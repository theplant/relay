package relay_test

import (
	"context"
	"testing"

	"github.com/pkg/errors"
	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay"
)

// paginate fetches one edge more than asked for to learn about the next page. That
// edge is not returned, so the node processor must not run on it: it costs work
// and an error there would fail a page that does not contain the node.
func TestNodeProcessorSkipsTheLookAheadEdge(t *testing.T) {
	apply := func(ctx context.Context, req *relay.ApplyCursorsRequest) (*relay.ApplyCursorsResponse[int], error) {
		edges := make([]*relay.LazyEdge[int], req.Limit)
		for i := range edges {
			edges[i] = &relay.LazyEdge[int]{Node: i, Cursor: func(context.Context) (string, error) { return "", nil }}
		}
		return &relay.ApplyCursorsResponse[int]{LazyEdges: edges}, nil
	}
	p := relay.New(apply)

	cases := []struct {
		name   string
		req    *relay.PaginateRequest[int]
		hidden int // the look-ahead node
		nodes  []int
	}{
		{"first", &relay.PaginateRequest[int]{First: lo.ToPtr(2)}, 2, []int{0, 1}},
		{"last", &relay.PaginateRequest[int]{Last: lo.ToPtr(2)}, 0, []int{1, 2}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var seen []int
			ctx := relay.WithNodeProcessor(context.Background(), func(ctx context.Context, n int) (int, error) {
				if n == c.hidden {
					return 0, errors.New("processed the look-ahead node")
				}
				seen = append(seen, n)
				return n, nil
			})
			conn, err := p.Paginate(ctx, c.req)
			require.NoError(t, err)
			assert.Equal(t, c.nodes, conn.Nodes)
			assert.Equal(t, c.nodes, seen)
		})
	}
}
