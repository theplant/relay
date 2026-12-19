package protofilter

import (
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// truncateTimestamps returns a copy of m with every google.protobuf.Timestamp cut to
// microseconds. protojson writes the nanoseconds, PostgreSQL rounds them, and pgx
// truncates the time a row was written with, so Eq would miss that row otherwise.
func truncateTimestamps[T proto.Message](m T) T {
	c := proto.Clone(m).(T)
	truncateTimestampsIn(c.ProtoReflect())
	return c
}

func truncateTimestampsIn(m protoreflect.Message) {
	if m.Descriptor().FullName() == "google.protobuf.Timestamp" {
		fd := m.Descriptor().Fields().ByName("nanos")
		// nanos is never negative, so this rounds down like pgx.
		m.Set(fd, protoreflect.ValueOfInt32(int32(m.Get(fd).Int()/1000*1000)))
		return
	}
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch {
		case fd.Message() == nil:
		case fd.IsList():
			for i := range v.List().Len() {
				truncateTimestampsIn(v.List().Get(i).Message())
			}
		case fd.IsMap():
			if fd.MapValue().Message() != nil {
				v.Map().Range(func(_ protoreflect.MapKey, mv protoreflect.Value) bool {
					truncateTimestampsIn(mv.Message())
					return true
				})
			}
		default:
			truncateTimestampsIn(v.Message())
		}
		return true
	})
}
