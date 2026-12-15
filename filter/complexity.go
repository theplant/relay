package filter

import (
	"strings"

	"github.com/pkg/errors"
)

// ComplexityLimits defines limits for filter complexity.
// A value of 0 means no limit for that metric.
type ComplexityLimits struct {
	MaxDepth            int // Maximum nesting depth of relationship filters
	MaxTotalFields      int // Maximum total number of field filters
	MaxLogicalOperators int // Maximum number of logical operators (And/Or/Not)
	MaxLogicalDepth     int // Maximum nesting depth of logical operators
	MaxOrBranches       int // Maximum branches in a single Or operator
	MaxListLength       int // Maximum values in a single list operand such as In or NotIn
	// MaxNesting is the deepest nesting of objects, the filter itself being 1 and
	// operand values counted too. It is checked before anything else walks the filter,
	// so a client cannot make the other checks do work that grows with the depth.
	// Unlike the other fields, 0 does not mean no limit: 0, or a value above
	// HardMaxNesting, means HardMaxNesting.
	MaxNesting int
}

// ComplexityResult contains the calculated complexity metrics of a filter.
type ComplexityResult struct {
	Depth            int // Deepest nesting level reached
	TotalFields      int // Total number of field filters
	LogicalOperators int // Total number of logical operators
	LogicalDepth     int // Deepest logical operator nesting
	OrBranches       int // Maximum branches found in any Or operator
	ListLength       int // Longest list operand found in any field filter
}

// Predefined complexity limits
var (
	// DefaultLimits provides reasonable defaults for most use cases.
	DefaultLimits = &ComplexityLimits{
		MaxDepth:            3,
		MaxTotalFields:      10,
		MaxLogicalOperators: 5,
		MaxLogicalDepth:     2,
		MaxOrBranches:       3,
		MaxListLength:       100,
		MaxNesting:          32,
	}

	// StrictLimits provides tighter limits for security-sensitive contexts.
	StrictLimits = &ComplexityLimits{
		MaxDepth:            2,
		MaxTotalFields:      5,
		MaxLogicalOperators: 3,
		MaxLogicalDepth:     1,
		MaxOrBranches:       2,
		MaxListLength:       20,
		MaxNesting:          32,
	}

	// RelaxedLimits provides looser limits for trusted/internal use.
	RelaxedLimits = &ComplexityLimits{
		MaxDepth:            5,
		MaxTotalFields:      20,
		MaxLogicalOperators: 10,
		MaxLogicalDepth:     3,
		MaxOrBranches:       5,
		MaxListLength:       1000,
		MaxNesting:          32,
	}
)

// CheckComplexity validates that a filter map doesn't exceed the specified limits.
// Returns an error describing which limit was exceeded, or nil if within limits.
// If limits is nil, no validation is performed.
func CheckComplexity(filterMap map[string]any, limits *ComplexityLimits) error {
	if limits == nil {
		return nil
	}
	if err := checkNesting(filterMap, limits.MaxNesting); err != nil {
		return err
	}

	result, err := CalculateComplexity(filterMap)
	if err != nil {
		return err
	}

	if limits.MaxDepth > 0 && result.Depth > limits.MaxDepth {
		return errors.Errorf("filter depth %d exceeds limit %d", result.Depth, limits.MaxDepth)
	}
	if limits.MaxTotalFields > 0 && result.TotalFields > limits.MaxTotalFields {
		return errors.Errorf("filter field count %d exceeds limit %d", result.TotalFields, limits.MaxTotalFields)
	}
	if limits.MaxLogicalOperators > 0 && result.LogicalOperators > limits.MaxLogicalOperators {
		return errors.Errorf("filter logical operator count %d exceeds limit %d", result.LogicalOperators, limits.MaxLogicalOperators)
	}
	if limits.MaxLogicalDepth > 0 && result.LogicalDepth > limits.MaxLogicalDepth {
		return errors.Errorf("filter logical nesting depth %d exceeds limit %d", result.LogicalDepth, limits.MaxLogicalDepth)
	}
	if limits.MaxOrBranches > 0 && result.OrBranches > limits.MaxOrBranches {
		return errors.Errorf("filter Or branches %d exceeds limit %d", result.OrBranches, limits.MaxOrBranches)
	}
	if limits.MaxListLength > 0 && result.ListLength > limits.MaxListLength {
		return errors.Errorf("filter list length %d exceeds limit %d", result.ListLength, limits.MaxListLength)
	}

	return nil
}

// CalculateComplexity analyzes a filter map and returns its complexity metrics.
func CalculateComplexity(filterMap map[string]any) (*ComplexityResult, error) {
	result := &ComplexityResult{}
	if err := calculateComplexityRecursive(filterMap, 1, 0, result); err != nil {
		return nil, err
	}
	return result, nil
}

func calculateComplexityRecursive(m map[string]any, depth int, logicalDepth int, result *ComplexityResult) error {
	if depth > result.Depth {
		result.Depth = depth
	}
	if logicalDepth > result.LogicalDepth {
		result.LogicalDepth = logicalDepth
	}

	for key, value := range m {
		if value == nil {
			continue
		}

		lowerKey := strings.ToLower(key)

		switch lowerKey {
		case "and", "or", "not":
			result.LogicalOperators++
			if err := handleLogicalComplexity(key, lowerKey, value, depth, logicalDepth+1, result); err != nil {
				return err
			}
		default:
			valueMap, ok := value.(map[string]any)
			if !ok {
				return errors.Errorf("invalid filter: expected map for key %q, got %T", key, value)
			}

			if isRelationshipFilterMap(valueMap) {
				// Relationship filter - recurse with increased depth
				if err := calculateComplexityRecursive(valueMap, depth+1, logicalDepth, result); err != nil {
					return err
				}
			} else {
				// Field filter - count it
				result.TotalFields++
				for _, operand := range valueMap {
					if list, ok := operand.([]any); ok && len(list) > result.ListLength {
						result.ListLength = len(list)
					}
				}
			}
		}
	}

	return nil
}

func handleLogicalComplexity(key, lowerKey string, value any, depth int, logicalDepth int, result *ComplexityResult) error {
	if logicalDepth > result.LogicalDepth {
		result.LogicalDepth = logicalDepth
	}

	switch lowerKey {
	case "and", "or":
		list, ok := value.([]any)
		if !ok {
			return errors.Errorf("invalid filter: expected array for key %q, got %T", key, value)
		}

		if lowerKey == "or" && len(list) > result.OrBranches {
			result.OrBranches = len(list)
		}

		for i, item := range list {
			subMap, ok := item.(map[string]any)
			if !ok {
				return errors.Errorf("invalid filter: expected map for %s[%d], got %T", key, i, item)
			}
			if err := calculateComplexityRecursive(subMap, depth, logicalDepth, result); err != nil {
				return err
			}
		}

	case "not":
		subMap, ok := value.(map[string]any)
		if !ok {
			return errors.Errorf("invalid filter: expected map for key %q, got %T", key, value)
		}
		if err := calculateComplexityRecursive(subMap, depth, logicalDepth, result); err != nil {
			return err
		}
	}

	return nil
}

// HardMaxNesting caps the nesting of any filter, whatever the limits say (none, or a
// MaxNesting of 0 or above it): the walks over a filter are recursive, and some cost
// more per level the deeper they are. No filter written for a real query comes close.
const HardMaxNesting = 1000

// EffectiveMaxNesting is the nesting bound a MaxNesting of limit stands for.
func EffectiveMaxNesting(limit int) int {
	if limit <= 0 || limit > HardMaxNesting {
		return HardMaxNesting
	}
	return limit
}

// checkNesting refuses a filter nested deeper than EffectiveMaxNesting(limit) objects,
// the root being 1. It walks with an explicit stack, so any depth costs one linear pass
// and no call stack.
func checkNesting(root map[string]any, limit int) error {
	limit = EffectiveMaxNesting(limit)
	type level struct {
		v     any
		depth int
	}
	stack := []level{{root, 1}}
	for len(stack) > 0 {
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		var m map[string]any
		switch v := top.v.(type) {
		case Map:
			m = v
		case map[string]any:
			m = v
		case []any:
			for _, item := range v {
				stack = append(stack, level{item, top.depth})
			}
			continue
		default:
			continue
		}
		if top.depth > limit {
			return errors.Errorf("filter is nested more than %d levels deep", limit)
		}
		for _, child := range m {
			stack = append(stack, level{child, top.depth + 1})
		}
	}
	return nil
}
