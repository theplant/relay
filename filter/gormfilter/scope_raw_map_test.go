package gormfilter_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/filter/gormfilter"
)

// A plain map may be decoded straight from a client and name any column, such
// as one the API never returns, so Scope refuses it. A filter.Map says the
// server built the keys.
func TestScopeRefusesPlainMap(t *testing.T) {
	dryRun := func(f any) error {
		return db.Session(&gorm.Session{DryRun: true}).Model(&User{}).Scopes(gormfilter.Scope(f)).Find(&[]*User{}).Error
	}
	clientMap := map[string]any{"Description": map[string]any{"StartsWith": "a"}}

	require.ErrorContains(t, dryRun(clientMap), "plain map[string]any filter refused")
	require.NoError(t, dryRun(filter.Map(clientMap)))

	m, err := filter.ToMap(&UserFilter{Name: &filter.String{Eq: new(string)}})
	require.NoError(t, err)
	require.NoError(t, dryRun(m))
}
