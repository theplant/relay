package gormfilter_test

import (
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/filter/gormfilter"
)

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
