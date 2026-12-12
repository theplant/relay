package gormfilter_test

import (
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/filter/gormfilter"
)

// Pins the README's "A nil In or Or is not none of these": a nil In alone is refused,
// a nil In next to another operator is dropped, and the same list in a Where on the
// db matches nothing.
func TestNilInAloneIsRefusedAndWhereOnDBMatchesNothing(t *testing.T) {
	var ids []string
	dry := db.Session(&gorm.Session{DryRun: true})
	find := func(tx *gorm.DB) *gorm.DB { return tx.Find(&[]*LikeCode{}) }

	alone := find(dry.Scopes(gormfilter.Scope(&LikeCodeFilter{Code: &filter.String{In: ids}})))
	require.ErrorContains(t, alone.Error, `field "Code" filter has no operators specified`)

	beside := find(dry.Scopes(gormfilter.Scope(&LikeCodeFilter{Code: &filter.String{In: ids, Neq: lo.ToPtr("x")}})))
	require.NoError(t, beside.Error)
	require.NotContains(t, beside.Statement.SQL.String(), " IN ")

	onDB := find(dry.Where("code IN ?", ids).Scopes(gormfilter.Scope(&LikeCodeFilter{})))
	require.NoError(t, onDB.Error)
	require.Contains(t, onDB.Statement.SQL.String(), "code IN (NULL)")
}
