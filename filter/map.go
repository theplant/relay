package filter

import (
	"encoding/json"
	"strconv"
	"strings"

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
	// Checked before serializing, with or without limits: encoding a map costs more
	// the deeper it is.
	var root map[string]any
	switch m := v.(type) {
	case Map:
		root = m
	case map[string]any:
		root = m
	}
	var maxNesting int
	if options.complexityLimits != nil {
		maxNesting = options.complexityLimits.MaxNesting
	}
	if err := checkNesting(root, maxNesting); err != nil {
		return nil, err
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
	if err := pruneFilter(filterMap, nil, false); err != nil {
		return nil, err
	}
	if err := CheckComplexity(filterMap, options.complexityLimits); err != nil {
		return nil, err
	}
	return Map(filterMap), nil
}

// restoreNumbers turns every json.Number back into a float64, as a plain decode gives,
// except an integer a float64 cannot hold exactly (beyond 2^53), which stays an int64,
// or a uint64 when it is above the int64 range.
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
		// Compare against 2^53 directly: converting float64(x) back is out of range at
		// the edges (MaxInt64, MaxUint64), and the result depends on the platform.
		if i, err := val.Int64(); err == nil {
			if i > 1<<53 || i < -(1<<53) {
				return i
			}
		} else if u, err := strconv.ParseUint(val.String(), 10, 64); err == nil {
			return u // above the int64 range only a uint64 can hold it
		}
		f, _ := val.Float64()
		return f
	}
	return v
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
// With dropEmptyFields, a field or relationship filter that holds no condition is
// dropped instead of refused; Transform uses it for its output, where a hook may
// have moved a field's condition elsewhere. An empty Not or And/Or item is still
// refused. Keys match in any case (in, In, not_in, NotIn).
//
// The root map may end up empty: that is no filter. Operator values are not filters
// and are left as they are.
func pruneFilter(m map[string]any, path *errPath, dropEmptyFields bool) error {
	for k, v := range m {
		p := path.child(k)
		name := pascalKey(k)
		switch val := v.(type) {
		case nil:
			delete(m, k)
		case []any:
			if len(val) == 0 {
				if name == "In" || name == "Or" {
					return errors.Errorf("filter %s is an empty list, which matches nothing; leave it nil to not filter", p)
				}
				// An empty operand list or And holds no condition. Anywhere else a list is
				// malformed: leave it for the caller to refuse rather than drop a filter.
				if operatorKeys[name] || name == "And" {
					delete(m, k)
				}
				continue
			}
			if operatorKeys[name] {
				continue
			}
			for _, item := range val {
				sub, ok := item.(map[string]any)
				if !ok {
					continue // gormfilter refuses it with a clearer message
				}
				if err := pruneFilter(sub, p, dropEmptyFields); err != nil {
					return err
				}
				if !holdsCondition(sub) {
					return errors.Errorf("filter %s has an empty item, which is true for every row; remove it", p)
				}
			}
		case map[string]any:
			if operatorKeys[name] {
				continue
			}
			if err := pruneFilter(val, p, dropEmptyFields); err != nil {
				return err
			}
			if !holdsCondition(val) {
				if dropEmptyFields && name != "Not" {
					delete(m, k)
					continue
				}
				return errors.Errorf("field %q filter has no operators specified; leave it nil to not filter", p)
			}
		}
	}
	return nil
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

// holdsCondition reports whether a pruned filter map has anything but Fold, which is
// a modifier, not a condition.
func holdsCondition(m map[string]any) bool {
	for k := range m {
		if pascalKey(k) != "Fold" {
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
