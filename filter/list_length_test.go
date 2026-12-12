package filter

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func intsUpTo(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

// An In or NotIn list becomes one bound parameter per value, so its length is
// limited like the rest of the filter's shape.
func TestToMapLimitsListLength(t *testing.T) {
	type f struct {
		And []*f
		A   *Int
	}
	_, err := ToMap(&f{A: &Int{In: intsUpTo(DefaultLimits.MaxListLength)}})
	require.NoError(t, err)

	_, err = ToMap(&f{A: &Int{In: intsUpTo(DefaultLimits.MaxListLength + 1)}})
	require.ErrorContains(t, err, "filter list length 101 exceeds limit 100")

	_, err = ToMap(&f{And: []*f{{A: &Int{NotIn: intsUpTo(101)}}}})
	require.ErrorContains(t, err, "filter list length 101 exceeds limit 100")

	// Limits that leave it at zero do not limit it, as with the other fields.
	_, err = ToMap(&f{A: &Int{In: intsUpTo(5000)}}, WithComplexityLimits(&ComplexityLimits{MaxTotalFields: 10}))
	require.NoError(t, err)

	require.Less(t, StrictLimits.MaxListLength, DefaultLimits.MaxListLength)
	require.Greater(t, RelaxedLimits.MaxListLength, DefaultLimits.MaxListLength)
}
