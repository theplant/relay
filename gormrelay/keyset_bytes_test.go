package gormrelay

import (
	"context"
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay"
)

type BinRow struct {
	ID  int `gorm:"primaryKey"`
	Bin []byte
}

// The cursor holds a []byte key as base64 text; the condition has to compare the
// bytea column with the bytes, not with the bytes of that text.
func TestKeysetPagesOverBytesKey(t *testing.T) {
	require.NoError(t, db.Exec("DROP TABLE IF EXISTS bin_rows").Error)
	require.NoError(t, db.AutoMigrate(&BinRow{}))
	for i, b := range [][]byte{{0xff}, {0x00, 0x01}, {0x7a}, {0x10}, {0x00}, {0xab, 0xcd}, {0x10}} {
		require.NoError(t, db.Create(&BinRow{ID: i + 1, Bin: b}).Error)
	}
	p := relay.New(NewKeysetAdapter[*BinRow](db), relay.EnsureLimits[*BinRow](10, 100))
	for _, d := range []relay.OrderDirection{relay.OrderDirectionAsc, relay.OrderDirectionDesc} {
		var want []int
		require.NoError(t, db.Model(&BinRow{}).Order("bin "+string(d)).Order("id").Pluck("id", &want).Error)
		var got []int
		var after *string
		for {
			conn, err := p.Paginate(context.Background(), &relay.PaginateRequest[*BinRow]{
				First: lo.ToPtr(2), After: after,
				OrderBy: []relay.Order{{Field: "Bin", Direction: d}, {Field: "ID", Direction: relay.OrderDirectionAsc}},
			})
			require.NoError(t, err)
			got = append(got, lo.Map(conn.Nodes, func(r *BinRow, _ int) int { return r.ID })...)
			if !conn.PageInfo.HasNextPage || len(got) > len(want) {
				break
			}
			after = conn.PageInfo.EndCursor
		}
		require.Equal(t, want, got, d)
	}

	_, err := p.Paginate(context.Background(), &relay.PaginateRequest[*BinRow]{
		First: lo.ToPtr(2), After: lo.ToPtr(`{"Bin":"not base64!","ID":1}`),
		OrderBy: []relay.Order{{Field: "Bin"}, {Field: "ID"}},
	})
	require.ErrorContains(t, err, `invalid cursor: key "Bin"`)
}
