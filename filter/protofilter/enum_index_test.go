package protofilter_test

import (
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/filter/protofilter"
	testdatav1 "github.com/theplant/relay/protorelay/testdata/gen/testdata/v1"
)

// Enum values inside And and Or are converted by name. They used to be read back from
// the message by list index, which went wrong once an empty item had been pruned (DRAFT
// came out as PUBLISHED).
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

// The converted value comes from the map the transform is given, not from the message:
// a hook that rewrites an enum value before the default transform is respected.
func TestEnumConversionUsesTheValueInTheMap(t *testing.T) {
	toPublished := func(next filter.TransformFunc) filter.TransformFunc {
		return func(in *filter.TransformInput) (*filter.TransformOutput, error) {
			if in.KeyPath.String() == "Or[1].Status.Eq" {
				in.Value = "PRODUCT_STATUS_PUBLISHED"
			}
			return next(in)
		}
	}
	m, err := protofilter.ToMap(&testdatav1.ProductFilter{Or: []*testdatav1.ProductFilter{
		{Name: &testdatav1.ProductFilter_NameFilter{Eq: lo.ToPtr("x")}},
		{Status: &testdatav1.ProductFilter_StatusFilter{Eq: lo.ToPtr(testdatav1.ProductStatus_PRODUCT_STATUS_DRAFT)}},
	}}, protofilter.WithTransformHook(toPublished))
	require.NoError(t, err)
	require.Equal(t, map[string]any{"Status": map[string]any{"Eq": "PUBLISHED"}}, m["Or"].([]any)[1])
}
