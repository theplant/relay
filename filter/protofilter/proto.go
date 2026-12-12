package protofilter

import (
	"encoding/json"
	"reflect"
	"strings"
	"sync"

	lru "github.com/hashicorp/golang-lru/v2"
	"github.com/pkg/errors"
	"github.com/samber/lo"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/protorelay"
)

type ToMapOption func(*toMapOptions)

type toMapOptions struct {
	transformHook    func(filter.TransformFunc) filter.TransformFunc
	complexityLimits *filter.ComplexityLimits
}

// WithTransformHook allows customizing the transform function
func WithTransformHook(hook func(filter.TransformFunc) filter.TransformFunc) ToMapOption {
	return func(opts *toMapOptions) {
		opts.transformHook = hook
	}
}

// WithComplexityLimits sets custom complexity limits for the filter.
// By default, filter.DefaultLimits is used.
// Pass nil to disable complexity checking.
func WithComplexityLimits(limits *filter.ComplexityLimits) ToMapOption {
	return func(opts *toMapOptions) {
		opts.complexityLimits = limits
	}
}

// ToMap converts a proto filter message to a map with proper transformations.
// It applies default transformations (enum conversion, capitalization) and any custom transforms.
// By default, complexity is checked against filter.DefaultLimits.
func ToMap[T proto.Message](protoFilter T, opts ...ToMapOption) (map[string]any, error) {
	if lo.IsNil(protoFilter) {
		return nil, nil
	}

	options := &toMapOptions{
		complexityLimits: filter.DefaultLimits,
	}
	for _, opt := range opts {
		opt(options)
	}

	// Stage 1: Convert proto message to camelCase map (no transformations)
	camelCaseMap, err := toRawMap(protoFilter)
	if err != nil {
		return nil, err
	}

	// Stage 2: Check complexity (early rejection of overly complex filters)
	if err := filter.CheckComplexity(camelCaseMap, options.complexityLimits); err != nil {
		return nil, err
	}

	// Stage 3: Capitalize keys (camelCase -> PascalCase)
	pascalCaseMap, err := filter.Transform(camelCaseMap, capitalizeTransform)
	if err != nil {
		return nil, err
	}

	// Stage 4: Apply transformations (enum conversion, custom hooks)
	transform := buildDefaultTransform(protoFilter)
	if options.transformHook != nil {
		transform = options.transformHook(transform)
	}

	return filter.Transform(pascalCaseMap, transform)
}

// toRawMap converts a proto message to a camelCase map without any transformations
func toRawMap[T proto.Message](protoFilter T) (map[string]any, error) {
	data, err := protojson.MarshalOptions{
		EmitUnpopulated: true,
	}.Marshal(protoFilter)
	if err != nil {
		return nil, errors.Wrap(err, "marshal proto to json")
	}

	var camelCaseMap map[string]any
	if err := json.Unmarshal(data, &camelCaseMap); err != nil {
		return nil, errors.Wrap(err, "unmarshal json to map")
	}

	filter.Prune(camelCaseMap)

	return camelCaseMap, nil
}

// capitalizeTransform converts camelCase keys to PascalCase keys.
func capitalizeTransform(input *filter.TransformInput) (*filter.TransformOutput, error) {
	return &filter.TransformOutput{Key: filter.Capitalize(input.KeyPath.Last()), Value: input.Value}, nil
}

var (
	typeInfoCache     *lru.Cache[typeCacheKey, *typeInfo]
	typeInfoCacheOnce sync.Once
)

type typeCacheKey struct {
	// The descriptor's full name, not the Go type: every dynamicpb message shares one.
	message protoreflect.FullName
	keyPath string
}

type typeInfo struct {
	fieldType  reflect.Type
	isEnum     bool
	isSlice    bool
	elemType   reflect.Type
	elemIsEnum bool
}

func getTypeInfoCache() *lru.Cache[typeCacheKey, *typeInfo] {
	typeInfoCacheOnce.Do(func() {
		cache, err := lru.New[typeCacheKey, *typeInfo](4096)
		if err != nil {
			panic(err)
		}
		typeInfoCache = cache
	})
	return typeInfoCache
}

// fieldGoType finds the field a key path names through the message descriptor, which
// also sees oneof members (a Go struct holds those behind an interface). It returns
// the Go type of an enum field, or of a list of enums, and nil otherwise.
func fieldGoType(md protoreflect.MessageDescriptor, segments filter.KeyPath) reflect.Type {
	var fd protoreflect.FieldDescriptor
	for _, seg := range segments {
		if strings.HasPrefix(seg, "[") {
			continue
		}
		if fd != nil {
			if fd.Message() == nil {
				return nil
			}
			md = fd.Message()
		}
		fd = nil
		fields := md.Fields()
		for i := range fields.Len() {
			if filter.Capitalize(fields.Get(i).JSONName()) == seg {
				fd = fields.Get(i)
				break
			}
		}
		if fd == nil {
			return nil
		}
	}
	if fd == nil || fd.Enum() == nil {
		return nil
	}
	et, err := protoregistry.GlobalTypes.FindEnumByName(fd.Enum().FullName())
	if err != nil {
		return nil
	}
	t := reflect.TypeOf(et.New(0))
	if fd.IsList() {
		return reflect.SliceOf(t)
	}
	return t
}

func getTypeInfo(model proto.Message, keyPath string, segments filter.KeyPath) *typeInfo {
	if model == nil || keyPath == "" {
		return nil
	}

	key := typeCacheKey{
		message: model.ProtoReflect().Descriptor().FullName(),
		keyPath: keyPath,
	}

	cache := getTypeInfoCache()
	if cached, ok := cache.Get(key); ok {
		return cached
	}

	info := &typeInfo{}
	info.fieldType = fieldGoType(model.ProtoReflect().Descriptor(), segments)

	if info.fieldType != nil {
		info.isSlice = info.fieldType.Kind() == reflect.Slice

		if info.isSlice {
			info.elemType = info.fieldType.Elem()
			info.elemIsEnum = isEnumType(info.elemType)
		} else {
			info.isEnum = isEnumType(info.fieldType)
		}
	}

	cache.Add(key, info)
	return info
}

func buildDefaultTransform(model proto.Message) filter.TransformFunc {
	return func(input *filter.TransformInput) (*filter.TransformOutput, error) {
		outputKey := input.KeyPath.Last()
		outputValue := input.Value

		if model == nil || input.KeyType != filter.KeyTypeOperator {
			return &filter.TransformOutput{Key: outputKey, Value: outputValue}, nil
		}

		keyPath := input.KeyPath.String()
		info := getTypeInfo(model, keyPath, input.KeyPath)
		if info == nil || info.fieldType == nil {
			return &filter.TransformOutput{Key: outputKey, Value: outputValue}, nil
		}

		// The value is converted from the enum name already in the map. Reading it back
		// from the message by key path would be wrong: empty items are pruned from And
		// and Or, so an index in the map can point at a different item of the message.
		if info.isEnum {
			converted, err := enumFromName(info.fieldType, outputValue)
			if err != nil {
				return nil, errors.Wrapf(err, "field %s", keyPath)
			}
			outputValue = converted
		}

		if info.isSlice && info.elemIsEnum {
			names, ok := outputValue.([]any)
			if !ok {
				return nil, errors.Errorf("field %s: expected a list of enum values, got %T", keyPath, outputValue)
			}
			converted := make([]any, 0, len(names))
			for i, name := range names {
				c, err := enumFromName(info.elemType, name)
				if err != nil {
					return nil, errors.Wrapf(err, "field %s index %d", keyPath, i)
				}
				converted = append(converted, c)
			}
			outputValue = converted
		}

		return &filter.TransformOutput{Key: outputKey, Value: outputValue}, nil
	}
}

// enumFromName converts an enum name as protojson writes it (PRODUCT_STATUS_DRAFT)
// to the value without the type prefix (DRAFT).
func enumFromName(enumType reflect.Type, v any) (string, error) {
	name, ok := v.(string)
	if !ok {
		// protojson writes a number for a value the enum does not define.
		return "", errors.Errorf("invalid enum value %v", v)
	}
	if enumType.Kind() == reflect.Pointer {
		enumType = enumType.Elem()
	}
	zero, ok := reflect.Zero(enumType).Interface().(protoreflect.Enum)
	if !ok {
		return "", errors.Errorf("%s is not a proto enum", enumType)
	}
	value := zero.Descriptor().Values().ByName(protoreflect.Name(name))
	if value == nil {
		return "", errors.Errorf("invalid enum value %s", name)
	}
	return protorelay.ParseEnum(zero.Type().New(value.Number()))
}

func isEnumType(t reflect.Type) bool {
	if t == nil {
		return false
	}
	enumType := reflect.TypeOf((*protoreflect.Enum)(nil)).Elem()
	return t.Implements(enumType)
}
