package protofilter_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/theplant/relay/filter/protofilter"
)

// A google.protobuf.BytesValue operand is written by protojson as base64 text, like
// plain bytes. Left as text it matches no row, and under a Not every row.
func TestToMapDecodesBytesValueOperands(t *testing.T) {
	op := func(name string, num int32, repeated bool) *descriptorpb.FieldDescriptorProto {
		f := &descriptorpb.FieldDescriptorProto{
			Name: proto.String(name), JsonName: proto.String(name), Number: proto.Int32(num),
			Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
			Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
			TypeName: proto.String(".google.protobuf.BytesValue"),
		}
		if repeated {
			f.Label = descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum()
		}
		return f
	}
	fdp := &descriptorpb.FileDescriptorProto{
		Name: proto.String("byteswrapper/v1/filter.proto"), Package: proto.String("byteswrapper.v1"),
		Syntax: proto.String("proto3"), Dependency: []string{"google/protobuf/wrappers.proto"},
		MessageType: []*descriptorpb.DescriptorProto{
			{Name: proto.String("HashFilter"), Field: []*descriptorpb.FieldDescriptorProto{op("eq", 1, false), op("in", 2, true)}},
			{Name: proto.String("Filter"), Field: []*descriptorpb.FieldDescriptorProto{{
				Name: proto.String("hash"), JsonName: proto.String("hash"), Number: proto.Int32(1),
				Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
				Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
				TypeName: proto.String(".byteswrapper.v1.HashFilter"),
			}}},
		},
	}
	fd, err := protodesc.NewFile(fdp, protoregistry.GlobalFiles)
	require.NoError(t, err)

	md := fd.Messages().ByName("Filter")
	hashFd := md.Fields().ByName("hash")
	hfd := hashFd.Message().Fields()
	hash := dynamicpb.NewMessage(hashFd.Message())
	hash.Set(hfd.ByName("eq"), protoreflect.ValueOfMessage(wrapperspb.Bytes([]byte{0x01, 0x02}).ProtoReflect()))
	in := hash.Mutable(hfd.ByName("in")).List()
	in.Append(protoreflect.ValueOfMessage(wrapperspb.Bytes([]byte{0xff}).ProtoReflect()))
	msg := dynamicpb.NewMessage(md)
	msg.Set(hashFd, protoreflect.ValueOfMessage(hash))

	m, err := protofilter.ToMap(msg)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"Hash": map[string]any{
		"Eq": []byte{0x01, 0x02},
		"In": []any{[]byte{0xff}},
	}}, map[string]any(m))
}
