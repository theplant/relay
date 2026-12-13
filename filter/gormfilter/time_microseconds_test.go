package gormfilter_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/filter/gormfilter"
)

type TimeRow struct {
	ID int `gorm:"primaryKey"`
	At time.Time
}

type TimeRowFilter struct {
	At *filter.Time
}

// pgx truncates the sub-microsecond part of a time it writes; a filter must find the
// row with the same time.Time, as db.Where("at = ?", at) does.
func TestScopeFindsRowWrittenWithSameTime(t *testing.T) {
	require.NoError(t, db.Migrator().DropTable(&TimeRow{}))
	require.NoError(t, db.AutoMigrate(&TimeRow{}))
	t.Cleanup(func() { _ = db.Migrator().DropTable(&TimeRow{}) })
	at := time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.FixedZone("JST", 9*3600))
	require.NoError(t, db.Create(&TimeRow{ID: 1, At: at}).Error)

	var direct []int
	require.NoError(t, db.Model(&TimeRow{}).Where("at = ?", at).Pluck("id", &direct).Error)
	require.Equal(t, []int{1}, direct)

	for name, tc := range map[string]struct {
		f    *filter.Time
		want []int
	}{
		"Eq":    {&filter.Time{Eq: &at}, []int{1}},
		"Lte":   {&filter.Time{Lte: &at}, []int{1}},
		"In":    {&filter.Time{In: []time.Time{at}}, []int{1}},
		"Neq":   {&filter.Time{Neq: &at}, []int{}},
		"NotIn": {&filter.Time{NotIn: []time.Time{at}}, []int{}},
		"Gt":    {&filter.Time{Gt: &at}, []int{}},
	} {
		t.Run(name, func(t *testing.T) {
			var got []int
			require.NoError(t, db.Model(&TimeRow{}).Scopes(gormfilter.Scope(&TimeRowFilter{At: tc.f})).Pluck("id", &got).Error)
			require.Equal(t, tc.want, got)
		})
	}
}
