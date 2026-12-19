package gormrelay

import (
	"context"
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay"
)

// An ORDER BY already on the db sorts rows ahead of the keyset order, while the
// cursor condition assumes the keyset order, so paging repeated some rows and
// never returned others. It is refused instead.
func TestKeysetRefusesCallerOrderBy(t *testing.T) {
	resetDB(t)

	p := relay.New(
		NewKeysetAdapter[*User](db.Order("name")),
		relay.EnsurePrimaryOrderBy[*User](relay.Order{Field: "ID"}),
		relay.EnsureLimits[*User](10, 10),
	)
	_, err := p.Paginate(context.Background(), &relay.PaginateRequest[*User]{
		First:   lo.ToPtr(10),
		OrderBy: []relay.Order{{Field: "Age"}},
	})
	require.ErrorContains(t, err, "ORDER BY")
}
