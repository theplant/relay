package filter_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/theplant/relay/filter"
)

// PostgreSQL rounds a time string to microseconds, while pgx truncates a time.Time it
// writes. ToMap truncates too, so Eq with the time a row was written with finds it.
func TestToMapTruncatesTimesToMicroseconds(t *testing.T) {
	type F struct{ At *filter.Time }
	at := time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.FixedZone("JST", 9*3600))
	m, err := filter.ToMap(&F{At: &filter.Time{Eq: &at, In: []time.Time{at}}})
	require.NoError(t, err)
	got := m["At"].(map[string]any)
	require.Equal(t, "2026-01-02T03:04:05.123456+09:00", got["Eq"])
	require.Equal(t, []any{"2026-01-02T03:04:05.123456+09:00"}, got["In"])
}
