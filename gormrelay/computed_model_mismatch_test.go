package gormrelay

import (
	"context"
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/theplant/relay"
)

// With computed fields, a db.Model whose type is not T (here *User for T = User)
// panicked in Transform's type assertion. It is an error, as without computed fields.
func TestComputedModelMismatchReturnsError(t *testing.T) {
	resetDB(t)

	for name, adapter := range map[string]func(*gorm.DB, ...Option[User]) relay.ApplyCursorsFunc[User]{
		"keyset": NewKeysetAdapter[User],
		"offset": NewOffsetAdapter[User],
	} {
		t.Run(name, func(t *testing.T) {
			p := relay.New(
				adapter(db.Model(&User{}), WithComputed(&Computed[User]{
					Columns: NewComputedColumns(map[string]string{"One": "1"}),
					Scanner: NewComputedScanner[User],
				})),
				relay.EnsurePrimaryOrderBy[User](relay.Order{Field: "ID"}),
			)
			require.NotPanics(t, func() {
				_, err := p.Paginate(context.Background(), &relay.PaginateRequest[User]{First: lo.ToPtr(5)})
				require.ErrorContains(t, err, "does not match")
			})
		})
	}
}
