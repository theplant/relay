package cursor

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// IDs above 2^53 lose precision as float64, and a cursor that rounds to a
// neighbouring ID makes paging skip or repeat rows.
func TestKeysetCursorKeepsBigIntegers(t *testing.T) {
	type node struct {
		ID    int64
		Score float64
	}
	id := int64(1)<<60 + 1
	c, err := EncodeKeysetCursor(node{ID: id, Score: 1.5}, []string{"ID", "Score"})
	require.NoError(t, err)
	m, err := DecodeKeysetCursor(c, []string{"ID", "Score"})
	require.NoError(t, err)
	require.Equal(t, id, m["ID"])
	require.Equal(t, 1.5, m["Score"])

	m, err = DecodeKeysetCursor(`{"ID":18446744073709551615,"Name":null}`, []string{"ID", "Name"})
	require.NoError(t, err)
	require.Equal(t, uint64(18446744073709551615), m["ID"])
	require.Nil(t, m["Name"])
}

func TestJSONUnmarshalKeepsFloat64Numbers(t *testing.T) {
	// The exported helper decodes numbers as encoding/json does; only cursors use json.Number.
	var m map[string]any
	require.NoError(t, JSONUnmarshal([]byte(`{"a":1}`), &m))
	assert.IsType(t, float64(0), m["a"])
}
