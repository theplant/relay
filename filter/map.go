package filter

import (
	jsoniter "github.com/json-iterator/go"
	"github.com/pkg/errors"
)

// TagKey is the tag key used to marshal and unmarshal filter to and from map[string]any.
const TagKey = "~~~filter~~~"

// use strcut field name as key and force emit empty
var jsoniterForFilter = jsoniter.Config{
	EscapeHTML:             true,
	SortMapKeys:            true,
	ValidateJsonRawMessage: true,
	TagKey:                 TagKey,
}.Froze()

// Map is a filter map whose keys were produced by server code: ToMap from a typed
// filter struct, Transform, or protofilter.ToMap from a proto message. gormfilter.Scope
// accepts a Map but refuses a plain map[string]any, because a map decoded straight from a
// client can name any column of the model, including ones the API never returns.
// Convert with Map(m) only when the server built every key of m itself.
type Map map[string]any

// ToMapOption configures ToMap.
type ToMapOption func(*toMapOptions)

type toMapOptions struct {
	complexityLimits *ComplexityLimits
}

// WithComplexityLimits replaces the DefaultLimits ToMap checks against; nil turns the check off.
func WithComplexityLimits(limits *ComplexityLimits) ToMapOption {
	return func(o *toMapOptions) { o.complexityLimits = limits }
}

// ToMap converts a filter to a Map. A typed filter usually comes straight from a
// client, so it is checked against DefaultLimits unless WithComplexityLimits says otherwise.
func ToMap(v any, opts ...ToMapOption) (Map, error) {
	if v == nil {
		return nil, nil
	}
	options := &toMapOptions{complexityLimits: DefaultLimits}
	for _, opt := range opts {
		opt(options)
	}
	data, err := jsoniterForFilter.Marshal(v)
	if err != nil {
		return nil, errors.Wrap(err, "marshal filter")
	}
	var filterMap map[string]any
	if err := jsoniterForFilter.Unmarshal(data, &filterMap); err != nil {
		return nil, errors.Wrap(err, "unmarshal filter to map")
	}
	prune(filterMap)
	if err := CheckComplexity(filterMap, options.complexityLimits); err != nil {
		return nil, err
	}
	return Map(filterMap), nil
}

// Prune recursively removes nil values, empty slices, and empty nested maps.
func Prune(m map[string]any) {
	prune(m)
}

// prune recursively processes a value and returns the pruned result.
// Returns nil if the value should be removed (nil, empty map, or empty slice).
func prune(v any) any {
	if v == nil {
		return nil
	}

	switch val := v.(type) {
	case map[string]any:
		for k, item := range val {
			pruned := prune(item)
			if pruned == nil {
				delete(val, k)
			} else {
				val[k] = pruned
			}
		}
		if len(val) == 0 {
			return nil
		}
		return val

	case []any:
		if len(val) == 0 {
			return nil
		}
		pruned := make([]any, 0, len(val))
		for _, item := range val {
			prunedItem := prune(item)
			if prunedItem != nil {
				pruned = append(pruned, prunedItem)
			}
		}
		if len(pruned) == 0 {
			return nil
		}
		return pruned

	default:
		return v
	}
}
