package cursor

import (
	"database/sql/driver"
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type textStatus int

func (s textStatus) MarshalText() ([]byte, error) { return []byte([]string{"draft", "active"}[s]), nil }

type upperName string

func (u upperName) MarshalJSON() ([]byte, error) {
	return []byte(`"` + strings.ToUpper(string(u)) + `"`), nil
}

// A Valuer that is not a struct marshals as a plain value, but its column holds Value().
type codeValuer int

func (c codeValuer) Value() (driver.Value, error) { return "code-" + string(rune('0'+c)), nil }

// The cursor carries what the column holds, not the field's JSON form, so the next
// page's WHERE compares like with like.
func TestKeysetCursorStoresTheColumnValue(t *testing.T) {
	type node struct {
		ID     int
		Status textStatus
		PS     *textStatus
		Name   upperName
		Code   codeValuer
		NilPS  *textStatus
	}
	active := textStatus(1)
	keys := []string{"ID", "Status", "PS", "Name", "Code", "NilPS"}
	c, err := EncodeKeysetCursor(&node{ID: 1, Status: 1, PS: &active, Name: "bob", Code: 7}, keys)
	require.NoError(t, err)
	m, err := DecodeKeysetCursor(c, keys)
	require.NoError(t, err)
	require.Equal(t, map[string]any{"ID": int64(1), "Status": int64(1), "PS": int64(1), "Name": "bob", "Code": "code-7", "NilPS": nil}, m)
}

// JSON has no NaN or Infinity; the cursor carries the spellings PostgreSQL accepts for a float.
func TestKeysetCursorEncodesNonFiniteFloats(t *testing.T) {
	type node struct {
		ID int
		F  float64
		G  float32
		P  *float64
	}
	ninf := math.Inf(-1)
	keys := []string{"ID", "F", "G", "P"}
	c, err := EncodeKeysetCursor(&node{ID: 1, F: math.NaN(), G: float32(math.Inf(1)), P: &ninf}, keys)
	require.NoError(t, err)
	m, err := DecodeKeysetCursor(c, keys)
	require.NoError(t, err)
	require.Equal(t, map[string]any{"ID": int64(1), "F": "NaN", "G": "Infinity", "P": "-Infinity"}, m)

	c, err = EncodeKeysetCursor(&node{ID: 1, F: 1.5, G: 2}, keys)
	require.NoError(t, err)
	require.Equal(t, `{"F":1.5,"G":2,"ID":1,"P":null}`, c)
}
