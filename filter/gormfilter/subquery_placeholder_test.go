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

type QmOwner struct {
	ID   int     `gorm:"primaryKey"`
	Nick *string `json:"nick"`
}

type QmPet struct {
	ID      int `gorm:"primaryKey"`
	Name    string
	OwnerID int
	Owner   *QmOwner
}

type QmOwnerFilter struct {
	Nick *filter.String
}

type QmPetFilter struct {
	Name  *filter.String
	Owner *QmOwnerFilter
}

// A raw column from a field column hook may hold a literal question mark. Written at
// the top level it stays as it is; inside a relationship subquery it must too, and
// must not be taken for a placeholder that shifts every bound value after it.
func TestRelationshipSubqueryKeepsALiteralQuestionMark(t *testing.T) {
	require.NoError(t, db.Migrator().DropTable(&QmPet{}, &QmOwner{}))
	require.NoError(t, db.AutoMigrate(&QmOwner{}, &QmPet{}))
	require.NoError(t, db.Create([]*QmOwner{{ID: 1}, {ID: 2, Nick: lo.ToPtr("x")}}).Error)
	require.NoError(t, db.Create([]*QmPet{{ID: 1, Name: "a", OwnerID: 1}, {ID: 2, Name: "b", OwnerID: 2}}).Error)

	// An owner without a nick reads as "?".
	nickOrMark := func(next gormfilter.FieldColumnFunc) gormfilter.FieldColumnFunc {
		return func(in *gormfilter.FieldColumnInput) (*gormfilter.FieldColumnOutput, error) {
			if in.FieldName == "Nick" {
				return &gormfilter.FieldColumnOutput{Column: clause.Column{Name: `COALESCE("qm_owners"."nick", '?')`, Raw: true}}, nil
			}
			return next(in)
		}
	}

	var pets []*QmPet
	err := db.Model(&QmPet{}).Scopes(gormfilter.Scope(&QmPetFilter{
		Name:  &filter.String{In: []string{"a", "b"}},
		Owner: &QmOwnerFilter{Nick: &filter.String{Eq: lo.ToPtr("?")}},
	}, gormfilter.WithFieldColumnHook(nickOrMark))).Order("id").Find(&pets).Error
	require.NoError(t, err)
	assert.Equal(t, []int{1}, lo.Map(pets, func(p *QmPet, _ int) int { return p.ID }))
}
