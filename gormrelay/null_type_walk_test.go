package gormrelay

import (
	"context"
	"database/sql"
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay"
	"github.com/theplant/relay/cursor"
)

type NtRow struct {
	ID int `gorm:"primaryKey"`
	NS sql.NullString
}

// A sql.Null* field marshals as an object, so its cursor used to be refused on page 2.
func TestKeysetPagingOverASQLNullField(t *testing.T) {
	require.NoError(t, db.Migrator().DropTable(&NtRow{}))
	require.NoError(t, db.AutoMigrate(&NtRow{}))
	require.NoError(t, db.Create(&[]NtRow{
		{ID: 1, NS: sql.NullString{String: "b", Valid: true}},
		{ID: 2, NS: sql.NullString{String: "a", Valid: true}},
		{ID: 3, NS: sql.NullString{String: "c", Valid: true}},
		{ID: 4, NS: sql.NullString{String: "a", Valid: true}},
	}).Error)

	p := relay.New(cursor.Base64(NewKeysetAdapter[*NtRow](db)), relay.EnsureLimits[*NtRow](10, 100))
	orderBy := []relay.Order{{Field: "NS"}, {Field: "ID"}}
	var got []int
	var after *string
	for range 10 {
		conn, err := p.Paginate(context.Background(), &relay.PaginateRequest[*NtRow]{First: lo.ToPtr(1), After: after, OrderBy: orderBy})
		require.NoError(t, err)
		for _, e := range conn.Edges {
			got = append(got, e.Node.ID)
		}
		if !conn.PageInfo.HasNextPage {
			break
		}
		after = conn.PageInfo.EndCursor
	}
	require.Equal(t, []int{2, 4, 1, 3}, got)
}
