package filter_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay/filter"
)

// WithSmartPascalCase renames what the transform it wraps returns. A key that
// transform skips, by returning nil or an empty Key, stays skipped: a hook that
// drops a field the client must not filter on cannot be undone by the renaming.
func TestWithSmartPascalCaseKeepsSkippedKeysSkipped(t *testing.T) {
	src := map[string]any{
		"categoryId": map[string]any{"eq": "c1"},
		"secret":     map[string]any{"eq": "s"},
	}
	for name, skip := range map[string]func() *filter.TransformOutput{
		"nil output": func() *filter.TransformOutput { return nil },
		"empty key":  func() *filter.TransformOutput { return &filter.TransformOutput{Key: "", Value: "ignored"} },
	} {
		t.Run(name, func(t *testing.T) {
			dropSecret := func(in *filter.TransformInput) (*filter.TransformOutput, error) {
				if in.KeyPath[0] == "secret" {
					return skip(), nil
				}
				return &filter.TransformOutput{Key: in.KeyPath.Last(), Value: in.Value}, nil
			}
			var got filter.Map
			var err error
			require.NotPanics(t, func() {
				got, err = filter.Transform(src, filter.WithSmartPascalCase()(dropSecret))
			})
			require.NoError(t, err)
			assert.Equal(t, filter.Map{"CategoryID": map[string]any{"Eq": "c1"}}, got)
		})
	}
}

func TestWithSmartPascalCaseReturnsNilOutputOnError(t *testing.T) {
	boom := errors.New("boom")
	failing := func(in *filter.TransformInput) (*filter.TransformOutput, error) {
		return &filter.TransformOutput{Key: "partial"}, boom
	}
	out, err := filter.WithSmartPascalCase()(failing)(&filter.TransformInput{KeyPath: filter.KeyPath{"name"}})
	require.ErrorIs(t, err, boom)
	assert.Nil(t, out)
}
