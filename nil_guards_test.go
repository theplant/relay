package relay_test

import (
	"context"
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay"
)

// Misuse by the caller comes back as an error, not a panic.
func TestPaginateNilGuards(t *testing.T) {
	p := relay.New(func(ctx context.Context, req *relay.ApplyCursorsRequest) (*relay.ApplyCursorsResponse[int], error) {
		return nil, nil
	})
	_, err := p.Paginate(context.Background(), nil)
	require.ErrorContains(t, err, "request must not be nil")

	_, err = p.Paginate(context.Background(), &relay.PaginateRequest[int]{First: lo.ToPtr(1)})
	require.ErrorContains(t, err, "returned a nil response")
}

// The hooks run before paginate's own nil check, so they must not touch a nil request.
func TestHooksPassANilRequestOn(t *testing.T) {
	apply := func(ctx context.Context, req *relay.ApplyCursorsRequest) (*relay.ApplyCursorsResponse[int], error) {
		return &relay.ApplyCursorsResponse[int]{}, nil
	}
	p := relay.New(apply, relay.EnsureLimits[int](10, 100), relay.EnsurePrimaryOrderBy[int](relay.Order{Field: "ID"}))
	_, err := p.Paginate(context.Background(), nil)
	require.ErrorContains(t, err, "request must not be nil")
}
