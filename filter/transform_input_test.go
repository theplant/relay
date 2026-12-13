package filter_test

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/theplant/relay/filter"
)

// A server may keep one base filter and transform it for every request, so Transform
// must only read its input.
func TestTransformLeavesInputAlone(t *testing.T) {
	base := map[string]any{
		"name": map[string]any{"eq": "x", "in": nil, "notIn": []any{}},
		"and":  []any{map[string]any{"age": map[string]any{"gt": 1, "lt": nil}}},
	}
	hook := func(in *filter.TransformInput) (*filter.TransformOutput, error) {
		return &filter.TransformOutput{Key: filter.Capitalize(in.KeyPath.Last()), Value: in.Value}, nil
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := filter.Transform(base, hook)
			require.NoError(t, err)
		}()
	}
	wg.Wait()
	require.Equal(t, map[string]any{
		"name": map[string]any{"eq": "x", "in": nil, "notIn": []any{}},
		"and":  []any{map[string]any{"age": map[string]any{"gt": 1, "lt": nil}}},
	}, base)
}
