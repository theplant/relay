package relay

import (
	"context"
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
)

func TestDefaultLimits(t *testing.T) {
	var gotLimit int
	apply := func(ctx context.Context, req *ApplyCursorsRequest) (*ApplyCursorsResponse[int], error) {
		gotLimit = req.Limit
		return &ApplyCursorsResponse[int]{}, nil
	}
	cases := []struct {
		name  string
		hooks []func(Paginator[int]) Paginator[int]
		req   *PaginateRequest[int]
		want  int // limit passed to ApplyCursors = page size + 1
	}{
		{"no hook, huge first is capped", nil, &PaginateRequest[int]{First: lo.ToPtr(1_000_000)}, DefaultMaxLimit + 1},
		{"no hook, nothing set uses default", nil, &PaginateRequest[int]{}, DefaultLimit + 1},
		{"no hook, small first kept", nil, &PaginateRequest[int]{First: lo.ToPtr(5)}, 6},
		{"own EnsureLimits wins over default max", []func(Paginator[int]) Paginator[int]{EnsureLimits[int](20, 500)}, &PaginateRequest[int]{First: lo.ToPtr(300)}, 301},
		{"own EnsureLimits default wins", []func(Paginator[int]) Paginator[int]{EnsureLimits[int](20, 500)}, &PaginateRequest[int]{}, 21},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := New(apply, tc.hooks...).Paginate(context.Background(), tc.req)
			require.NoError(t, err)
			require.Equal(t, tc.want, gotLimit)
		})
	}
}

func TestDefaultLimitsKeepNegativeError(t *testing.T) {
	apply := func(ctx context.Context, req *ApplyCursorsRequest) (*ApplyCursorsResponse[int], error) {
		return &ApplyCursorsResponse[int]{}, nil
	}
	_, err := New(apply).Paginate(context.Background(), &PaginateRequest[int]{First: lo.ToPtr(-1)})
	require.ErrorContains(t, err, "first must be a non-negative integer")
}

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
