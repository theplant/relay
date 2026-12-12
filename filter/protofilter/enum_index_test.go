package protofilter_test

import (
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay/filter/protofilter"
	testdatav1 "github.com/theplant/relay/protorelay/testdata/gen/testdata/v1"
)

// Empty items are pruned from And and Or, so an item's index in the map can differ
// from its index in the message. Enum values used to be read back from the message
// by that index: here DRAFT came out as PUBLISHED, and PUBLISHED was left unconverted.
func TestEnumConversionSurvivesPrunedItems(t *testing.T) {
	status := func(s testdatav1.ProductStatus) *testdatav1.ProductFilter {
		return &testdatav1.ProductFilter{Status: &testdatav1.ProductFilter_StatusFilter{Eq: lo.ToPtr(s), In: []testdatav1.ProductStatus{s}}}
	}
	m, err := protofilter.ToMap(&testdatav1.ProductFilter{And: []*testdatav1.ProductFilter{
		{},
		status(testdatav1.ProductStatus_PRODUCT_STATUS_PUBLISHED),
		status(testdatav1.ProductStatus_PRODUCT_STATUS_DRAFT),
	}})
	require.NoError(t, err)
	require.Equal(t, []any{
		map[string]any{"Status": map[string]any{"Eq": "PUBLISHED", "In": []any{"PUBLISHED"}}},
		map[string]any{"Status": map[string]any{"Eq": "DRAFT", "In": []any{"DRAFT"}}},
	}, m["And"])
}
