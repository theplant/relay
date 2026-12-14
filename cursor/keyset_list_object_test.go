package cursor

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// An order-by field holds one value. A list or object in a cursor could only fail
// later in the database, so it is refused when the cursor is decoded.
func TestKeysetCursorRefusesListsAndObjects(t *testing.T) {
	for _, c := range []string{`{"ID":[1,2]}`, `{"ID":[]}`, `{"ID":{"a":1}}`} {
		_, err := DecodeKeysetCursor(c, []string{"ID"})
		require.ErrorContains(t, err, `key "ID" must hold a single value`, c)
	}
	m, err := DecodeKeysetCursor(`{"ID":1,"Name":null}`, []string{"ID", "Name"})
	require.NoError(t, err)
	require.Nil(t, m["Name"])
}
