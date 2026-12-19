package protorelay_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/theplant/relay"
	"github.com/theplant/relay/protorelay"
	relayv1 "github.com/theplant/relay/protorelay/gen/relay/v1"
	testdatav1 "github.com/theplant/relay/protorelay/testdata/gen/testdata/v1"
)

// A client that leaves out the direction, or sends a number the enum does not define,
// gets an error instead of a guessed direction.
func TestParseOrderByRefusesADirectionItDoesNotKnow(t *testing.T) {
	for _, d := range []relayv1.OrderDirection{
		relayv1.OrderDirection_ORDER_DIRECTION_UNSPECIFIED,
		relayv1.OrderDirection(7),
	} {
		t.Run(d.String(), func(t *testing.T) {
			_, err := protorelay.ParseOrderBy([]*testdatav1.ProductOrder{{
				Field:     testdatav1.ProductOrderField_PRODUCT_ORDER_FIELD_ID,
				Direction: d,
			}}, []relay.Order{{Field: "ID", Direction: relay.OrderDirectionAsc}})
			require.ErrorContains(t, err, "invalid order direction")
		})
	}
}

func TestParseOrderByRefusesAnUndefinedField(t *testing.T) {
	_, err := protorelay.ParseOrderBy([]*testdatav1.ProductOrder{{
		Field:     testdatav1.ProductOrderField(42),
		Direction: relayv1.OrderDirection_ORDER_DIRECTION_ASC,
	}}, nil)
	require.ErrorContains(t, err, "invalid order field")
}

// An enum whose values do not start with the type's prefix cannot be read reliably,
// so ParseEnum refuses it rather than return the full name.
func TestParseEnumRefusesAValueWithoutThePrefix(t *testing.T) {
	fd, err := protodesc.NewFile(&descriptorpb.FileDescriptorProto{
		Name:    proto.String("noprefix/v1/noprefix.proto"),
		Package: proto.String("noprefix.v1"),
		Syntax:  proto.String("proto3"),
		EnumType: []*descriptorpb.EnumDescriptorProto{{
			Name: proto.String("Color"),
			Value: []*descriptorpb.EnumValueDescriptorProto{
				{Name: proto.String("COLOR_UNSPECIFIED"), Number: proto.Int32(0)},
				{Name: proto.String("RED"), Number: proto.Int32(1)},
			},
		}},
	}, nil)
	require.NoError(t, err)

	_, err = protorelay.ParseEnum(dynamicpb.NewEnumType(fd.Enums().ByName("Color")).New(1))
	require.ErrorContains(t, err, "expected prefix COLOR_")
}

func TestParseOrderByDefaultFieldName(t *testing.T) {
	got, err := protorelay.ParseOrderBy([]*testdatav1.ProductOrder{{
		Field:     testdatav1.ProductOrderField_PRODUCT_ORDER_FIELD_CREATED_AT,
		Direction: relayv1.OrderDirection_ORDER_DIRECTION_DESC,
	}}, nil)
	require.NoError(t, err)
	assert.Equal(t, []relay.Order{{Field: "CreatedAt", Direction: relay.OrderDirectionDesc}}, got)
}
