package gormfilter_test

import (
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/filter/gormfilter"
)

// A column hook that returns no column without an error is refused with an
// error instead of panicking inside the query.
func TestFieldColumnHookWithoutColumnIsRefused(t *testing.T) {
	for name, out := range map[string]*gormfilter.FieldColumnOutput{
		"nil output": nil,
		"nil column": {},
	} {
		t.Run(name, func(t *testing.T) {
			hook := func(next gormfilter.FieldColumnFunc) gormfilter.FieldColumnFunc {
				return func(*gormfilter.FieldColumnInput) (*gormfilter.FieldColumnOutput, error) { return out, nil }
			}
			var err error
			require.NotPanics(t, func() {
				err = db.Session(&gorm.Session{DryRun: true}).Scopes(gormfilter.Scope(
					&LikeCodeFilter{Code: &filter.String{Eq: lo.ToPtr("x")}},
					gormfilter.WithFieldColumnHook(hook),
				)).Find(&[]*LikeCode{}).Error
			})
			assert.ErrorContains(t, err, `no column for field "Code"`)
		})
	}
}
