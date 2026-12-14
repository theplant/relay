package protofilter_test

import (
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/filter/protofilter"
	testdatav1 "github.com/theplant/relay/protorelay/testdata/gen/testdata/v1"
)

// notChain decodes {"not": ... {"name": {"eq": "x"}}}, which nests nots+2 messages.
func notChain(t *testing.T, nots int) *testdatav1.ProductFilter {
	var f testdatav1.ProductFilter
	data := strings.Repeat(`{"not":`, nots) + `{"name":{"eq":"x"}}` + strings.Repeat("}", nots)
	require.NoError(t, protojson.Unmarshal([]byte(data), &f))
	return &f
}

func TestToMapRefusesNestingBeyondMaxNesting(t *testing.T) {
	limits := &filter.ComplexityLimits{MaxNesting: 32}

	_, err := protofilter.ToMap(notChain(t, 30), protofilter.WithComplexityLimits(limits)) // 32 levels
	require.NoError(t, err)

	_, err = protofilter.ToMap(notChain(t, 31), protofilter.WithComplexityLimits(limits)) // 33 levels
	require.ErrorContains(t, err, "filter is nested more than 32 levels deep")
}

// The bound is checked before any other walk over the message.
func TestToMapRefusesDeepMessageFirst(t *testing.T) {
	f := notChain(t, 9990)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	_, err := protofilter.ToMap(f)
	runtime.ReadMemStats(&after)
	require.ErrorContains(t, err, "nested more than 32 levels deep")
	assert.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(1<<20))
}
