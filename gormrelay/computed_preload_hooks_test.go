package gormrelay

import (
	"context"
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/theplant/relay"
)

type hookAuthor struct {
	ID    int          `gorm:"primarykey"`
	Found bool         `gorm:"-"`
	Books []hookedBook `gorm:"foreignKey:AuthorID"`
}

type hookedBook struct {
	ID       int `gorm:"primarykey"`
	AuthorID int
}

func (a *hookAuthor) AfterFind(*gorm.DB) error {
	a.Found = true
	return nil
}

// With computed fields the rows were read through Rows and scanned by hand, which
// skipped the db's Preload and the model's AfterFind hook without an error.
func TestComputedKeepsPreloadAndAfterFind(t *testing.T) {
	require.NoError(t, db.Exec("DROP TABLE IF EXISTS hooked_books, hook_authors").Error)
	require.NoError(t, db.AutoMigrate(&hookAuthor{}, &hookedBook{}))
	require.NoError(t, db.Create(&hookAuthor{ID: 1}).Error)
	require.NoError(t, db.Create(&[]hookedBook{{ID: 1, AuthorID: 1}, {ID: 2, AuthorID: 1}}).Error)

	for name, adapter := range map[string]func(*gorm.DB, ...Option[*hookAuthor]) relay.ApplyCursorsFunc[*hookAuthor]{
		"keyset": NewKeysetAdapter[*hookAuthor],
		"offset": NewOffsetAdapter[*hookAuthor],
	} {
		t.Run(name, func(t *testing.T) {
			p := relay.New(
				adapter(db.Preload("Books"), WithComputed(&Computed[*hookAuthor]{
					Columns: NewComputedColumns(map[string]string{"One": "1"}),
					Scanner: NewComputedScanner[*hookAuthor],
				})),
				relay.EnsurePrimaryOrderBy[*hookAuthor](relay.Order{Field: "ID"}),
			)
			conn, err := p.Paginate(context.Background(), &relay.PaginateRequest[*hookAuthor]{First: lo.ToPtr(5)})
			require.NoError(t, err)
			require.Len(t, conn.Nodes, 1)
			assert.True(t, conn.Nodes[0].Found, "AfterFind")
			assert.Len(t, conn.Nodes[0].Books, 2, "Preload")

			// An empty page runs no callbacks against the model.
			conn, err = p.Paginate(context.Background(), &relay.PaginateRequest[*hookAuthor]{First: lo.ToPtr(5), After: conn.PageInfo.EndCursor})
			require.NoError(t, err)
			assert.Empty(t, conn.Nodes)
		})
	}
}
