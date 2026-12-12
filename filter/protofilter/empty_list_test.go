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

// The wire format cannot carry an empty list, so a decoded message is unaffected.
func TestToMapStillAcceptsDecodedEmptyLists(t *testing.T) {
	b, err := proto.Marshal(&testdatav1.ProductFilter{
		Status: &testdatav1.ProductFilter_StatusFilter{In: []testdatav1.ProductStatus{}},
	})
	require.NoError(t, err)
	var decoded testdatav1.ProductFilter
	require.NoError(t, proto.Unmarshal(b, &decoded))
	_, err = protofilter.ToMap(&decoded)
	require.NoError(t, err)
}
