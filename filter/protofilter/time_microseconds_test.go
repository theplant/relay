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

// Like filter.ToMap, a Timestamp is truncated to microseconds, as pgx does when it
// writes one; PostgreSQL would round the string instead. The message is left as it was.
func TestToMapTruncatesTimestampsToMicroseconds(t *testing.T) {
	at := timestamppb.New(time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.UTC))
	f := &testdatav1.ProductFilter{
		CreatedAt: &testdatav1.ProductFilter_CreatedAtFilter{Gte: at},
		And: []*testdatav1.ProductFilter{
			{UpdatedAt: &testdatav1.ProductFilter_UpdatedAtFilter{Lt: at}},
		},
	}
	before := proto.Clone(f)
	m, err := protofilter.ToMap(f)
	require.NoError(t, err)
	require.Equal(t, "2026-01-02T03:04:05.123456Z", m["CreatedAt"].(map[string]any)["Gte"])
	and := m["And"].([]any)[0].(map[string]any)
	require.Equal(t, "2026-01-02T03:04:05.123456Z", and["UpdatedAt"].(map[string]any)["Lt"])
	require.True(t, proto.Equal(before, f))
}
