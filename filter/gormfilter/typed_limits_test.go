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

// Scope takes a typed filter the way it did before: a server that builds a long In or
// a wide Or itself must not hit the client-facing complexity limits. Callers that pass
// a client's filter check it with filter.ToMap first.
func TestScopeDoesNotLimitATypedFilter(t *testing.T) {
	dry := db.Session(&gorm.Session{DryRun: true})
	ids := lo.Times(150, func(i int) string { return fmt.Sprint(i) })
	require.NoError(t, dry.Scopes(gormfilter.Scope(&LikeCodeFilter{Code: &filter.String{In: ids}})).Find(&[]*LikeCode{}).Error)

	_, err := filter.ToMap(&LikeCodeFilter{Code: &filter.String{In: ids}})
	require.ErrorContains(t, err, "exceeds limit 100")
}
