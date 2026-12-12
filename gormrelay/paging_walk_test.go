package gormrelay

import (
	"context"
	"fmt"
	"math/rand"
	"testing"
	"time"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm/logger"

	"github.com/theplant/relay"
	"github.com/theplant/relay/cursor"
)

type WkRow struct {
	ID  int `gorm:"primaryKey"`
	A   *int
	B   string `gorm:"not null"`
	C   *string
	T   time.Time
	F   float64
	Big int64
}

// Pages every way a client can (forward, backward, and a window between two
// cursors) over random orderings, and compares the rows with one plain ordered
// query. The data has NULLs in two order-by columns: a keyset condition built from
// < and > alone never matches a NULL row, so those rows used to vanish from every
// page after the first.
func TestPagingMatchesOneOrderedQuery(t *testing.T) {
	old := db.Logger
	db.Logger = logger.Discard
	defer func() { db.Logger = old }()
	require.NoError(t, db.Exec("DROP TABLE IF EXISTS wk_rows").Error)
	require.NoError(t, db.AutoMigrate(&WkRow{}))
	rnd := rand.New(rand.NewSource(7))
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var rows []*WkRow
	for i := 1; i <= 60; i++ {
		r := &WkRow{ID: i, B: []string{"x", "y", "Z", "a b", "é"}[rnd.Intn(5)], T: base.Add(time.Duration(rnd.Intn(5)) * time.Microsecond * 1001), F: float64(rnd.Intn(4)) / 3, Big: 9007199254740993 + int64(rnd.Intn(3))}
		r.A = lo.ToPtr(rnd.Intn(4))
		r.C = lo.ToPtr([]string{"p", "q", "50%", "_"}[rnd.Intn(4)])
		if rnd.Intn(4) == 0 {
			r.A = nil
		}
		if rnd.Intn(4) == 0 {
			r.C = nil
		}
		rows = append(rows, r)
	}
	require.NoError(t, db.Create(rows).Error)

	fields := []string{"A", "B", "C", "T", "F", "Big"}
	cols := map[string]string{"A": "a", "B": "b", "C": "c", "T": "t", "F": "f", "Big": "big", "ID": "id"}
	for iter := 0; iter < 40; iter++ {
		var orderBy []relay.Order
		rnd.Shuffle(len(fields), func(i, j int) { fields[i], fields[j] = fields[j], fields[i] })
		for _, f := range fields[:rnd.Intn(4)] {
			orderBy = append(orderBy, relay.Order{Field: f, Direction: lo.Ternary(rnd.Intn(2) == 0, relay.OrderDirectionAsc, relay.OrderDirectionDesc)})
		}
		orderBy = append(orderBy, relay.Order{Field: "ID", Direction: lo.Ternary(rnd.Intn(2) == 0, relay.OrderDirectionAsc, relay.OrderDirectionDesc)})
		k := 1 + rnd.Intn(7)
		var want []int
		q := db.Model(&WkRow{})
		for _, o := range orderBy {
			q = q.Order(cols[o.Field] + " " + string(o.Direction))
		}
		require.NoError(t, q.Pluck("id", &want).Error)

		for _, mode := range []string{"keyset", "offset"} {
			var apply relay.ApplyCursorsFunc[*WkRow]
			if mode == "keyset" {
				apply = NewKeysetAdapter[*WkRow](db.Where("b <> ?", ""))
			} else {
				apply = NewOffsetAdapter[*WkRow](db)
			}
			p := relay.New(cursor.Base64(apply), relay.EnsureLimits[*WkRow](10, 100))
			// forward
			var got []int
			var after *string
			for n := 0; n < 200; n++ {
				conn, err := p.Paginate(context.Background(), &relay.PaginateRequest[*WkRow]{First: &k, After: after, OrderBy: orderBy})
				require.NoError(t, err, "%v", orderBy)
				for _, e := range conn.Edges {
					got = append(got, e.Node.ID)
				}
				require.Equal(t, 60, *conn.TotalCount)
				if !conn.PageInfo.HasNextPage {
					break
				}
				after = conn.PageInfo.EndCursor
			}
			require.Equal(t, want, got, "forward %s, page size %d, order %v", mode, k, orderBy)
			// backward
			got = nil
			var before *string
			for n := 0; n < 200; n++ {
				conn, err := p.Paginate(context.Background(), &relay.PaginateRequest[*WkRow]{Last: &k, Before: before, OrderBy: orderBy})
				require.NoError(t, err, "%v", orderBy)
				var page []int
				for _, e := range conn.Edges {
					page = append(page, e.Node.ID)
				}
				got = append(page, got...)
				if !conn.PageInfo.HasPreviousPage {
					break
				}
				before = conn.PageInfo.StartCursor
			}
			require.Equal(t, want, got, "backward %s, page size %d, order %v", mode, k, orderBy)
			// window: after + before together
			all, err := p.Paginate(context.Background(), &relay.PaginateRequest[*WkRow]{First: lo.ToPtr(100), OrderBy: orderBy})
			require.NoError(t, err)
			i := rnd.Intn(58)
			j := i + 1 + rnd.Intn(59-i)
			win := want[i+1 : j]
			for _, fromEnd := range []bool{false, true} {
				for _, skipTotal := range []bool{false, true} {
					req := &relay.PaginateRequest[*WkRow]{After: &all.Edges[i].Cursor, Before: &all.Edges[j].Cursor, OrderBy: orderBy}
					exp := win
					if fromEnd {
						req.Last = &k
						if len(exp) > k {
							exp = exp[len(exp)-k:]
						}
					} else {
						req.First = &k
						if len(exp) > k {
							exp = exp[:k]
						}
					}
					ctx := context.Background()
					if skipTotal {
						ctx = relay.WithSkip(ctx, relay.Skip{TotalCount: true})
					}
					conn, err := p.Paginate(ctx, req)
					require.NoError(t, err)
					var g []int
					for _, e := range conn.Edges {
						g = append(g, e.Node.ID)
					}
					require.Equal(t, fmt.Sprint(exp), fmt.Sprint(g), "window %s, from end %v, page size %d, order %v", mode, fromEnd, k, orderBy)
				}
			}
		}
	}
}
