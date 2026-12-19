package gormfilter_test

import (
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/filter/gormfilter"
)

type LikeCode struct {
	ID   string `gorm:"primaryKey"`
	Code string
}

type LikeCodeFilter struct {
	Code *filter.String
}

// Contains, StartsWith and EndsWith match the text literally: % and _ in the
// input are not wildcards.
func TestLikeOperatorsMatchLiterally(t *testing.T) {
	require.NoError(t, db.Exec("DROP TABLE IF EXISTS like_codes").Error)
	require.NoError(t, db.AutoMigrate(&LikeCode{}))
	require.NoError(t, db.Create([]*LikeCode{
		{ID: "1", Code: "ORD_2026"}, {ID: "2", Code: "ORDX2026"},
		{ID: "3", Code: "50%OFF"}, {ID: "4", Code: "500FF"},
		{ID: "5", Code: `A\B`}, {ID: "6", Code: "AB"}, {ID: "7", Code: "A!B"},
	}).Error)

	for _, tc := range []struct {
		f    filter.String
		want []string
	}{
		{filter.String{Contains: lo.ToPtr("D_2")}, []string{"ORD_2026"}},
		{filter.String{StartsWith: lo.ToPtr("50%")}, []string{"50%OFF"}},
		{filter.String{EndsWith: lo.ToPtr("%OFF"), Fold: true}, []string{"50%OFF"}},
		{filter.String{Contains: lo.ToPtr("%")}, []string{"50%OFF"}},
		{filter.String{Contains: lo.ToPtr(`\`)}, []string{`A\B`}},
		{filter.String{Contains: lo.ToPtr("!")}, []string{"A!B"}},
	} {
		var got []*LikeCode
		require.NoError(t, db.Scopes(gormfilter.Scope(&LikeCodeFilter{Code: &tc.f})).Order("id").Find(&got).Error)
		require.Equal(t, tc.want, lo.Map(got, func(c *LikeCode, _ int) string { return c.Code }))
	}
}

// The escape character is named in the SQL rather than left to the database's
// default: SQLite has no default, and MySQL treats a backslash in a string
// literal as an escape of its own.
func TestLikeNamesItsEscapeCharacter(t *testing.T) {
	stmt := db.Session(&gorm.Session{DryRun: true}).Scopes(gormfilter.Scope(&LikeCodeFilter{Code: &filter.String{Contains: lo.ToPtr("50%")}})).Find(&[]*LikeCode{}).Statement
	require.Contains(t, stmt.SQL.String(), `LIKE $1 ESCAPE '!'`)
	require.Equal(t, []any{"%50!%%"}, stmt.Vars)
}

// namedDialector reuses the test database's dialector under another name, so
// the SQL built for that database can be checked without connecting to it.
type namedDialector struct {
	gorm.Dialector
	name string
}

func (d namedDialector) Name() string { return d.name }

// SQLite's LIKE ignores ASCII case and MySQL's default collations ignore case,
// so without Fold the string operators use a case-sensitive form there.
// PostgreSQL keeps plain LIKE.
func TestLikeIsCaseSensitiveOnEveryDatabase(t *testing.T) {
	sqlFor := func(name string, f filter.String) (string, []any) {
		d, err := gorm.Open(namedDialector{Dialector: db.Dialector, name: name}, &gorm.Config{DryRun: true})
		require.NoError(t, err)
		stmt := d.Scopes(gormfilter.Scope(&LikeCodeFilter{Code: &f})).Find(&[]*LikeCode{}).Statement
		return stmt.SQL.String(), stmt.Vars
	}

	sql, vars := sqlFor("postgres", filter.String{Contains: lo.ToPtr("a*_")})
	require.Contains(t, sql, `"like_codes"."code" LIKE $1 ESCAPE '!'`)
	require.Equal(t, []any{"%a*!_%"}, vars)

	sql, vars = sqlFor("sqlite", filter.String{Contains: lo.ToPtr("a*_[?")})
	require.Contains(t, sql, `"like_codes"."code" GLOB $1`)
	require.Equal(t, []any{"*a[*]_[[][?]*"}, vars)

	sql, vars = sqlFor("mysql", filter.String{StartsWith: lo.ToPtr("50%")})
	// The plain LIKE keeps MySQL's index range scan; the binary one adds case sensitivity.
	require.Contains(t, sql, `("like_codes"."code" LIKE $1 ESCAPE '!' AND "like_codes"."code" LIKE CAST($2 AS BINARY) ESCAPE '!')`)
	require.Equal(t, []any{"50!%%", "50!%%"}, vars)

	// Fold is case-insensitive on purpose: LOWER(...) LIKE everywhere.
	for _, name := range []string{"sqlite", "mysql"} {
		sql, vars = sqlFor(name, filter.String{EndsWith: lo.ToPtr("OFF"), Fold: true})
		require.Contains(t, sql, `LOWER("like_codes"."code") LIKE $1 ESCAPE '!'`, name)
		require.Equal(t, []any{"%off"}, vars, name)
	}
}
