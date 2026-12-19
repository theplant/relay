package filter_test

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay/filter"
)

// A float above 2^53 is written as its shortest digits, which read back as an
// integer; ToMap must still give the float the client sent, not a nearby integer.
func TestToMapKeepsLargeFloatsExact(t *testing.T) {
	type F struct{ Score *filter.Float }
	for _, v := range []float64{1<<56 + 16, -(1<<56 + 16), 1e19, math.MaxFloat64, 1 << 53, 0.5, 18} {
		m, err := filter.ToMap(&F{Score: &filter.Float{Eq: &v, In: []float64{v}}})
		require.NoError(t, err)
		score := m["Score"].(map[string]any)
		assert.Equal(t, v, score["Eq"], "Eq %v", v)
		assert.Equal(t, []any{v}, score["In"], "In %v", v)
	}
}

func TestToMapRefusesNaNAndInf(t *testing.T) {
	type F struct{ Score *filter.Float }
	for _, v := range []float64{math.NaN(), math.Inf(1)} {
		_, err := filter.ToMap(&F{Score: &filter.Float{Eq: &v}})
		require.Error(t, err)
	}
}
