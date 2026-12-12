package relay_test

import (
	"context"
	"math"
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay"
)

// EnsureLimits with math.MaxInt as the cap means "no cap"; first or last at that
// value must still fetch, not overflow the look-ahead limit into a negative one.
func TestFirstOrLastAtMaxIntStillFetches(t *testing.T) {
	var gotLimit int
	apply := func(ctx context.Context, req *relay.ApplyCursorsRequest) (*relay.ApplyCursorsResponse[int], error) {
		gotLimit = req.Limit
		return &relay.ApplyCursorsResponse[int]{}, nil
	}
	p := relay.New(apply, relay.EnsureLimits[int](10, math.MaxInt))
	for _, req := range []*relay.PaginateRequest[int]{
		{First: lo.ToPtr(math.MaxInt)},
		{Last: lo.ToPtr(math.MaxInt)},
	} {
		_, err := p.Paginate(context.Background(), req)
		require.NoError(t, err)
		assert.Equal(t, math.MaxInt, gotLimit)
	}
}
