package gormfilter_test

import (
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm/clause"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/filter/gormfilter"
)

// A field column hook may compute a column with a GORM subquery (a *gorm.DB var).
// Inside a relationship filter its values must still line up with its placeholders:
// a nested *gorm.DB writes its own placeholders, so the values after it must not move.
func TestRelationshipSubqueryKeepsANestedSubqueryBound(t *testing.T) {
	require.NoError(t, db.Migrator().DropTable(&QmPet{}, &QmOwner{}))
	require.NoError(t, db.AutoMigrate(&QmOwner{}, &QmPet{}))
	require.NoError(t, db.Create([]*QmOwner{{ID: 1}, {ID: 2, Nick: lo.ToPtr("x")}}).Error)
	require.NoError(t, db.Create([]*QmPet{{ID: 1, Name: "a", OwnerID: 1}, {ID: 2, Name: "b", OwnerID: 2}}).Error)

	// An owner without a nick reads as "zz", the default taken from a subquery.
	hook := func(next gormfilter.FieldColumnFunc) gormfilter.FieldColumnFunc {
		return func(in *gormfilter.FieldColumnInput) (*gormfilter.FieldColumnOutput, error) {
			if in.FieldName == "Nick" {
				return &gormfilter.FieldColumnOutput{Column: clause.Expr{
					SQL:  `COALESCE("qm_owners"."nick", (?))`,
					Vars: []any{db.Raw("SELECT CAST(? AS text)", "zz")},
				}}, nil
			}
			return next(in)
		}
	}

	t.Run("top level (control)", func(t *testing.T) {
		var owners []*QmOwner
		err := db.Model(&QmOwner{}).Scopes(gormfilter.Scope(&QmOwnerFilter{
			Nick: &filter.String{Eq: lo.ToPtr("zz")},
		}, gormfilter.WithFieldColumnHook(hook))).Order("id").Find(&owners).Error
		require.NoError(t, err)
		assert.Equal(t, []int{1}, lo.Map(owners, func(o *QmOwner, _ int) int { return o.ID }))
	})

	t.Run("inside relationship subquery", func(t *testing.T) {
		var pets []*QmPet
		err := db.Model(&QmPet{}).Scopes(gormfilter.Scope(&QmPetFilter{
			Name:  &filter.String{In: []string{"a", "b"}},
			Owner: &QmOwnerFilter{Nick: &filter.String{Eq: lo.ToPtr("zz")}},
		}, gormfilter.WithFieldColumnHook(hook))).Order("id").Find(&pets).Error
		require.NoError(t, err)
		assert.Equal(t, []int{1}, lo.Map(pets, func(p *QmPet, _ int) int { return p.ID }))
	})
}
