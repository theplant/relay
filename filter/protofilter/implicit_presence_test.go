package protofilter_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay/filter/protofilter"
	testdatav1 "github.com/theplant/relay/protorelay/testdata/gen/testdata/v1"
)

// An operator without optional cannot tell "unset" from its zero value. ToMap must
// read it as unset, as proto3 does, not add "= ”" or "> 0" to the query.
func TestToMapLeavesOutUnsetImplicitOperators(t *testing.T) {
	tests := []struct {
		name string
		in   *testdatav1.PresenceFilter
		want map[string]any
	}{
		{
			name: "string operator left at its zero value",
			in: &testdatav1.PresenceFilter{Name: &testdatav1.PresenceFilter_NameFilter{
				Contains: "x",
			}},
			want: map[string]any{"Name": map[string]any{"Contains": "x"}},
		},
		{
			name: "int operator left at its zero value",
			in: &testdatav1.PresenceFilter{Score: &testdatav1.PresenceFilter_ScoreFilter{
				Lt: 10,
			}},
			want: map[string]any{"Score": map[string]any{"Lt": float64(10)}},
		},
		{
			name: "enum operator left at its zero value",
			in: &testdatav1.PresenceFilter{Status: &testdatav1.PresenceFilter_StatusFilter{
				In: []testdatav1.PresenceStatus{testdatav1.PresenceStatus_PRESENCE_STATUS_A},
			}},
			want: map[string]any{"Status": map[string]any{"In": []any{"A"}}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := protofilter.ToMap(tt.in)
			require.NoError(t, err)
			assert.Equal(t, tt.want, map[string]any(m))
		})
	}
}
