package gormfilter_test

import (
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/filter/gormfilter"
)

type TableOrg struct {
	ID   string `gorm:"primaryKey"`
	Name string
}

type TableItem struct {
	ID    string `gorm:"primaryKey"`
	Code  string
	OrgID *string
	Org   *TableOrg `gorm:"foreignKey:OrgID"`
}

type TableItemFilter struct {
	Code *filter.String
	Org  *struct{ Name *filter.String }
}

// A query that reads the model from another table, or under an alias, through
// db.Table must have its filter columns qualified with that name, as GORM does
// for everything else in the statement.
func TestScopeFollowsTableOfTheQuery(t *testing.T) {
	require.NoError(t, db.Exec("DROP TABLE IF EXISTS table_items, table_items_archive, table_orgs").Error)
	require.NoError(t, db.AutoMigrate(&TableOrg{}, &TableItem{}))
	require.NoError(t, db.Exec("CREATE TABLE table_items_archive (LIKE table_items INCLUDING ALL)").Error)
	require.NoError(t, db.Create(&TableOrg{ID: "o1", Name: "acme"}).Error)
	require.NoError(t, db.Create(&TableItem{ID: "live", Code: "x", OrgID: lo.ToPtr("o1")}).Error)
	require.NoError(t, db.Table("table_items_archive").Create(&TableItem{ID: "old", Code: "x", OrgID: lo.ToPtr("o1")}).Error)

	byCode := &TableItemFilter{Code: &filter.String{Eq: lo.ToPtr("x")}}
	byOrg := &TableItemFilter{Org: &struct{ Name *filter.String }{Name: &filter.String{Eq: lo.ToPtr("acme")}}}
	for _, tc := range []struct {
		name  string
		table string
		f     *TableItemFilter
	}{
		{"other table, field", "table_items_archive", byCode},
		{"other table, relationship", "table_items_archive", byOrg},
		{"alias, field", "table_items_archive AS a", byCode},
		{"alias, relationship", "table_items_archive AS a", byOrg},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []*TableItem
			err := db.Table(tc.table).Scopes(gormfilter.Scope(tc.f)).Find(&got).Error
			require.NoError(t, err)
			assert.Equal(t, []string{"old"}, lo.Map(got, func(it *TableItem, _ int) string { return it.ID }))
		})
	}
}
