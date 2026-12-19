package gormfilter_test

import (
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/filter/gormfilter"
)

// A typed filter passed to Scope is checked against filter.DefaultLimits, since it may
// come straight from a client. A server that builds a wide Or itself says so.
func TestScopeLimitsATypedFilterUnlessTold(t *testing.T) {
	dry := db.Session(&gorm.Session{DryRun: true})
	f := &UserFilter{}
	for _, n := range []string{"a", "b", "c", "d"} {
		f.Or = append(f.Or, &UserFilter{Name: &filter.String{Eq: lo.ToPtr(n)}})
	}

	err := dry.Scopes(gormfilter.Scope(f)).Find(&[]*User{}).Error
	require.ErrorContains(t, err, "filter Or branches 4 exceeds limit 3")

	err = dry.Scopes(gormfilter.Scope(f, gormfilter.WithComplexityLimits(nil))).Find(&[]*User{}).Error
	require.NoError(t, err)
}
