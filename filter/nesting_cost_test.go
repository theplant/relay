package filter

import (
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pruneFilter runs before any limit is checked, on maps decoded from client JSON
// (nested up to 10000 levels), so it must not cost more per level the deeper it is.
func TestPruneFilterCostGrowsLinearlyWithNesting(t *testing.T) {
	cost := func(depth int) uint64 {
		var m map[string]any
		data := strings.Repeat(`{"Not":`, depth) + `{"Name":{"Eq":"x"}}` + strings.Repeat("}", depth)
		require.NoError(t, json.Unmarshal([]byte(data), &m))
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		err := pruneFilter(m, nil, false)
		runtime.ReadMemStats(&after)
		require.NoError(t, err)
		return after.TotalAlloc - before.TotalAlloc
	}
	cost(100) // warm up caches so they do not count against the first depth
	small, large := cost(2000), cost(8000)
	assert.Less(t, float64(large)/float64(small), 8.0, "4x the depth must cost about 4x (16x if quadratic), got %d -> %d bytes", small, large)
}

func TestErrPathString(t *testing.T) {
	var root *errPath
	assert.Equal(t, "", root.String())
	assert.Equal(t, "Not.Or[1].Name", root.child("Not").child("Or").child("[1]").child("Name").String())
}
