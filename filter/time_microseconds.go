package filter

import (
	"reflect"
	"time"
	"unsafe"

	jsoniter "github.com/json-iterator/go"
	"github.com/modern-go/reflect2"
)

// ToMap turns a time into a string, and PostgreSQL rounds that string to microseconds,
// while pgx truncates a time.Time it writes or binds. Truncating here makes Eq with the
// time a row was written with find that row, as db.Where("at = ?", t) does.
func init() {
	jsoniterForFilter.RegisterExtension(&microsecondTimeExtension{})
}

type microsecondTimeExtension struct{ jsoniter.DummyExtension }

var timeType = reflect.TypeOf(time.Time{})

func (*microsecondTimeExtension) CreateEncoder(typ reflect2.Type) jsoniter.ValEncoder {
	switch typ.Type1() {
	case timeType:
		return microsecondTimeEncoder{}
	case reflect.PointerTo(timeType):
		// A *time.Time would otherwise use its MarshalJSON before reaching the element.
		return &jsoniter.OptionalEncoder{ValueEncoder: microsecondTimeEncoder{}}
	}
	return nil
}

type microsecondTimeEncoder struct{}

func (microsecondTimeEncoder) IsEmpty(ptr unsafe.Pointer) bool { return false }

func (microsecondTimeEncoder) Encode(ptr unsafe.Pointer, stream *jsoniter.Stream) {
	data, err := (*time.Time)(ptr).Truncate(time.Microsecond).MarshalJSON()
	if err != nil {
		stream.Error = err
		return
	}
	stream.WriteRaw(string(data))
}
