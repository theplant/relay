package filter

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func listOf(n int) []any {
	out := make([]any, n)
	for i := range out {
		out[i] = float64(i)
	}
	return out
}

// An In or NotIn list becomes one bound parameter per value, so its length is
// limited like the rest of the filter's shape.
func TestCheckComplexityLimitsListLength(t *testing.T) {
	field := func(op string, n int) map[string]any {
		return map[string]any{"id": map[string]any{op: listOf(n)}}
	}
	require.NoError(t, CheckComplexity(field("in", DefaultLimits.MaxListLength), DefaultLimits))

	err := CheckComplexity(field("in", DefaultLimits.MaxListLength+1), DefaultLimits)
	require.ErrorContains(t, err, "filter list length 101 exceeds limit 100")

	nested := map[string]any{"and": []any{field("notIn", 101)}}
	require.ErrorContains(t, CheckComplexity(nested, DefaultLimits), "filter list length 101 exceeds limit 100")

	// Limits that leave it at zero do not limit it, as with the other fields.
	require.NoError(t, CheckComplexity(field("in", 5000), &ComplexityLimits{MaxTotalFields: 10}))

	require.Less(t, StrictLimits.MaxListLength, DefaultLimits.MaxListLength)
	require.Greater(t, RelaxedLimits.MaxListLength, DefaultLimits.MaxListLength)
}
