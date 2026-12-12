package relay

import (
	"context"
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A cursor hook added with PrependCursorHook belongs to that paginator. One called
// from inside it with the same context must use only its own cursor hooks, or its
// cursors come out wrapped in the outer encoding and fail when the inner paginator
// is called on its own.
func TestCursorHookDoesNotReachANestedPaginator(t *testing.T) {
	wrap := func(next ApplyCursorsFunc[int]) ApplyCursorsFunc[int] {
		return func(ctx context.Context, req *ApplyCursorsRequest) (*ApplyCursorsResponse[int], error) {
			rsp, err := next(ctx, req)
			if err != nil {
				return nil, err
			}
			for _, e := range rsp.LazyEdges {
				orig := e.Cursor
				e.Cursor = func(ctx context.Context) (string, error) {
					c, err := orig(ctx)
					return "outer:" + c, err
				}
			}
			return rsp, nil
		}
	}
	inner := New(func(ctx context.Context, req *ApplyCursorsRequest) (*ApplyCursorsResponse[int], error) {
		return &ApplyCursorsResponse[int]{LazyEdges: []*LazyEdge[int]{{
			Node:   1,
			Cursor: func(context.Context) (string, error) { return "c1", nil },
		}}}, nil
	})
	var innerConn *Connection[int]
	outer := New(func(ctx context.Context, req *ApplyCursorsRequest) (*ApplyCursorsResponse[int], error) {
		var err error
		innerConn, err = inner.Paginate(ctx, &PaginateRequest[int]{First: lo.ToPtr(1)})
		return &ApplyCursorsResponse[int]{}, err
	}, PrependCursorHook(wrap))

	_, err := outer.Paginate(context.Background(), &PaginateRequest[int]{First: lo.ToPtr(1)})
	require.NoError(t, err)
	require.Len(t, innerConn.Edges, 1)
	assert.Equal(t, "c1", innerConn.Edges[0].Cursor)
}
