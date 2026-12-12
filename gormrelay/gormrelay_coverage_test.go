package gormrelay

import (
	"context"
	"database/sql"
	"math"
	"testing"

	"github.com/pkg/errors"
	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/theplant/relay"
	"github.com/theplant/relay/cursor"
)

func onePriorityComputed() *Computed[*User] {
	return &Computed[*User]{
		Columns: NewComputedColumns(map[string]string{"Priority": "CASE WHEN users.age > 50 THEN 1 ELSE 2 END"}),
		Scanner: NewComputedScanner[*User],
	}
}

// A Where the caller puts on the db (a tenant or permission scope) must hold on
// every page, in the count, and must not pick up the previous request's cursor.
func TestCallerWhereHoldsOnEveryPage(t *testing.T) {
	resetDB(t)

	adapters := map[string]func(*gorm.DB, ...Option[*User]) relay.ApplyCursorsFunc[*User]{
		"keyset": NewKeysetAdapter[*User],
		"offset": NewOffsetAdapter[*User],
	}
	for name, adapter := range adapters {
		for _, computed := range []bool{false, true} {
			t.Run(name+lo.Ternary(computed, "/computed", ""), func(t *testing.T) {
				var opts []Option[*User]
				if computed {
					opts = append(opts, WithComputed(onePriorityComputed()))
				}
				scoped := db.Where("age > ?", 90) // ids 1..10
				p := relay.New(
					cursor.Base64(adapter(scoped, opts...)),
					relay.EnsurePrimaryOrderBy[*User](relay.Order{Field: "ID"}),
				)

				var ids []int
				var after *string
				for range 5 {
					conn, err := p.Paginate(context.Background(), &relay.PaginateRequest[*User]{First: lo.ToPtr(4), After: after})
					require.NoError(t, err)
					require.Equal(t, 10, *conn.TotalCount)
					for _, n := range conn.Nodes {
						ids = append(ids, n.ID)
					}
					if !conn.PageInfo.HasNextPage {
						break
					}
					after = conn.PageInfo.EndCursor
				}
				assert.Equal(t, []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}, ids)

				// The first page again: nothing from the earlier cursors sticks to the db.
				conn, err := p.Paginate(context.Background(), &relay.PaginateRequest[*User]{First: lo.ToPtr(2)})
				require.NoError(t, err)
				assert.Equal(t, []int{1, 2}, lo.Map(conn.Nodes, func(u *User, _ int) int { return u.ID }))
			})
		}
	}
}

type joinedNote struct {
	ID     int `gorm:"primarykey"`
	UserID int
	Age    int
}

// Order and cursor columns are qualified with the model's table, so a join that
// brings in columns of the same name does not make them ambiguous.
func TestKeysetWithJoinOfSameColumnNames(t *testing.T) {
	resetDB(t)
	require.NoError(t, db.Exec("DROP TABLE IF EXISTS joined_notes").Error)
	require.NoError(t, db.AutoMigrate(&joinedNote{}))
	require.NoError(t, db.Create(&[]joinedNote{{ID: 1, UserID: 1, Age: 7}, {ID: 2, UserID: 2, Age: 7}, {ID: 3, UserID: 3, Age: 7}}).Error)

	base := db.Joins("JOIN joined_notes ON joined_notes.user_id = users.id")
	p := relay.New(NewKeysetAdapter[*User](base), relay.EnsurePrimaryOrderBy[*User](relay.Order{Field: "ID"}))
	orderBy := []relay.Order{{Field: "Age", Direction: relay.OrderDirectionDesc}}
	conn, err := p.Paginate(context.Background(), &relay.PaginateRequest[*User]{First: lo.ToPtr(2), OrderBy: orderBy})
	require.NoError(t, err)
	assert.Equal(t, []int{1, 2}, lo.Map(conn.Nodes, func(u *User, _ int) int { return u.ID }))

	conn, err = p.Paginate(context.Background(), &relay.PaginateRequest[*User]{First: lo.ToPtr(2), After: conn.PageInfo.EndCursor, OrderBy: orderBy})
	require.NoError(t, err)
	assert.Equal(t, []int{3}, lo.Map(conn.Nodes, func(u *User, _ int) int { return u.ID }))
}

type nullableAge struct {
	ID  int `gorm:"primarykey"`
	Age *int
}

func TestKeysetFinderDirect(t *testing.T) {
	require.NoError(t, db.Exec("DROP TABLE IF EXISTS nullable_ages").Error)
	require.NoError(t, db.AutoMigrate(&nullableAge{}))
	require.NoError(t, db.Create(&[]nullableAge{{ID: 1, Age: lo.ToPtr(1)}, {ID: 2}}).Error)
	ctx := context.Background()
	f := NewKeysetFinder[*nullableAge](db)
	orderBy := []relay.Order{{Field: "Age"}}

	t.Run("nothing sorts after a NULL in a NULLS LAST order", func(t *testing.T) {
		nodes, err := f.Find(ctx, &map[string]any{"Age": nil}, nil, orderBy, 10, false)
		require.NoError(t, err)
		assert.Empty(t, nodes)
	})

	t.Run("cursor missing an order-by field", func(t *testing.T) {
		_, err := f.Find(ctx, &map[string]any{"ID": 1}, nil, orderBy, 10, false)
		assert.ErrorContains(t, err, `missing field "Age" in keyset`)
		_, err = f.Find(ctx, nil, &map[string]any{"ID": 1}, orderBy, 10, false)
		assert.ErrorContains(t, err, `missing field "Age" in keyset`)
	})

	t.Run("order by a field the model lacks", func(t *testing.T) {
		_, err := f.Find(ctx, &map[string]any{"Nope": 1}, nil, []relay.Order{{Field: "Nope"}}, 10, false)
		assert.ErrorContains(t, err, `missing field "Nope" in schema`)
		_, err = f.Find(ctx, nil, nil, []relay.Order{{Field: "Nope"}}, 10, false)
		assert.ErrorContains(t, err, `missing field "Nope" in schema`)
	})

	t.Run("negative limit", func(t *testing.T) {
		_, err := f.Find(ctx, nil, nil, orderBy, -1, false)
		assert.ErrorContains(t, err, "limit must be greater than 0")
	})
}

func TestFinderErrors(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	scannerErr := errors.New("scanner failed")
	badComputed := map[string]*Computed[*User]{
		"invalid computed": {Columns: map[string]clause.Column{}, Scanner: NewComputedScanner[*User]},
		"scanner error": {
			Columns: NewComputedColumns(map[string]string{"X": "1"}),
			Scanner: func(*gorm.DB) (*ComputedScanner[*User], error) { return nil, scannerErr },
		},
		"bad expression": {
			Columns: NewComputedColumns(map[string]string{"X": "no_such_column"}),
			Scanner: NewComputedScanner[*User],
		},
	}
	wantErr := map[string]string{
		"invalid computed": "Columns must not be empty",
		"scanner error":    "scanner failed",
		"bad expression":   "failed to scan records with computed columns",
	}
	for name, c := range badComputed {
		t.Run("keyset/"+name, func(t *testing.T) {
			_, err := NewKeysetFinder(db, WithComputed(c)).Find(ctx, nil, nil, []relay.Order{{Field: "ID"}}, 10, false)
			assert.ErrorContains(t, err, wantErr[name])
		})
		t.Run("offset/"+name, func(t *testing.T) {
			_, err := NewOffsetFinder(db, WithComputed(c)).Find(ctx, []relay.Order{{Field: "ID"}}, 0, 10)
			assert.ErrorContains(t, err, wantErr[name])
		})
	}

	t.Run("T is neither a struct nor a pointer to one, and no Model", func(t *testing.T) {
		_, err := NewKeysetFinder[int](db).Find(ctx, nil, nil, nil, 10, false)
		assert.ErrorContains(t, err, "invalid model type")
		_, err = NewKeysetFinder[int](db).Count(ctx)
		assert.ErrorContains(t, err, "invalid model type")
		_, err = NewOffsetFinder[int](db).Find(ctx, nil, 0, 10)
		assert.ErrorContains(t, err, "invalid model type")
		_, err = NewOffsetFinder[int](db).Count(ctx)
		assert.ErrorContains(t, err, "invalid model type")
	})

	t.Run("Model that is not a schema", func(t *testing.T) {
		_, err := NewKeysetFinder[any](db.Model(new(int))).Find(ctx, nil, nil, []relay.Order{{Field: "ID"}}, 10, false)
		assert.ErrorContains(t, err, "failed to parse schema")
		_, err = NewOffsetFinder[any](db.Model(new(int))).Find(ctx, []relay.Order{{Field: "ID"}}, 0, 10)
		assert.ErrorContains(t, err, "failed to parse schema")
	})

	t.Run("database errors", func(t *testing.T) {
		missing := func() *gorm.DB { return db.Table("no_such_table") }
		_, err := NewKeysetFinder[*User](missing()).Find(ctx, nil, nil, []relay.Order{{Field: "ID"}}, 10, false)
		assert.ErrorContains(t, err, "failed to find records with keyset pagination")
		_, err = NewKeysetFinder[any](missing().Model(&User{})).Find(ctx, nil, nil, []relay.Order{{Field: "ID"}}, 10, false)
		assert.ErrorContains(t, err, "failed to find records based on model")
		_, err = NewOffsetFinder[*User](missing()).Find(ctx, nil, 0, 10)
		assert.ErrorContains(t, err, "failed to find records with offset pagination")
		_, err = NewOffsetFinder[any](missing().Model(&User{})).Find(ctx, nil, 0, 10)
		assert.ErrorContains(t, err, "failed to find records based on model")
		_, err = NewKeysetFinder[*User](missing()).Count(ctx)
		assert.ErrorContains(t, err, "failed to count total records")
		_, err = NewOffsetFinder[*User](missing()).Count(ctx)
		assert.ErrorContains(t, err, "failed to count total records")
	})

	t.Run("offset: limit 0 queries nothing, unknown order field", func(t *testing.T) {
		nodes, err := NewOffsetFinder[*User](db.Table("no_such_table")).Find(ctx, nil, 0, 0)
		require.NoError(t, err)
		assert.Empty(t, nodes)
		_, err = NewOffsetFinder[*User](db).Find(ctx, []relay.Order{{Field: "Nope"}}, 0, 10)
		assert.ErrorContains(t, err, `missing field "Nope" in schema for OrderBy`)
	})

	t.Run("NewComputedScanner without Model", func(t *testing.T) {
		_, err := NewComputedScanner[*User](db)
		assert.ErrorContains(t, err, "Model cannot be nil")
	})
}

func TestMarshalComputedResultErrors(t *testing.T) {
	_, err := WithComputedResult(math.Inf(1), nil).MarshalJSON()
	assert.Error(t, err)
	_, err = WithComputedResult(map[string]any{}, map[string]any{"": 1}).MarshalJSON()
	assert.Error(t, err)
}

type failingRows struct {
	gorm.Rows
	err error
}

func (r failingRows) ColumnTypes() ([]*sql.ColumnType, error) { return nil, r.err }

func TestScanEdgeCases(t *testing.T) {
	t.Run("NewRowsSplitter needs rows with column types", func(t *testing.T) {
		_, err := NewRowsSplitter(nil, nil)
		assert.ErrorContains(t, err, "rows cannot be nil")
		_, err = NewRowsSplitter(failingRows{err: errors.New("boom")}, nil)
		assert.ErrorContains(t, err, "boom")
	})

	t.Run("split values: a fixed destination, a Valuer, and raw bytes", func(t *testing.T) {
		var dest []map[string]any
		var split []map[string]any
		tx := Scan(db.Raw("SELECT 1 AS id, 'x' AS _s_, 'y' AS _v_, 'z' AS _b_"), &dest, WithSplitter(map[string]func(*sql.ColumnType) any{
			"_s_": func(*sql.ColumnType) any { return new(string) },
			"_v_": func(*sql.ColumnType) any { return new(sql.NullString) },
			"_b_": func(*sql.ColumnType) any { return new(sql.RawBytes) },
		}, &split))
		require.NoError(t, tx.Error)
		require.Len(t, dest, 1)
		assert.Equal(t, map[string]any{"id": int32(1)}, dest[0])
		assert.Equal(t, []map[string]any{{"_s_": "x", "_v_": "y", "_b_": "z"}}, split)
	})

	t.Run("a split destination that cannot hold the value", func(t *testing.T) {
		var dest []map[string]any
		var split []map[string]any
		tx := Scan(db.Raw("SELECT 'not a number' AS _n_"), &dest, WithSplitter(map[string]func(*sql.ColumnType) any{
			"_n_": func(*sql.ColumnType) any { return new(int) },
		}, &split))
		assert.ErrorContains(t, tx.Error, "failed to scan rows with mapped columns")
	})

	t.Run("no splitter keeps every column", func(t *testing.T) {
		var dest []map[string]any
		tx := Scan(db.Raw("SELECT 1 AS a, 2 AS b"), &dest)
		require.NoError(t, tx.Error)
		assert.Equal(t, []map[string]any{{"a": int32(1), "b": int32(2)}}, dest)
	})

	t.Run("a destination gorm cannot parse", func(t *testing.T) {
		var dest []chan int
		tx := Scan(db.Raw("SELECT 1 AS a"), &dest)
		assert.Error(t, tx.Error)
	})

	t.Run("query error", func(t *testing.T) {
		var dest []map[string]any
		tx := Scan(db.Raw("SELECT * FROM no_such_table"), &dest)
		assert.Error(t, tx.Error)
	})
}

func TestAppendSelectEdgeCases(t *testing.T) {
	t.Run("no columns leaves the query alone", func(t *testing.T) {
		sql := db.ToSQL(func(tx *gorm.DB) *gorm.DB {
			return tx.Scopes(AppendSelect()).Find(&testModel{})
		})
		assert.Equal(t, `SELECT "test_models"."id","test_models"."name","test_models"."email","test_models"."profile_id" FROM "test_models"`, sql)
	})

	t.Run("an empty Select clause becomes * plus the columns", func(t *testing.T) {
		sql := db.ToSQL(func(tx *gorm.DB) *gorm.DB {
			return tx.Clauses(clause.Select{}).Scopes(AppendSelect(clause.Column{Name: "(1)", Raw: true, Alias: "one"})).Find(&testModel{})
		})
		assert.Equal(t, `SELECT *,(1) AS one FROM "test_models"`, sql)
	})
}
