package gormfilter_test

import (
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/filter/gormfilter"
)

// The parts of a Not are one AND group. GORM's clause.Not joins an Or group to
// its neighbours with OR, which turned NOT (a AND (b OR c)) into NOT (a OR (b OR c)).
func TestNotKeepsAnOrGroupANDed(t *testing.T) {
	require.NoError(t, db.Migrator().DropTable(&User{}, &Company{}, &Country{}))
	require.NoError(t, db.AutoMigrate(&Country{}, &Company{}, &User{}))
	require.NoError(t, db.Create(&Country{ID: "country1", Name: "Country", Code: "C1"}).Error)
	require.NoError(t, db.Create(&Company{ID: "c1", Name: "C1", CountryID: "country1"}).Error)
	require.NoError(t, db.Create([]*User{
		{ID: "u1", Name: "alice", Age: 20, CompanyID: "c1"},
		{ID: "u2", Name: "bob", Age: 30, CompanyID: "c1"},
		{ID: "u3", Name: "carol", Age: 20, CompanyID: "c1"},
		{ID: "u4", Name: "dave", Age: 30, CompanyID: "c1"},
	}).Error)

	// NOT (age >= 25 AND age <= 40 AND (name = alice OR name = bob)) leaves out bob only.
	f := &UserFilter{Not: &UserFilter{
		And: []*UserFilter{{Age: &filter.Int{Gte: lo.ToPtr(25)}}, {Age: &filter.Int{Lte: lo.ToPtr(40)}}},
		Or:  []*UserFilter{{Name: &filter.String{Eq: lo.ToPtr("alice")}}, {Name: &filter.String{Eq: lo.ToPtr("bob")}}},
	}}
	var got []string
	require.NoError(t, db.Model(&User{}).Scopes(gormfilter.Scope(f)).Order("id").Pluck("id", &got).Error)
	require.Equal(t, []string{"u1", "u3", "u4"}, got)
}
