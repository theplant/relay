package gormrelay

import (
	"context"
	"database/sql/driver"
	"encoding/base64"
	"encoding/json"
	"reflect"

	"github.com/pkg/errors"
	"github.com/samber/lo"
	"github.com/samber/lo/mutable"
	"golang.org/x/exp/maps"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/schema"

	"github.com/theplant/relay"
	"github.com/theplant/relay/cursor"
)

// keysetColumn is an order-by column as the keyset condition needs it.
type keysetColumn struct {
	clause.Column
	// Nullable says the column can hold NULL, so the condition has to place NULL rows.
	Nullable bool
	// Bytes says the field is a []byte, which the cursor holds as base64 text.
	Bytes bool
}

var (
	valuerType        = reflect.TypeOf((*driver.Valuer)(nil)).Elem()
	jsonMarshalerType = reflect.TypeOf((*json.Marshaler)(nil)).Elem()
)

// isBytes says whether a field marshals as base64 text: a []byte (or a pointer to
// one) with no MarshalJSON of its own.
func isBytes(t reflect.Type) bool {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Uint8 &&
		!reflect.PointerTo(t).Implements(jsonMarshalerType)
}

// canBeNull says whether a cursor can carry NULL for the field: the column allows
// it and the Go type can hold it (a pointer, or a Valuer such as sql.NullString).
// A plain string or time.Time field never yields a NULL cursor value, so its
// condition stays a bare comparison that an index can serve.
//
// WARNING: if such a column does hold NULL, GORM scans it as the zero value, the
// cursor carries that, and paging past it skips every NULL row without an error.
// Give the field a pointer or sql.Null* type, or make the column NOT NULL.
func canBeNull(f *schema.Field) bool {
	if f.PrimaryKey || f.NotNull {
		return false
	}
	switch f.FieldType.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Interface:
		return true
	}
	return f.FieldType.Implements(valuerType) || reflect.PointerTo(f.FieldType).Implements(valuerType)
}

// beyondExpr matches the rows that sort strictly beyond v on one column. NULL rows
// sit at one end of the order (nullsLarge: after every value, as in PostgreSQL), and
// a plain < or > never matches them, which would drop them from every later page.
// It returns nil when no row can be beyond v.
func beyondExpr(column keysetColumn, v any, desc, nullsLarge bool) clause.Expression {
	nullsBeyond := desc != nullsLarge // NULL rows come after non-NULL rows in this direction
	if v == nil {
		if nullsBeyond {
			return nil
		}
		return clause.Neq{Column: column.Column, Value: nil}
	}
	var expr clause.Expression
	if desc {
		expr = clause.Lt{Column: column.Column, Value: v}
	} else {
		expr = clause.Gt{Column: column.Column, Value: v}
	}
	if column.Nullable && nullsBeyond {
		expr = clause.Or(expr, clause.Eq{Column: column.Column, Value: nil})
	}
	return expr
}

func buildWhereExpr(getColumn func(fieldName string) (keysetColumn, error), orderBy []relay.Order, keyset map[string]any, reverse, nullsLarge bool) (clause.Expression, error) {
	ors := make([]clause.Expression, 0, len(orderBy))
	eqs := make([]clause.Expression, 0, len(orderBy))
	for i, order := range orderBy {
		v, ok := keyset[order.Field]
		if !ok {
			return nil, errors.Errorf("missing field %q in keyset", order.Field)
		}

		column, err := getColumn(order.Field)
		if err != nil {
			return nil, err
		}
		if s, ok := v.(string); ok && column.Bytes {
			b, err := base64.StdEncoding.DecodeString(s)
			if err != nil {
				return nil, errors.Wrapf(err, "invalid cursor: key %q is not base64", order.Field)
			}
			v = b
		}

		desc := order.Direction == relay.OrderDirectionDesc
		if reverse {
			desc = !desc
		}

		if expr := beyondExpr(column, v, desc, nullsLarge); expr != nil {
			ands := make([]clause.Expression, len(eqs)+1)
			copy(ands, eqs)
			ands[len(eqs)] = expr
			ors = append(ors, clause.And(ands...))
		}

		if i < len(orderBy)-1 {
			eqs = append(eqs, clause.Eq{Column: column.Column, Value: v})
		}
	}
	if len(ors) == 0 {
		return clause.Expr{SQL: "1 = 0"}, nil
	}
	return clause.And(clause.Or(ors...)), nil
}

// Example:
// db.Clauses(
//
//	 	// This is for `Where`, so we cant use `Where(clause.And(clause.Or(...),clause.Or(...)))`
//		clause.And(
//			clause.Or( // after
//				clause.And(
//					clause.Gt{Column: "age", Value: 85}, // ASC
//				),
//				clause.And(
//					clause.Eq{Column: "age", Value: 85},
//					clause.Lt{Column: "name", Value: "name15"}, // DESC
//				),
//			),
//		),
//		clause.And(
//			clause.Or( // before
//				clause.And(
//					clause.Lt{Column: "age", Value: 88},
//				),
//				clause.And(
//					clause.Eq{Column: "age", Value: 88},
//					clause.Gt{Column: "name", Value: "name12"},
//				),
//			),
//		),
//		clause.OrderBy{
//			Columns: []clause.OrderByColumn{
//				{Column: clause.Column{Name: "age"}, Desc: false},
//				{Column: clause.Column{Name: "name"}, Desc: true},
//			},
//		},
//		clause.Limit{Limit: &limit},
//
// )
func scopeKeyset(computedColumns map[string]clause.Column, after, before *map[string]any, orderBy []relay.Order, limit int, fromEnd bool) func(db *gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		if db.Statement.Model == nil {
			_ = db.AddError(errors.New("model is nil"))
			return db
		}
		// The cursor condition follows orderBy; a caller's ORDER BY would sort ahead of it
		// and make pages repeat or skip rows.
		if _, ok := db.Statement.Clauses[clause.OrderBy{}.Name()]; ok {
			_ = db.AddError(errors.New("db must not carry an ORDER BY for keyset pagination; pass the order as OrderBy"))
			return db
		}

		s, err := parseSchema(db, db.Statement.Model)
		if err != nil {
			_ = db.AddError(err)
			return db
		}

		getColumn := func(fieldName string) (keysetColumn, error) {
			if column, ok := computedColumns[fieldName]; ok {
				return keysetColumn{Column: column, Nullable: true}, nil
			}
			field, ok := s.FieldsByName[fieldName]
			if !ok {
				return keysetColumn{}, errors.Errorf("missing field %q in schema", fieldName)
			}
			return keysetColumn{
				Column:   clause.Column{Table: clause.CurrentTable, Name: field.DBName},
				Nullable: canBeNull(field),
				Bytes:    isBytes(field.FieldType),
			}, nil
		}
		// PostgreSQL sorts NULL after every value; MySQL and SQLite sort it before.
		nullsLarge := db.Name() == "postgres"

		var exprs []clause.Expression

		if after != nil {
			expr, err := buildWhereExpr(getColumn, orderBy, *after, false, nullsLarge)
			if err != nil {
				_ = db.AddError(err)
				return db
			}
			exprs = append(exprs, expr)
		}

		if before != nil {
			expr, err := buildWhereExpr(getColumn, orderBy, *before, true, nullsLarge)
			if err != nil {
				_ = db.AddError(err)
				return db
			}
			exprs = append(exprs, expr)
		}

		computedColumns = lo.MapEntries(computedColumns, func(field string, column clause.Column) (string, clause.Column) {
			column.Alias = ComputedFieldToColumnAlias(field)
			return field, column
		})

		if len(orderBy) > 0 {
			orderByColumns := make([]clause.OrderByColumn, 0, len(orderBy))
			for _, orderBy := range orderBy {
				column, ok := computedColumns[orderBy.Field]
				if ok {
					column = clause.Column{Name: column.Alias, Raw: true}
				} else {
					kc, err := getColumn(orderBy.Field)
					if err != nil {
						_ = db.AddError(err)
						return db
					}
					column = kc.Column
				}

				desc := orderBy.Direction == relay.OrderDirectionDesc
				if fromEnd {
					desc = !desc
				}
				orderByColumns = append(orderByColumns, clause.OrderByColumn{
					Column: column,
					Desc:   desc,
				})
			}
			exprs = append(exprs, clause.OrderBy{Columns: orderByColumns})
		}

		if limit > 0 {
			exprs = append(exprs, clause.Limit{Limit: &limit})
		} else {
			_ = db.AddError(errors.New("limit must be greater than 0"))
		}
		if len(computedColumns) > 0 {
			db = db.Scopes(AppendSelect(maps.Values(computedColumns)...))
		}
		return db.Clauses(exprs...)
	}
}

type KeysetFinder[T any] struct {
	db   *gorm.DB
	opts options[T]
}

func NewKeysetFinder[T any](db *gorm.DB, opts ...Option[T]) *KeysetFinder[T] {
	o := options[T]{}
	for _, opt := range opts {
		opt(&o)
	}
	return &KeysetFinder[T]{db: db, opts: o}
}

func (a *KeysetFinder[T]) Find(ctx context.Context, after, before *map[string]any, orderBy []relay.Order, limit int, fromEnd bool) ([]cursor.Node[T], error) {
	if limit == 0 {
		return []cursor.Node[T]{}, nil
	}

	db := a.db.WithContext(ctx)
	db, err := refuseOffset(db, 0)
	if err != nil {
		return nil, err
	}

	basedOnModel, err := shouldBasedOnModel[T](db)
	if err != nil {
		return nil, err
	}

	if !basedOnModel {
		db = applyModel[T](db)
	}

	if a.opts.Computed != nil {
		if err := a.opts.Computed.Validate(); err != nil {
			return nil, err
		}

		scanner, err := a.opts.Computed.Scanner(db)
		if err != nil {
			return nil, err
		}

		computedResults, err := computedSplitScan(
			db.Scopes(scopeKeyset(a.opts.Computed.Columns, after, before, orderBy, limit, fromEnd)),
			scanner.Destination,
			a.opts.Computed.Columns,
		)
		if err != nil {
			return nil, err
		}

		nodes := scanner.Transform(computedResults)
		if fromEnd {
			mutable.Reverse(nodes)
		}
		return nodes, nil
	}

	if basedOnModel {
		modelType := reflect.TypeOf(db.Statement.Model)
		sliceType := reflect.SliceOf(modelType)
		nodesVal := reflect.New(sliceType).Elem()

		err := db.Scopes(scopeKeyset(nil, after, before, orderBy, limit, fromEnd)).Find(nodesVal.Addr().Interface()).Error
		if err != nil {
			return nil, errors.Wrap(err, "failed to find records based on model")
		}

		nodes := make([]T, nodesVal.Len())
		for i := 0; i < nodesVal.Len(); i++ {
			node, ok := nodesVal.Index(i).Interface().(T)
			if !ok {
				return nil, errors.Errorf("db.Model type %s does not match the paginated type %T", nodesVal.Type().Elem(), node)
			}
			nodes[i] = node
		}

		if fromEnd {
			mutable.Reverse(nodes)
		}
		return lo.Map(nodes, func(node T, _ int) cursor.Node[T] {
			return &cursor.SelfNode[T]{Node: node}
		}), nil
	}

	var nodes []T
	err = db.Scopes(scopeKeyset(nil, after, before, orderBy, limit, fromEnd)).Find(&nodes).Error
	if err != nil {
		return nil, errors.Wrap(err, "failed to find records with keyset pagination")
	}
	if fromEnd {
		mutable.Reverse(nodes)
	}
	return lo.Map(nodes, func(node T, _ int) cursor.Node[T] {
		return &cursor.SelfNode[T]{Node: node}
	}), nil
}

func (a *KeysetFinder[T]) Count(ctx context.Context) (int, error) {
	db := a.db.WithContext(ctx)
	db, err := refuseOffset(db, 0)
	if err != nil {
		return 0, err
	}

	basedOnModel, err := shouldBasedOnModel[T](db)
	if err != nil {
		return 0, err
	}

	if !basedOnModel {
		db = applyModel[T](db)
	}

	var totalCount int64
	if err := db.Count(&totalCount).Error; err != nil {
		return 0, errors.Wrap(err, "failed to count total records")
	}
	return int(totalCount), nil
}

var _ cursor.KeysetFinder[any] = &KeysetFinder[any]{}

func NewKeysetAdapter[T any](db *gorm.DB, opts ...Option[T]) relay.ApplyCursorsFunc[T] {
	return cursor.NewKeysetAdapter(NewKeysetFinder(db, opts...))
}
