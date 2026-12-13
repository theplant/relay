package filter_test

import (
	"math"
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

// The same holds for an unsigned field above the int64 range, such as a uint64 ID.
func TestToMapKeepsBigUnsignedIntegersExact(t *testing.T) {
	type Uint64 struct {
		Eq *uint64
		In []uint64
	}
	type F struct{ ID *Uint64 }
	big := uint64(1<<63 + 1)
	m, err := filter.ToMap(&F{ID: &Uint64{Eq: &big, In: []uint64{big, 7}}})
	require.NoError(t, err)
	id := m["ID"].(map[string]any)
	require.Equal(t, big, id["Eq"])
	require.Equal(t, []any{big, float64(7)}, id["In"])
}

// At the edges of the integer ranges float64(x) itself is out of range, so a check
// that converts back gives a platform-dependent answer (arm64 saturates).
func TestToMapKeepsIntegerRangeEdgesExact(t *testing.T) {
	type F struct {
		U *struct{ Eq *uint64 }
		I *struct{ Eq *int64 }
	}
	for _, u := range []uint64{math.MaxUint64, math.MaxUint64 - 1, 1<<63 + 1} {
		m, err := filter.ToMap(&F{U: &struct{ Eq *uint64 }{Eq: &u}})
		require.NoError(t, err)
		require.Equal(t, u, m["U"].(map[string]any)["Eq"])
	}
	for _, i := range []int64{math.MaxInt64, math.MinInt64, math.MinInt64 + 1, 1<<53 + 1, -(1<<53 + 1)} {
		m, err := filter.ToMap(&F{I: &struct{ Eq *int64 }{Eq: &i}})
		require.NoError(t, err)
		require.Equal(t, i, m["I"].(map[string]any)["Eq"])
	}
}
