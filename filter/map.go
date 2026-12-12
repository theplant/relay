package filter

import (
	"encoding/json"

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
	// Numbers decode as json.Number so integers above 2^53 survive; see restoreNumbers.
	UseNumber: true,
}.Froze()

// Map is a filter map whose keys were produced by server code: ToMap from a typed
// filter struct, or protofilter.ToMap from a proto message. Transform also returns a
// Map but keeps whatever keys its input and hook give it, so call it only on a map
// whose keys the server controls. gormfilter.Scope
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
//
// WARNING: an empty, non-nil In or Or is refused, and so is a field filter that is
// set but has no operator, which is what {In: nil} alone amounts to. A nil In or Or
// next to another operator is dropped, exactly like one that was never set. A
// restriction the server must enforce belongs in a Where on the db, not in v.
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
	restoreNumbers(filterMap)
	if err := rejectEmptyLists(filterMap, ""); err != nil {
		return nil, err
	}
	prune(filterMap)
	if err := CheckComplexity(filterMap, options.complexityLimits); err != nil {
		return nil, err
	}
	return Map(filterMap), nil
}

// restoreNumbers turns every json.Number back into a float64, as a plain decode gives,
// except an integer a float64 cannot hold exactly (beyond 2^53), which stays an int64.
// Without that, an Eq on such an ID would be rounded and match a neighbouring row.
func restoreNumbers(v any) any {
	switch val := v.(type) {
	case map[string]any:
		for k, item := range val {
			val[k] = restoreNumbers(item)
		}
	case []any:
		for i, item := range val {
			val[i] = restoreNumbers(item)
		}
	case json.Number:
		if i, err := val.Int64(); err == nil && int64(float64(i)) != i {
			return i
		}
		f, _ := val.Float64()
		return f
	}
	return v
}

// rejectEmptyLists refuses an In or Or that is an empty, non-nil list. Such a list
// matches nothing, but pruning would drop it and the filter would then match every
// row: a server that builds In from the IDs a caller may see would return the whole
// table to a caller who may see none. A nil list still means "not set".
//
// It also refuses a nested filter that is set but holds no condition, which is what a
// field filter built around a nil In looks like: {ID: &filter.Int{In: nil}} is an ID
// filter with nothing in it, not the absence of one. Pruning would drop it too.
// An empty item of And or Or is refused as well: pruning it narrows an Or, and under
// a Not that widens the result, so Not{Or: [{}]} would match every row.
//
// Operator values are not filters and are not looked into.
func rejectEmptyLists(v any, path string) error {
	val, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	for k, item := range val {
		p := k
		if path != "" {
			p = path + "." + k
		}
		list, isList := item.([]any)
		if isList && len(list) == 0 && (k == "In" || k == "Or") {
			return errors.Errorf("filter %s is an empty list, which matches nothing; leave it nil to not filter", p)
		}
		if operatorKeys[k] {
			continue
		}
		if hollow(item) {
			return errors.Errorf("field %q filter has no operators specified; leave it nil to not filter", p)
		}
		for _, sub := range list {
			if hollow(sub) {
				return errors.Errorf("filter %s has an empty item, which is true for every row; remove it", p)
			}
			if err := rejectEmptyLists(sub, p); err != nil {
				return err
			}
		}
		if err := rejectEmptyLists(item, p); err != nil {
			return err
		}
	}
	return nil
}

// operatorKeys are the keys whose values are operands, not nested filters.
var operatorKeys = map[string]bool{
	"Eq": true, "Neq": true, "Lt": true, "Lte": true, "Gt": true, "Gte": true,
	"In": true, "NotIn": true, "IsNull": true, "Contains": true, "StartsWith": true,
	"EndsWith": true, "Fold": true,
}

// hollow reports whether v is a filter map with no condition in it. Fold alone is a
// modifier, not a condition.
func hollow(v any) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	for k, item := range m {
		if item != nil && k != "Fold" {
			return false
		}
	}
	return true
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
