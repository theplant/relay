package filter_test

import (
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay/filter"
)

type itemFilter struct {
	Or   []*itemFilter
	Name *filter.String
}

func fourBranches() *itemFilter {
	f := &itemFilter{}
	for _, n := range []string{"a", "b", "c", "d"} {
		f.Or = append(f.Or, &itemFilter{Name: &filter.String{Eq: lo.ToPtr(n)}})
	}
	return f
}

// A typed filter usually comes from a client (a GraphQL input, say), so ToMap
// checks it against DefaultLimits unless told otherwise.
func TestToMapChecksComplexity(t *testing.T) {
	_, err := filter.ToMap(fourBranches())
	require.ErrorContains(t, err, "exceeds limit")

	_, err = filter.ToMap(fourBranches(), filter.WithComplexityLimits(filter.RelaxedLimits))
	require.NoError(t, err)

	_, err = filter.ToMap(fourBranches(), filter.WithComplexityLimits(nil))
	require.NoError(t, err, "nil limits turn the check off")
}

// Neq is an operator like Eq, not a relationship to recurse into.
func TestNeqIsAnOperator(t *testing.T) {
	require.NoError(t, filter.CheckComplexity(map[string]any{"name": map[string]any{"neq": "x"}}, filter.DefaultLimits))
	_, err := filter.ToMap(&itemFilter{Name: &filter.String{Neq: lo.ToPtr("x")}})
	require.NoError(t, err)
}

// A float64 holds integers exactly only up to 2^53. Beyond that an Eq on an ID
// would be rounded and match a neighbouring row.
func TestToMapKeepsBigIntegersExact(t *testing.T) {
	type F struct{ ID *filter.Int }
	big := 1<<53 + 1
	m, err := filter.ToMap(&F{ID: &filter.Int{Eq: &big, In: []int{big, 7}}})
	require.NoError(t, err)
	id := m["ID"].(map[string]any)
	require.Equal(t, int64(big), id["Eq"])
	require.Equal(t, []any{int64(big), float64(7)}, id["In"])
}

// An empty In or Or matches nothing. Dropping it, as pruning would, turns a
// filter built from "the IDs this caller may see" into no filter at all.
func TestToMapRefusesEmptyInAndOr(t *testing.T) {
	type F struct {
		ID *filter.Int
		Or []*F
	}
	_, err := filter.ToMap(&F{ID: &filter.Int{In: []int{}}})
	require.ErrorContains(t, err, "filter ID.In is an empty list")
	_, err = filter.ToMap(&F{Or: []*F{}})
	require.ErrorContains(t, err, "filter Or is an empty list")

	// An empty NotIn excludes nothing, so this ID filter holds no condition.
	_, err = filter.ToMap(&F{ID: &filter.Int{In: nil, NotIn: []int{}}, Or: nil})
	require.ErrorContains(t, err, `field "ID" filter has no operators specified`)

	m, err := filter.ToMap(&F{ID: nil, Or: nil})
	require.NoError(t, err)
	require.Empty(t, m)
}

// A nil In is no condition, so a field filter built around nothing else is an empty
// shell. Dropping the shell would match every row; the caller meant "none of these".
func TestToMapRefusesAFieldFilterWithNoCondition(t *testing.T) {
	type F struct {
		ID   *filter.Int
		Name *filter.String
		Or   []*F
	}
	var ids []int
	_, err := filter.ToMap(&F{ID: &filter.Int{In: ids}})
	require.ErrorContains(t, err, `field "ID" filter has no operators specified`)

	_, err = filter.ToMap(&F{Name: &filter.String{Fold: true}})
	require.ErrorContains(t, err, `field "Name" filter has no operators specified`)

	_, err = filter.ToMap(&F{Or: []*F{{ID: &filter.Int{In: ids}}}})
	require.ErrorContains(t, err, `field "Or.ID" filter has no operators specified`)

	m, err := filter.ToMap(&F{})
	require.NoError(t, err)
	require.Empty(t, m)

	m, err = filter.ToMap(&F{ID: &filter.Int{In: ids, Gt: lo.ToPtr(1)}})
	require.NoError(t, err)
	require.Equal(t, filter.Map{"ID": map[string]any{"Gt": float64(1)}}, m)
}

func TestToMapRefusesAnEmptyAndOrItem(t *testing.T) {
	type F struct {
		ID  *filter.Int
		Not *F
		And []*F
		Or  []*F
	}
	_, err := filter.ToMap(&F{Not: &F{Or: []*F{{}}}})
	require.ErrorContains(t, err, `filter Not.Or has an empty item`)

	_, err = filter.ToMap(&F{Or: []*F{{}, {ID: &filter.Int{Eq: lo.ToPtr(1)}}}})
	require.ErrorContains(t, err, `filter Or has an empty item`)
}

// Transform returns a Map that gormfilter.Scope trusts, so it refuses what ToMap refuses.
func TestTransformRefusesEmptyListsAndHollowFilters(t *testing.T) {
	same := func(in *filter.TransformInput) (*filter.TransformOutput, error) {
		return &filter.TransformOutput{Key: in.KeyPath[len(in.KeyPath)-1], Value: in.Value}, nil
	}
	_, err := filter.Transform(map[string]any{"ID": map[string]any{"In": []any{}}}, same)
	require.ErrorContains(t, err, "filter ID.In is an empty list")

	_, err = filter.Transform(map[string]any{"Or": []any{map[string]any{}}}, same)
	require.ErrorContains(t, err, "filter Or has an empty item")
}

// Pruning removes unset parts, and a container left empty by that is refused rather
// than dropped: Not{And: []} is NOT TRUE, and dropping it would match every row.
func TestToMapRefusesWhatPruningWouldEmpty(t *testing.T) {
	type F struct {
		Code *filter.Int
		Not  *F
		And  []*F
		Or   []*F
	}
	_, err := filter.ToMap(&F{Not: &F{And: []*F{}}})
	require.ErrorContains(t, err, `field "Not" filter has no operators specified`)

	_, err = filter.ToMap(&F{Not: &F{Or: []*F{{And: []*F{}}}}})
	require.ErrorContains(t, err, `filter Not.Or has an empty item`)

	_, err = filter.ToMap(&F{Not: &F{Code: &filter.Int{NotIn: []int{}}}})
	require.ErrorContains(t, err, `field "Not.Code" filter has no operators specified`)

	m, err := filter.ToMap(&F{And: []*F{}})
	require.NoError(t, err)
	require.Empty(t, m)
}

// Transform checks the map it produces, so client-style keys and keys a hook skips
// are covered too.
func TestTransformChecksItsOutput(t *testing.T) {
	pascal := filter.WithSmartPascalCase()(func(in *filter.TransformInput) (*filter.TransformOutput, error) {
		return &filter.TransformOutput{Key: in.KeyPath.Last(), Value: in.Value}, nil
	})
	_, err := filter.Transform(map[string]any{"or": []any{}}, pascal)
	require.ErrorContains(t, err, "filter Or is an empty list")
	_, err = filter.Transform(map[string]any{"id": map[string]any{"in": []any{}}}, pascal)
	require.ErrorContains(t, err, "filter ID.In is an empty list")

	skipOwner := func(in *filter.TransformInput) (*filter.TransformOutput, error) {
		if in.KeyPath.Last() == "Owner" {
			return nil, nil
		}
		return &filter.TransformOutput{Key: in.KeyPath.Last(), Value: in.Value}, nil
	}
	_, err = filter.Transform(map[string]any{"Or": []any{map[string]any{"Owner": map[string]any{"Eq": "x"}}}}, skipOwner)
	require.ErrorContains(t, err, "filter Or has an empty item")
	_, err = filter.Transform(map[string]any{"Not": map[string]any{"Owner": map[string]any{"Eq": "bob"}}}, skipOwner)
	require.ErrorContains(t, err, `field "Not" filter has no operators specified`)
}
