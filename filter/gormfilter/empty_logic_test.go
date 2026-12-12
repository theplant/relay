package gormfilter_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/filter/gormfilter"
)

// The last gate: a Map that reaches Scope with an Or, an And item or a Not that builds
// no condition is refused instead of being skipped, which used to match every row.
func TestScopeRefusesLogicThatBuildsNoCondition(t *testing.T) {
	dry := db.Session(&gorm.Session{DryRun: true})
	for name, m := range map[string]filter.Map{
		"empty Or":          {"Or": []any{}},
		"empty Or item":     {"Or": []any{map[string]any{}}},
		"empty And item":    {"And": []any{map[string]any{}}},
		"empty Not":         {"Not": map[string]any{}},
		"Not over empty Or": {"Not": map[string]any{"Or": []any{map[string]any{}}}},
	} {
		err := dry.Scopes(gormfilter.Scope(m)).Find(&[]*LikeCode{}).Error
		require.Error(t, err, name)
	}
}
