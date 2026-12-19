package gormrelay

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"
)

// A panic while scanning (here from a split column factory) must not leave the
// rows open: the connection would stay checked out of the pool for good.
func TestScanClosesRowsWhenScanningPanics(t *testing.T) {
	sqlDB, err := db.DB()
	require.NoError(t, err)
	require.Equal(t, 0, sqlDB.Stats().InUse)

	splitColumns := map[string]func(columnType *sql.ColumnType) any{
		"_x_": func(*sql.ColumnType) any { panic("factory failed") },
	}
	var dest []map[string]any
	var split []map[string]any
	require.PanicsWithValue(t, "factory failed", func() {
		Scan(db.Raw("SELECT 1 AS id, 2 AS _x_"), &dest, WithSplitter(splitColumns, &split))
	})
	require.Equal(t, 0, sqlDB.Stats().InUse)
}
