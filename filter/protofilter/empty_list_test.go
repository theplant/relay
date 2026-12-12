package protofilter_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/theplant/relay/filter/protofilter"
	testdatav1 "github.com/theplant/relay/protorelay/testdata/gen/testdata/v1"
)

// A server that builds the message itself and ends up with no values must not have
// the condition dropped: dropping In turns "none of these" into "all of them".
func TestToMapRefusesEmptyInAndOrBuiltInProcess(t *testing.T) {
	_, err := protofilter.ToMap(&testdatav1.ProductFilter{
		Status: &testdatav1.ProductFilter_StatusFilter{In: []testdatav1.ProductStatus{}},
	})
	require.ErrorContains(t, err, "Status.In is an empty list")

	_, err = protofilter.ToMap(&testdatav1.ProductFilter{
		And: []*testdatav1.ProductFilter{{Or: []*testdatav1.ProductFilter{}}},
	})
	require.ErrorContains(t, err, "And.Or is an empty list")
}

// The wire format cannot carry an empty list, but it does carry the message around it:
// "Status: {In: []}" arrives as a Status filter with nothing in it, which is not the
// same as no Status filter. Dropping it would match every row.
func TestToMapRefusesAFieldFilterWithNoCondition(t *testing.T) {
	b, err := proto.Marshal(&testdatav1.ProductFilter{
		Status: &testdatav1.ProductFilter_StatusFilter{In: []testdatav1.ProductStatus{}},
	})
	require.NoError(t, err)
	var decoded testdatav1.ProductFilter
	require.NoError(t, proto.Unmarshal(b, &decoded))
	_, err = protofilter.ToMap(&decoded)
	require.ErrorContains(t, err, `field "Status" filter has no operators specified`)

	_, err = protofilter.ToMap(&testdatav1.ProductFilter{Not: &testdatav1.ProductFilter{}})
	require.ErrorContains(t, err, `field "Not" filter has no operators specified`)

	// No filter at all is still no filter.
	m, err := protofilter.ToMap(&testdatav1.ProductFilter{})
	require.NoError(t, err)
	require.Empty(t, m)
}
