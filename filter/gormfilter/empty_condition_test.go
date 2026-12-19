package gormfilter_test

import (
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/filter/gormfilter"
)

// The last gate: a map that reaches Scope with an Or, an And item or a Not that builds
// no condition is refused instead of being skipped, which used to match every row.
func TestScopeRefusesLogicThatBuildsNoCondition(t *testing.T) {
	dry := db.Session(&gorm.Session{DryRun: true})
	for name, m := range map[string]map[string]any{
		"empty Or":          {"Or": []any{}},
		"empty Or item":     {"Or": []any{map[string]any{}}},
		"empty And item":    {"And": []any{map[string]any{}}},
		"empty Not":         {"Not": map[string]any{}},
		"Not over empty Or": {"Not": map[string]any{"Or": []any{map[string]any{}}}},
	} {
		err := dry.Scopes(gormfilter.Scope(m)).Find(&[]*User{}).Error
		require.Error(t, err, name)
	}

	err := dry.Scopes(gormfilter.Scope(&UserFilter{Or: []*UserFilter{}})).Find(&[]*User{}).Error
	require.ErrorContains(t, err, "filter Or is an empty list")
}

// Pins the README's "A nil In or Or is not none of these": a nil In alone is refused,
// a nil In next to another operator is dropped, and the same list in a Where on the
// db matches nothing.
func TestNilInAloneIsRefusedAndWhereOnDBMatchesNothing(t *testing.T) {
	var ids []string
	dry := db.Session(&gorm.Session{DryRun: true})
	find := func(tx *gorm.DB) *gorm.DB { return tx.Find(&[]*User{}) }

	alone := find(dry.Scopes(gormfilter.Scope(&UserFilter{Name: &filter.String{In: ids}})))
	require.ErrorContains(t, alone.Error, `field "Name" filter has no operators specified`)

	beside := find(dry.Scopes(gormfilter.Scope(&UserFilter{Name: &filter.String{In: ids, Neq: lo.ToPtr("x")}})))
	require.NoError(t, beside.Error)
	require.NotContains(t, beside.Statement.SQL.String(), " IN ")

	onDB := find(dry.Where("name IN ?", ids).Scopes(gormfilter.Scope(&UserFilter{})))
	require.NoError(t, onDB.Error)
	require.Contains(t, onDB.Statement.SQL.String(), "name IN (NULL)")
}
