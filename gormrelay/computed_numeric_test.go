package gormrelay

import (
	"context"
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay"
	"github.com/theplant/relay/cursor"
)

// A NUMERIC computed column was scanned as float64, so values that differ past
// float precision collapsed to one cursor value and keyset paging lost rows.
func TestComputedNumericKeepsExactDigits(t *testing.T) {
	resetDB(t)

	p := relay.New(
		cursor.Base64(NewKeysetAdapter[*User](db.Where("id <= 3"), WithComputed(&Computed[*User]{
			Columns: NewComputedColumns(map[string]string{
				"N": "CASE WHEN users.id = 1 THEN 1.00000000000000001 WHEN users.id = 2 THEN 1.00000000000000002 ELSE 2 END",
			}),
			Scanner: NewComputedScanner[*User],
		}))),
		relay.EnsurePrimaryOrderBy[*User](relay.Order{Field: "ID"}),
	)

	for _, dir := range []relay.OrderDirection{relay.OrderDirectionDesc, relay.OrderDirectionAsc} {
		t.Run(string(dir), func(t *testing.T) {
			var ids []int
			var after *string
			for range 4 {
				conn, err := p.Paginate(context.Background(), &relay.PaginateRequest[*User]{
					First: lo.ToPtr(1), After: after,
					OrderBy: []relay.Order{{Field: "N", Direction: dir}},
				})
				require.NoError(t, err)
				if len(conn.Nodes) == 0 {
					break
				}
				ids = append(ids, conn.Nodes[0].ID)
				after = conn.PageInfo.EndCursor
			}
			want := []int{3, 2, 1}
			if dir == relay.OrderDirectionAsc {
				want = []int{1, 2, 3}
			}
			assert.Equal(t, want, ids)
		})
	}
}
