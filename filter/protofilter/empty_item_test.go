package protofilter_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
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
