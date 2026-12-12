package protofilter_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/filter/protofilter"
	testdatav1 "github.com/theplant/relay/protorelay/testdata/gen/testdata/v1"
)

// A oneof member can be set while holding nothing. Pruning it would drop the
// condition around it, and under a Not that widens the result.
func TestToMapRefusesAnEmptyOneof(t *testing.T) {
	tests := []struct {
		name string
		in   *testdatav1.OneofFilter
	}{
		{
			name: "oneof member set to a nil message, in an Or under a Not",
			in: &testdatav1.OneofFilter{Not: &testdatav1.OneofFilter{Or: []*testdatav1.OneofFilter{
				{Field: &testdatav1.OneofFilter_Name{}},
				{Id: &testdatav1.OneofFilter_IDFilter{Op: &testdatav1.OneofFilter_IDFilter_Eq{Eq: "x"}}},
			}}},
		},
		{
			name: "oneof member set to a nil message under a Not",
			in:   &testdatav1.OneofFilter{Not: &testdatav1.OneofFilter{Field: &testdatav1.OneofFilter_Name{Name: nil}}},
		},
		{
			name: "field filter whose oneof is a typed nil",
			in: &testdatav1.OneofFilter{Not: &testdatav1.OneofFilter{
				Id: &testdatav1.OneofFilter_IDFilter{Op: (*testdatav1.OneofFilter_IDFilter_Eq)(nil)},
			}},
		},
		{
			name: "oneof member set to an empty message",
			in:   &testdatav1.OneofFilter{Field: &testdatav1.OneofFilter_Name{Name: &testdatav1.OneofFilter_NameFilter{}}},
		},
		{
			name: "empty In inside a oneof member",
			in: &testdatav1.OneofFilter{Field: &testdatav1.OneofFilter_Name{Name: &testdatav1.OneofFilter_NameFilter{
				In: []string{},
			}}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := protofilter.ToMap(tt.in)
			require.Error(t, err, "got %v", m)
		})
	}
}

func TestToMapKeepsASetOneof(t *testing.T) {
	m, err := protofilter.ToMap(&testdatav1.OneofFilter{
		Field: &testdatav1.OneofFilter_Name{Name: &testdatav1.OneofFilter_NameFilter{Eq: new(string)}},
		Id:    &testdatav1.OneofFilter_IDFilter{Op: &testdatav1.OneofFilter_IDFilter_Neq{Neq: "x"}},
	})
	require.NoError(t, err)
	assert.Equal(t, filter.Map{
		"Name": map[string]any{"Eq": ""},
		"Id":   map[string]any{"Neq": "x"},
	}, m)
}

func TestToMapConvertsAnEnumInsideAOneof(t *testing.T) {
	m, err := protofilter.ToMap(&testdatav1.OneofFilter{And: []*testdatav1.OneofFilter{{
		Status: &testdatav1.OneofFilter_StatusFilter{Op: &testdatav1.OneofFilter_StatusFilter_Eq{Eq: testdatav1.OneofStatus_ONEOF_STATUS_A}},
	}}})
	require.NoError(t, err)
	assert.Equal(t, filter.Map{
		"And": []any{map[string]any{"Status": map[string]any{"Eq": "A"}}},
	}, m)
}

// Every dynamicpb message has the same Go type, so enum types must be cached per
// message descriptor, or one message's enum is used to read another's.
func TestToMapConvertsEnumsOfDifferentDynamicMessages(t *testing.T) {
	product := dynamicpb.NewMessage((&testdatav1.ProductFilter{}).ProtoReflect().Descriptor())
	require.NoError(t, protojson.Unmarshal([]byte(`{"status":{"eq":"PRODUCT_STATUS_DRAFT"}}`), product))
	m, err := protofilter.ToMap(product)
	require.NoError(t, err)
	assert.Equal(t, filter.Map{"Status": map[string]any{"Eq": "DRAFT"}}, m)

	oneof := dynamicpb.NewMessage((&testdatav1.OneofFilter{}).ProtoReflect().Descriptor())
	require.NoError(t, protojson.Unmarshal([]byte(`{"status":{"eq":"ONEOF_STATUS_A"}}`), oneof))
	m, err = protofilter.ToMap(oneof)
	require.NoError(t, err)
	assert.Equal(t, filter.Map{"Status": map[string]any{"Eq": "A"}}, m)
}
