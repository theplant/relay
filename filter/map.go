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

// ToMap converts a filter to a map[string]any.
//
// WARNING: an empty, non-nil In or Or is refused, and so is a field filter that is
// set but has no operator, which is what {In: nil} alone amounts to. A nil In or Or
// next to another operator is dropped, exactly like one that was never set. A
// restriction the server must enforce belongs in a Where on the db, not in v.
func ToMap(v any) (map[string]any, error) {
	if v == nil {
		return nil, nil
	}
	data, err := jsoniterForFilter.Marshal(v)
	if err != nil {
		return nil, errors.Wrap(err, "marshal filter")
	}
	var filterMap map[string]any
	if err := jsoniterForFilter.Unmarshal(data, &filterMap); err != nil {
		return nil, errors.Wrap(err, "unmarshal filter to map")
	}
	if err := pruneFilter(filterMap, ""); err != nil {
		return nil, err
	}
	return filterMap, nil
}

// pruneFilter removes the unset parts of a filter map (nil values, and empty lists
// that only say a field was not set) and refuses whatever removing would widen the
// query instead:
//
//   - an empty In or Or, which matches nothing. A server that builds In from the IDs
//     a caller may see would otherwise return the whole table to a caller who may see
//     none. A nil list still means "not set".
//   - a nested filter that holds no condition once its unset parts are gone: a field
//     filter around a nil In or an empty NotIn, a Not around an empty And, an empty
//     And or Or item. Dropping it would drop the condition around it too, and under
//     a Not that turns "match nothing" into "match everything".
//
// The root map may end up empty: that is no filter. Operator values are not filters
// and are left as they are.
func pruneFilter(m map[string]any, path string) error {
	for k, v := range m {
		p := k
		if path != "" {
			p = path + "." + k
		}
		switch val := v.(type) {
		case nil:
			delete(m, k)
		case []any:
			if len(val) == 0 {
				if k == "In" || k == "Or" {
					return errors.Errorf("filter %s is an empty list, which matches nothing; leave it nil to not filter", p)
				}
				delete(m, k)
				continue
			}
			if operatorKeys[k] {
				continue
			}
			for _, item := range val {
				sub, ok := item.(map[string]any)
				if !ok {
					continue // gormfilter refuses it with a clearer message
				}
				if err := pruneFilter(sub, p); err != nil {
					return err
				}
				if !holdsCondition(sub) {
					return errors.Errorf("filter %s has an empty item, which is true for every row; remove it", p)
				}
			}
		case map[string]any:
			if operatorKeys[k] {
				continue
			}
			if err := pruneFilter(val, p); err != nil {
				return err
			}
			if !holdsCondition(val) {
				return errors.Errorf("field %q filter has no operators specified; leave it nil to not filter", p)
			}
		}
	}
	return nil
}

// holdsCondition reports whether a pruned filter map has anything but Fold, which is
// a modifier, not a condition.
func holdsCondition(m map[string]any) bool {
	for k := range m {
		if k != "Fold" {
			return true
		}
	}
	return false
}

// operatorKeys are the keys whose values are operands, not nested filters.
var operatorKeys = map[string]bool{
	"Eq": true, "Neq": true, "Lt": true, "Lte": true, "Gt": true, "Gte": true,
	"In": true, "NotIn": true, "IsNull": true, "Contains": true, "StartsWith": true,
	"EndsWith": true, "Fold": true,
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
