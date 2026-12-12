package protofilter_test

import (
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay/filter/protofilter"
	testdatav1 "github.com/theplant/relay/protorelay/testdata/gen/testdata/v1"
)

// Enum values inside And and Or are converted by name. They used to be read back from
// the message by list index, which went wrong once an empty item had been pruned (DRAFT
// came out as PUBLISHED); empty items are now refused, and conversion no longer
// depends on the index either way.
func TestEnumConversionInsideAndItems(t *testing.T) {
	status := func(s testdatav1.ProductStatus) *testdatav1.ProductFilter {
		return &testdatav1.ProductFilter{Status: &testdatav1.ProductFilter_StatusFilter{Eq: lo.ToPtr(s), In: []testdatav1.ProductStatus{s}}}
	}
	m, err := protofilter.ToMap(&testdatav1.ProductFilter{And: []*testdatav1.ProductFilter{
		status(testdatav1.ProductStatus_PRODUCT_STATUS_PUBLISHED),
		status(testdatav1.ProductStatus_PRODUCT_STATUS_DRAFT),
	}})
	require.NoError(t, err)
	require.Equal(t, []any{
		map[string]any{"Status": map[string]any{"Eq": "PUBLISHED", "In": []any{"PUBLISHED"}}},
		map[string]any{"Status": map[string]any{"Eq": "DRAFT", "In": []any{"DRAFT"}}},
	}, m["And"])
}
