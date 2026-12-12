package gormfilter_test

import (
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/filter/gormfilter"
)

type NsOwner struct {
	ID     string `gorm:"primaryKey"`
	TeamID *string
	Team   *NsTeam `gorm:"foreignKey:TeamID"`
	Badge  *NsBadge
}

type NsTeam struct {
	ID   string `gorm:"primaryKey"`
	Name string
}

type NsBadge struct {
	ID        string `gorm:"primaryKey"`
	NsOwnerID *string
	Label     string
}

type NsOwnerFilter struct {
	Not   *NsOwnerFilter
	Team  *NsTeamFilter
	Badge *NsBadgeFilter
}

type NsTeamFilter struct{ Name *filter.String }

type NsBadgeFilter struct{ Label *filter.String }

// A relationship filter is true or false, never unknown: a NULL key on either
// side of the IN must not change what a Not around it selects.
func TestRelationshipFilterIgnoresNullKeys(t *testing.T) {
	require.NoError(t, db.Migrator().DropTable(&NsBadge{}, &NsOwner{}, &NsTeam{}))
	require.NoError(t, db.AutoMigrate(&NsTeam{}, &NsOwner{}, &NsBadge{}))
	require.NoError(t, db.Create(&NsTeam{ID: "red", Name: "red"}).Error)
	require.NoError(t, db.Create([]*NsOwner{{ID: "in-red", TeamID: lo.ToPtr("red")}, {ID: "no-team"}}).Error)
	require.NoError(t, db.Create([]*NsBadge{
		{ID: "b1", NsOwnerID: lo.ToPtr("in-red"), Label: "gold"},
		{ID: "b2", NsOwnerID: nil, Label: "gold"}, // belongs to nobody
	}).Error)

	ids := func(f *NsOwnerFilter) []string {
		var got []string
		require.NoError(t, db.Model(&NsOwner{}).Scopes(gormfilter.Scope(f)).Order("id").Pluck("id", &got).Error)
		return got
	}
	gold := &NsOwnerFilter{Badge: &NsBadgeFilter{Label: &filter.String{Eq: lo.ToPtr("gold")}}}
	red := &NsOwnerFilter{Team: &NsTeamFilter{Name: &filter.String{Eq: lo.ToPtr("red")}}}

	require.Equal(t, []string{"in-red"}, ids(gold))
	// The badge with a NULL owner used to empty this result: x NOT IN (..., NULL) is never true.
	require.Equal(t, []string{"no-team"}, ids(&NsOwnerFilter{Not: gold}))
	require.Equal(t, []string{"in-red"}, ids(red))
	// An owner without a team is not in the red team; a NULL foreign key used to drop it.
	require.Equal(t, []string{"no-team"}, ids(&NsOwnerFilter{Not: red}))
}
