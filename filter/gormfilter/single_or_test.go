package gormfilter_test

import (
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/filter/gormfilter"
)

// A single-element Or must stay ANDed with its sibling conditions. GORM joins a
// one-element clause.OrConditions to the previous expression with OR, so a
// server-side scope such as CompanyID = <mine> placed next to a client Or used
// to become "company_id = <mine> OR <client condition>".
func TestSingleElementOrKeepsSiblingConditions(t *testing.T) {
	require.NoError(t, db.Migrator().DropTable(&User{}, &Company{}, &Country{}))
	require.NoError(t, db.AutoMigrate(&Country{}, &Company{}, &User{}))
	require.NoError(t, db.Create(&Country{ID: "country1", Name: "Country", Code: "C1"}).Error)
	require.NoError(t, db.Create([]*Company{
		{ID: "mine", Name: "Mine", CountryID: "country1"},
		{ID: "other", Name: "Other", CountryID: "country1"},
	}).Error)
	require.NoError(t, db.Create([]*User{
		{ID: "m1", Name: "alice", Age: 20, CompanyID: "mine"},
		{ID: "m2", Name: "bob", Age: 30, CompanyID: "mine"},
		{ID: "o1", Name: "carol", Age: 20, CompanyID: "other"},
		{ID: "o2", Name: "dave", Age: 30, CompanyID: "other"},
	}).Error)

	mine := &filter.ID{Eq: lo.ToPtr("mine")}
	ageIs20 := &UserFilter{Age: &filter.Int{Eq: lo.ToPtr(20)}}
	otherCompany := &UserFilter{CompanyID: &filter.ID{Eq: lo.ToPtr("other")}}

	tests := []struct {
		name    string
		filter  *UserFilter
		wantIDs []string
	}{
		{
			name:    "single Or next to a field",
			filter:  &UserFilter{CompanyID: mine, Or: []*UserFilter{ageIs20}},
			wantIDs: []string{"m1"},
		},
		{
			name:    "single Or reaching for other rows",
			filter:  &UserFilter{CompanyID: mine, Or: []*UserFilter{otherCompany}},
			wantIDs: []string{},
		},
		{
			name:    "nested single Or",
			filter:  &UserFilter{CompanyID: mine, Or: []*UserFilter{{Or: []*UserFilter{otherCompany}}}},
			wantIDs: []string{},
		},
		{
			name:    "single Or next to And",
			filter:  &UserFilter{And: []*UserFilter{{CompanyID: mine}}, Or: []*UserFilter{otherCompany}},
			wantIDs: []string{},
		},
		{
			name: "single Or inside a relationship filter",
			filter: &UserFilter{Company: &CompanyFilter{
				ID: mine,
				Or: []*CompanyFilter{{ID: &filter.ID{Eq: lo.ToPtr("other")}}},
			}},
			wantIDs: []string{},
		},
		{
			name:    "single Or inside Not",
			filter:  &UserFilter{CompanyID: mine, Not: &UserFilter{Or: []*UserFilter{ageIs20}}},
			wantIDs: []string{"m2"},
		},
		{
			name:    "two-element Or still works",
			filter:  &UserFilter{CompanyID: mine, Or: []*UserFilter{ageIs20, otherCompany}},
			wantIDs: []string{"m1"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var users []*User
			require.NoError(t, db.Scopes(gormfilter.Scope(tt.filter)).Order("id").Find(&users).Error)
			require.Equal(t, tt.wantIDs, lo.Map(users, func(u *User, _ int) string { return u.ID }))
		})
	}

	// An empty item is true for every row, so dropping it is not an option; it is refused.
	err := db.Scopes(gormfilter.Scope(&UserFilter{CompanyID: mine, Or: []*UserFilter{{}, otherCompany}})).Find(&[]*User{}).Error
	require.ErrorContains(t, err, "has an empty item")
}
