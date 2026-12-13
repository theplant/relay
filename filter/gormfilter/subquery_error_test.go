package gormfilter_test

import (
	"errors"
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/filter/gormfilter"
)

// A plugin can refuse a query from a callback, say one that checks every query for a
// tenant condition. A relationship subquery runs those callbacks too; its error must
// reach the caller, not be dropped while the subquery runs without what the plugin
// asked for.
func TestRelationshipSubqueryErrorReachesTheCaller(t *testing.T) {
	require.NoError(t, db.Migrator().DropTable(&QmPet{}, &QmOwner{}))
	require.NoError(t, db.AutoMigrate(&QmOwner{}, &QmPet{}))

	sqlDB, err := db.DB()
	require.NoError(t, err)
	guarded, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	refused := errors.New("query on qm_owners refused")
	require.NoError(t, guarded.Callback().Query().After("gorm:query").Register("test:guard", func(tx *gorm.DB) {
		if tx.Statement.Table == "qm_owners" {
			_ = tx.AddError(refused)
		}
	}))

	var pets []*QmPet
	err = guarded.Model(&QmPet{}).Scopes(gormfilter.Scope(&QmPetFilter{
		Owner: &QmOwnerFilter{Nick: &filter.String{Eq: lo.ToPtr("x")}},
	})).Find(&pets).Error
	require.ErrorIs(t, err, refused)
}
