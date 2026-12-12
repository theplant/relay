package relay

import (
	"context"
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
)

// EnsureLimits marks the context so New skips its defaults. The mark must stop at
// that paginator: one called from inside it with the same context (a node processor
// loading a nested list, say) still needs its own cap.
func TestLimitsMarkDoesNotReachANestedPaginator(t *testing.T) {
	var innerLimit int
	inner := New(func(ctx context.Context, req *ApplyCursorsRequest) (*ApplyCursorsResponse[int], error) {
		innerLimit = req.Limit
		return &ApplyCursorsResponse[int]{}, nil
	})
	outer := New(func(ctx context.Context, req *ApplyCursorsRequest) (*ApplyCursorsResponse[int], error) {
		_, err := inner.Paginate(ctx, &PaginateRequest[int]{First: lo.ToPtr(1_000_000)})
		return &ApplyCursorsResponse[int]{}, err
	}, EnsureLimits[int](20, 500))

	_, err := outer.Paginate(context.Background(), &PaginateRequest[int]{First: lo.ToPtr(5)})
	require.NoError(t, err)
	require.Equal(t, DefaultMaxLimit+1, innerLimit)
}
