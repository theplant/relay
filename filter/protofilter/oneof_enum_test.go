package protofilter_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/theplant/relay/filter/protofilter"
	testdatav1 "github.com/theplant/relay/protorelay/testdata/gen/testdata/v1"
)

func TestToMapConvertsAnEnumInsideAOneof(t *testing.T) {
	m, err := protofilter.ToMap(&testdatav1.OneofFilter{And: []*testdatav1.OneofFilter{{
		Status: &testdatav1.OneofFilter_StatusFilter{Op: &testdatav1.OneofFilter_StatusFilter_Eq{Eq: testdatav1.OneofStatus_ONEOF_STATUS_A}},
	}}})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{
		"And": []any{map[string]any{"Status": map[string]any{"Eq": "A"}}},
	}, map[string]any(m))
}

// Every dynamicpb message has the same Go type, so enum types must be cached per
// message descriptor, or one message's enum is used to read another's.
func TestToMapConvertsEnumsOfDifferentDynamicMessages(t *testing.T) {
	product := dynamicpb.NewMessage((&testdatav1.ProductFilter{}).ProtoReflect().Descriptor())
	require.NoError(t, protojson.Unmarshal([]byte(`{"status":{"eq":"PRODUCT_STATUS_DRAFT"}}`), product))
	m, err := protofilter.ToMap(product)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"Status": map[string]any{"Eq": "DRAFT"}}, map[string]any(m))

	oneof := dynamicpb.NewMessage((&testdatav1.OneofFilter{}).ProtoReflect().Descriptor())
	require.NoError(t, protojson.Unmarshal([]byte(`{"status":{"eq":"ONEOF_STATUS_A"}}`), oneof))
	m, err = protofilter.ToMap(oneof)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"Status": map[string]any{"Eq": "A"}}, map[string]any(m))
}
