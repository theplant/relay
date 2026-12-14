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

func allocatedBytes(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// A client can nest a filter as deep as the decoder allows (10000 messages). The
// checks that run before the complexity limit must not cost more per level the
// deeper they are, or one request can burn seconds of CPU.
func TestToMapCostGrowsLinearlyWithNesting(t *testing.T) {
	cost := func(depth int) uint64 {
		var f testdatav1.ProductFilter
		data := strings.Repeat(`{"not":`, depth) + `{"name":{"eq":"x"}}` + strings.Repeat("}", depth)
		require.NoError(t, protojson.Unmarshal([]byte(data), &f))
		return allocatedBytes(func() {
			// No MaxNesting, so the walks run in full before the operator count refuses it.
			_, err := protofilter.ToMap(&f, protofilter.WithComplexityLimits(&filter.ComplexityLimits{MaxLogicalOperators: 5}))
			require.ErrorContains(t, err, "logical operator count")
		})
	}
	cost(100) // warm up caches so they do not count against the first depth
	small, large := cost(2000), cost(8000)
	assert.Less(t, float64(large)/float64(small), 8.0, "4x the depth must cost about 4x (16x if quadratic), got %d -> %d bytes", small, large)
}
