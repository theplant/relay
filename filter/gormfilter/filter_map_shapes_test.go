package gormfilter_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/filter/gormfilter"
)

// A filter.Map built by server code uses Go types ([]string, []map[string]any, a nested
// filter.Map); it must give the same query as the shapes a JSON decode gives.
func TestScopeAcceptsGoShapesInFilterMap(t *testing.T) {
	big := int64(1<<53 + 1)
	cases := map[string]struct{ native, decoded filter.Map }{
		"In with []string": {
			filter.Map{"Name": map[string]any{"In": []string{"a", "b"}}},
			filter.Map{"Name": map[string]any{"In": []any{"a", "b"}}},
		},
		"NotIn with []int64 keeps big integers exact": {
			filter.Map{"Age": map[string]any{"NotIn": []int64{big}}},
			filter.Map{"Age": map[string]any{"NotIn": []any{big}}},
		},
		"nested filter.Map": {
			filter.Map{"Name": filter.Map{"Eq": "a"}},
			filter.Map{"Name": map[string]any{"Eq": "a"}},
		},
		"Or with []map and Not with filter.Map": {
			filter.Map{"Or": []map[string]any{{"Name": map[string]any{"Eq": "a"}}, {"Not": filter.Map{"Age": filter.Map{"Eq": 1}}}}},
			filter.Map{"Or": []any{map[string]any{"Name": map[string]any{"Eq": "a"}}, map[string]any{"Not": map[string]any{"Age": map[string]any{"Eq": 1}}}}},
		},
		"relationship": {
			filter.Map{"Company": map[string]any{"Name": map[string]any{"In": []string{"x"}}}},
			filter.Map{"Company": map[string]any{"Name": map[string]any{"In": []any{"x"}}}},
		},
	}
	sql := func(t *testing.T, m filter.Map) string {
		var err error
		s := db.ToSQL(func(tx *gorm.DB) *gorm.DB {
			tx = tx.Model(&User{}).Scopes(gormfilter.Scope(m)).Find(&[]*User{})
			err = tx.Error
			return tx
		})
		require.NoError(t, err)
		return s
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, sql(t, tc.decoded), sql(t, tc.native))
		})
	}
	require.Contains(t, sql(t, cases["NotIn with []int64 keeps big integers exact"].native), "9007199254740993")
}
