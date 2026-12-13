package relay

import (
	"context"
	"math"

	"github.com/pkg/errors"
	"github.com/samber/lo"

	"github.com/theplant/relay/internal/hook"
)

type OrderDirection string

const (
	OrderDirectionAsc  OrderDirection = "ASC"
	OrderDirectionDesc OrderDirection = "DESC"
)

type Order struct {
	Field     string         `json:"field"`
	Direction OrderDirection `json:"direction"`
}

type PaginateRequest[T any] struct {
	After   *string `json:"after"`
	First   *int    `json:"first"`
	Before  *string `json:"before"`
	Last    *int    `json:"last"`
	OrderBy []Order `json:"orderBy"`
}

type Edge[T any] struct {
	Node   T      `json:"node"`
	Cursor string `json:"cursor"`
}

type PageInfo struct {
	HasNextPage     bool    `json:"hasNextPage"`
	HasPreviousPage bool    `json:"hasPreviousPage"`
	StartCursor     *string `json:"startCursor"`
	EndCursor       *string `json:"endCursor"`
}

type Connection[T any] struct {
	Edges      []*Edge[T] `json:"edges,omitempty"`
	Nodes      []T        `json:"nodes,omitempty"`
	PageInfo   *PageInfo  `json:"pageInfo,omitempty"`
	TotalCount *int       `json:"totalCount,omitempty"`
}

type ApplyCursorsRequest struct {
	Before  *string
	After   *string
	OrderBy []Order
	Limit   int
	FromEnd bool
}

type LazyEdge[T any] struct {
	Node   T
	Cursor func(ctx context.Context) (string, error)
}

type ApplyCursorsResponse[T any] struct {
	LazyEdges          []*LazyEdge[T]
	TotalCount         *int
	HasBeforeOrNext    bool // `before` exists or it's next exists
	HasAfterOrPrevious bool // `after` exists or it's previous exists
}

// https://relay.dev/graphql/connections.htm#ApplyCursorsToEdges()
type ApplyCursorsFunc[T any] func(ctx context.Context, req *ApplyCursorsRequest) (*ApplyCursorsResponse[T], error)

// https://relay.dev/graphql/connections.htm#sec-Pagination-algorithm
// https://relay.dev/graphql/connections.htm#sec-undefined.PageInfo.Fields
func paginate[T any](ctx context.Context, req *PaginateRequest[T], applyCursorsFunc ApplyCursorsFunc[T]) (*Connection[T], error) {
	if req == nil {
		return nil, errors.New("paginate request must not be nil")
	}
	if req.First == nil && req.Last == nil {
		return nil, errors.New("first or last must be set")
	}
	if req.First != nil && req.Last != nil {
		return nil, errors.New("first and last cannot be used together")
	}
	if req.First != nil && *req.First < 0 {
		return nil, errors.New("first must be a non-negative integer")
	}
	if req.Last != nil && *req.Last < 0 {
		return nil, errors.New("last must be a non-negative integer")
	}

	orderBy := req.OrderBy
	for _, o := range orderBy {
		// The finders sort descending only for OrderDirectionDesc; an empty direction is ascending.
		if o.Direction != "" && o.Direction != OrderDirectionAsc && o.Direction != OrderDirectionDesc {
			return nil, errors.Errorf("invalid order direction %q for field %q", o.Direction, o.Field)
		}
	}
	if len(orderBy) > 0 {
		dups := lo.FindDuplicatesBy(orderBy, func(item Order) string {
			return item.Field
		})
		if len(dups) > 0 {
			return nil, errors.Errorf("duplicated order by fields %v", lo.Map(dups, func(item Order, _ int) string {
				return item.Field
			}))
		}
	}

	skip := GetSkip(ctx)
	if skip.All() {
		return &Connection[T]{}, nil
	}

	// One more than asked for, to learn whether there is a next (or previous) page.
	limit := lo.FromPtr(req.First)
	if req.Last != nil {
		limit = *req.Last
	}
	if limit < math.MaxInt {
		limit++
	}

	rsp, err := applyCursorsFunc(ctx, &ApplyCursorsRequest{
		Before:  req.Before,
		After:   req.After,
		OrderBy: orderBy,
		Limit:   limit,
		FromEnd: req.Last != nil,
	})
	if err != nil {
		return nil, err
	}
	if rsp == nil {
		return nil, errors.New("ApplyCursorsFunc returned a nil response without an error")
	}

	lazyEdges := rsp.LazyEdges

	var hasPreviousPage, hasNextPage bool

	if req.First != nil && len(lazyEdges) > *req.First {
		lazyEdges = lazyEdges[:*req.First]
		hasNextPage = true
	}
	if req.Before != nil && rsp.HasBeforeOrNext {
		hasNextPage = true
	}

	if req.Last != nil && len(lazyEdges) > *req.Last {
		lazyEdges = lazyEdges[len(lazyEdges)-*req.Last:]
		hasPreviousPage = true
	}
	if req.After != nil && rsp.HasAfterOrPrevious {
		hasPreviousPage = true
	}

	// Only the edges returned; the look-ahead edge is dropped above.
	processor := GetNodeProcessor[T](ctx)
	if processor != nil {
		// The Skip and the processor are for this paginator only: a paginator the
		// processor calls with this ctx (loading each node's children, say) would skip
		// its own TotalCount, and with nodes of the same type run this processor on its
		// nodes too, and again on theirs.
		processorCtx := context.WithValue(context.WithValue(ctx, ctxKeySkip{}, Skip{}), ctxKeyNodeProcessor{}, nil)
		for _, lazyEdge := range lazyEdges {
			node, err := processor(processorCtx, lazyEdge.Node)
			if err != nil {
				return nil, err
			}
			lazyEdge.Node = node
		}
	}

	conn := &Connection[T]{}

	if !skip.Edges {
		edges := make([]*Edge[T], len(lazyEdges))
		for i, lazyEdge := range lazyEdges {
			cursor, err := lazyEdge.Cursor(ctx)
			if err != nil {
				return nil, err
			}
			edges[i] = &Edge[T]{Node: lazyEdge.Node, Cursor: cursor}
		}
		conn.Edges = edges
	}

	if !skip.Nodes {
		nodes := make([]T, len(lazyEdges))
		for i, lazyEdge := range lazyEdges {
			nodes[i] = lazyEdge.Node
		}
		conn.Nodes = nodes
	}

	if !skip.TotalCount {
		conn.TotalCount = rsp.TotalCount
	}

	if !skip.PageInfo {
		pageInfo := &PageInfo{
			HasNextPage:     hasNextPage,
			HasPreviousPage: hasPreviousPage,
		}
		if len(lazyEdges) > 0 {
			var startCursor, endCursor string
			if len(conn.Edges) > 0 {
				startCursor = conn.Edges[0].Cursor
				endCursor = conn.Edges[len(conn.Edges)-1].Cursor
			} else {
				startCursor, err = lazyEdges[0].Cursor(ctx)
				if err != nil {
					return nil, err
				}
				endIndex := len(lazyEdges) - 1
				if endIndex == 0 {
					endCursor = startCursor
				} else {
					endCursor, err = lazyEdges[endIndex].Cursor(ctx)
					if err != nil {
						return nil, err
					}
				}
			}
			pageInfo.StartCursor = &startCursor
			pageInfo.EndCursor = &endCursor
		}
		conn.PageInfo = pageInfo
	}

	return conn, nil
}

type Paginator[T any] interface {
	Paginate(ctx context.Context, req *PaginateRequest[T]) (*Connection[T], error)
}

type PaginatorFunc[T any] func(ctx context.Context, req *PaginateRequest[T]) (*Connection[T], error)

func (f PaginatorFunc[T]) Paginate(ctx context.Context, req *PaginateRequest[T]) (*Connection[T], error) {
	return f(ctx, req)
}

func New[T any](applyCursorsFunc ApplyCursorsFunc[T], hooks ...func(next Paginator[T]) Paginator[T]) Paginator[T] {
	if applyCursorsFunc == nil {
		panic("applyCursorsFunc must be set")
	}

	var p Paginator[T] = PaginatorFunc[T](func(ctx context.Context, req *PaginateRequest[T]) (*Connection[T], error) {
		applyCursors := applyCursorsFunc
		cursorHook := CursorHookFromContext[T](ctx)
		if cursorHook != nil {
			applyCursors = cursorHook(applyCursors)
			// Like the limits mark below, the hook is for this paginator only.
			ctx = context.WithValue(ctx, ctxCursorHook{}, nil)
		}
		if limitsEnsured(ctx) {
			// The mark is for this paginator only: another paginator called with this
			// context (from a node processor, say) must apply its own limits.
			ctx = context.WithValue(ctx, ctxKeyLimitsEnsured{}, false)
		} else if req != nil {
			// A paginator without EnsureLimits must not let a client fetch the whole table.
			// Unlike EnsureLimits, a negative value is left for paginate to reject.
			applyDefaultLimits(req)
		}
		return paginate(ctx, req, applyCursors)
	})

	hook := hook.Chain(hooks...)
	if hook != nil {
		p = hook(p)
	}
	return p
}

func applyDefaultLimits[T any](req *PaginateRequest[T]) {
	maxLimit, defaultLimit := DefaultMaxLimit, DefaultLimit
	if req.First != nil && *req.First > maxLimit {
		req.First = &maxLimit
	}
	if req.Last != nil && *req.Last > maxLimit {
		req.Last = &maxLimit
	}
	if req.First == nil && req.Last == nil {
		if req.After == nil && req.Before != nil {
			req.Last = &defaultLimit
		} else {
			req.First = &defaultLimit
		}
	}
}
