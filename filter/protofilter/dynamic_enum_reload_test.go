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

// reloadedFilter builds Filter { StatusFilter status = 1; } with
// StatusFilter { optional <string or ReloadStatus> eq = 1; } in package pkg, as a
// service would after loading a changed descriptor set at run time.
func reloadedFilter(t *testing.T, pkg string, eqIsEnum bool) protoreflect.MessageDescriptor {
	eq := &descriptorpb.FieldDescriptorProto{
		Name: proto.String("eq"), JsonName: proto.String("eq"), Number: proto.Int32(1),
		Label:          descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
		Type:           descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
		Proto3Optional: proto.Bool(true), OneofIndex: proto.Int32(0),
	}
	if eqIsEnum {
		eq.Type = descriptorpb.FieldDescriptorProto_TYPE_ENUM.Enum()
		eq.TypeName = proto.String("." + pkg + ".ReloadStatus")
	}
	fdp := &descriptorpb.FileDescriptorProto{
		Name: proto.String(pkg + "/reload.proto"), Package: proto.String(pkg), Syntax: proto.String("proto3"),
		EnumType: []*descriptorpb.EnumDescriptorProto{{
			Name: proto.String("ReloadStatus"),
			Value: []*descriptorpb.EnumValueDescriptorProto{
				{Name: proto.String("RELOAD_STATUS_UNSPECIFIED"), Number: proto.Int32(0)},
				{Name: proto.String("RELOAD_STATUS_A"), Number: proto.Int32(1)},
			},
		}},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("StatusFilter"), Field: []*descriptorpb.FieldDescriptorProto{eq},
				OneofDecl: []*descriptorpb.OneofDescriptorProto{{Name: proto.String("_eq")}},
			},
			{Name: proto.String("Filter"), Field: []*descriptorpb.FieldDescriptorProto{{
				Name: proto.String("status"), JsonName: proto.String("status"), Number: proto.Int32(1),
				Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
				Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
				TypeName: proto.String("." + pkg + ".StatusFilter"),
			}}},
		},
	}
	fd, err := protodesc.NewFile(fdp, nil)
	require.NoError(t, err)
	return fd.Messages().ByName("Filter")
}

func statusEq(md protoreflect.MessageDescriptor, v protoreflect.Value) proto.Message {
	sf := md.Fields().ByName("status")
	s := dynamicpb.NewMessage(sf.Message())
	s.Set(sf.Message().Fields().ByName("eq"), v)
	m := dynamicpb.NewMessage(md)
	m.Set(sf, protoreflect.ValueOfMessage(s))
	return m
}

// A descriptor reloaded under the same full name can change a field's type. What
// ToMap learned about the old descriptor must not be applied to the new one.
func TestToMapFollowsAReloadedDescriptor(t *testing.T) {
	t.Run("string, then enum", func(t *testing.T) {
		before := reloadedFilter(t, "reload.a", false)
		after := reloadedFilter(t, "reload.a", true)

		m, err := protofilter.ToMap(statusEq(before, protoreflect.ValueOfString("x")))
		require.NoError(t, err)
		assert.Equal(t, map[string]any{"Status": map[string]any{"Eq": "x"}}, map[string]any(m))

		m, err = protofilter.ToMap(statusEq(after, protoreflect.ValueOfEnum(1)))
		require.NoError(t, err)
		assert.Equal(t, map[string]any{"Status": map[string]any{"Eq": "A"}}, map[string]any(m))
	})
	t.Run("enum, then string", func(t *testing.T) {
		before := reloadedFilter(t, "reload.b", true)
		after := reloadedFilter(t, "reload.b", false)

		m, err := protofilter.ToMap(statusEq(before, protoreflect.ValueOfEnum(1)))
		require.NoError(t, err)
		assert.Equal(t, map[string]any{"Status": map[string]any{"Eq": "A"}}, map[string]any(m))

		m, err = protofilter.ToMap(statusEq(after, protoreflect.ValueOfString("x")))
		require.NoError(t, err)
		assert.Equal(t, map[string]any{"Status": map[string]any{"Eq": "x"}}, map[string]any(m))
	})
}
