package gormfilter_test

import (
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/filter/gormfilter"
)

// A hook may name the column with a plain string. Every operator must read it as a
// column: bound as a value, 'code' LIKE '%D%' is the same for every row, so it
// matches all of them or none.
func TestFieldColumnHookStringColumnWorksForEveryOperator(t *testing.T) {
	require.NoError(t, db.Exec("DROP TABLE IF EXISTS like_codes").Error)
	require.NoError(t, db.AutoMigrate(&LikeCode{}))
	require.NoError(t, db.Create([]*LikeCode{{ID: "1", Code: "ORD"}, {ID: "2", Code: "abc"}}).Error)
	hook := func(next gormfilter.FieldColumnFunc) gormfilter.FieldColumnFunc {
		return func(in *gormfilter.FieldColumnInput) (*gormfilter.FieldColumnOutput, error) {
			return &gormfilter.FieldColumnOutput{Column: "code"}, nil
		}
	}
	for name, f := range map[string]filter.String{
		"Eq":         {Eq: lo.ToPtr("ORD")},
		"Contains":   {Contains: lo.ToPtr("R")},
		"StartsWith": {StartsWith: lo.ToPtr("OR")},
		"EndsWith":   {EndsWith: lo.ToPtr("RD")},
		"In":         {In: []string{"ORD"}},
	} {
		var got []*LikeCode
		require.NoError(t, db.Scopes(gormfilter.Scope(&LikeCodeFilter{Code: &f}, gormfilter.WithFieldColumnHook(hook))).Order("id").Find(&got).Error)
		require.Equal(t, []string{"ORD"}, lo.Map(got, func(c *LikeCode, _ int) string { return c.Code }), name)
	}
}
