package filter

import (
	"math"
	"reflect"
	"strconv"
	"unsafe"

	jsoniter "github.com/json-iterator/go"
	"github.com/modern-go/reflect2"
)

// ToMap reads numbers back as text (see restoreNumbers), and a float above 2^53 is
// written as its shortest digits, which look like an integer: 2^56+16 is written
// 72057594037927950 and would come back as that integer. Writing such a float in
// exponent form keeps it a float, and its shortest digits read back as itself.
func init() {
	jsoniterForFilter.RegisterExtension(&largeFloatExtension{})
}

type largeFloatExtension struct{ jsoniter.DummyExtension }

func (*largeFloatExtension) CreateEncoder(typ reflect2.Type) jsoniter.ValEncoder {
	if typ.Kind() == reflect.Float64 {
		return largeFloatEncoder{}
	}
	return nil
}

type largeFloatEncoder struct{}

func (largeFloatEncoder) IsEmpty(ptr unsafe.Pointer) bool { return *(*float64)(ptr) == 0 }

func (largeFloatEncoder) Encode(ptr unsafe.Pointer, stream *jsoniter.Stream) {
	f := *(*float64)(ptr)
	if math.IsNaN(f) || math.IsInf(f, 0) || math.Abs(f) < 1<<53 {
		stream.WriteFloat64(f) // jsoniter refuses NaN and Inf
		return
	}
	stream.WriteRaw(strconv.FormatFloat(f, 'e', -1, 64))
}
