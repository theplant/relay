package filter_test

import (
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay/filter"
)

type itemFilter struct {
	Or   []*itemFilter
	Name *filter.String
}

func fourBranches() *itemFilter {
	f := &itemFilter{}
	for _, n := range []string{"a", "b", "c", "d"} {
		f.Or = append(f.Or, &itemFilter{Name: &filter.String{Eq: lo.ToPtr(n)}})
	}
	return f
}

// A typed filter usually comes from a client (a GraphQL input, say), so ToMap
// checks it against DefaultLimits unless told otherwise.
func TestToMapChecksComplexity(t *testing.T) {
	_, err := filter.ToMap(fourBranches())
	require.ErrorContains(t, err, "exceeds limit")

	_, err = filter.ToMap(fourBranches(), filter.WithComplexityLimits(filter.RelaxedLimits))
	require.NoError(t, err)

	_, err = filter.ToMap(fourBranches(), filter.WithComplexityLimits(nil))
	require.NoError(t, err, "nil limits turn the check off")
}

// Neq is an operator like Eq, not a relationship to recurse into.
func TestNeqIsAnOperator(t *testing.T) {
	require.NoError(t, filter.CheckComplexity(map[string]any{"name": map[string]any{"neq": "x"}}, filter.DefaultLimits))
	_, err := filter.ToMap(&itemFilter{Name: &filter.String{Neq: lo.ToPtr("x")}})
	require.NoError(t, err)
}
