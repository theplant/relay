package filter_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/theplant/relay/filter"
)

func keepKey(in *filter.TransformInput) (*filter.TransformOutput, error) {
	return &filter.TransformOutput{Key: in.KeyPath.Last(), Value: in.Value}, nil
}

// Two keys that a transform turns into one key are two conditions. Keeping only
// one of them, whichever the map iteration wrote last, drops the other condition.
func TestTransformRefusesKeysThatBecomeTheSameKey(t *testing.T) {
	for name, src := range map[string]map[string]any{
		"fields":        {"userId": map[string]any{"eq": "u1"}, "user_id": map[string]any{"eq": "u2"}},
		"operators":     {"name": map[string]any{"eq": "a", "Eq": "b"}},
		"logical":       {"and": []any{map[string]any{"name": map[string]any{"eq": "a"}}}, "And": []any{map[string]any{"name": map[string]any{"eq": "b"}}}},
		"not":           {"not": map[string]any{"name": map[string]any{"eq": "a"}}, "Not": map[string]any{"name": map[string]any{"eq": "b"}}},
		"relationships": {"company": map[string]any{"name": map[string]any{"eq": "a"}}, "Company": map[string]any{"name": map[string]any{"eq": "b"}}},
	} {
		t.Run(name, func(t *testing.T) {
			for range 20 { // map order is random: either key may come first
				_, err := filter.Transform(src, filter.WithSmartPascalCase()(keepKey))
				require.ErrorContains(t, err, "become")
			}
		})
	}
}

func TestTransformKeepsDistinctKeys(t *testing.T) {
	got, err := filter.Transform(map[string]any{
		"userId": map[string]any{"eq": "u1"},
		"name":   map[string]any{"eq": "a"},
	}, filter.WithSmartPascalCase()(keepKey))
	require.NoError(t, err)
	require.Equal(t, filter.Map{"UserID": map[string]any{"Eq": "u1"}, "Name": map[string]any{"Eq": "a"}}, got)
}
