package cursor

import (
	"database/sql"
	"database/sql/driver"
	"testing"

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
}

// An order-by field holds one value. A list or object in a cursor could only fail
// later in the database, so it is refused when the cursor is decoded.
func TestKeysetCursorRefusesListsAndObjects(t *testing.T) {
	for _, c := range []string{`{"ID":[1,2]}`, `{"ID":[]}`, `{"ID":{"a":1}}`} {
		_, err := DecodeKeysetCursor(c, []string{"ID"})
		require.ErrorContains(t, err, `key "ID" must hold a single value`, c)
	}
	m, err := DecodeKeysetCursor(`{"ID":18446744073709551615,"Name":null}`, []string{"ID", "Name"})
	require.NoError(t, err)
	require.Equal(t, uint64(18446744073709551615), m["ID"])
	require.Nil(t, m["Name"])
}

// A sql.Null* field marshals as an object, which a cursor cannot carry; its Value goes
// into the cursor instead, so paging over a nullable column of that type works.
func TestKeysetCursorStoresTheValueOfANullType(t *testing.T) {
	type node struct {
		ID int
		NS sql.NullString
	}
	for _, ns := range []sql.NullString{{String: "a", Valid: true}, {}} {
		c, err := EncodeKeysetCursor(&node{ID: 1, NS: ns}, []string{"ID", "NS"})
		require.NoError(t, err)
		m, err := DecodeKeysetCursor(c, []string{"ID", "NS"})
		require.NoError(t, err)
		if ns.Valid {
			require.Equal(t, "a", m["NS"])
		} else {
			require.Nil(t, m["NS"])
		}
	}
}

type ptrValuer struct {
	V     string
	Valid bool
}

func (p *ptrValuer) Value() (driver.Value, error) {
	if !p.Valid {
		return nil, nil
	}
	return p.V, nil
}

// A Valuer whose Value has a pointer receiver is stored by value in the node.
func TestKeysetCursorStoresThePointerReceiverValue(t *testing.T) {
	type node struct {
		ID int
		C  ptrValuer
	}
	c, err := EncodeKeysetCursor(&node{ID: 1, C: ptrValuer{V: "c", Valid: true}}, []string{"ID", "C"})
	require.NoError(t, err)
	m, err := DecodeKeysetCursor(c, []string{"ID", "C"})
	require.NoError(t, err)
	require.Equal(t, "c", m["C"])
}
