package gormrelay

import (
	"context"
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/theplant/relay"
)

// An OFFSET already on the db survived into every query: each keyset page silently
// skipped its first rows, and TotalCount came back 0 (the single COUNT row was
// offset away), which made the whole connection empty. It is refused instead.
func TestRefusesCallerOffset(t *testing.T) {
	resetDB(t)

	for name, adapter := range map[string]func(*gorm.DB, ...Option[*User]) relay.ApplyCursorsFunc[*User]{
		"keyset": NewKeysetAdapter[*User],
		"offset": NewOffsetAdapter[*User],
	} {
		t.Run(name, func(t *testing.T) {
			// A scope runs only when the query does, so its OFFSET is not on the db yet
			// when the finder starts; it must be refused all the same.
			for _, callerDB := range []*gorm.DB{
				db.Offset(5),
				db.Scopes(func(tx *gorm.DB) *gorm.DB { return tx.Offset(5) }),
			} {
				p := relay.New(
					adapter(callerDB),
					relay.EnsurePrimaryOrderBy[*User](relay.Order{Field: "ID"}),
				)
				for _, ctx := range []context.Context{
					context.Background(),
					relay.WithSkip(context.Background(), relay.Skip{TotalCount: true}),
				} {
					for _, req := range []*relay.PaginateRequest[*User]{
						{First: lo.ToPtr(10)},
						{First: lo.ToPtr(3), After: lo.ToPtr(firstCursor(t, adapter))},
					} {
						_, err := p.Paginate(ctx, req)
						require.ErrorContains(t, err, "OFFSET")
					}
				}
			}
		})
	}
}

// firstCursor is the end cursor of a first page read without any OFFSET.
func firstCursor(t *testing.T, adapter func(*gorm.DB, ...Option[*User]) relay.ApplyCursorsFunc[*User]) string {
	conn, err := relay.New(adapter(db), relay.EnsurePrimaryOrderBy[*User](relay.Order{Field: "ID"})).
		Paginate(context.Background(), &relay.PaginateRequest[*User]{First: lo.ToPtr(3)})
	require.NoError(t, err)
	return *conn.PageInfo.EndCursor
}
