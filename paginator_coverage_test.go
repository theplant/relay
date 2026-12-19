package relay_test

import (
	"context"
	"strconv"
	"testing"

	"github.com/pkg/errors"
	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay"
)

// sliceApply serves n edges whose cursor is their index, honouring only Limit and
// FromEnd; it records the request it got and how many cursors were computed.
type sliceApply struct {
	n                    int
	hasBefore, hasAfter  bool
	got                  relay.ApplyCursorsRequest
	cursorCalls, applied int
}

func (s *sliceApply) apply(ctx context.Context, req *relay.ApplyCursorsRequest) (*relay.ApplyCursorsResponse[int], error) {
	s.applied++
	s.got = *req
	start, end := 0, min(req.Limit, s.n)
	if req.FromEnd {
		start, end = max(s.n-req.Limit, 0), s.n
	}
	var edges []*relay.LazyEdge[int]
	for i := start; i < end; i++ {
		edges = append(edges, &relay.LazyEdge[int]{Node: i, Cursor: func(context.Context) (string, error) {
			s.cursorCalls++
			return strconv.Itoa(i), nil
		}})
	}
	total := s.n
	return &relay.ApplyCursorsResponse[int]{LazyEdges: edges, TotalCount: &total, HasBeforeOrNext: s.hasBefore, HasAfterOrPrevious: s.hasAfter}, nil
}

func TestPaginateRefusals(t *testing.T) {
	s := &sliceApply{n: 3}
	p := relay.New(s.apply, relay.EnsureLimits[int](0, 10))
	for _, c := range []struct {
		name    string
		req     *relay.PaginateRequest[int]
		wantErr string
	}{
		{"first and last", &relay.PaginateRequest[int]{First: lo.ToPtr(1), Last: lo.ToPtr(1)}, "first and last cannot be used together"},
		{"duplicated order by", &relay.PaginateRequest[int]{First: lo.ToPtr(1), OrderBy: []relay.Order{{Field: "A"}, {Field: "B"}, {Field: "A", Direction: relay.OrderDirectionDesc}}}, "duplicated order by fields [A]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := p.Paginate(context.Background(), c.req)
			assert.ErrorContains(t, err, c.wantErr)
		})
	}
	assert.Equal(t, 0, s.applied, "a refused request never reaches ApplyCursors")

	// paginate itself also refuses what only a hook placed in front of it could let through.
	bypass := func(next relay.Paginator[int]) relay.Paginator[int] {
		return relay.PaginatorFunc[int](func(ctx context.Context, req *relay.PaginateRequest[int]) (*relay.Connection[int], error) {
			req.First, req.Last = nil, nil
			return next.Paginate(ctx, req)
		})
	}
	_, err := relay.New(s.apply, relay.EnsureLimits[int](1, 10), bypass).Paginate(context.Background(), &relay.PaginateRequest[int]{})
	assert.ErrorContains(t, err, "first or last must be set")

	_, err = relay.New(s.apply).Paginate(context.Background(), &relay.PaginateRequest[int]{Last: lo.ToPtr(-1)})
	assert.ErrorContains(t, err, "last must be a non-negative integer")
}

func TestPaginatePassesErrorsOn(t *testing.T) {
	_, err := relay.New(func(context.Context, *relay.ApplyCursorsRequest) (*relay.ApplyCursorsResponse[int], error) {
		return nil, errors.New("apply boom")
	}).Paginate(context.Background(), &relay.PaginateRequest[int]{First: lo.ToPtr(1)})
	assert.ErrorContains(t, err, "apply boom")

	s := &sliceApply{n: 3}
	ctx := relay.WithNodeProcessor(context.Background(), func(context.Context, int) (int, error) { return 0, errors.New("processor boom") })
	_, err = relay.New(s.apply).Paginate(ctx, &relay.PaginateRequest[int]{First: lo.ToPtr(1)})
	assert.ErrorContains(t, err, "processor boom")

	failingCursor := func(context.Context, *relay.ApplyCursorsRequest) (*relay.ApplyCursorsResponse[int], error) {
		return &relay.ApplyCursorsResponse[int]{LazyEdges: []*relay.LazyEdge[int]{
			{Node: 1, Cursor: func(context.Context) (string, error) { return "", errors.New("cursor boom") }},
			{Node: 2, Cursor: func(context.Context) (string, error) { return "", errors.New("cursor boom") }},
		}}, nil
	}
	for _, skip := range []relay.Skip{{}, {Edges: true}} {
		_, err = relay.New(failingCursor).Paginate(relay.WithSkip(context.Background(), skip), &relay.PaginateRequest[int]{First: lo.ToPtr(2)})
		assert.ErrorContains(t, err, "cursor boom", "%+v", skip)
	}
}

func TestPaginatePageInfo(t *testing.T) {
	cases := []struct {
		name             string
		s                sliceApply
		req              relay.PaginateRequest[int]
		nodes            []int
		hasNext, hasPrev bool
		startCur, endCur string
		wantLimit        int
		wantFromEnd      bool
	}{
		{name: "first, more left", s: sliceApply{n: 5}, req: relay.PaginateRequest[int]{First: lo.ToPtr(2)}, nodes: []int{0, 1}, hasNext: true, startCur: "0", endCur: "1", wantLimit: 3},
		{name: "first, all fit", s: sliceApply{n: 2}, req: relay.PaginateRequest[int]{First: lo.ToPtr(2)}, nodes: []int{0, 1}, startCur: "0", endCur: "1", wantLimit: 3},
		{name: "first zero still reports a next page", s: sliceApply{n: 2}, req: relay.PaginateRequest[int]{First: lo.ToPtr(0)}, nodes: []int{}, hasNext: true, wantLimit: 1},
		{name: "last, more before", s: sliceApply{n: 5}, req: relay.PaginateRequest[int]{Last: lo.ToPtr(2)}, nodes: []int{3, 4}, hasPrev: true, startCur: "3", endCur: "4", wantLimit: 3, wantFromEnd: true},
		{name: "after with something before it", s: sliceApply{n: 2, hasAfter: true}, req: relay.PaginateRequest[int]{First: lo.ToPtr(5), After: lo.ToPtr("x")}, nodes: []int{0, 1}, hasPrev: true, startCur: "0", endCur: "1", wantLimit: 6},
		{name: "after without anything before it", s: sliceApply{n: 2}, req: relay.PaginateRequest[int]{First: lo.ToPtr(5), After: lo.ToPtr("x")}, nodes: []int{0, 1}, startCur: "0", endCur: "1", wantLimit: 6},
		{name: "before with something after it", s: sliceApply{n: 2, hasBefore: true}, req: relay.PaginateRequest[int]{Last: lo.ToPtr(5), Before: lo.ToPtr("x")}, nodes: []int{0, 1}, hasNext: true, startCur: "0", endCur: "1", wantLimit: 6, wantFromEnd: true},
		// The adapter's flags only count for the cursor they describe.
		{name: "flags without cursors are ignored", s: sliceApply{n: 2, hasBefore: true, hasAfter: true}, req: relay.PaginateRequest[int]{First: lo.ToPtr(5)}, nodes: []int{0, 1}, startCur: "0", endCur: "1", wantLimit: 6},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := c.s
			conn, err := relay.New(s.apply).Paginate(context.Background(), &c.req)
			require.NoError(t, err)
			assert.Equal(t, c.wantLimit, s.got.Limit)
			assert.Equal(t, c.wantFromEnd, s.got.FromEnd)
			assert.Equal(t, c.nodes, conn.Nodes)
			assert.Len(t, conn.Edges, len(c.nodes))
			assert.Equal(t, c.hasNext, conn.PageInfo.HasNextPage)
			assert.Equal(t, c.hasPrev, conn.PageInfo.HasPreviousPage)
			if c.startCur == "" {
				assert.Nil(t, conn.PageInfo.StartCursor)
				assert.Nil(t, conn.PageInfo.EndCursor)
			} else {
				assert.Equal(t, c.startCur, *conn.PageInfo.StartCursor)
				assert.Equal(t, c.endCur, *conn.PageInfo.EndCursor)
			}
		})
	}
}

func TestPaginateSkip(t *testing.T) {
	t.Run("everything skipped never calls ApplyCursors", func(t *testing.T) {
		s := &sliceApply{n: 3}
		ctx := relay.WithSkip(context.Background(), relay.Skip{Edges: true, Nodes: true, TotalCount: true, PageInfo: true})
		conn, err := relay.New(s.apply).Paginate(ctx, &relay.PaginateRequest[int]{First: lo.ToPtr(2)})
		require.NoError(t, err)
		assert.Equal(t, &relay.Connection[int]{}, conn)
		assert.Equal(t, 0, s.applied)
	})

	t.Run("each part can be skipped", func(t *testing.T) {
		s := &sliceApply{n: 3}
		ctx := relay.WithSkip(context.Background(), relay.Skip{Nodes: true, TotalCount: true})
		conn, err := relay.New(s.apply).Paginate(ctx, &relay.PaginateRequest[int]{First: lo.ToPtr(2)})
		require.NoError(t, err)
		assert.Nil(t, conn.Nodes)
		assert.Nil(t, conn.TotalCount)
		assert.Len(t, conn.Edges, 2)
		require.NotNil(t, conn.PageInfo)

		ctx = relay.WithSkip(context.Background(), relay.Skip{PageInfo: true})
		conn, err = relay.New(s.apply).Paginate(ctx, &relay.PaginateRequest[int]{First: lo.ToPtr(2)})
		require.NoError(t, err)
		assert.Nil(t, conn.PageInfo)
		assert.Equal(t, 3, *conn.TotalCount)
	})

	// Without edges, page info still needs the first and last cursors, and only those.
	for _, c := range []struct {
		first, cursorCalls int
		start, end         string
	}{
		{first: 3, cursorCalls: 2, start: "0", end: "2"},
		{first: 1, cursorCalls: 1, start: "0", end: "0"},
	} {
		s := &sliceApply{n: 5}
		ctx := relay.WithSkip(context.Background(), relay.Skip{Edges: true})
		conn, err := relay.New(s.apply).Paginate(ctx, &relay.PaginateRequest[int]{First: lo.ToPtr(c.first)})
		require.NoError(t, err)
		assert.Nil(t, conn.Edges)
		assert.Equal(t, c.start, *conn.PageInfo.StartCursor)
		assert.Equal(t, c.end, *conn.PageInfo.EndCursor)
		assert.Equal(t, c.cursorCalls, s.cursorCalls)
	}
}

func TestEnsureLimits(t *testing.T) {
	cases := []struct {
		name        string
		req         relay.PaginateRequest[int]
		wantLimit   int
		wantFromEnd bool
	}{
		{"negative first uses the default", relay.PaginateRequest[int]{First: lo.ToPtr(-1)}, 6, false},
		{"negative last uses the default", relay.PaginateRequest[int]{Last: lo.ToPtr(-1)}, 6, true},
		{"first over the cap", relay.PaginateRequest[int]{First: lo.ToPtr(100)}, 21, false},
		{"last over the cap", relay.PaginateRequest[int]{Last: lo.ToPtr(100)}, 21, true},
		{"only before pages backwards", relay.PaginateRequest[int]{Before: lo.ToPtr("x")}, 6, true},
		{"before and after page forwards", relay.PaginateRequest[int]{Before: lo.ToPtr("x"), After: lo.ToPtr("y")}, 6, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := &sliceApply{}
			_, err := relay.New(s.apply, relay.EnsureLimits[int](5, 20)).Paginate(context.Background(), &c.req)
			require.NoError(t, err)
			assert.Equal(t, c.wantLimit, s.got.Limit)
			assert.Equal(t, c.wantFromEnd, s.got.FromEnd)
		})
	}

	assert.PanicsWithValue(t, "defaultLimit cannot be negative", func() { relay.EnsureLimits[int](-1, 10) })
	assert.PanicsWithValue(t, "maxLimit must be greater than or equal to defaultLimit", func() { relay.EnsureLimits[int](10, 5) })
}

// Without EnsureLimits, New caps and defaults the same way, but leaves negatives to paginate.
func TestDefaultLimitsWithoutEnsureLimits(t *testing.T) {
	for _, c := range []struct {
		name        string
		req         relay.PaginateRequest[int]
		wantLimit   int
		wantFromEnd bool
	}{
		{"last over the cap", relay.PaginateRequest[int]{Last: lo.ToPtr(relay.DefaultMaxLimit + 1)}, relay.DefaultMaxLimit + 1, true},
		{"only before pages backwards", relay.PaginateRequest[int]{Before: lo.ToPtr("x")}, relay.DefaultLimit + 1, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := &sliceApply{}
			_, err := relay.New(s.apply).Paginate(context.Background(), &c.req)
			require.NoError(t, err)
			assert.Equal(t, c.wantLimit, s.got.Limit)
			assert.Equal(t, c.wantFromEnd, s.got.FromEnd)
		})
	}
}

func TestEnsurePrimaryOrderBy(t *testing.T) {
	id := relay.Order{Field: "ID", Direction: relay.OrderDirectionAsc}
	name := relay.Order{Field: "Name", Direction: relay.OrderDirectionDesc}

	s := &sliceApply{}
	p := relay.New(s.apply, relay.EnsurePrimaryOrderBy[int](id))
	_, err := p.Paginate(context.Background(), &relay.PaginateRequest[int]{First: lo.ToPtr(1), OrderBy: []relay.Order{name}})
	require.NoError(t, err)
	assert.Equal(t, []relay.Order{name, id}, s.got.OrderBy)

	// The client's own direction for a primary field wins; the field is not added twice.
	idDesc := relay.Order{Field: "ID", Direction: relay.OrderDirectionDesc}
	_, err = p.Paginate(context.Background(), &relay.PaginateRequest[int]{First: lo.ToPtr(1), OrderBy: []relay.Order{idDesc}})
	require.NoError(t, err)
	assert.Equal(t, []relay.Order{idDesc}, s.got.OrderBy)

	assert.Equal(t, []relay.Order{name}, relay.AppendPrimaryOrderBy([]relay.Order{name}))
	assert.Equal(t, []relay.Order{id, name}, relay.AppendPrimaryOrderBy(nil, id, name))
}

// Hooks given to New run in the order given, the first one outermost; cursor hooks
// from PrependCursorHook added later run before those added earlier.
func TestHookOrder(t *testing.T) {
	var trace []string
	paginatorHook := func(name string) func(relay.Paginator[int]) relay.Paginator[int] {
		return func(next relay.Paginator[int]) relay.Paginator[int] {
			return relay.PaginatorFunc[int](func(ctx context.Context, req *relay.PaginateRequest[int]) (*relay.Connection[int], error) {
				trace = append(trace, name)
				return next.Paginate(ctx, req)
			})
		}
	}
	cursorHook := func(name string) func(relay.ApplyCursorsFunc[int]) relay.ApplyCursorsFunc[int] {
		return func(next relay.ApplyCursorsFunc[int]) relay.ApplyCursorsFunc[int] {
			return func(ctx context.Context, req *relay.ApplyCursorsRequest) (*relay.ApplyCursorsResponse[int], error) {
				trace = append(trace, name)
				return next(ctx, req)
			}
		}
	}
	s := &sliceApply{}
	p := relay.New(s.apply,
		paginatorHook("p1"),
		relay.PrependCursorHook(cursorHook("c1"), cursorHook("c2")),
		paginatorHook("p2"),
		relay.PrependCursorHook(cursorHook("c3")),
		relay.PrependCursorHook[int](),
	)
	_, err := p.Paginate(context.Background(), &relay.PaginateRequest[int]{First: lo.ToPtr(1)})
	require.NoError(t, err)
	assert.Equal(t, []string{"p1", "p2", "c3", "c1", "c2"}, trace)
}

func TestNewRefusesANilApplyCursorsFunc(t *testing.T) {
	assert.PanicsWithValue(t, "applyCursorsFunc must be set", func() { relay.New[int](nil) })
}

func TestOrderByFromOrderBys(t *testing.T) {
	assert.Equal(t,
		[]relay.Order{{Field: "A", Direction: relay.OrderDirectionAsc}, {Field: "B", Direction: relay.OrderDirectionDesc}},
		relay.OrderByFromOrderBys([]relay.OrderBy{{Field: "A"}, {Field: "B", Desc: true}}),
	)
	assert.Empty(t, relay.OrderByFromOrderBys(nil))
}

func TestPtrAs(t *testing.T) {
	assert.Nil(t, relay.PtrAs[int32, int](nil))
	assert.Equal(t, lo.ToPtr(7), relay.PtrAs[int32, int](lo.ToPtr(int32(7))))
	assert.Equal(t, lo.ToPtr(uint8(255)), relay.PtrAs[int, uint8](lo.ToPtr(255)))
}
