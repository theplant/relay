package cursor_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/pkg/errors"
	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay"
	"github.com/theplant/relay/cursor"
)

type row struct {
	ID   int
	Name string
}

// memKeyset serves rows ordered by ID ascending; it records what the adapter asked for.
type memKeyset struct {
	rows     []row
	countErr error
	findErr  error

	finds         int
	after, before *map[string]any
	limit         int
	fromEnd       bool
}

func (m *memKeyset) Find(_ context.Context, after, before *map[string]any, _ []relay.Order, limit int, fromEnd bool) ([]cursor.Node[row], error) {
	m.finds++
	m.after, m.before, m.limit, m.fromEnd = after, before, limit, fromEnd
	if m.findErr != nil {
		return nil, m.findErr
	}
	var in []row
	for _, r := range m.rows {
		if after != nil && int64(r.ID) <= keyInt((*after)["ID"]) {
			continue
		}
		if before != nil && int64(r.ID) >= keyInt((*before)["ID"]) {
			continue
		}
		in = append(in, r)
	}
	if fromEnd && len(in) > limit {
		in = in[len(in)-limit:]
	}
	if len(in) > limit {
		in = in[:limit]
	}
	return lo.Map(in, func(r row, _ int) cursor.Node[row] { return &cursor.SelfNode[row]{Node: r} }), nil
}

func (m *memKeyset) Count(context.Context) (int, error) {
	return len(m.rows), m.countErr
}

// keyInt reads a decoded integer key whether it comes back as int64 or float64.
func keyInt(v any) int64 {
	if f, ok := v.(float64); ok {
		return int64(f)
	}
	return v.(int64)
}

func rows(n int) []row {
	out := make([]row, n)
	for i := range out {
		out[i] = row{ID: i + 1, Name: strings.Repeat("x", i)}
	}
	return out
}

var byID = []relay.Order{{Field: "ID", Direction: relay.OrderDirectionAsc}}

func ids(conn *relay.Connection[row]) []int {
	return lo.Map(conn.Nodes, func(r row, _ int) int { return r.ID })
}

func TestKeysetAdapterPagesForwardAndBack(t *testing.T) {
	f := &memKeyset{rows: rows(5)}
	p := relay.New(cursor.NewKeysetAdapter[row](f))
	ctx := context.Background()

	conn, err := p.Paginate(ctx, &relay.PaginateRequest[row]{First: lo.ToPtr(2), OrderBy: byID})
	require.NoError(t, err)
	assert.Equal(t, []int{1, 2}, ids(conn))
	assert.Equal(t, 5, *conn.TotalCount)
	assert.Equal(t, `{"ID":2}`, *conn.PageInfo.EndCursor)
	assert.True(t, conn.PageInfo.HasNextPage)
	assert.False(t, conn.PageInfo.HasPreviousPage)

	conn, err = p.Paginate(ctx, &relay.PaginateRequest[row]{First: lo.ToPtr(2), After: conn.PageInfo.EndCursor, OrderBy: byID})
	require.NoError(t, err)
	assert.Equal(t, []int{3, 4}, ids(conn))
	assert.True(t, conn.PageInfo.HasPreviousPage, "an after cursor implies a previous page")
	assert.False(t, f.fromEnd)

	conn, err = p.Paginate(ctx, &relay.PaginateRequest[row]{Last: lo.ToPtr(2), Before: conn.PageInfo.StartCursor, OrderBy: byID})
	require.NoError(t, err)
	assert.Equal(t, []int{1, 2}, ids(conn))
	assert.True(t, f.fromEnd)
	assert.True(t, conn.PageInfo.HasNextPage, "a before cursor implies a next page")
	assert.False(t, conn.PageInfo.HasPreviousPage)
}

func TestKeysetAdapterRefusals(t *testing.T) {
	cases := []struct {
		name    string
		finder  *memKeyset
		req     *relay.PaginateRequest[row]
		wantErr string
	}{
		{"no order by", &memKeyset{}, &relay.PaginateRequest[row]{First: lo.ToPtr(1)}, "requires orderBy"},
		{"identical after and before", &memKeyset{}, &relay.PaginateRequest[row]{First: lo.ToPtr(1), After: lo.ToPtr(`{"ID":1}`), Before: lo.ToPtr(`{"ID":1}`), OrderBy: byID}, "identical"},
		{"bad after", &memKeyset{}, &relay.PaginateRequest[row]{First: lo.ToPtr(1), After: lo.ToPtr(`{"Name":"a"}`), OrderBy: byID}, `required key "ID"`},
		{"bad before", &memKeyset{}, &relay.PaginateRequest[row]{Last: lo.ToPtr(1), Before: lo.ToPtr(`not json`), OrderBy: byID}, "failed to parse cursor"},
		{"count fails", &memKeyset{countErr: errors.New("count boom")}, &relay.PaginateRequest[row]{First: lo.ToPtr(1), OrderBy: byID}, "count boom"},
		{"find fails", &memKeyset{rows: rows(1), findErr: errors.New("find boom")}, &relay.PaginateRequest[row]{First: lo.ToPtr(1), OrderBy: byID}, "find boom"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := relay.New(cursor.NewKeysetAdapter[row](c.finder)).Paginate(context.Background(), c.req)
			assert.ErrorContains(t, err, c.wantErr)
		})
	}
}

// The adapter does not query rows it does not need: none when only the count is
// wanted, and none when the count is zero or the limit is zero.
func TestKeysetAdapterSkipsFind(t *testing.T) {
	cases := []struct {
		name   string
		skip   relay.Skip
		rows   int
		first  int
		wantTC *int
	}{
		{"only total count wanted", relay.Skip{Edges: true, Nodes: true, PageInfo: true}, 3, 2, lo.ToPtr(3)},
		{"empty set", relay.Skip{}, 0, 2, lo.ToPtr(0)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := &memKeyset{rows: rows(c.rows)}
			ctx := relay.WithSkip(context.Background(), c.skip)
			conn, err := relay.New(cursor.NewKeysetAdapter[row](f)).Paginate(ctx, &relay.PaginateRequest[row]{First: lo.ToPtr(c.first), OrderBy: byID})
			require.NoError(t, err)
			assert.Equal(t, 0, f.finds)
			assert.Equal(t, c.wantTC, conn.TotalCount)
			assert.Empty(t, conn.Nodes)
		})
	}

	// Without the count the adapter cannot tell the set is empty, so it asks.
	f := &memKeyset{rows: rows(3)}
	ctx := relay.WithSkip(context.Background(), relay.Skip{TotalCount: true})
	conn, err := relay.New(cursor.NewKeysetAdapter[row](f)).Paginate(ctx, &relay.PaginateRequest[row]{First: lo.ToPtr(1), OrderBy: byID})
	require.NoError(t, err)
	assert.Equal(t, 1, f.finds)
	assert.Nil(t, conn.TotalCount)
	assert.Equal(t, []int{1}, ids(conn))
}

func TestEncodeKeysetCursorRefusals(t *testing.T) {
	_, err := cursor.EncodeKeysetCursor(row{ID: 1}, []string{"Missing"})
	assert.ErrorContains(t, err, `required key "Missing" not found`)

	_, err = cursor.EncodeKeysetCursor(func() {}, []string{"ID"})
	assert.ErrorContains(t, err, "failed to marshal node")

	// A node that marshals to something other than an object has no keys.
	_, err = cursor.EncodeKeysetCursor(42, []string{"ID"})
	assert.ErrorContains(t, err, "failed to unmarshal node JSON to map")
}

func TestNodes(t *testing.T) {
	self := &cursor.SelfNode[row]{Node: row{ID: 7, Name: "n"}}
	assert.Equal(t, row{ID: 7, Name: "n"}, self.RelayNode())
	b, err := json.Marshal(self)
	require.NoError(t, err)
	assert.JSONEq(t, `{"ID":7,"Name":"n"}`, string(b))

	// A wrapper marshals the object it wraps (the finder's row), not the relay node,
	// so its cursor keys come from that object.
	w := &cursor.NodeWrapper[string]{Object: row{ID: 8}, Unwrap: func() string { return "eight" }}
	assert.Equal(t, "eight", w.RelayNode())
	c, err := cursor.EncodeKeysetCursor(w, []string{"ID"})
	require.NoError(t, err)
	assert.Equal(t, `{"ID":8}`, c)
}

func TestOffsetAdapterBranches(t *testing.T) {
	ctx := context.Background()
	newP := func(f cursor.OffsetFinder[int]) relay.Paginator[int] {
		return relay.New(cursor.NewOffsetAdapter[int](f))
	}

	t.Run("after and before together", func(t *testing.T) {
		conn, err := newP(memFinder(10)).Paginate(ctx, &relay.PaginateRequest[int]{
			First: lo.ToPtr(10), After: lo.ToPtr("2"), Before: lo.ToPtr("6"),
		})
		require.NoError(t, err)
		assert.Equal(t, []int{3, 4, 5}, conn.Nodes)
		assert.Equal(t, "3", *conn.PageInfo.StartCursor)
		assert.True(t, conn.PageInfo.HasPreviousPage)
		assert.True(t, conn.PageInfo.HasNextPage)
	})

	t.Run("last without before counts back from the end", func(t *testing.T) {
		conn, err := newP(memFinder(10)).Paginate(ctx, &relay.PaginateRequest[int]{Last: lo.ToPtr(3)})
		require.NoError(t, err)
		assert.Equal(t, []int{7, 8, 9}, conn.Nodes)
		assert.True(t, conn.PageInfo.HasPreviousPage)
		assert.False(t, conn.PageInfo.HasNextPage)
	})

	t.Run("last with after and no before stays after the cursor", func(t *testing.T) {
		conn, err := newP(memFinder(10)).Paginate(ctx, &relay.PaginateRequest[int]{Last: lo.ToPtr(5), After: lo.ToPtr("6")})
		require.NoError(t, err)
		assert.Equal(t, []int{7, 8, 9}, conn.Nodes)
		assert.True(t, conn.PageInfo.HasPreviousPage)
	})

	t.Run("after past the end", func(t *testing.T) {
		conn, err := newP(memFinder(3)).Paginate(ctx, &relay.PaginateRequest[int]{First: lo.ToPtr(2), After: lo.ToPtr("5")})
		require.NoError(t, err)
		assert.Empty(t, conn.Nodes)
		assert.False(t, conn.PageInfo.HasPreviousPage, "nothing exists at or before a cursor past the end")
	})

	t.Run("without total count", func(t *testing.T) {
		sctx := relay.WithSkip(ctx, relay.Skip{TotalCount: true})
		conn, err := newP(memFinder(10)).Paginate(sctx, &relay.PaginateRequest[int]{First: lo.ToPtr(2), After: lo.ToPtr("50")})
		require.NoError(t, err)
		assert.Empty(t, conn.Nodes)
		assert.Nil(t, conn.TotalCount)
		assert.True(t, conn.PageInfo.HasPreviousPage, "without a count any after cursor counts as a previous page")

		_, err = newP(memFinder(10)).Paginate(sctx, &relay.PaginateRequest[int]{Last: lo.ToPtr(2)})
		assert.ErrorContains(t, err, "totalCount is required")

		conn, err = newP(memFinder(10)).Paginate(sctx, &relay.PaginateRequest[int]{Last: lo.ToPtr(2), Before: lo.ToPtr("5")})
		require.NoError(t, err)
		assert.Equal(t, []int{3, 4}, conn.Nodes)
		assert.True(t, conn.PageInfo.HasNextPage)
	})

	t.Run("only total count wanted", func(t *testing.T) {
		called := false
		f := offsetFinder{
			find: func(context.Context, []relay.Order, int, int) ([]cursor.Node[int], error) {
				called = true
				return nil, nil
			},
			count: memFinder(4).Count,
		}
		sctx := relay.WithSkip(ctx, relay.Skip{Edges: true, Nodes: true, PageInfo: true})
		conn, err := newP(f).Paginate(sctx, &relay.PaginateRequest[int]{First: lo.ToPtr(2)})
		require.NoError(t, err)
		assert.False(t, called)
		assert.Equal(t, 4, *conn.TotalCount)
	})

	t.Run("finder errors", func(t *testing.T) {
		_, err := newP(offsetFinder{find: memFinder(3).Find, count: func(context.Context) (int, error) { return 0, errors.New("count boom") }}).
			Paginate(ctx, &relay.PaginateRequest[int]{First: lo.ToPtr(2)})
		assert.ErrorContains(t, err, "count boom")

		_, err = newP(offsetFinder{
			find: func(context.Context, []relay.Order, int, int) ([]cursor.Node[int], error) {
				return nil, errors.New("find boom")
			},
			count: memFinder(3).Count,
		}).Paginate(ctx, &relay.PaginateRequest[int]{First: lo.ToPtr(2)})
		assert.ErrorContains(t, err, "find boom")
	})
}

type offsetFinder struct {
	find  cursor.OffsetFinderFunc[int]
	count func(context.Context) (int, error)
}

func (f offsetFinder) Find(ctx context.Context, o []relay.Order, skip, limit int) ([]cursor.Node[int], error) {
	return f.find.Find(ctx, o, skip, limit)
}
func (f offsetFinder) Count(ctx context.Context) (int, error) { return f.count(ctx) }

func TestOffsetCursorRefusals(t *testing.T) {
	p := relay.New(cursor.NewOffsetAdapter[int](memFinder(10)))
	for _, c := range []struct {
		name          string
		after, before *string
		wantErr       string
	}{
		{"after not a number", lo.ToPtr("x"), nil, `invalid offset cursor "x"`},
		{"before not a number", nil, lo.ToPtr("1.5"), `invalid offset cursor "1.5"`},
		{"negative after", lo.ToPtr("-1"), nil, "after cursor must be non-negative"},
		{"negative before", nil, lo.ToPtr("-1"), "before cursor must be non-negative"},
		{"after equals before", lo.ToPtr("3"), lo.ToPtr("3"), "after cursor must be less than before cursor"},
		{"after beyond before", lo.ToPtr("4"), lo.ToPtr("3"), "after cursor must be less than before cursor"},
		{"overflowing number", lo.ToPtr("99999999999999999999"), nil, "invalid offset cursor"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := p.Paginate(context.Background(), &relay.PaginateRequest[int]{First: lo.ToPtr(1), After: c.after, Before: c.before})
			assert.ErrorContains(t, err, c.wantErr)
		})
	}
}

func encodeAll(t *testing.T, s string) string {
	t.Helper()
	return base64.RawURLEncoding.EncodeToString([]byte(s))
}

func TestBase64RoundTrip(t *testing.T) {
	p := relay.New(cursor.NewOffsetAdapter[int](memFinder(10)), relay.PrependCursorHook(cursor.Base64[int]))
	ctx := context.Background()

	conn, err := p.Paginate(ctx, &relay.PaginateRequest[int]{First: lo.ToPtr(2)})
	require.NoError(t, err)
	assert.Equal(t, encodeAll(t, "1"), *conn.PageInfo.EndCursor)

	conn, err = p.Paginate(ctx, &relay.PaginateRequest[int]{First: lo.ToPtr(2), After: conn.PageInfo.EndCursor})
	require.NoError(t, err)
	assert.Equal(t, []int{2, 3}, conn.Nodes)

	conn, err = p.Paginate(ctx, &relay.PaginateRequest[int]{Last: lo.ToPtr(1), Before: conn.PageInfo.StartCursor})
	require.NoError(t, err)
	assert.Equal(t, []int{1}, conn.Nodes)

	_, err = p.Paginate(ctx, &relay.PaginateRequest[int]{First: lo.ToPtr(1), After: lo.ToPtr("!!")})
	assert.ErrorContains(t, err, "invalid after cursor")
	_, err = p.Paginate(ctx, &relay.PaginateRequest[int]{Last: lo.ToPtr(1), Before: lo.ToPtr("!!")})
	assert.ErrorContains(t, err, "invalid before cursor")
	// Padded standard base64 is not what Base64 hands out.
	_, err = p.Paginate(ctx, &relay.PaginateRequest[int]{First: lo.ToPtr(1), After: lo.ToPtr(base64.StdEncoding.EncodeToString([]byte("1")))})
	assert.ErrorContains(t, err, "invalid after cursor")
}

// failingEdges is an ApplyCursorsFunc whose edges fail to produce a cursor, or which fails outright.
func failingApply(applyErr, cursorErr error) relay.ApplyCursorsFunc[int] {
	return func(ctx context.Context, req *relay.ApplyCursorsRequest) (*relay.ApplyCursorsResponse[int], error) {
		if applyErr != nil {
			return nil, applyErr
		}
		return &relay.ApplyCursorsResponse[int]{LazyEdges: []*relay.LazyEdge[int]{{
			Node:   1,
			Cursor: func(context.Context) (string, error) { return "", cursorErr },
		}}}, nil
	}
}

func TestCursorHooksPassErrorsOn(t *testing.T) {
	gcm, err := cursor.NewGCM(make([]byte, 32))
	require.NoError(t, err)
	hooks := map[string]func(relay.ApplyCursorsFunc[int]) relay.ApplyCursorsFunc[int]{
		"Base64": cursor.Base64[int],
		"GCM":    cursor.GCM[int](gcm),
	}
	for name, h := range hooks {
		t.Run(name, func(t *testing.T) {
			_, err := relay.New(failingApply(errors.New("apply boom"), nil), relay.PrependCursorHook(h)).
				Paginate(context.Background(), &relay.PaginateRequest[int]{First: lo.ToPtr(1)})
			assert.ErrorContains(t, err, "apply boom")

			_, err = relay.New(failingApply(nil, errors.New("cursor boom")), relay.PrependCursorHook(h)).
				Paginate(context.Background(), &relay.PaginateRequest[int]{First: lo.ToPtr(1)})
			assert.ErrorContains(t, err, "cursor boom")
		})
	}
}

func TestGCMCursors(t *testing.T) {
	key := make([]byte, 32)
	key[0] = 1
	gcm, err := cursor.NewGCM(key)
	require.NoError(t, err)
	p := relay.New(cursor.NewOffsetAdapter[int](memFinder(10)), relay.PrependCursorHook(cursor.GCM[int](gcm)))
	ctx := context.Background()

	conn, err := p.Paginate(ctx, &relay.PaginateRequest[int]{First: lo.ToPtr(2)})
	require.NoError(t, err)
	end := *conn.PageInfo.EndCursor
	assert.NotContains(t, end, encodeAll(t, "1"))

	t.Run("round trip both ways", func(t *testing.T) {
		next, err := p.Paginate(ctx, &relay.PaginateRequest[int]{First: lo.ToPtr(2), After: &end})
		require.NoError(t, err)
		assert.Equal(t, []int{2, 3}, next.Nodes)

		prev, err := p.Paginate(ctx, &relay.PaginateRequest[int]{Last: lo.ToPtr(5), Before: next.PageInfo.StartCursor})
		require.NoError(t, err)
		assert.Equal(t, []int{0, 1}, prev.Nodes)
	})

	t.Run("a fresh nonce every time", func(t *testing.T) {
		again, err := p.Paginate(ctx, &relay.PaginateRequest[int]{First: lo.ToPtr(2)})
		require.NoError(t, err)
		assert.NotEqual(t, end, *again.PageInfo.EndCursor)
	})

	otherGCM, err := cursor.NewGCM(make([]byte, 32))
	require.NoError(t, err)
	foreign, err := relay.New(cursor.NewOffsetAdapter[int](memFinder(10)), relay.PrependCursorHook(cursor.GCM[int](otherGCM))).
		Paginate(ctx, &relay.PaginateRequest[int]{First: lo.ToPtr(2)})
	require.NoError(t, err)

	raw, err := base64.RawURLEncoding.DecodeString(end)
	require.NoError(t, err)
	flipped := append([]byte(nil), raw...)
	flipped[len(flipped)-1] ^= 1

	for _, c := range []struct {
		name, cursor, wantErr string
	}{
		{"tampered", base64.RawURLEncoding.EncodeToString(flipped), "could not decrypt"},
		{"made with another key", *foreign.PageInfo.EndCursor, "could not decrypt"},
		{"forged plain offset", encodeAll(t, "5"), "cipher text too short"},
		{"not base64", "%%%", "could not decode"},
		{"empty", "", "cipher text too short"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := p.Paginate(ctx, &relay.PaginateRequest[int]{First: lo.ToPtr(1), After: &c.cursor})
			assert.ErrorContains(t, err, "invalid after cursor")
			assert.ErrorContains(t, err, c.wantErr)
			_, err = p.Paginate(ctx, &relay.PaginateRequest[int]{Last: lo.ToPtr(1), Before: &c.cursor})
			assert.ErrorContains(t, err, "invalid before cursor")
		})
	}
}

func TestNewGCMKeyLength(t *testing.T) {
	for _, n := range []int{16, 24, 32} {
		_, err := cursor.NewGCM(make([]byte, n))
		assert.NoError(t, err, n)
	}
	_, err := cursor.NewGCM(make([]byte, 10))
	assert.ErrorContains(t, err, "could not create cipher")
}

// Stale cursors on both sides can leave nothing between them once before is capped
// at the end; that is an empty page, not an error.
func TestOffsetStaleCursorsLeaveAnEmptyRange(t *testing.T) {
	conn, err := relay.New(cursor.NewOffsetAdapter[int](memFinder(10))).Paginate(context.Background(), &relay.PaginateRequest[int]{
		First: lo.ToPtr(2), After: lo.ToPtr("15"), Before: lo.ToPtr("20"),
	})
	require.NoError(t, err)
	assert.Empty(t, conn.Nodes)
	assert.False(t, conn.PageInfo.HasNextPage)
	assert.False(t, conn.PageInfo.HasPreviousPage)
}
