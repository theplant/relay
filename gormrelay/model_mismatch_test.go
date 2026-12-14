package gormrelay

import (
	"context"
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay"
)

type mismatchA struct{ ID int }
type mismatchB struct{ ID int }

// db.Model naming a different type than T is a caller bug; it surfaces as an
// error instead of a failed type assertion.
func TestModelMismatchReturnsError(t *testing.T) {
	require.NoError(t, db.Exec("DROP TABLE IF EXISTS mismatch_bs").Error)
	require.NoError(t, db.AutoMigrate(&mismatchB{}))
	require.NoError(t, db.Create(&mismatchB{ID: 1}).Error)

	for name, apply := range map[string]relay.ApplyCursorsFunc[*mismatchA]{
		"keyset": NewKeysetAdapter[*mismatchA](db.Model(&mismatchB{})),
		"offset": NewOffsetAdapter[*mismatchA](db.Model(&mismatchB{})),
	} {
		t.Run(name, func(t *testing.T) {
			p := relay.New(apply, relay.EnsurePrimaryOrderBy[*mismatchA](relay.Order{Field: "ID"}))
			_, err := p.Paginate(context.Background(), &relay.PaginateRequest[*mismatchA]{First: lo.ToPtr(1)})
			require.ErrorContains(t, err, "does not match")
		})
	}
}
