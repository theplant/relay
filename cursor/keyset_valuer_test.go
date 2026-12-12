package cursor

import (
	"database/sql"
	"database/sql/driver"
	"testing"

	"github.com/stretchr/testify/require"
)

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
