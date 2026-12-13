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

// An In or NotIn list becomes one bound parameter per value, so StrictLimits and
// RelaxedLimits limit its length. DefaultLimits does not: servers already pass long ID
// lists through filters checked against it (500 identity IDs per call, say).
func TestCheckComplexityLimitsListLength(t *testing.T) {
	field := func(op string, n int) map[string]any {
		return map[string]any{"id": map[string]any{op: listOf(n)}}
	}
	require.NoError(t, CheckComplexity(field("in", 500), DefaultLimits))

	require.NoError(t, CheckComplexity(field("in", StrictLimits.MaxListLength), StrictLimits))
	err := CheckComplexity(field("in", StrictLimits.MaxListLength+1), StrictLimits)
	require.ErrorContains(t, err, "filter list length 21 exceeds limit 20")

	nested := map[string]any{"and": []any{field("notIn", 1001)}}
	require.ErrorContains(t, CheckComplexity(nested, RelaxedLimits), "filter list length 1001 exceeds limit 1000")

	// Limits that leave it at zero do not limit it, as with the other fields.
	require.NoError(t, CheckComplexity(field("in", 5000), &ComplexityLimits{MaxTotalFields: 10}))
}
