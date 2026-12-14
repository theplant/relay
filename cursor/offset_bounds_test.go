package cursor_test

import (
	"context"
	"math"
	"strconv"

	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay"
	"github.com/theplant/relay/cursor"
)

// memFinder serves the integers 0..n-1, one per offset.
type memFinder int

func (m memFinder) Find(_ context.Context, _ []relay.Order, skip, limit int) ([]cursor.Node[int], error) {
	out := []cursor.Node[int]{}
	for i := skip; i < int(m) && i-skip < limit; i++ {
		out = append(out, &cursor.SelfNode[int]{Node: i})
	}
	return out, nil
}

func (m memFinder) Count(context.Context) (int, error) { return int(m), nil }

// With first, the page starts at the beginning of the range the cursors leave,
// even when only before is given.
func TestOffsetFirstWithBeforeStartsAtTheBeginning(t *testing.T) {
	p := relay.New(cursor.NewOffsetAdapter[int](memFinder(10)))
	conn, err := p.Paginate(context.Background(), &relay.PaginateRequest[int]{
		First:  lo.ToPtr(2),
		Before: lo.ToPtr(cursor.EncodeOffsetCursor(5)),
	})
	require.NoError(t, err)
	assert.Equal(t, []int{0, 1}, conn.Nodes)
	assert.True(t, conn.PageInfo.HasNextPage)
	assert.False(t, conn.PageInfo.HasPreviousPage)
}

// An after cursor at the largest offset leaves nothing after it; it must not wrap
// around to the first page.
func TestOffsetAfterMaxIntDoesNotWrap(t *testing.T) {
	p := relay.New(cursor.NewOffsetAdapter[int](memFinder(10)))
	conn, err := p.Paginate(context.Background(), &relay.PaginateRequest[int]{
		First: lo.ToPtr(2),
		After: lo.ToPtr(strconv.Itoa(math.MaxInt)),
	})
	require.NoError(t, err)
	assert.Empty(t, conn.Nodes)
	assert.False(t, conn.PageInfo.HasNextPage)
}

// A before cursor past the end (rows were deleted since it was issued) still means
// "everything before it": last takes the final rows, not an empty page.
func TestOffsetLastWithBeforePastTheEnd(t *testing.T) {
	p := relay.New(cursor.NewOffsetAdapter[int](memFinder(10)))
	conn, err := p.Paginate(context.Background(), &relay.PaginateRequest[int]{
		Last:   lo.ToPtr(2),
		Before: lo.ToPtr(cursor.EncodeOffsetCursor(20)),
	})
	require.NoError(t, err)
	assert.Equal(t, []int{8, 9}, conn.Nodes)
	assert.True(t, conn.PageInfo.HasPreviousPage)
	assert.False(t, conn.PageInfo.HasNextPage)
}
