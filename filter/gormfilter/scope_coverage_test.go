package gormfilter_test

import (
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/filter/gormfilter"
)

func dryRunUsers(t *testing.T, f any, opts ...gormfilter.Option) (string, error) {
	t.Helper()
	stmt := db.Session(&gorm.Session{DryRun: true}).Scopes(gormfilter.Scope(f, opts...)).Find(&[]*User{})
	return stmt.Statement.SQL.String(), stmt.Error
}

// A filter.Map is trusted for its keys, not for its shape: whatever would drop a
// condition, and so widen the query, is still refused.
func TestScopeRefusesMalformedServerMaps(t *testing.T) {
	for _, tc := range []struct {
		name string
		m    filter.Map
		want string
	}{
		{"empty Or", filter.Map{"Or": []any{}}, "empty OR matches nothing"},
		{"Or item without condition", filter.Map{"Or": []any{map[string]any{}, map[string]any{"Name": map[string]any{"Eq": "a"}}}}, "OR has an item with no condition"},
		{"And item without condition", filter.Map{"And": []any{map[string]any{}}}, "AND has an item with no condition"},
		{"empty Not", filter.Map{"Not": map[string]any{}}, "NOT has no condition"},
		{"And item that is not a map", filter.Map{"And": []any{"x"}}, "invalid filter in AND array"},
		{"Or that is not a list", filter.Map{"Or": map[string]any{}}, "invalid OR filter format"},
		{"Not that is not a map", filter.Map{"Not": []any{}}, "invalid NOT filter format"},
		{"empty In", filter.Map{"Name": map[string]any{"In": []any{}}}, `empty In values for field "Name"`},
		{"empty NotIn", filter.Map{"Name": map[string]any{"NotIn": []any{}}}, `empty NotIn values for field "Name"`},
		{"In that is not a list", filter.Map{"Name": map[string]any{"In": "a"}}, `invalid In values for field "Name"`},
		{"IsNull that is not a bool", filter.Map{"Name": map[string]any{"IsNull": "yes"}}, `invalid IS NULL value for field "Name"`},
		{"Contains that is not a string", filter.Map{"Name": map[string]any{"Contains": float64(1)}}, `invalid Contains value for field "Name"`},
		{"only Fold", filter.Map{"Name": map[string]any{"Fold": true}}, `field "Name" filter has no operators specified`},
		{"unknown operator", filter.Map{"Name": map[string]any{"Like": "a"}}, "unknown operator Like"},
		{"unknown field inside Or", filter.Map{"Or": []any{map[string]any{"Nope": map[string]any{"Eq": "a"}}, map[string]any{"Name": map[string]any{"Eq": "a"}}}}, `missing field "Nope"`},
		{"unknown field inside Not", filter.Map{"Not": map[string]any{"Nope": map[string]any{"Eq": "a"}}}, `missing field "Nope"`},
		{"unknown field inside a relationship", filter.Map{"Company": map[string]any{"Nope": map[string]any{"Eq": "a"}}}, `missing field "Nope"`},
		{"has_many relationship", filter.Map{"Company": map[string]any{"Users": map[string]any{"Name": map[string]any{"Eq": "a"}}}}, "only belongs_to and has_one are supported"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := dryRunUsers(t, tc.m)
			assert.ErrorContains(t, err, tc.want)
		})
	}
}

// A nil value in a server-built map means the key is not set.
func TestScopeSkipsNilValuesInServerMaps(t *testing.T) {
	sql, err := dryRunUsers(t, filter.Map{"Not": nil, "Age": nil, "Name": map[string]any{"Eq": "a", "Neq": nil}})
	require.NoError(t, err)
	assert.Contains(t, sql, `WHERE "users"."name" = $1 AND "users"."deleted_at" IS NULL`)
}

// Under Fold, only strings in an In list are lowered.
func TestScopeFoldLowersOnlyStringsInLists(t *testing.T) {
	stmt := db.Session(&gorm.Session{DryRun: true}).Scopes(gormfilter.Scope(
		filter.Map{"Name": map[string]any{"In": []any{"AbC", float64(1)}, "Fold": true}},
	)).Find(&[]*User{}).Statement
	require.NoError(t, stmt.Error)
	assert.Contains(t, stmt.SQL.String(), `LOWER("users"."name") IN ($1,$2)`)
	assert.Equal(t, []any{"abc", float64(1)}, stmt.Vars)
}

func TestScopeNeedsAModel(t *testing.T) {
	err := db.Session(&gorm.Session{DryRun: true}).Table("users").
		Scopes(gormfilter.Scope(&UserFilter{Name: &filter.String{Eq: lo.ToPtr("a")}})).
		Find(nil).Error
	assert.ErrorContains(t, err, "model is nil")

	t.Run("nil filter leaves the query alone", func(t *testing.T) {
		sql, err := dryRunUsers(t, nil)
		require.NoError(t, err)
		assert.Contains(t, sql, `WHERE "users"."deleted_at" IS NULL`)
		assert.NotContains(t, sql, " AND ")
	})
	t.Run("nil db", func(t *testing.T) {
		assert.Nil(t, gormfilter.Scope(&UserFilter{})(nil))
	})
}

// MySQL's case-sensitive pattern match is one expression holding an AND. Under a
// Not, alone or next to another condition, it is negated as a whole.
func TestNotAroundMySQLPatternMatch(t *testing.T) {
	d, err := gorm.Open(namedDialector{Dialector: db.Dialector, name: "mysql"}, &gorm.Config{DryRun: true})
	require.NoError(t, err)
	sqlFor := func(f *LikeCodeNotFilter) string {
		stmt := d.Scopes(gormfilter.Scope(f)).Find(&[]*LikeCode{}).Statement
		require.NoError(t, stmt.Error)
		return stmt.SQL.String()
	}
	match := `("like_codes"."code" LIKE $1 ESCAPE '!' AND "like_codes"."code" LIKE CAST($2 AS BINARY) ESCAPE '!')`

	alone := sqlFor(&LikeCodeNotFilter{Not: &LikeCodeNotFilter{Code: &filter.String{Contains: lo.ToPtr("a")}}})
	assert.Contains(t, alone, "WHERE NOT ("+match+")")

	// Next to a condition GORM can negate itself, the Not becomes an OR of negations.
	withSibling := sqlFor(&LikeCodeNotFilter{Not: &LikeCodeNotFilter{
		ID:   &filter.String{Eq: lo.ToPtr("1")},
		Code: &filter.String{Contains: lo.ToPtr("a")},
	}})
	assert.Contains(t, withSibling, `WHERE (NOT (`+match+`) OR "like_codes"."id" <> $3)`)
}

type LikeCodeNotFilter struct {
	Not  *LikeCodeNotFilter
	ID   *filter.String
	Code *filter.String
}

func TestClauseNotWithoutExpressions(t *testing.T) {
	assert.Nil(t, gormfilter.ClauseNot())
}
