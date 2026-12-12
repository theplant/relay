package filter_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay/filter"
)

func keep(in *filter.TransformInput) (*filter.TransformOutput, error) {
	return &filter.TransformOutput{Key: in.KeyPath.Last(), Value: in.Value}, nil
}

// A relationship filter is recursed into and reported as such; a Not keeps its
// conditions; Fold is reported as a modifier, not an operator.
func TestTransformWalksRelationshipsAndNot(t *testing.T) {
	src := map[string]any{
		"Company": map[string]any{"Name": map[string]any{"Eq": "acme", "Fold": true}},
		"Not":     map[string]any{"Age": map[string]any{"Gt": float64(3)}},
	}
	types := map[string]filter.KeyType{}
	got, err := filter.Transform(src, func(in *filter.TransformInput) (*filter.TransformOutput, error) {
		types[in.KeyPath.String()] = in.KeyType
		return keep(in)
	})
	require.NoError(t, err)
	assert.Equal(t, filter.Map(src), got)
	assert.Equal(t, map[string]filter.KeyType{
		"Company":           filter.KeyTypeRelationship,
		"Company.Name":      filter.KeyTypeField,
		"Company.Name.Eq":   filter.KeyTypeOperator,
		"Company.Name.Fold": filter.KeyTypeModifier,
		"Not":               filter.KeyTypeLogical,
		"Not.Age":           filter.KeyTypeField,
		"Not.Age.Gt":        filter.KeyTypeOperator,
	}, types)
}

// The container accessors give a hook the output being built around a key.
func TestTransformInputAccessors(t *testing.T) {
	src := map[string]any{"Company": map[string]any{"Name": map[string]any{"Eq": "acme"}}}
	var at *filter.TransformInput
	_, err := filter.Transform(src, func(in *filter.TransformInput) (*filter.TransformOutput, error) {
		if in.KeyPath.String() == "Company.Name.Eq" {
			at = in
		}
		return keep(in)
	})
	require.NoError(t, err)
	require.NotNil(t, at)
	require.Len(t, at.Containers, 3)
	assert.Equal(t, at.Containers[0], at.Root())
	assert.NotNil(t, at.RootMap())
	assert.Equal(t, at.Containers[1], at.Parent())
	assert.NotNil(t, at.ParentMap())
	assert.Equal(t, at.Containers[2], at.Current())
	assert.NotNil(t, at.CurrentMap())
	assert.Equal(t, at.Containers[1], at.ContainerAt(1))
	assert.Nil(t, at.ContainerAt(-1))
	assert.Nil(t, at.ContainerAt(3))

	empty := &filter.TransformInput{}
	assert.Nil(t, empty.Root())
	assert.Nil(t, empty.RootMap())
	assert.Nil(t, empty.Current())
	assert.Nil(t, empty.Parent())
	assert.Nil(t, empty.ParentMap())
}

func TestTransformRefusesMalformedInput(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  map[string]any
		want string
	}{
		{"field is not a map", map[string]any{"Name": "x"}, "field Name value should be map[string]any"},
		{"And is not a list", map[string]any{"And": map[string]any{"Name": map[string]any{"Eq": "x"}}}, "logical filter And should be []any"},
		{"Or item is not a map", map[string]any{"Or": []any{"x"}}, "logical filter Or item at index 0 should be map[string]any"},
		{"Not is not a map", map[string]any{"Not": []any{}}, "logical filter Not should be map[string]any"},
		{"bad field inside an And item", map[string]any{"And": []any{map[string]any{"Name": "x"}}}, "index 0"},
		{"bad field inside Not", map[string]any{"Not": map[string]any{"Name": "x"}}, "field Name value should be map[string]any"},
		{"bad field inside a relationship", map[string]any{"Company": map[string]any{"Name": "x"}}, "field Company"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := filter.Transform(tc.src, keep)
			assert.ErrorContains(t, err, tc.want)
		})
	}

	t.Run("nil source", func(t *testing.T) {
		got, err := filter.Transform(nil, keep)
		require.NoError(t, err)
		assert.Nil(t, got)
	})
}

// An error from the hook stops the transform and names the key it failed on.
func TestTransformStopsOnHookError(t *testing.T) {
	src := map[string]any{
		"And":  []any{map[string]any{"Name": map[string]any{"Eq": "x"}}},
		"Code": map[string]any{"Eq": "y"},
	}
	boom := errors.New("boom")
	for _, failAt := range []string{"And", "Code", "Code.Eq", "And[0].Name"} {
		t.Run(failAt, func(t *testing.T) {
			_, err := filter.Transform(src, func(in *filter.TransformInput) (*filter.TransformOutput, error) {
				if in.KeyPath.String() == failAt {
					return nil, boom
				}
				return keep(in)
			})
			assert.ErrorIs(t, err, boom)
		})
	}
}

// The result of Transform is checked like ToMap's: a hook that empties a Not is refused.
func TestTransformRefusesNotEmptiedByHook(t *testing.T) {
	_, err := filter.Transform(map[string]any{"Not": map[string]any{"Secret": map[string]any{"Eq": "x"}}},
		func(in *filter.TransformInput) (*filter.TransformOutput, error) {
			if in.KeyPath.Last() == "Secret" {
				return nil, nil
			}
			return keep(in)
		})
	assert.ErrorContains(t, err, "no operators specified")
}

func TestToMapInputs(t *testing.T) {
	t.Run("nil", func(t *testing.T) {
		m, err := filter.ToMap(nil)
		require.NoError(t, err)
		assert.Nil(t, m)
	})
	t.Run("value that cannot be marshaled", func(t *testing.T) {
		_, err := filter.ToMap(struct{ C chan int }{C: make(chan int)})
		assert.ErrorContains(t, err, "marshal filter")
	})
	t.Run("value that is not an object", func(t *testing.T) {
		_, err := filter.ToMap(5)
		assert.ErrorContains(t, err, "unmarshal filter to map")
	})
	t.Run("nil item in And", func(t *testing.T) {
		type F struct {
			And  []*F
			Name *filter.String
		}
		_, err := filter.ToMap(&F{And: []*F{nil}})
		assert.ErrorContains(t, err, "expected map for And[0]")
	})
}

// Prune drops what protojson writes for unset fields (null, [] and {} left behind)
// and keeps every set value, including false, zero and the empty string.
func TestPrune(t *testing.T) {
	m := map[string]any{
		"Name":  map[string]any{"Eq": nil, "In": []any{}, "Fold": false},
		"Code":  map[string]any{"Eq": ""},
		"Age":   map[string]any{"Gt": float64(0)},
		"Empty": map[string]any{"Eq": nil},
		"And":   []any{map[string]any{}, nil},
		"Or":    []any{map[string]any{"Code": map[string]any{"Eq": "x"}}, map[string]any{"Not": nil}},
	}
	filter.Prune(m)
	assert.Equal(t, map[string]any{
		"Name": map[string]any{"Fold": false},
		"Code": map[string]any{"Eq": ""},
		"Age":  map[string]any{"Gt": float64(0)},
		"Or":   []any{map[string]any{"Code": map[string]any{"Eq": "x"}}},
	}, m)
}

func TestCalculateComplexityNestedErrorsAndNils(t *testing.T) {
	for _, tc := range []struct {
		name string
		m    map[string]any
	}{
		{"inside an And item", map[string]any{"And": []any{map[string]any{"Name": "x"}}}},
		{"inside Not", map[string]any{"Not": map[string]any{"Name": "x"}}},
		{"inside a relationship", map[string]any{"Company": map[string]any{"Name": "x"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := filter.CalculateComplexity(tc.m)
			assert.ErrorContains(t, err, `expected map for key "Name"`)
		})
	}

	t.Run("nil values are not counted", func(t *testing.T) {
		r, err := filter.CalculateComplexity(map[string]any{"Name": nil, "Not": nil, "Code": map[string]any{"Eq": "x"}})
		require.NoError(t, err)
		assert.Equal(t, &filter.ComplexityResult{Depth: 1, TotalFields: 1}, r)
	})
}
