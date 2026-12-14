package relay

import (
	"context"
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
)

func staticNodes(n int) ApplyCursorsFunc[int] {
	return func(ctx context.Context, req *ApplyCursorsRequest) (*ApplyCursorsResponse[int], error) {
		var edges []*LazyEdge[int]
		for i := 0; i < n && i < req.Limit; i++ {
			i := i
			edges = append(edges, &LazyEdge[int]{Node: i, Cursor: func(context.Context) (string, error) { return "c", nil }})
		}
		total := n
		if GetSkip(ctx).TotalCount {
			return &ApplyCursorsResponse[int]{LazyEdges: edges}, nil
		}
		return &ApplyCursorsResponse[int]{LazyEdges: edges, TotalCount: &total}, nil
	}
}

// The outer list skips TotalCount (the client did not ask for it there). A paginator
// called from the outer node processor with its ctx must still give its own TotalCount.
func TestNestedPaginatorDoesNotInheritSkip(t *testing.T) {
	inner := New(staticNodes(3))
	var innerConn *Connection[int]
	outer := New(staticNodes(1))
	ctx := WithSkip(context.Background(), Skip{TotalCount: true})
	// guard against the processor leak recursing forever
	depth := 0
	ctx = WithNodeProcessor(ctx, func(ctx context.Context, node int) (int, error) {
		depth++
		if depth > 1 {
			return node, nil
		}
		var err error
		innerConn, err = inner.Paginate(ctx, &PaginateRequest[int]{First: lo.ToPtr(5)})
		return node, err
	})
	_, err := outer.Paginate(ctx, &PaginateRequest[int]{First: lo.ToPtr(1)})
	require.NoError(t, err)
	require.NotNil(t, innerConn.TotalCount, "inner paginator inherited the outer Skip")
}

// A node processor is for its own paginator: one that loads children of the same
// type would otherwise run on them too, and again on theirs, without end.
func TestNestedPaginatorDoesNotRunTheOuterNodeProcessor(t *testing.T) {
	inner := New(staticNodes(3))
	outer := New(staticNodes(1))
	calls := 0
	ctx := WithNodeProcessor(context.Background(), func(ctx context.Context, node int) (int, error) {
		calls++
		if calls > 10 {
			return node, nil // would otherwise recurse until the stack overflows
		}
		_, err := inner.Paginate(ctx, &PaginateRequest[int]{First: lo.ToPtr(5)})
		return node, err
	})
	_, err := outer.Paginate(ctx, &PaginateRequest[int]{First: lo.ToPtr(1)})
	require.NoError(t, err)
	require.Equal(t, 1, calls, "outer processor ran on the nested paginator's nodes")
}
