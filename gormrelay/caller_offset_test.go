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
			p := relay.New(
				adapter(db.Offset(5)),
				relay.EnsurePrimaryOrderBy[*User](relay.Order{Field: "ID"}),
			)
			for _, ctx := range []context.Context{
				context.Background(),
				relay.WithSkip(context.Background(), relay.Skip{TotalCount: true}),
			} {
				_, err := p.Paginate(ctx, &relay.PaginateRequest[*User]{First: lo.ToPtr(10)})
				require.ErrorContains(t, err, "OFFSET")
			}
		})
	}
}
