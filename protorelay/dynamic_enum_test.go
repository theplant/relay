package protorelay_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/theplant/relay/protorelay"
	testdatav1 "github.com/theplant/relay/protorelay/testdata/gen/testdata/v1"
)

// A dynamicpb enum has a descriptor but no String method; ParseEnum must read the
// name from the descriptor.
func TestParseEnumOfADynamicEnum(t *testing.T) {
	et := dynamicpb.NewEnumType(testdatav1.ProductStatus(0).Descriptor())

	got, err := protorelay.ParseEnum(et.New(2))
	require.NoError(t, err)
	assert.Equal(t, "PENDING_REVIEW", got)

	_, err = protorelay.ParseEnum(et.New(0))
	require.Error(t, err, "unspecified")
	_, err = protorelay.ParseEnum(et.New(99))
	require.Error(t, err, "undefined number")
}
