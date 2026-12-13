package protofilter_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay/filter/protofilter"
	testdatav1 "github.com/theplant/relay/protorelay/testdata/gen/testdata/v1"
)

// An operator without optional cannot tell "unset" from its zero value, so
// {Gt: 0, Lt: 10} would arrive as Lt 10 alone and match negative scores too.
// ToMap refuses a field filter declared that way instead of guessing.
func TestToMapRefusesOperatorsWithoutOptional(t *testing.T) {
	tests := []struct {
		name    string
		in      *testdatav1.PresenceFilter
		wantErr string
	}{
		{
			name: "zero value that reads as unset",
			in: &testdatav1.PresenceFilter{Score: &testdatav1.PresenceFilter_ScoreFilter{
				Gt: 0, Lt: 10,
			}},
			wantErr: `field "Score" operator Gt is declared without optional`,
		},
		{
			name: "only the other operator set",
			in: &testdatav1.PresenceFilter{Name: &testdatav1.PresenceFilter_NameFilter{
				Contains: "x",
			}},
			wantErr: `field "Name" operator Eq is declared without optional`,
		},
		{
			name: "enum operator",
			in: &testdatav1.PresenceFilter{Status: &testdatav1.PresenceFilter_StatusFilter{
				In: []testdatav1.PresenceStatus{testdatav1.PresenceStatus_PRESENCE_STATUS_A},
			}},
			wantErr: `field "Status" operator Eq is declared without optional`,
		},
		{
			name: "under Not and Or",
			in: &testdatav1.PresenceFilter{Not: &testdatav1.PresenceFilter{Or: []*testdatav1.PresenceFilter{
				{Hash: &testdatav1.PresenceFilter_HashFilter{Eq: []byte{1}}},
				{Score: &testdatav1.PresenceFilter_ScoreFilter{Lt: 10}},
			}}},
			wantErr: `field "Not.Or.Score" operator Gt is declared without optional`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := protofilter.ToMap(tt.in)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
			assert.Nil(t, m)
		})
	}
}

// Only field filters that are set are checked: a message that also declares
// such a field filter still works for the fields that have optional.
func TestToMapAcceptsOptionalOperatorsBesideImplicitOnes(t *testing.T) {
	m, err := protofilter.ToMap(&testdatav1.PresenceFilter{Hash: &testdatav1.PresenceFilter_HashFilter{
		Eq: []byte{1},
	}})
	require.NoError(t, err)
	assert.Contains(t, map[string]any(m), "Hash")
}
