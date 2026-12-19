package cursor_test

import (
	"database/sql/driver"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay/cursor"
)

type failingValuer struct{ X int }

func (failingValuer) Value() (driver.Value, error) { return nil, errors.New("valuer boom") }

func TestDecodeKeysetCursorRefusals(t *testing.T) {
	keys := []string{"ID"}
	for _, c := range []struct {
		cursor, wantErr string
	}{
		{`{"ID":1,"Name":"a"}`, "has 2 keys, but 1 keys are expected"},
		{`{}`, "has 0 keys"},
		{`null`, "has 0 keys"},
		{`[1]`, "failed to parse cursor"},
		{`{"ID":[1]}`, "must hold a single value"},
		{`{"ID":{"a":1}}`, "must hold a single value"},
	} {
		_, err := cursor.DecodeKeysetCursor(c.cursor, keys)
		assert.ErrorContains(t, err, c.wantErr, c.cursor)
	}
}

func TestDecodeKeysetCursorNumbers(t *testing.T) {
	m, err := cursor.DecodeKeysetCursor(`{"A":-3,"B":2.5,"C":1e400,"D":"s","E":true}`, []string{"A", "B", "C", "D", "E"})
	// 1e400 is not a float64; refusing it beats a silent +Inf.
	require.ErrorContains(t, err, `invalid number for key "C"`)
	assert.Nil(t, m)

	m, err = cursor.DecodeKeysetCursor(`{"A":-3,"B":2.5,"D":"s","E":true}`, []string{"A", "B", "D", "E"})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"A": int64(-3), "B": 2.5, "D": "s", "E": true}, m)
}

func TestEncodeKeysetCursorValuerError(t *testing.T) {
	type node struct {
		ID int
		V  failingValuer
	}
	_, err := cursor.EncodeKeysetCursor(node{ID: 1}, []string{"ID", "V"})
	assert.ErrorContains(t, err, `failed to get the value of key "V"`)
	assert.ErrorContains(t, err, "valuer boom")
}
