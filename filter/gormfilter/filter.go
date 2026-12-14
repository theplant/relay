// Package gormfilter provides powerful and type-safe filtering capabilities for GORM queries.
package gormfilter

import (
	"cmp"
	"reflect"
	"sort"
	"strings"

	"github.com/pkg/errors"
	"github.com/samber/lo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/schema"

	filterpkg "github.com/theplant/relay/filter"
	"github.com/theplant/relay/internal/hook"
)

// FieldColumnInput provides context for building a field's column.
type FieldColumnInput struct {
	FieldName string
	Fold      bool
}

// FieldColumnOutput specifies the column to use for filtering.
// Column can be clause.Column or clause.Expr (for computed expressions like LOWER()).
type FieldColumnOutput struct {
	Column any // clause.Column or clause.Expr (for computed expressions like LOWER())
}

// FieldColumnFunc builds a column for a given field.
type FieldColumnFunc func(input *FieldColumnInput) (*FieldColumnOutput, error)

type options struct {
	disableBelongsTo bool
	disableHasOne    bool
	fieldColumnHook  func(next FieldColumnFunc) FieldColumnFunc
	complexityLimits *filterpkg.ComplexityLimits
}

type Option func(*options)

// likeEscaper makes % and _ in the input match literally. The escape character is
// named in the SQL (ESCAPE '!') because databases disagree on a default: SQLite has
// none, and MySQL reads a backslash in a string literal as its own escape.
var likeEscaper = strings.NewReplacer(`!`, `!!`, `%`, `!%`, `_`, `!_`)

// globEscaper makes GLOB's wildcards match literally by putting each in brackets.
var globEscaper = strings.NewReplacer(`*`, `[*]`, `?`, `[?]`, `[`, `[[]`)

// WithComplexityLimits replaces the filter.DefaultLimits a typed filter is checked
// against when it is passed to Scope; nil turns the check off. Use nil only for a
// filter the server built itself, such as an In over a long list of its own IDs.
// A filter.Map is not checked here: filter.ToMap and protofilter.ToMap check it.
func WithComplexityLimits(limits *filterpkg.ComplexityLimits) Option {
	return func(o *options) {
		o.complexityLimits = limits
	}
}

// WithDisableBelongsTo returns an option that disables filtering by belongs_to relationships.
// This can be useful when you want to prevent complex subqueries or restrict filtering to direct fields only.
func WithDisableBelongsTo() Option {
	return func(o *options) {
		o.disableBelongsTo = true
	}
}

// WithDisableHasOne returns an option that disables filtering by has_one relationships.
// This can be useful when you want to prevent complex subqueries or restrict filtering to direct fields only.
func WithDisableHasOne() Option {
	return func(o *options) {
		o.disableHasOne = true
	}
}

// WithDisableRelationships returns an option that disables filtering by all relationship types.
func WithDisableRelationships() Option {
	return func(o *options) {
		o.disableBelongsTo = true
		o.disableHasOne = true
	}
}

// WithFieldColumnHook installs a hook to customize how field columns are built.
// This allows dynamic column resolution based on field name and filter context (e.g., Fold).
// Multiple hooks can be chained together.
//
// Example:
//
//	// Filter on JSON field: WHERE "snapshot"->>'name' = 'Old Name'
//	snapshotHook := func(next gormfilter.FieldColumnFunc) gormfilter.FieldColumnFunc {
//	    return func(input *gormfilter.FieldColumnInput) (*gormfilter.FieldColumnOutput, error) {
//	        if input.FieldName == "SnapshotName" {
//	            var column any = clause.Column{Name: `"snapshot"->>'name'`, Raw: true}
//	            if input.Fold {
//	                column = clause.Expr{SQL: "LOWER(?)", Vars: []any{column}}
//	            }
//	            return &gormfilter.FieldColumnOutput{Column: column}, nil
//	        }
//	        return next(input)
//	    }
//	}
//
//	db.Scopes(gormfilter.Scope(&ProductFilter{
//	    Name: &filter.String{Eq: lo.ToPtr("Old Name")},
//	}, gormfilter.WithFieldColumnHook(snapshotHook)))
func WithFieldColumnHook(hooks ...func(next FieldColumnFunc) FieldColumnFunc) Option {
	return func(o *options) {
		o.fieldColumnHook = hook.Prepend(o.fieldColumnHook, hooks...)
	}
}

// Scope returns a GORM scope function that applies the given filter to the query.
// The filter parameter should be a struct with fields matching the model's schema.
// Fields use filter types from the filter package (filter.String, filter.Int, etc.).
//
// The filter struct can include:
//   - Field filters using types from the filter package
//   - Logical operators: And, Or, Not
//   - Relationship filters (BelongsTo, HasOne)
//
// Example:
//
//	type UserFilter struct {
//	    Name    *filter.String
//	    Age     *filter.Int
//	    Company *CompanyFilter  // BelongsTo relationship
//	    Profile *ProfileFilter  // HasOne relationship
//	    And     []*UserFilter
//	    Or      []*UserFilter
//	    Not     *UserFilter
//	}
//
//	// Simple filter
//	db.Scopes(gormfilter.Scope(&UserFilter{
//	    Name: &filter.String{Contains: lo.ToPtr("john"), Fold: true},
//	})).Find(&users)
//
//	// Complex filter with relationships
//	db.Scopes(gormfilter.Scope(&UserFilter{
//	    Age: &filter.Int{Gte: lo.ToPtr(18)},
//	    Company: &CompanyFilter{
//	        Name: &filter.String{Eq: lo.ToPtr("Tech Corp")},
//	    },
//	})).Find(&users)
//
//	// Logical combinations
//	db.Scopes(gormfilter.Scope(&UserFilter{
//	    Or: []*UserFilter{
//	        {Age: &filter.Int{Lt: lo.ToPtr(25)}},
//	        {Age: &filter.Int{Gt: lo.ToPtr(60)}},
//	    },
//	})).Find(&users)
//
// WARNING: Scope only narrows a query by what the filter says, and a nil In or Or
// says nothing. Alone in its field filter it is refused; next to another operator it
// is dropped and every row the other conditions allow is returned.
// Do not express "the rows this caller may see" as an In. Put it in a Where on db
// before Scope, where GORM writes a nil or an empty list as IN (NULL):
//
//	db.Where("id IN ?", allowedIDs).Scopes(gormfilter.Scope(clientFilter)).Find(&users)
//
// Options:
//   - WithDisableBelongsTo: Disables filtering by belongs_to relationships
//   - WithDisableHasOne: Disables filtering by has_one relationships
//   - WithDisableRelationships: Disables filtering by all relationship types
func Scope(filter any, opts ...Option) func(db *gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		if db == nil {
			return nil
		}

		if filter == nil {
			return db
		}

		options := &options{complexityLimits: filterpkg.DefaultLimits}
		for _, opt := range opts {
			opt(options)
		}

		fdb, err := addFilter(db, filter, options)
		if err != nil {
			_ = db.AddError(err)
			return db
		}
		return fdb
	}
}

func addFilter(db *gorm.DB, filter any, opts *options) (*gorm.DB, error) {
	if db == nil {
		return nil, errors.New("db is nil")
	}
	if filter == nil {
		return db, nil
	}

	model := cmp.Or(db.Statement.Model, db.Statement.Dest)
	if model == nil {
		return nil, errors.New("model is nil")
	}
	// Parse keeps a Table that is already set: db.Table names the table or alias the
	// query reads from, and the filter's columns must be qualified with it.
	stmt := &gorm.Statement{DB: db, Table: db.Statement.Table}
	if err := stmt.Parse(model); err != nil {
		return nil, errors.Wrap(err, "parse schema with db")
	}

	var filterMap map[string]any
	switch f := filter.(type) {
	case filterpkg.Map:
		filterMap = f
	case map[string]any:
		if f == nil {
			return db, nil // names no column
		}
		// Keys of a plain map may come straight from a client and name any column.
		return nil, errors.New("plain map[string]any filter refused: build it with filter.ToMap or protofilter.ToMap, or convert a map whose keys the server built with filter.Map(m)")
	default:
		// A typed filter may come straight from a client, so it is limited by default;
		// WithComplexityLimits(nil) is for one the server built.
		var err error
		filterMap, err = filterpkg.ToMap(filter, filterpkg.WithComplexityLimits(opts.complexityLimits))
		if err != nil {
			return nil, err
		}
	}
	expr, err := buildFilterExpr(stmt, filterMap, opts)
	if err != nil {
		return nil, err
	}
	if expr != nil {
		db = db.Where(expr)
	}
	return db, nil
}

// patternMatchExpr builds Contains, StartsWith and EndsWith as a literal match.
// Without Fold the match is case-sensitive: SQLite's LIKE ignores ASCII case, so it
// uses GLOB there, and MySQL's default collations ignore case, so the pattern is
// also compared as binary there. Every other database, PostgreSQL included, uses LIKE.
func patternMatchExpr(dialect string, column any, op, str string, fold bool) clause.Expression {
	wrap := func(escaped, any string) string {
		switch op {
		case "Contains":
			return any + escaped + any
		case "StartsWith":
			return escaped + any
		default: // EndsWith
			return any + escaped
		}
	}
	if !fold && dialect == "sqlite" {
		return clause.Expr{SQL: "? GLOB ?", Vars: []any{column, wrap(globEscaper.Replace(str), "*")}}
	}
	pattern := wrap(likeEscaper.Replace(str), "%")
	if !fold && dialect == "mysql" {
		// The plain LIKE lets MySQL use an index range scan for StartsWith; the binary
		// one alone would scan the whole index.
		return clause.Expr{SQL: "(? LIKE ? ESCAPE '!' AND ? LIKE CAST(? AS BINARY) ESCAPE '!')", Vars: []any{column, pattern, column, pattern}}
	}
	return clause.Expr{SQL: "? LIKE ? ESCAPE '!'", Vars: []any{column, pattern}}
}

func buildFilterExpr(stmt *gorm.Statement, filterMap map[string]any, opts *options) (clause.Expression, error) {
	var exprs []clause.Expression

	keys := lo.Keys(filterMap)
	sort.Strings(keys)

	for _, key := range keys {
		value := filterMap[key]
		if value == nil {
			continue
		}

		switch key {
		case "And", "Or":
			filters, ok := value.([]any)
			if !ok {
				return nil, errors.Errorf("invalid %s filter format", strings.ToUpper(key))
			}
			var subExprs []clause.Expression
			for _, f := range filters {
				filterData, ok := f.(map[string]any)
				if !ok {
					return nil, errors.Errorf("invalid filter in %s array", strings.ToUpper(key))
				}
				expr, err := buildFilterExpr(stmt, filterData, opts)
				if err != nil {
					return nil, err
				}
				// An item with no condition is true; skipping it would narrow an Or,
				// and under a Not that widens the result.
				if expr == nil {
					return nil, errors.Errorf("%s has an item with no condition", strings.ToUpper(key))
				}
				subExprs = append(subExprs, expr)
			}
			if key == "Or" && len(subExprs) == 0 {
				return nil, errors.New("empty OR matches nothing; leave it out to not filter")
			}
			if len(subExprs) > 0 {
				switch {
				case key == "And":
					exprs = append(exprs, clause.And(subExprs...))
				case len(subExprs) == 1:
					// GORM joins a one-element clause.OrConditions to the previous
					// expression with OR, which would turn "a AND OR(b)" into "a OR b".
					exprs = append(exprs, subExprs[0])
				default:
					exprs = append(exprs, clause.Or(subExprs...))
				}
			}

		case "Not":
			filterData, ok := value.(map[string]any)
			if !ok {
				return nil, errors.Errorf("invalid NOT filter format")
			}
			expr, err := buildFilterExpr(stmt, filterData, opts)
			if err != nil {
				return nil, err
			}
			if expr == nil {
				return nil, errors.New("NOT has no condition")
			}
			exprs = append(exprs, ClauseNot(expr))

		default:
			filterData, ok := value.(map[string]any)
			if !ok {
				return nil, errors.Errorf("invalid filter format for field %s", key)
			}
			expr, err := buildFilterFieldExpr(stmt, key, filterData, opts)
			if err != nil {
				return nil, err
			}
			if expr != nil {
				exprs = append(exprs, expr)
			}
		}
	}

	return clause.And(exprs...), nil
}

func buildFilterFieldExpr(stmt *gorm.Statement, fieldName string, filter map[string]any, opts *options) (clause.Expression, error) {
	// Check if this is a relationship
	if rel := stmt.Schema.Relationships.Relations[fieldName]; rel != nil {
		switch rel.Type {
		case schema.BelongsTo:
			if opts != nil && opts.disableBelongsTo {
				return nil, errors.Errorf("belongs_to filter is disabled for field %q", fieldName)
			}
			return buildRelationshipFilterExpr(stmt, rel, filter, opts)
		case schema.HasOne:
			if opts != nil && opts.disableHasOne {
				return nil, errors.Errorf("has_one filter is disabled for field %q", fieldName)
			}
			return buildRelationshipFilterExpr(stmt, rel, filter, opts)
		default:
			return nil, errors.Errorf("unsupported relationship type %q for field %q (only belongs_to and has_one are supported)", rel.Type, fieldName)
		}
	}

	var exprs []clause.Expression

	fold := false
	if v, ok := filter["Fold"].(bool); ok && v {
		fold = true
	}

	// Build default field column function
	fieldColumnFunc := func(input *FieldColumnInput) (*FieldColumnOutput, error) {
		field, ok := stmt.Schema.FieldsByName[input.FieldName]
		if !ok {
			return nil, errors.Errorf("missing field %q in schema", input.FieldName)
		}

		var column any
		column = clause.Column{Table: stmt.Table, Name: field.DBName}
		if input.Fold {
			column = clause.Expr{SQL: "LOWER(?)", Vars: []any{column}}
		}
		return &FieldColumnOutput{Column: column}, nil
	}

	// Apply hook if provided
	if opts != nil && opts.fieldColumnHook != nil {
		fieldColumnFunc = opts.fieldColumnHook(fieldColumnFunc)
	}

	// Get column from field column func
	output, err := fieldColumnFunc(&FieldColumnInput{
		FieldName: fieldName,
		Fold:      fold,
	})
	if err != nil {
		return nil, errors.Wrapf(err, "field column func failed for field %q", fieldName)
	}
	if output == nil || output.Column == nil {
		return nil, errors.Errorf("field column func returned no column for field %q", fieldName)
	}

	column := output.Column
	if name, ok := column.(string); ok {
		// clause.Eq quotes a string column, but a string in Vars is bound as a value:
		// make it a column for the operators built with clause.Expr too.
		column = clause.Column{Name: name}
	}

	ops := lo.Keys(filter)
	sort.Strings(ops)

	for _, op := range ops {
		value := filter[op]
		if value == nil || op == "Fold" {
			continue
		}

		var expr clause.Expression

		switch op {
		case "Eq", "Neq", "Lt", "Lte", "Gt", "Gte":
			value = foldValue(value, fold)
			switch op {
			case "Eq":
				expr = clause.Eq{Column: column, Value: value}
			case "Neq":
				expr = clause.Neq{Column: column, Value: value}
			case "Lt":
				expr = clause.Lt{Column: column, Value: value}
			case "Lte":
				expr = clause.Lte{Column: column, Value: value}
			case "Gt":
				expr = clause.Gt{Column: column, Value: value}
			case "Gte":
				expr = clause.Gte{Column: column, Value: value}
			}

		case "In", "NotIn":
			arr, ok := value.([]any)
			if !ok {
				return nil, errors.Errorf("invalid %s values for field %q", op, fieldName)
			}
			if len(arr) == 0 {
				return nil, errors.Errorf("empty %s values for field %q", op, fieldName)
			}

			if fold {
				arr = foldArray(arr)
			}
			expr = clause.IN{Column: column, Values: arr}
			if op != "In" {
				expr = clause.Not(expr)
			}

		case "IsNull":
			isNull, ok := value.(bool)
			if !ok {
				return nil, errors.Errorf("invalid IS NULL value for field %q", fieldName)
			}
			if isNull {
				expr = clause.Eq{Column: column, Value: nil}
			} else {
				expr = clause.Neq{Column: column, Value: nil}
			}

		case "Contains", "StartsWith", "EndsWith":
			str, ok := value.(string)
			if !ok {
				return nil, errors.Errorf("invalid %s value for field %q", op, fieldName)
			}
			if fold {
				str = strings.ToLower(str)
			}
			// stmt.Name() is the dialector's name (postgres, mysql, sqlite, ...).
			expr = patternMatchExpr(stmt.Name(), column, op, str, fold)

		default:
			return nil, errors.Errorf("unknown operator %s for field %q", op, fieldName)
		}

		if expr != nil {
			exprs = append(exprs, expr)
		}
	}

	if len(exprs) == 0 {
		return nil, errors.Errorf("field %q filter has no operators specified", fieldName)
	}

	return clause.And(exprs...), nil
}

// foldValue handles case folding for a single value, converting strings to lowercase if case-insensitive comparison is needed
func foldValue(value any, fold bool) any {
	if str, ok := value.(string); ok && fold {
		return strings.ToLower(str)
	}
	return value
}

// foldArray handles case folding for array values, converting all strings to lowercase
func foldArray(arr []any) []any {
	result := make([]any, len(arr))
	for i, v := range arr {
		if str, ok := v.(string); ok {
			result[i] = strings.ToLower(str)
		} else {
			result[i] = v
		}
	}
	return result
}

func buildRelationshipFilterExpr(stmt *gorm.Statement, rel *schema.Relationship, filter map[string]any, opts *options) (clause.Expression, error) {
	if len(rel.References) == 0 {
		return nil, errors.Errorf("no references found for %s relationship %q", rel.Type, rel.Name)
	}

	if len(rel.References) > 1 {
		// Matching on the first column alone would pair rows that differ in the others.
		return nil, errors.Errorf("%s relationship %q joins on %d columns; only single-column relationships can be filtered", rel.Type, rel.Name, len(rel.References))
	}

	foreignKey := rel.References[0].ForeignKey
	if foreignKey == nil {
		return nil, errors.Errorf("foreign key not found for %s relationship %q", rel.Type, rel.Name)
	}

	referencedKey := rel.References[0].PrimaryKey
	if referencedKey == nil {
		return nil, errors.Errorf("referenced key not found for %s relationship %q", rel.Type, rel.Name)
	}

	modelType := rel.FieldSchema.ModelType
	var relatedModelInstance any
	if modelType.Kind() == reflect.Ptr {
		relatedModelInstance = reflect.New(modelType.Elem()).Interface()
	} else {
		relatedModelInstance = reflect.New(modelType).Interface()
	}

	subQuery := stmt.DB.Session(&gorm.Session{NewDB: true}).Model(relatedModelInstance)

	// The nested map was split out of an already-accepted filter, so it is trusted.
	subQuery, err := addFilter(subQuery, filterpkg.Map(filter), opts)
	if err != nil {
		return nil, err
	}

	// Render the subquery with a mark for each bound value; Build puts the values back
	// through the outer statement, so they get its placeholders.
	originalDialector := subQuery.Statement.Dialector
	subQuery.Statement.Dialector = &varMarkDialector{Dialector: originalDialector}

	var localColumn, subQueryColumn clause.Column
	var localField, subQueryField *schema.Field

	switch rel.Type {
	case schema.BelongsTo:
		// BelongsTo: foreign key is in current table, primary key is in related table
		// Query: current_table.foreign_key IN (SELECT related_table.primary_key WHERE ...)
		localField, subQueryField = foreignKey, referencedKey

	case schema.HasOne:
		// HasOne: primary key is in current table, foreign key is in related table
		// Query: current_table.primary_key IN (SELECT related_table.foreign_key WHERE ...)
		localField, subQueryField = referencedKey, foreignKey
	}
	localColumn = clause.Column{Table: stmt.Table, Name: localField.DBName}
	subQueryColumn = clause.Column{Table: clause.CurrentTable, Name: subQueryField.DBName}

	// A relationship filter means "a related row exists and matches", so it must be
	// plainly true or false. A NULL on either side of IN makes it unknown instead:
	// one NULL in the subquery empties every NOT IN, and a NULL local key drops the
	// row from any NOT around the filter.
	if !neverNull(subQueryField) {
		subQuery = subQuery.Where(clause.Neq{Column: subQueryColumn, Value: nil})
	}

	dryRun := subQuery.
		Clauses(clause.Select{Columns: []clause.Column{subQueryColumn}}).
		Session(&gorm.Session{DryRun: true}).
		Find(nil)
	// A callback (a plugin's check, say) may refuse the subquery; running the outer
	// query without what it asked for would be wrong.
	if err := dryRun.Error; err != nil {
		return nil, errors.Wrapf(err, "build %s relationship %q subquery", rel.Type, rel.Name)
	}
	dryRunStmt := dryRun.Statement

	return &RelationshipInExpr{
		Expr: clause.Expr{
			SQL:  dryRunStmt.SQL.String(),
			Vars: dryRunStmt.Vars,
		},
		LocalColumn:   localColumn,
		LocalNullable: !neverNull(localField),
	}, nil
}

func neverNull(f *schema.Field) bool {
	return f.PrimaryKey || f.NotNull
}

// varMark stands for a bound value in a rendered subquery. It is not "?", which a raw
// column can hold literally (a string literal, the jsonb ? operator): re-reading "?"
// as placeholders would hand every value after it to the wrong one.
const varMark = "\x00"

// varMarkDialector wraps any dialector to write varMark for each bound value.
type varMarkDialector struct {
	gorm.Dialector
}

func (d *varMarkDialector) BindVarTo(writer clause.Writer, stmt *gorm.Statement, v any) {
	_, _ = writer.WriteString(varMark)
}

// buildSubquery writes the rendered subquery, adding each bound value where its mark is.
func (in *RelationshipInExpr) buildSubquery(builder clause.Builder) {
	parts := strings.Split(in.SQL, varMark)
	for i, part := range parts {
		_, _ = builder.WriteString(part)
		if i < len(parts)-1 && i < len(in.Vars) {
			builder.AddVar(builder, in.Vars[i])
		}
	}
}

// RelationshipInExpr represents an IN subquery expression for relationship filters (BelongsTo, HasOne)
type RelationshipInExpr struct {
	clause.Expr
	LocalColumn clause.Column
	// LocalNullable says LocalColumn can be NULL; the expression then checks for it
	// so that it stays true or false and never unknown.
	LocalNullable bool
}

func (in *RelationshipInExpr) Build(builder clause.Builder) {
	if in.LocalNullable {
		_ = builder.WriteByte('(')
		builder.WriteQuoted(in.LocalColumn)
		_, _ = builder.WriteString(" IS NOT NULL AND ")
	}
	builder.WriteQuoted(in.LocalColumn)
	_, _ = builder.WriteString(" IN (")
	in.buildSubquery(builder)
	_ = builder.WriteByte(')')
	if in.LocalNullable {
		_ = builder.WriteByte(')')
	}
}

func (in *RelationshipInExpr) NegationBuild(builder clause.Builder) {
	if in.LocalNullable {
		_ = builder.WriteByte('(')
		builder.WriteQuoted(in.LocalColumn)
		_, _ = builder.WriteString(" IS NULL OR ")
	}
	builder.WriteQuoted(in.LocalColumn)
	_, _ = builder.WriteString(" NOT IN (")
	in.buildSubquery(builder)
	_ = builder.WriteByte(')')
	if in.LocalNullable {
		_ = builder.WriteByte(')')
	}
}
