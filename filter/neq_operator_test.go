package filter_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/theplant/relay/filter"
)

// Neq is an operator like Eq, not a relationship to recurse into.
func TestNeqIsAnOperator(t *testing.T) {
	m := map[string]any{"name": map[string]any{"neq": "x"}}

	require.NoError(t, filter.CheckComplexity(m, filter.DefaultLimits))

	got, err := filter.Transform(m, func(in *filter.TransformInput) (*filter.TransformOutput, error) {
		return &filter.TransformOutput{Key: filter.Capitalize(in.KeyPath[len(in.KeyPath)-1]), Value: in.Value}, nil
	})
	require.NoError(t, err)
	require.Equal(t, map[string]any{"Name": map[string]any{"Neq": "x"}}, map[string]any(got))
}
