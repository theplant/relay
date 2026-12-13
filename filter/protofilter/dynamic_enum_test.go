package protofilter_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/theplant/relay/filter/protofilter"
)

// A filter built from descriptors loaded at run time has enums that are not in the
// global registry. Their values must still lose the type prefix: a value left as
// DYN_STATUS_A matches no row, and under a Not it matches every row.
func TestToMapConvertsEnumsOfAnUnregisteredDescriptor(t *testing.T) {
	label := descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum()
	fdp := &descriptorpb.FileDescriptorProto{
		Name:    proto.String("dynamic/v1/dynamic.proto"),
		Package: proto.String("dynamic.v1"),
		Syntax:  proto.String("proto3"),
		EnumType: []*descriptorpb.EnumDescriptorProto{{
			Name: proto.String("DynStatus"),
			Value: []*descriptorpb.EnumValueDescriptorProto{
				{Name: proto.String("DYN_STATUS_UNSPECIFIED"), Number: proto.Int32(0)},
				{Name: proto.String("DYN_STATUS_A"), Number: proto.Int32(1)},
			},
		}},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("StatusFilter"),
				Field: []*descriptorpb.FieldDescriptorProto{{
					Name: proto.String("in"), JsonName: proto.String("in"), Number: proto.Int32(1),
					Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
					Type:     descriptorpb.FieldDescriptorProto_TYPE_ENUM.Enum(),
					TypeName: proto.String(".dynamic.v1.DynStatus"),
				}},
			},
			{
				Name: proto.String("Filter"),
				Field: []*descriptorpb.FieldDescriptorProto{{
					Name: proto.String("status"), JsonName: proto.String("status"), Number: proto.Int32(1),
					Label:    label,
					Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
					TypeName: proto.String(".dynamic.v1.StatusFilter"),
				}},
			},
		},
	}
	fd, err := protodesc.NewFile(fdp, nil)
	require.NoError(t, err)

	md := fd.Messages().ByName("Filter")
	statusFd := md.Fields().ByName("status")
	status := dynamicpb.NewMessage(statusFd.Message())
	list := status.Mutable(statusFd.Message().Fields().ByName("in")).List()
	list.Append(protoreflect.ValueOfEnum(1))
	msg := dynamicpb.NewMessage(md)
	msg.Set(statusFd, protoreflect.ValueOfMessage(status))

	m, err := protofilter.ToMap(msg)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"Status": map[string]any{"In": []any{"A"}}}, map[string]any(m))
}
