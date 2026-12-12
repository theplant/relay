package gormfilter_test

import (
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/filter/gormfilter"
)

// The parts of a Not are one AND group. GORM's clause.Not joins an Or group to
// its neighbours with OR, which turned NOT (a AND (c OR d)) into NOT (a OR (c OR d)).
func TestNotKeepsAnOrGroupANDed(t *testing.T) {
	f := &FzItemFilter{Not: &FzItemFilter{
		And: []*FzItemFilter{{A: &filter.Int{Gte: lo.ToPtr(1)}}, {A: &filter.Int{Lte: lo.ToPtr(3)}}},
		Or:  []*FzItemFilter{{B: &filter.String{Eq: lo.ToPtr("a")}}, {B: &filter.String{Eq: lo.ToPtr("b")}}},
	}}
	stmt := db.Session(&gorm.Session{DryRun: true}).Model(&FzItem{}).Scopes(gormfilter.Scope(f)).Find(&[]*FzItem{}).Statement
	require.Contains(t, stmt.SQL.String(), `WHERE NOT (("fz_items"."a" >= $1 AND "fz_items"."a" <= $2) AND ("fz_items"."b" = $3 OR "fz_items"."b" = $4))`)
}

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

type CkTenantOrg struct {
	TenantID string `gorm:"primaryKey"`
	ID       string `gorm:"primaryKey"`
	Name     string
}

type CkDoc struct {
	ID       string `gorm:"primaryKey"`
	TenantID string
	OrgID    string
	Org      *CkTenantOrg `gorm:"foreignKey:TenantID,OrgID;references:TenantID,ID"`
}

type CkDocFilter struct{ Org *CkOrgFilter }

type CkOrgFilter struct{ Name *filter.String }

// The subquery matches on one column. For a relationship joined on several it
// would pair a row with related rows that only share the first column.
func TestRelationshipFilterRefusesCompositeKeys(t *testing.T) {
	f := &CkDocFilter{Org: &CkOrgFilter{Name: &filter.String{Eq: lo.ToPtr("x")}}}
	err := db.Session(&gorm.Session{DryRun: true}).Model(&CkDoc{}).Scopes(gormfilter.Scope(f)).Find(&[]*CkDoc{}).Error
	require.ErrorContains(t, err, `relationship "Org" joins on 2 columns`)
}
