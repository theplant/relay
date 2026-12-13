package gormrelay

import (
	"context"
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/theplant/relay"
)

// FAQ_COMPUTED.md passes db.Scopes(AppendSelect(...)) to the adapter. Count replaces
// the SELECT with count(*) before the scope runs; the columns must not be added to it.
func TestAppendSelectOnTheDbKeepsTotalCount(t *testing.T) {
	resetDB(t)
	for name, adapter := range map[string]func(*gorm.DB, ...Option[*User]) relay.ApplyCursorsFunc[*User]{
		"keyset": NewKeysetAdapter[*User],
		"offset": NewOffsetAdapter[*User],
	} {
		t.Run(name, func(t *testing.T) {
			for _, base := range []*gorm.DB{db, db.Select("users.*, ? AS tag", "t")} {
				p := relay.New(
					adapter(base.Scopes(AppendSelect(clause.Column{Name: "'x'", Alias: "extra", Raw: true}))),
					relay.EnsurePrimaryOrderBy[*User](relay.Order{Field: "ID"}),
				)
				conn, err := p.Paginate(context.Background(), &relay.PaginateRequest[*User]{First: lo.ToPtr(5)})
				require.NoError(t, err)
				require.Equal(t, 100, *conn.TotalCount)
				require.Len(t, conn.Edges, 5)
			}
		})
	}
}
