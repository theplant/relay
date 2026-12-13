package relay_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/theplant/relay"
)

// A default order shared by every request may have spare capacity. Appending the
// primary order in place would write into that shared array, so one request's
// order changes under another (and races when they run at once).
func TestAppendPrimaryOrderByLeavesTheCallersSliceAlone(t *testing.T) {
	shared := make([]relay.Order, 1, 4)
	shared[0] = relay.Order{Field: "Name", Direction: relay.OrderDirectionAsc}

	first := relay.AppendPrimaryOrderBy(shared, relay.Order{Field: "ID", Direction: relay.OrderDirectionAsc})
	second := relay.AppendPrimaryOrderBy(shared, relay.Order{Field: "Code", Direction: relay.OrderDirectionDesc})

	assert.Equal(t, []relay.Order{
		{Field: "Name", Direction: relay.OrderDirectionAsc},
		{Field: "ID", Direction: relay.OrderDirectionAsc},
	}, first)
	assert.Equal(t, []relay.Order{
		{Field: "Name", Direction: relay.OrderDirectionAsc},
		{Field: "Code", Direction: relay.OrderDirectionDesc},
	}, second)
}
