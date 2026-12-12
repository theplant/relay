package filter_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/theplant/relay/filter"
)

// A float64 holds integers exactly only up to 2^53. Beyond that an Eq on an ID
// would be rounded and match a neighbouring row.
func TestToMapKeepsBigIntegersExact(t *testing.T) {
	type F struct{ ID *filter.Int }
	big := 1<<53 + 1
	m, err := filter.ToMap(&F{ID: &filter.Int{Eq: &big, In: []int{big, 7}}})
	require.NoError(t, err)
	id := m["ID"].(map[string]any)
	require.Equal(t, int64(big), id["Eq"])
	require.Equal(t, []any{int64(big), float64(7)}, id["In"])
}
