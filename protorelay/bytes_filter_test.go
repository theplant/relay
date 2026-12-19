package protorelay_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay/filter/gormfilter"
	"github.com/theplant/relay/filter/protofilter"
	testdatav1 "github.com/theplant/relay/protorelay/testdata/gen/testdata/v1"
)

type hashRow struct {
	ID   int `gorm:"primaryKey"`
	Hash []byte
}

// protojson writes bytes as base64 text. Handed to the database as is, the text is
// compared with the raw bytes of the column and matches nothing.
func TestBytesFilterMatchesTheBytes(t *testing.T) {
	require.NoError(t, db.Exec("DROP TABLE IF EXISTS hash_rows").Error)
	require.NoError(t, db.AutoMigrate(&hashRow{}))
	t.Cleanup(func() { db.Exec("DROP TABLE IF EXISTS hash_rows") })
	require.NoError(t, db.Create(&[]hashRow{{ID: 1, Hash: []byte{0x01, 0x02}}, {ID: 2, Hash: []byte{0xff}}}).Error)

	tests := []struct {
		name string
		in   *testdatav1.PresenceFilter_HashFilter
		want []int
	}{
		{name: "eq", in: &testdatav1.PresenceFilter_HashFilter{Eq: []byte{0x01, 0x02}}, want: []int{1}},
		{name: "in", in: &testdatav1.PresenceFilter_HashFilter{In: [][]byte{{0xff}, {0x03}}}, want: []int{2}},
		{name: "not under Not", in: &testdatav1.PresenceFilter_HashFilter{Eq: []byte{0xff}}, want: []int{1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pf := &testdatav1.PresenceFilter{Hash: tt.in}
			if tt.name == "not under Not" {
				pf = &testdatav1.PresenceFilter{Not: pf}
			}
			m, err := protofilter.ToMap(pf)
			require.NoError(t, err)

			var ids []int
			require.NoError(t, db.Model(&hashRow{}).Scopes(gormfilter.Scope(m)).Order("id").Pluck("id", &ids).Error)
			assert.Equal(t, tt.want, ids)
		})
	}
}
