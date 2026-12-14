package cursor

import (
	"context"
	"database/sql/driver"
	"encoding"
	"encoding/json"
	"math"
	"reflect"
	"strconv"
	"unsafe"

	jsoniter "github.com/json-iterator/go"
	"github.com/modern-go/reflect2"
	"github.com/pkg/errors"
	"github.com/samber/lo"

	"github.com/theplant/relay"
)

type KeysetFinder[T any] interface {
	Find(ctx context.Context, after, before *map[string]any, orderBy []relay.Order, limit int, fromEnd bool) ([]Node[T], error)
	Count(ctx context.Context) (int, error)
}

func NewKeysetAdapter[T any](finder KeysetFinder[T]) relay.ApplyCursorsFunc[T] {
	return func(ctx context.Context, req *relay.ApplyCursorsRequest) (*relay.ApplyCursorsResponse[T], error) {
		keys := lo.Map(req.OrderBy, func(item relay.Order, _ int) string {
			return item.Field
		})
		if len(keys) == 0 {
			return nil, errors.New("keyset pagination requires orderBy to be set")
		}

		after, before, err := decodeKeysetCursors(req.After, req.Before, keys)
		if err != nil {
			return nil, err
		}

		skip := relay.GetSkip(ctx)

		var totalCount *int
		if !skip.TotalCount {
			count, err := finder.Count(ctx)
			if err != nil {
				return nil, err
			}
			totalCount = &count
		}

		if skip.Edges && skip.Nodes && skip.PageInfo {
			return &relay.ApplyCursorsResponse[T]{
				TotalCount: totalCount,
			}, nil
		}

		var edges []*relay.LazyEdge[T]
		if req.Limit <= 0 || (totalCount != nil && *totalCount <= 0) {
			edges = make([]*relay.LazyEdge[T], 0)
		} else {
			nodes, err := finder.Find(ctx, after, before, req.OrderBy, req.Limit, req.FromEnd)
			if err != nil {
				return nil, err
			}
			edges = make([]*relay.LazyEdge[T], len(nodes))
			for i, node := range nodes {
				edges[i] = &relay.LazyEdge[T]{
					Node: node.RelayNode(),
					Cursor: func(_ context.Context) (string, error) {
						return EncodeKeysetCursor(node, keys)
					},
				}
			}
		}

		return &relay.ApplyCursorsResponse[T]{
			LazyEdges:  edges,
			TotalCount: totalCount,
			// It would be very costly to check whether after and before really exist,
			// So it is usually not worth it. Normally, checking that it is not nil is sufficient.
			HasAfterOrPrevious: after != nil,
			HasBeforeOrNext:    before != nil,
		}, nil
	}
}

const KeysetTagKey = "relay"

// use strcut field name as key and force emit empty
var jsoniterForKeyset = jsoniter.Config{
	EscapeHTML:             true,
	SortMapKeys:            true,
	ValidateJsonRawMessage: true,
	TagKey:                 KeysetTagKey,
}.Froze()

// jsoniterForCursor reads cursor maps: numbers decode as json.Number so IDs above
// 2^53 survive the round trip. The exported JSONUnmarshal keeps float64.
var jsoniterForCursor = jsoniter.Config{
	EscapeHTML:             true,
	SortMapKeys:            true,
	ValidateJsonRawMessage: true,
	TagKey:                 KeysetTagKey,
	UseNumber:              true,
}.Froze()

func init() {
	jsoniterForKeyset.RegisterExtension(&nonFiniteFloatExtension{})
}

// nonFiniteFloatExtension writes NaN and ±Infinity, which JSON cannot hold, as the
// strings PostgreSQL accepts for a float parameter, so such a sort key still pages.
type nonFiniteFloatExtension struct{ jsoniter.DummyExtension }

func (*nonFiniteFloatExtension) DecorateEncoder(typ reflect2.Type, encoder jsoniter.ValEncoder) jsoniter.ValEncoder {
	switch typ.Kind() {
	case reflect.Float32, reflect.Float64:
		return &nonFiniteFloatEncoder{ValEncoder: encoder, is32: typ.Kind() == reflect.Float32}
	}
	return encoder
}

type nonFiniteFloatEncoder struct {
	jsoniter.ValEncoder
	is32 bool
}

func (e *nonFiniteFloatEncoder) Encode(ptr unsafe.Pointer, stream *jsoniter.Stream) {
	f := float64(*(*float32)(ptr))
	if !e.is32 {
		f = *(*float64)(ptr)
	}
	switch {
	case math.IsNaN(f):
		stream.WriteString("NaN")
	case math.IsInf(f, 1):
		stream.WriteString("Infinity")
	case math.IsInf(f, -1):
		stream.WriteString("-Infinity")
	default:
		e.ValEncoder.Encode(ptr, stream)
	}
}

func JSONMarshal(v any) ([]byte, error) {
	b, err := jsoniterForKeyset.Marshal(v)
	if err != nil {
		return nil, errors.Wrap(err, "failed to marshal to JSON")
	}
	return b, nil
}

func JSONUnmarshal(data []byte, v any) error {
	if err := jsoniterForKeyset.Unmarshal(data, v); err != nil {
		return errors.Wrap(err, "failed to unmarshal from JSON")
	}
	return nil
}

func EncodeKeysetCursor(node any, keys []string) (string, error) {
	b, err := JSONMarshal(node)
	if err != nil {
		return "", errors.Wrap(err, "failed to marshal node to JSON")
	}

	m := make(map[string]any)
	if err := jsoniterForCursor.Unmarshal(b, &m); err != nil {
		return "", errors.Wrap(err, "failed to unmarshal node JSON to map")
	}

	keysMap := lo.SliceToMap(keys, func(key string) (string, bool) {
		return key, true
	})
	for k := range keysMap {
		if _, ok := m[k]; !ok {
			return "", errors.Errorf("required key %q not found in node when encoding cursor", k)
		}
	}
	for k := range m {
		if _, ok := keysMap[k]; !ok {
			delete(m, k)
		}
	}
	if err := useValuerValues(node, m); err != nil {
		return "", err
	}

	b, err = JSONMarshal(m)
	if err != nil {
		return "", errors.Wrap(err, "failed to marshal filtered cursor map to JSON")
	}
	return string(b), nil
}

func DecodeKeysetCursor(cursor string, keys []string) (map[string]any, error) {
	var m map[string]any
	if err := jsoniterForCursor.Unmarshal([]byte(cursor), &m); err != nil {
		return nil, errors.Wrap(err, "failed to parse cursor JSON")
	}

	if len(m) != len(keys) {
		return nil, errors.Errorf("invalid cursor: has %d keys, but %d keys are expected", len(m), len(keys))
	}

	for _, k := range keys {
		if _, ok := m[k]; !ok {
			return nil, errors.Errorf("required key %q not found in cursor", k)
		}
	}
	for k, v := range m {
		switch v.(type) {
		case []any, map[string]any:
			// An order-by field holds a single value; anything else would only fail in the database.
			return nil, errors.Errorf("invalid cursor: key %q must hold a single value", k)
		}
		n, ok := v.(json.Number)
		if !ok {
			continue
		}
		if i, err := n.Int64(); err == nil {
			m[k] = i
		} else if u, err := strconv.ParseUint(n.String(), 10, 64); err == nil {
			m[k] = u
		} else if f, err := n.Float64(); err == nil {
			m[k] = f
		} else {
			return nil, errors.Wrapf(err, "invalid number for key %q in cursor", k)
		}
	}
	return m, nil
}

func decodeKeysetCursors(after, before *string, keys []string) (afterKeyset, beforeKeyset *map[string]any, err error) {
	if after != nil && before != nil && *after == *before {
		return nil, nil, errors.New("invalid pagination: after and before cursors are identical")
	}
	if after != nil {
		m, err := DecodeKeysetCursor(*after, keys)
		if err != nil {
			return nil, nil, err
		}
		afterKeyset = &m
	}
	if before != nil {
		m, err := DecodeKeysetCursor(*before, keys)
		if err != nil {
			return nil, nil, err
		}
		beforeKeyset = &m
	}
	return afterKeyset, beforeKeyset, nil
}

var (
	jsonMarshalerType = reflect.TypeOf((*json.Marshaler)(nil)).Elem()
	textMarshalerType = reflect.TypeOf((*encoding.TextMarshaler)(nil)).Elem()
)

// useValuerValues replaces each key's JSON form with what its column holds, so the
// next page compares the column with a value of its own kind: a driver.Valuer's Value
// (such as sql.NullString, or nil for NULL), or the underlying number, string or bool of
// a basic type whose JSON form differs from it (an int enum with MarshalText).
func useValuerValues(node any, m map[string]any) error {
	v := reflect.ValueOf(node)
	// A finder node wraps the relay node; the fields are on the relay node.
	if mt := v.MethodByName("RelayNode"); mt.IsValid() && mt.Type().NumIn() == 0 && mt.Type().NumOut() == 1 {
		v = mt.Call(nil)[0]
	}
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return nil
	}
	for k := range m {
		f := v.FieldByName(k)
		if !f.IsValid() || !f.CanInterface() {
			continue
		}
		// A wrapper such as a computed-field node may have set this key over the field.
		if same, err := sameJSON(f.Interface(), m[k]); err != nil {
			return err
		} else if !same {
			continue
		}
		for f.Kind() == reflect.Pointer {
			if f.IsNil() {
				break // NULL; the JSON null is already right
			}
			if valuer, ok := f.Interface().(driver.Valuer); ok {
				dv, err := valuer.Value()
				if err != nil {
					return errors.Wrapf(err, "failed to get the value of key %q when encoding cursor", k)
				}
				m[k] = dv
				break
			}
			f = f.Elem()
		}
		if f.Kind() == reflect.Pointer {
			continue
		}
		// Value may have a pointer receiver.
		ptr := reflect.New(f.Type())
		ptr.Elem().Set(f)
		if valuer, ok := ptr.Interface().(driver.Valuer); ok {
			dv, err := valuer.Value()
			if err != nil {
				return errors.Wrapf(err, "failed to get the value of key %q when encoding cursor", k)
			}
			m[k] = dv
			continue
		}
		if !ptr.Type().Implements(jsonMarshalerType) && !ptr.Type().Implements(textMarshalerType) {
			continue
		}
		switch f.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			m[k] = f.Int()
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
			m[k] = f.Uint()
		case reflect.Float32, reflect.Float64:
			m[k] = f.Float()
		case reflect.String:
			m[k] = f.String()
		case reflect.Bool:
			m[k] = f.Bool()
		}
	}
	return nil
}

// sameJSON says whether a and b have the same JSON form, compared after decoding so
// key order and number spelling do not matter.
func sameJSON(a, b any) (bool, error) {
	var da, db any
	for _, p := range []struct {
		v   any
		out *any
	}{{a, &da}, {b, &db}} {
		bs, err := JSONMarshal(p.v)
		if err != nil {
			return false, err
		}
		if err := JSONUnmarshal(bs, p.out); err != nil {
			return false, err
		}
	}
	return reflect.DeepEqual(da, db), nil
}
