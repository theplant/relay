package protofilter_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/theplant/relay/filter/protofilter"
	testdatav1 "github.com/theplant/relay/protorelay/testdata/gen/testdata/v1"
)

// An empty item of And or Or is true. Dropping it from an Or narrows the Or, which
// under a Not widens the result: Not{Or: [{}]} is "match nothing" and used to match all.
func TestToMapRefusesAnEmptyAndOrItem(t *testing.T) {
	_, err := protofilter.ToMap(&testdatav1.ProductFilter{Not: &testdatav1.ProductFilter{Or: []*testdatav1.ProductFilter{{}}}})
	require.ErrorContains(t, err, `filter Not.Or has an empty item`)

	_, err = protofilter.ToMap(&testdatav1.ProductFilter{And: []*testdatav1.ProductFilter{{}}})
	require.ErrorContains(t, err, `filter And has an empty item`)
}

// A zero operand is a value, not an empty filter: the Unix epoch is a real time.
func TestToMapAcceptsAZeroOperand(t *testing.T) {
	m, err := protofilter.ToMap(&testdatav1.ProductFilter{
		CreatedAt: &testdatav1.ProductFilter_CreatedAtFilter{Gte: timestamppb.New(time.Unix(0, 0))},
	})
	require.NoError(t, err)
	require.Contains(t, m, "CreatedAt")
}

func TestToMapRefusesAMessageLeftEmptyByEmptyLists(t *testing.T) {
	_, err := protofilter.ToMap(&testdatav1.ProductFilter{Not: &testdatav1.ProductFilter{And: []*testdatav1.ProductFilter{}}})
	require.ErrorContains(t, err, `field "Not" filter has no operators specified`)

	_, err = protofilter.ToMap(&testdatav1.ProductFilter{Not: &testdatav1.ProductFilter{
		Id: &testdatav1.ProductFilter_IDFilter{NotIn: []string{}},
	}})
	require.ErrorContains(t, err, `field "Not.Id" filter has no operators specified`)
}

// protojson writes a nil list item as {}, which pruning would then drop: under a Not
// that widened the result. Over the wire the same item arrives as an empty message.
func TestToMapRefusesANilAndOrItem(t *testing.T) {
	_, err := protofilter.ToMap(&testdatav1.ProductFilter{Not: &testdatav1.ProductFilter{And: []*testdatav1.ProductFilter{nil}}})
	require.ErrorContains(t, err, `filter Not.And has an empty item`)
}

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
