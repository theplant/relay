package protofilter

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"

	lru "github.com/hashicorp/golang-lru/v2"
	"github.com/pkg/errors"
	"github.com/samber/lo"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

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
//
// WARNING: Protobuf encodes an empty repeated field and an unset one identically, so
// an empty In or Or sent over the wire is nil here and cannot be told from "not set".
// What still arrives is the message around it: a field filter that is set but has no
// operator is refused instead of dropped, so "id: {in: []}" is an error. A nil In
// next to another operator of the same field is dropped silently. A restriction the
// server must enforce belongs in a Where on the db, not in the filter.
//
// A message holding unknown fields (conditions from a newer schema) is refused.
func ToMap[T proto.Message](protoFilter T, opts ...ToMapOption) (filter.Map, error) {
	if lo.IsNil(protoFilter) {
		return nil, nil
	}

	options := &toMapOptions{
		complexityLimits: filter.DefaultLimits,
	}
	for _, opt := range opts {
		opt(options)
	}

	var maxNesting int
	if options.complexityLimits != nil {
		maxNesting = options.complexityLimits.MaxNesting
	}
	if err := checkNesting(protoFilter.ProtoReflect(), filter.EffectiveMaxNesting(maxNesting)); err != nil {
		return nil, err
	}
	if err := rejectUnknownFields(protoFilter.ProtoReflect(), nil); err != nil {
		return nil, err
	}
	if err := rejectEmptyLists(reflect.ValueOf(protoFilter), nil); err != nil {
		return nil, err
	}
	if err := rejectEmptyMessages(protoFilter); err != nil {
		return nil, err
	}
	if err := rejectImplicitOperators(protoFilter.ProtoReflect(), nil); err != nil {
		return nil, err
	}

	// Stage 1: Convert proto message to camelCase map (no transformations)
	camelCaseMap, err := toRawMap(truncateTimestamps(protoFilter))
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

// checkNesting refuses a message nested deeper than limit messages, the filter itself
// being 1, as filter.ComplexityLimits.MaxNesting counts its map. It runs before the
// other walks, with or without limits, with an explicit stack.
func checkNesting(root protoreflect.Message, limit int) error {
	type level struct {
		m     protoreflect.Message
		depth int
	}
	stack := []level{{root, 1}}
	for len(stack) > 0 {
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if top.depth > limit {
			return errors.Errorf("filter is nested more than %d levels deep", limit)
		}
		top.m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
			switch {
			case fd.IsMap():
				if fd.MapValue().Message() != nil {
					v.Map().Range(func(_ protoreflect.MapKey, mv protoreflect.Value) bool {
						stack = append(stack, level{mv.Message(), top.depth + 1})
						return true
					})
				}
			case fd.IsList():
				if fd.Message() != nil {
					for i := range v.List().Len() {
						stack = append(stack, level{v.List().Get(i).Message(), top.depth + 1})
					}
				}
			case fd.Message() != nil:
				stack = append(stack, level{v.Message(), top.depth + 1})
			}
			return true
		})
	}
	return nil
}

// rejectUnknownFields refuses a message that holds unknown fields at any depth. A
// client on a newer schema can send conditions this server does not know: decoded
// from binary they are kept as unknown fields, which the map cannot show, and
// dropping them would match more rows than asked for.
func rejectUnknownFields(m protoreflect.Message, path *errPath) error {
	if raw := m.GetUnknown(); len(raw) > 0 {
		where := "filter"
		if path != nil {
			where += " " + path.String()
		}
		return errors.Errorf("%s has fields this server does not know (field numbers %v); refusing instead of dropping their conditions", where, unknownFieldNumbers(raw))
	}
	var err error
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		p := path.child(filter.Capitalize(fd.JSONName()))
		switch {
		case fd.IsMap():
			if fd.MapValue().Message() != nil {
				v.Map().Range(func(k protoreflect.MapKey, mv protoreflect.Value) bool {
					err = rejectUnknownFields(mv.Message(), p.child(fmt.Sprintf("[%v]", k.Interface())))
					return err == nil
				})
			}
		case fd.IsList():
			if fd.Message() != nil {
				for i := range v.List().Len() {
					if err = rejectUnknownFields(v.List().Get(i).Message(), p.child(fmt.Sprintf("[%d]", i))); err != nil {
						break
					}
				}
			}
		case fd.Message() != nil:
			err = rejectUnknownFields(v.Message(), p)
		}
		return err == nil
	})
	return err
}

func unknownFieldNumbers(raw protoreflect.RawFields) []protowire.Number {
	var nums []protowire.Number
	for len(raw) > 0 {
		num, _, n := protowire.ConsumeField(raw)
		if n < 0 {
			break
		}
		nums = append(nums, num)
		raw = raw[n:]
	}
	return nums
}

// rejectEmptyLists refuses an In or Or that is set to an empty list. A message
// cannot carry one over the wire, so this only sees messages built in-process,
// where an empty list means "none of these" and dropping it would match everything.
// A nil list is indistinguishable from an unset one and still means "no filter".
//
// It also refuses a nested message that is set but holds no condition. That is how an
// empty In does arrive over the wire: the list is gone, but the field filter around it
// is still there, and "an ID filter with nothing in it" is not "no ID filter".
// An empty item of And or Or is refused too: pruning it narrows an Or, which under a
// Not widens the result. Operator fields (Eq, Gte, ...) hold values, not filters, and
// are not looked into: a Timestamp at the Unix epoch is all zero and still a value.
func rejectEmptyLists(v reflect.Value, path *errPath) error {
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return nil
	}
	for i := range v.NumField() {
		sf := v.Type().Field(i)
		if !sf.IsExported() {
			continue
		}
		f := v.Field(i)
		p := path.child(sf.Name)
		if operatorFields[sf.Name] {
			if sf.Name == "In" && f.Kind() == reflect.Slice && !f.IsNil() && f.Len() == 0 {
				return errors.Errorf("filter %s is an empty list, which matches nothing; leave it nil to not filter", p)
			}
			continue
		}
		if f.Kind() != reflect.Slice {
			if err := rejectEmptyLists(f, p); err != nil {
				return err
			}
			if hollow(f) {
				return errors.Errorf("field %q filter has no operators specified; leave it unset to not filter", p)
			}
			continue
		}
		if sf.Name == "Or" && !f.IsNil() && f.Len() == 0 {
			return errors.Errorf("filter %s is an empty list, which matches nothing; leave it nil to not filter", p)
		}
		for j := range f.Len() {
			if item := f.Index(j); item.Kind() == reflect.Pointer && item.IsNil() {
				return errors.Errorf("filter %s has an empty item, which is true for every row; remove it", p)
			}
			if err := rejectEmptyLists(f.Index(j), p); err != nil {
				return err
			}
			if hollow(f.Index(j)) {
				return errors.Errorf("filter %s has an empty item, which is true for every row; remove it", p)
			}
		}
	}
	return nil
}

// rejectEmptyMessages refuses a message that is set but holds nothing, as protojson
// sees it: it writes such a message as {}. This catches what Go reflection does not
// see as empty, such as a oneof member set to a nil message or a typed-nil oneof.
func rejectEmptyMessages(protoFilter proto.Message) error {
	data, err := protojson.Marshal(protoFilter)
	if err != nil {
		return errors.Wrap(err, "marshal proto to json")
	}
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return errors.Wrap(err, "unmarshal json")
	}
	return rejectEmptyObjects(v, nil)
}

func rejectEmptyObjects(v any, path *errPath) error {
	switch v := v.(type) {
	case map[string]any:
		for k, child := range v {
			key := filter.Capitalize(k)
			if operatorFields[key] {
				continue
			}
			p := path.child(key)
			if m, ok := child.(map[string]any); ok && len(m) == 0 {
				return errors.Errorf("field %q filter has no operators specified; leave it unset to not filter", p)
			}
			if err := rejectEmptyObjects(child, p); err != nil {
				return err
			}
		}
	case []any:
		for _, item := range v {
			if m, ok := item.(map[string]any); ok && len(m) == 0 {
				return errors.Errorf("filter %s has an empty item, which is true for every row; remove it", path)
			}
			if err := rejectEmptyObjects(item, path); err != nil {
				return err
			}
		}
	}
	return nil
}

// rejectImplicitOperators refuses a set field filter whose message declares an operator
// without optional. proto3 cannot tell such an operator left unset from one set to its
// zero value, so {Gt: 0, Lt: 10} would be read as Lt 10 alone and match more rows.
// Fold is exempt: unset and false mean the same.
func rejectImplicitOperators(m protoreflect.Message, path *errPath) error {
	var err error
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		key := filter.Capitalize(fd.JSONName())
		if fd.Message() == nil || fd.IsMap() || operatorFields[key] {
			return true
		}
		p := path.child(key)
		if fd.IsList() {
			l := v.List()
			for i := 0; i < l.Len() && err == nil; i++ {
				err = rejectImplicitOperators(l.Get(i).Message(), p)
			}
			return err == nil
		}
		sub := v.Message()
		if !isFieldFilter(sub.Descriptor()) {
			err = rejectImplicitOperators(sub, p)
			return err == nil
		}
		fields := sub.Descriptor().Fields()
		for i := range fields.Len() {
			f := fields.Get(i)
			name := filter.Capitalize(f.JSONName())
			if name == "Fold" || !operatorFields[name] || f.IsList() || f.HasPresence() {
				continue
			}
			err = errors.Errorf("field %q operator %s is declared without optional, so its zero value cannot be told from unset; declare it optional", p, name)
			return false
		}
		return true
	})
	return err
}

// errPath is a filter path built one key at a time and joined only for an error
// message. Joining at every level copies the whole path again, which makes a deeply
// nested filter cost quadratic time before the complexity limit can refuse it.
type errPath struct {
	parent *errPath
	key    string
}

func (p *errPath) child(key string) *errPath { return &errPath{parent: p, key: key} }

func (p *errPath) String() string {
	var keys []string
	for ; p != nil; p = p.parent {
		keys = append(keys, p.key)
	}
	var b strings.Builder
	for i := len(keys) - 1; i >= 0; i-- {
		if i < len(keys)-1 && !strings.HasPrefix(keys[i], "[") {
			b.WriteByte('.')
		}
		b.WriteString(keys[i])
	}
	return b.String()
}

// isFieldFilter reports whether md holds operators (Eq, In, ...) rather than nested filters.
func isFieldFilter(md protoreflect.MessageDescriptor) bool {
	fields := md.Fields()
	for i := range fields.Len() {
		if operatorFields[filter.Capitalize(fields.Get(i).JSONName())] {
			return true
		}
	}
	return false
}

// operatorFields are the fields of a field filter message that hold operands.
var operatorFields = map[string]bool{
	"Eq": true, "Neq": true, "Lt": true, "Lte": true, "Gt": true, "Gte": true,
	"In": true, "NotIn": true, "IsNull": true, "Contains": true, "StartsWith": true,
	"EndsWith": true, "Fold": true,
}

// hollow reports whether v is a message that is set but has every field unset or an
// empty list: pruning would remove it, and the condition around it with it.
func hollow(v reflect.Value) bool {
	if v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		return false
	}
	v = v.Elem()
	for i := range v.NumField() {
		f := v.Field(i)
		if !v.Type().Field(i).IsExported() || f.IsZero() || (f.Kind() == reflect.Slice && f.Len() == 0) {
			continue
		}
		return false
	}
	return true
}

// toRawMap converts a proto message to a camelCase map without any transformations
func toRawMap[T proto.Message](protoFilter T) (map[string]any, error) {
	// Not EmitUnpopulated: it writes an operator without optional at its zero value,
	// adding "Eq: ''" or "Gt: 0" that the client never sent. Fields with presence
	// (optional, oneof, messages) are written whenever they are set, zero or not.
	data, err := protojson.Marshal(protoFilter)
	if err != nil {
		return nil, errors.Wrap(err, "marshal proto to json")
	}

	var camelCaseMap map[string]any
	if err := json.Unmarshal(data, &camelCaseMap); err != nil {
		return nil, errors.Wrap(err, "unmarshal json to map")
	}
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
	// The descriptor itself, not the Go type (every dynamicpb message shares one) nor
	// its full name (a descriptor reloaded at run time keeps the name, not the fields).
	message protoreflect.MessageDescriptor
	keyPath string
}

type typeInfo struct {
	// enum is the field's enum type, from its descriptor rather than the global
	// registry, which has no enums of descriptors loaded at run time.
	enum    protoreflect.EnumType
	isList  bool
	isBytes bool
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

// findField finds the field a key path names through the message descriptor, which
// also sees oneof members (a Go struct holds those behind an interface).
func findField(md protoreflect.MessageDescriptor, segments filter.KeyPath) protoreflect.FieldDescriptor {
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
	return fd
}

func getTypeInfo(model proto.Message, keyPath string, segments filter.KeyPath) *typeInfo {
	if model == nil || keyPath == "" {
		return nil
	}

	key := typeCacheKey{
		message: model.ProtoReflect().Descriptor(),
		keyPath: keyPath,
	}

	cache := getTypeInfoCache()
	if cached, ok := cache.Get(key); ok {
		return cached
	}

	fd := findField(model.ProtoReflect().Descriptor(), segments)
	info := &typeInfo{}
	if fd != nil {
		info.isList = fd.IsList()
		// protojson writes the BytesValue wrapper as base64 text too.
		info.isBytes = fd.Kind() == protoreflect.BytesKind ||
			(fd.Message() != nil && fd.Message().FullName() == "google.protobuf.BytesValue")
		if fd.Enum() != nil {
			info.enum = dynamicpb.NewEnumType(fd.Enum())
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
		if info != nil && info.isBytes {
			// protojson writes bytes as base64 text; the column holds the bytes.
			converted, err := decodeBytes(outputValue)
			if err != nil {
				return nil, errors.Wrapf(err, "field %s", keyPath)
			}
			return &filter.TransformOutput{Key: outputKey, Value: converted}, nil
		}
		if info == nil || info.enum == nil {
			return &filter.TransformOutput{Key: outputKey, Value: outputValue}, nil
		}

		// The value is converted from the enum name already in the map. Reading it back
		// from the message by key path would be wrong: empty items are pruned from And
		// and Or, so an index in the map can point at a different item of the message.
		if !info.isList {
			converted, err := enumFromName(info.enum, outputValue)
			if err != nil {
				return nil, errors.Wrapf(err, "field %s", keyPath)
			}
			outputValue = converted
		}

		if info.isList {
			names, ok := outputValue.([]any)
			if !ok {
				return nil, errors.Errorf("field %s: expected a list of enum values, got %T", keyPath, outputValue)
			}
			converted := make([]any, 0, len(names))
			for i, name := range names {
				c, err := enumFromName(info.enum, name)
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

// decodeBytes turns the base64 text protojson writes for a bytes field, or a list of
// them, back into bytes.
func decodeBytes(v any) (any, error) {
	switch v := v.(type) {
	case string:
		return base64.StdEncoding.DecodeString(v)
	case []any:
		out := make([]any, 0, len(v))
		for i, item := range v {
			b, err := decodeBytes(item)
			if err != nil {
				return nil, errors.Wrapf(err, "index %d", i)
			}
			out = append(out, b)
		}
		return out, nil
	default:
		return nil, errors.Errorf("expected base64 bytes, got %T", v)
	}
}

// enumFromName converts an enum name as protojson writes it (PRODUCT_STATUS_DRAFT)
// to the value without the type prefix (DRAFT).
func enumFromName(enumType protoreflect.EnumType, v any) (string, error) {
	name, ok := v.(string)
	if !ok {
		// protojson writes a number for a value the enum does not define.
		return "", errors.Errorf("invalid enum value %v", v)
	}
	value := enumType.Descriptor().Values().ByName(protoreflect.Name(name))
	if value == nil {
		return "", errors.Errorf("invalid enum value %s", name)
	}
	return protorelay.ParseEnum(enumType.New(value.Number()))
}
