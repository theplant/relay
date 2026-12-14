package filter

import (
	"fmt"
	"strings"

	"github.com/pkg/errors"
	"github.com/samber/lo"
)

// KeyType represents the type of a filter key
type KeyType string

const (
	// KeyTypeLogical represents a logical operator key (And, Or, Not)
	KeyTypeLogical KeyType = "LOGICAL"

	// KeyTypeField represents a scalar field filter key (Name, Code, CategoryID, etc.)
	KeyTypeField KeyType = "FIELD"

	// KeyTypeRelationship represents a relationship filter key (Category, Author, etc.)
	KeyTypeRelationship KeyType = "RELATIONSHIP"

	// KeyTypeOperator represents a filter operator key (Eq, Contains, In, Gt, etc.)
	KeyTypeOperator KeyType = "OPERATOR"

	// KeyTypeModifier represents a modifier key that changes operator behavior (Fold, etc.)
	KeyTypeModifier KeyType = "MODIFIER"
)

type KeyPath []string

func (k KeyPath) Last() string {
	if len(k) == 0 {
		return ""
	}
	return k[len(k)-1]
}

// String returns a human-readable representation of the key path.
// Array indices like "[0]" are appended directly without a dot separator.
// Example: ["And", "[0]", "Name", "Eq"] -> "And[0].Name.Eq"
func (k KeyPath) String() string {
	if len(k) == 0 {
		return ""
	}

	var sb strings.Builder
	for i, part := range k {
		if strings.HasPrefix(part, "[") {
			sb.WriteString(part)
		} else {
			if i > 0 {
				sb.WriteString(".")
			}
			sb.WriteString(part)
		}
	}
	return sb.String()
}

// TransformInput provides input information for transformation
type TransformInput struct {
	KeyPath    KeyPath
	KeyType    KeyType
	Value      any
	Containers []any // Containers[i] is the container that holds KeyPath[i]
}

func (t *TransformInput) Root() any {
	if len(t.Containers) == 0 {
		return nil
	}
	return t.Containers[0]
}

func (t *TransformInput) RootMap() map[string]any {
	m, _ := t.Root().(map[string]any)
	return m
}

func (t *TransformInput) Current() any {
	if len(t.Containers) == 0 {
		return nil
	}
	return t.Containers[len(t.Containers)-1]
}

func (t *TransformInput) CurrentMap() map[string]any {
	m, _ := t.Current().(map[string]any)
	return m
}

func (t *TransformInput) Parent() any {
	if len(t.Containers) < 2 {
		return nil
	}
	return t.Containers[len(t.Containers)-2]
}

func (t *TransformInput) ParentMap() map[string]any {
	m, _ := t.Parent().(map[string]any)
	return m
}

func (t *TransformInput) ContainerAt(index int) any {
	if index < 0 || index >= len(t.Containers) {
		return nil
	}
	return t.Containers[index]
}

// TransformOutput represents the result of transformation.
// Return nil or empty Key to skip this key.
type TransformOutput struct {
	Key   string
	Value any
}

func (o *TransformOutput) skip() bool {
	return o == nil || o.Key == ""
}

// TransformFunc is a function that transforms keys and values.
type TransformFunc func(input *TransformInput) (*TransformOutput, error)

// transformMaxNesting bounds any map given to Transform; see Transform.
const transformMaxNesting = 1000

// Transform applies transformations to a filter map.
//
// A copy of the input is pruned like ToMap's (the input itself is only read) and refused where pruning would widen
// the query (see ToMap). The output is checked again, because a hook can rename or
// skip keys: a field filter a hook left empty (say, its condition was moved to a
// sibling key) is dropped, but an And/Or item, a Not or the whole filter left with
// no condition is refused, since dropping it would widen the result.
//
// A map nested more than 1000 levels deep is refused before anything else: each hook
// call gets the key path so far, so the work grows with the square of the depth. ToMap
// and protofilter.ToMap bound the depth much lower through ComplexityLimits.MaxNesting.
func Transform(sourceMap map[string]any, transform TransformFunc) (Map, error) {
	if sourceMap == nil {
		return nil, nil
	}
	if err := checkNesting(sourceMap, transformMaxNesting); err != nil {
		return nil, err
	}
	sourceMap = cloneFilter(sourceMap).(map[string]any)
	if err := pruneFilter(sourceMap, nil, false); err != nil {
		return nil, err
	}
	rootMap := make(map[string]any)
	if err := transformMap(sourceMap, rootMap, nil, nil, transform); err != nil {
		return nil, err
	}
	if err := pruneFilter(rootMap, nil, true); err != nil {
		return nil, err
	}
	if len(rootMap) == 0 && len(sourceMap) > 0 {
		return nil, errors.New("filter has no condition left after transform, which is true for every row")
	}
	return Map(rootMap), nil
}

func transformMap(
	sourceMap map[string]any,
	targetMap map[string]any,
	parentPath []string,
	parentContainers []any,
	transform TransformFunc,
) error {
	for key, value := range sourceMap {
		if value == nil {
			continue
		}

		currentPath := appendPath(parentPath, key)
		currentContainers := appendContainer(parentContainers, targetMap)

		lowerKey := strings.ToLower(key)
		isLogical := lowerKey == "and" || lowerKey == "or" || lowerKey == "not"

		if isLogical {
			if err := handleLogical(lowerKey, value, currentPath, currentContainers, transform); err != nil {
				return err
			}
			continue
		}

		valueMap, ok := value.(map[string]any)
		if !ok {
			return errors.Errorf("field %s value should be map[string]any, got %T", key, value)
		}

		isRelationship := isRelationshipFilterMap(valueMap)
		keyType := KeyTypeField
		if isRelationship {
			keyType = KeyTypeRelationship
		}

		input := &TransformInput{
			KeyPath:    currentPath,
			KeyType:    keyType,
			Value:      value,
			Containers: currentContainers,
		}
		output, err := transform(input)
		if err != nil {
			return errors.Wrapf(err, "transform key %s", strings.Join(currentPath, "."))
		}

		if output.skip() {
			continue
		}

		if isRelationship {
			nestedResult := make(map[string]any)
			if err := transformMap(valueMap, nestedResult, currentPath, currentContainers, transform); err != nil {
				return errors.Wrapf(err, "field %s", key)
			}
			if err := setKey(targetMap, output.Key, nestedResult, currentPath); err != nil {
				return err
			}
		} else {
			fieldResult := make(map[string]any)
			for opKey, opValue := range valueMap {
				opPath := appendPath(currentPath, opKey)
				opContainers := appendContainer(currentContainers, fieldResult)
				keyType := KeyTypeOperator
				if strings.ToLower(opKey) == "fold" {
					keyType = KeyTypeModifier
				}
				opInput := &TransformInput{
					KeyPath:    opPath,
					KeyType:    keyType,
					Value:      opValue,
					Containers: opContainers,
				}
				opOutput, err := transform(opInput)
				if err != nil {
					return errors.Wrapf(err, "transform key %s", strings.Join(opPath, "."))
				}
				if !opOutput.skip() {
					if err := setKey(fieldResult, opOutput.Key, opOutput.Value, opPath); err != nil {
						return err
					}
				}
			}
			if err := setKey(targetMap, output.Key, fieldResult, currentPath); err != nil {
				return err
			}
		}
	}
	return nil
}

func handleLogical(
	lowerKey string,
	value any,
	currentPath []string,
	currentContainers []any,
	transform TransformFunc,
) error {
	input := &TransformInput{
		KeyPath:    currentPath,
		KeyType:    KeyTypeLogical,
		Value:      value,
		Containers: currentContainers,
	}
	output, err := transform(input)
	if err != nil {
		return err
	}

	if output.skip() {
		return nil
	}

	targetMap := input.CurrentMap()
	pathStr := strings.Join(currentPath, ".")
	switch lowerKey {
	case "and", "or":
		filterList, ok := value.([]any)
		if !ok {
			return errors.Errorf("logical filter %s should be []any, got %T", pathStr, value)
		}

		transformedList := make([]any, 0, len(filterList))
		for i, item := range filterList {
			subMap, ok := item.(map[string]any)
			if !ok {
				return errors.Errorf("logical filter %s item at index %d should be map[string]any, got %T", pathStr, i, item)
			}

			result := make(map[string]any)
			itemPath := appendPath(currentPath, fmt.Sprintf("[%d]", i))
			itemContainers := appendContainer(currentContainers, transformedList)
			if err := transformMap(subMap, result, itemPath, itemContainers, transform); err != nil {
				return errors.Wrapf(err, "index %d", i)
			}
			transformedList = append(transformedList, result)
		}
		if err := setKey(targetMap, output.Key, transformedList, currentPath); err != nil {
			return err
		}

	case "not":
		subMap, ok := value.(map[string]any)
		if !ok {
			return errors.Errorf("logical filter %s should be map[string]any, got %T", pathStr, value)
		}

		result := make(map[string]any)
		if err := transformMap(subMap, result, currentPath, currentContainers, transform); err != nil {
			return err
		}
		if err := setKey(targetMap, output.Key, result, currentPath); err != nil {
			return err
		}
	}

	return nil
}

// setKey refuses a key that another key of the same map already became (userId and
// user_id both become UserID): they are two conditions, and keeping one drops the other.
func setKey(m map[string]any, key string, value any, path []string) error {
	if _, ok := m[key]; ok {
		return errors.Errorf("filter %s: more than one key would become %q", strings.Join(path, "."), key)
	}
	m[key] = value
	return nil
}

func appendPath(parent []string, key string) []string {
	return append(append([]string(nil), parent...), key)
}

func appendContainer(parent []any, container any) []any {
	return append(append([]any(nil), parent...), container)
}

var knownKeys = map[string]bool{
	"eq":          true,
	"neq":         true,
	"in":          true,
	"not_in":      true,
	"contains":    true,
	"starts_with": true,
	"ends_with":   true,
	"gt":          true,
	"gte":         true,
	"lt":          true,
	"lte":         true,
	"between":     true,
	"is_null":     true,
	"fold":        true,
}

func isRelationshipFilterMap(m map[string]any) bool {
	if len(m) == 0 {
		return false
	}

	for key := range m {
		snakeKey := lo.SnakeCase(key)
		if !knownKeys[snakeKey] {
			return true
		}
	}

	return false
}

// Capitalize simply capitalizes the first letter without acronym handling
func Capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// Initialisms is a set of common initialisms for identifier naming.
// Based on https://github.com/dominikh/go-tools/blob/master/config/example.conf
// This is the canonical list from staticcheck.
var Initialisms = map[string]bool{
	"acl":   true,
	"amqp":  true,
	"api":   true,
	"ascii": true,
	"cpu":   true,
	"css":   true,
	"db":    true,
	"dns":   true,
	"eof":   true,
	"gid":   true,
	"guid":  true,
	"html":  true,
	"http":  true,
	"https": true,
	"id":    true,
	"ip":    true,
	"json":  true,
	"qps":   true,
	"ram":   true,
	"rpc":   true,
	"rtp":   true,
	"sip":   true,
	"sla":   true,
	"smtp":  true,
	"sql":   true,
	"ssh":   true,
	"tcp":   true,
	"tls":   true,
	"ts":    true,
	"ttl":   true,
	"udp":   true,
	"ui":    true,
	"uid":   true,
	"uri":   true,
	"url":   true,
	"utf8":  true,
	"uuid":  true,
	"vm":    true,
	"xml":   true,
	"xmpp":  true,
	"xsrf":  true,
	"xss":   true,
}

// SmartPascalCase converts a string to PascalCase with proper handling of common acronyms.
// It handles consecutive uppercase letters specially: a sequence like "HTMLParser" is split
// into "HTML" + "Parser" rather than individual letters.
// Uses Initialisms from staticcheck.
func SmartPascalCase(s string) string {
	if s == "" {
		return s
	}

	words := lo.Words(s)

	var result strings.Builder
	for _, word := range words {
		if len(word) == 0 {
			continue
		}
		lower := strings.ToLower(word)
		if Initialisms[lower] {
			result.WriteString(strings.ToUpper(word))
		} else {
			result.WriteString(strings.ToUpper(word[:1]) + strings.ToLower(word[1:]))
		}
	}

	return result.String()
}

// WithSmartPascalCase creates a transform hook that uses SmartPascalCase for all keys
// the transform it wraps keeps; a key that transform skips stays skipped.
func WithSmartPascalCase() func(next TransformFunc) TransformFunc {
	return func(next TransformFunc) TransformFunc {
		return func(input *TransformInput) (*TransformOutput, error) {
			output, err := next(input)
			if err != nil {
				return nil, err
			}
			if output.skip() {
				return output, nil
			}
			output.Key = SmartPascalCase(input.KeyPath.Last())
			return output, nil
		}
	}
}

// cloneFilter copies the maps and lists of a filter, so pruning the copy leaves the
// caller's filter, which may be shared across requests, untouched.
func cloneFilter(v any) any {
	switch val := v.(type) {
	case map[string]any:
		m := make(map[string]any, len(val))
		for k, item := range val {
			m[k] = cloneFilter(item)
		}
		return m
	case []any:
		l := make([]any, len(val))
		for i, item := range val {
			l[i] = cloneFilter(item)
		}
		return l
	default:
		return v
	}
}
