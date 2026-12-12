package gormfilter_test

import (
	"fmt"
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/filter/gormfilter"
)

// A typed filter passed to Scope is checked against filter.DefaultLimits, since it may
// come straight from a client. A server that builds a long In itself says so.
func TestScopeLimitsATypedFilterUnlessTold(t *testing.T) {
	dry := db.Session(&gorm.Session{DryRun: true})
	ids := lo.Times(150, func(i int) string { return fmt.Sprint(i) })
	f := &LikeCodeFilter{Code: &filter.String{In: ids}}

	err := dry.Scopes(gormfilter.Scope(f)).Find(&[]*LikeCode{}).Error
	require.ErrorContains(t, err, "exceeds limit 100")

	err = dry.Scopes(gormfilter.Scope(f, gormfilter.WithComplexityLimits(nil))).Find(&[]*LikeCode{}).Error
	require.NoError(t, err)
}
