package filter_test

import (
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay/filter"
)

// notChain decodes {"Not": ... {"Name": {"Eq": "x"}}}, which nests nots+2 objects.
func notChain(t *testing.T, nots int) map[string]any {
	var m map[string]any
	data := strings.Repeat(`{"Not":`, nots) + `{"Name":{"Eq":"x"}}` + strings.Repeat("}", nots)
	require.NoError(t, json.Unmarshal([]byte(data), &m))
	return m
}

func TestToMapRefusesNestingBeyondMaxNesting(t *testing.T) {
	limits := &filter.ComplexityLimits{MaxNesting: 32}

	_, err := filter.ToMap(notChain(t, 30), filter.WithComplexityLimits(limits)) // 32 levels
	require.NoError(t, err)

	_, err = filter.ToMap(notChain(t, 31), filter.WithComplexityLimits(limits)) // 33 levels
	require.ErrorContains(t, err, "filter is nested more than 32 levels deep")
}

func TestPresetLimitsCapNestingAt32(t *testing.T) {
	for _, limits := range []*filter.ComplexityLimits{filter.StrictLimits, filter.DefaultLimits, filter.RelaxedLimits} {
		assert.Equal(t, 32, limits.MaxNesting)
	}
}

// Without a MaxNesting, or with none of the limits, the depth is still capped at
// filter.HardMaxNesting: the walks before the other limits would otherwise run on any
// depth a caller builds.
func TestNestingIsCappedAt1000WhateverTheLimits(t *testing.T) {
	for name, opts := range map[string][]filter.ToMapOption{
		"no limits":       {filter.WithComplexityLimits(nil)},
		"MaxNesting 0":    {filter.WithComplexityLimits(&filter.ComplexityLimits{})},
		"MaxNesting 5000": {filter.WithComplexityLimits(&filter.ComplexityLimits{MaxNesting: 5000})},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := filter.ToMap(notChain(t, 998), opts...) // 1000 levels
			require.NoError(t, err)

			_, err = filter.ToMap(notChain(t, 999), opts...) // 1001 levels
			require.ErrorContains(t, err, "filter is nested more than 1000 levels deep")
		})
	}
	require.NoError(t, filter.CheckComplexity(notChain(t, 998), &filter.ComplexityLimits{}))
	require.ErrorContains(t, filter.CheckComplexity(notChain(t, 999), &filter.ComplexityLimits{}), "nested more than 1000 levels deep")
}

func TestCheckComplexityRefusesNestingBeyondMaxNesting(t *testing.T) {
	err := filter.CheckComplexity(notChain(t, 31), &filter.ComplexityLimits{MaxNesting: 32})
	require.ErrorContains(t, err, "filter is nested more than 32 levels deep")
}

// Operand values count too: a deep object hidden under Eq would otherwise still be
// serialized before anything refuses it.
func TestToMapCountsNestingInsideOperands(t *testing.T) {
	var m map[string]any
	data := `{"Name":{"Eq":` + strings.Repeat(`{"a":`, 40) + `1` + strings.Repeat("}", 40) + `}}`
	require.NoError(t, json.Unmarshal([]byte(data), &m))
	_, err := filter.ToMap(m)
	require.ErrorContains(t, err, "filter is nested more than 32 levels deep")
}

// The bound is checked before the map is serialized, so the deepest map a decoder
// lets through (about 10000 levels) is refused for next to nothing.
func TestToMapRefusesDeepMapBeforeSerializing(t *testing.T) {
	m := notChain(t, 9990)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	_, err := filter.ToMap(m)
	runtime.ReadMemStats(&after)
	require.ErrorContains(t, err, "nested more than 32 levels deep")
	assert.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(1<<20))
}

// Transform takes any map, so it refuses one nested deeper than 1000 levels whatever
// the caller checked before it. Each hook call gets the key path so far, so the cost of
// a walk grows with the square of the depth; 1000 levels is about 12ms.
func TestTransformRefusesNestingBeyond1000(t *testing.T) {
	keep := func(in *filter.TransformInput) (*filter.TransformOutput, error) {
		return &filter.TransformOutput{Key: in.KeyPath.Last(), Value: in.Value}, nil
	}
	_, err := filter.Transform(notChain(t, 998), keep) // 1000 levels
	require.NoError(t, err)

	_, err = filter.Transform(notChain(t, 999), keep) // 1001 levels
	require.ErrorContains(t, err, "filter is nested more than 1000 levels deep")
}
