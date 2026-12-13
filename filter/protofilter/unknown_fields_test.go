package protofilter_test

import (
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/theplant/relay/filter/protofilter"
	testdatav1 "github.com/theplant/relay/protorelay/testdata/gen/testdata/v1"
)

// unknownCondition is field 109 (say tenant_id: {eq: "t1"}) of a newer schema.
func unknownCondition() []byte {
	inner := protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), "t1")
	return protowire.AppendBytes(protowire.AppendTag(nil, 109, protowire.BytesType), inner)
}

func withUnknown[T proto.Message](m T) T {
	m.ProtoReflect().SetUnknown(unknownCondition())
	return m
}

// A filter from a client on a newer schema can hold conditions this server does not
// know. proto.Unmarshal keeps them as unknown fields, which ToMap cannot read: dropping
// them matches more rows than asked for, and a filter of only those matches every row.
func TestToMapRefusesUnknownFields(t *testing.T) {
	decoded := func(t *testing.T, known proto.Message, into proto.Message) proto.Message {
		b, err := proto.Marshal(known)
		require.NoError(t, err)
		require.NoError(t, proto.Unmarshal(append(b, unknownCondition()...), into))
		return into
	}
	tests := []struct {
		name string
		in   func(t *testing.T) proto.Message
		want string
	}{
		{
			name: "only condition, over the wire",
			in: func(t *testing.T) proto.Message {
				return decoded(t, &testdatav1.ProductFilter{}, &testdatav1.ProductFilter{})
			},
			want: "filter has fields this server does not know (field numbers [109])",
		},
		{
			name: "next to a known condition, over the wire",
			in: func(t *testing.T) proto.Message {
				return decoded(t, &testdatav1.ProductFilter{Id: &testdatav1.ProductFilter_IDFilter{Eq: lo.ToPtr("a")}}, &testdatav1.ProductFilter{})
			},
			want: "filter has fields this server does not know (field numbers [109])",
		},
		{
			name: "dynamic message",
			in: func(t *testing.T) proto.Message {
				return decoded(t, &testdatav1.ProductFilter{}, dynamicpb.NewMessage((&testdatav1.ProductFilter{}).ProtoReflect().Descriptor()))
			},
			want: "filter has fields this server does not know",
		},
		{
			name: "in a field filter",
			in: func(t *testing.T) proto.Message {
				return &testdatav1.ProductFilter{Id: withUnknown(&testdatav1.ProductFilter_IDFilter{Eq: lo.ToPtr("a")})}
			},
			want: "filter Id has fields this server does not know",
		},
		{
			name: "in a list item",
			in: func(t *testing.T) proto.Message {
				return &testdatav1.ProductFilter{And: []*testdatav1.ProductFilter{
					{Id: &testdatav1.ProductFilter_IDFilter{Eq: lo.ToPtr("a")}},
					withUnknown(&testdatav1.ProductFilter{Id: &testdatav1.ProductFilter_IDFilter{Eq: lo.ToPtr("b")}}),
				}}
			},
			want: "filter And[1] has fields this server does not know",
		},
		{
			name: "in a oneof member under not",
			in: func(t *testing.T) proto.Message {
				return &testdatav1.OneofFilter{Not: &testdatav1.OneofFilter{Field: &testdatav1.OneofFilter_Name{
					Name: withUnknown(&testdatav1.OneofFilter_NameFilter{Eq: lo.ToPtr("a")}),
				}}}
			},
			want: "filter Not.Name has fields this server does not know",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := protofilter.ToMap(tt.in(t))
			require.ErrorContains(t, err, tt.want, "got %v", m)
		})
	}
}
