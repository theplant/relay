package filter_test

import (
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay/filter"
)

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
	require.Equal(t, map[string]any{"ID": map[string]any{"Gt": float64(1)}}, map[string]any(m))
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

func sameKey(in *filter.TransformInput) (*filter.TransformOutput, error) {
	return &filter.TransformOutput{Key: in.KeyPath.Last(), Value: in.Value}, nil
}

// Transform refuses on its input what ToMap refuses, in any key case.
func TestTransformRefusesEmptyListsAndHollowFilters(t *testing.T) {
	_, err := filter.Transform(map[string]any{"ID": map[string]any{"In": []any{}}}, sameKey)
	require.ErrorContains(t, err, "filter ID.In is an empty list")

	_, err = filter.Transform(map[string]any{"Or": []any{map[string]any{}}}, sameKey)
	require.ErrorContains(t, err, "filter Or has an empty item")

	_, err = filter.Transform(map[string]any{"or": []any{}}, sameKey)
	require.ErrorContains(t, err, "filter or is an empty list")

	_, err = filter.Transform(map[string]any{"id": map[string]any{"in": []any{}}}, sameKey)
	require.ErrorContains(t, err, "filter id.in is an empty list")

	_, err = filter.Transform(map[string]any{"id": map[string]any{}}, sameKey)
	require.ErrorContains(t, err, `field "id" filter has no operators specified`)

	_, err = filter.Transform(map[string]any{"not": map[string]any{"name": map[string]any{"fold": true}}}, sameKey)
	require.ErrorContains(t, err, `field "not.name" filter has no operators specified`)
}

// A hook that moves a field's condition to a sibling key leaves the original field
// filter empty. That one is dropped: the condition still applies under the new key.
func TestTransformDropsAFieldFilterAHookMovedElsewhere(t *testing.T) {
	hashEmail := func(in *filter.TransformInput) (*filter.TransformOutput, error) {
		if len(in.KeyPath) >= 2 && in.KeyPath[len(in.KeyPath)-2] == "Email" && in.KeyPath.Last() == "Eq" {
			parent := in.ContainerAt(len(in.Containers) - 2).(map[string]any)
			parent["EmailHash"] = map[string]any{"Eq": "hash(" + in.Value.(string) + ")"}
			return nil, nil
		}
		return sameKey(in)
	}

	m, err := filter.Transform(map[string]any{"Email": map[string]any{"Eq": "a@example.com"}}, hashEmail)
	require.NoError(t, err)
	require.Equal(t, map[string]any{"EmailHash": map[string]any{"Eq": "hash(a@example.com)"}}, map[string]any(m))

	m, err = filter.Transform(map[string]any{"Or": []any{
		map[string]any{"Email": map[string]any{"Eq": "a@example.com"}},
		map[string]any{"Name": map[string]any{"Eq": "bob"}},
	}}, hashEmail)
	require.NoError(t, err)
	require.Equal(t, map[string]any{"Or": []any{
		map[string]any{"EmailHash": map[string]any{"Eq": "hash(a@example.com)"}},
		map[string]any{"Name": map[string]any{"Eq": "bob"}},
	}}, map[string]any(m))
}

// A hook that skips a key can leave an Or item, a Not or the whole filter with no
// condition. Dropping any of those would widen the result, so it is refused.
func TestTransformRefusesWhatAHookLeftWithNoCondition(t *testing.T) {
	skipOwner := func(in *filter.TransformInput) (*filter.TransformOutput, error) {
		if in.KeyPath.Last() == "Owner" {
			return nil, nil
		}
		return sameKey(in)
	}
	_, err := filter.Transform(map[string]any{"Or": []any{
		map[string]any{"Owner": map[string]any{"Eq": "x"}},
		map[string]any{"Name": map[string]any{"Eq": "bob"}},
	}}, skipOwner)
	require.ErrorContains(t, err, "filter Or has an empty item")

	_, err = filter.Transform(map[string]any{"Not": map[string]any{"Owner": map[string]any{"Eq": "bob"}}}, skipOwner)
	require.ErrorContains(t, err, `field "Not" filter has no operators specified`)

	_, err = filter.Transform(map[string]any{"Owner": map[string]any{"Eq": "bob"}}, skipOwner)
	require.ErrorContains(t, err, "no condition left after transform")

	m, err := filter.Transform(map[string]any{}, skipOwner)
	require.NoError(t, err)
	require.Empty(t, m)
}

// Only an operand list or And may be empty and dropped. A Not or a field given an
// empty list is malformed; dropping it would leave no condition, true for every row.
func TestTransformRefusesAnEmptyListWhereAFilterBelongs(t *testing.T) {
	keep := func(in *filter.TransformInput) (*filter.TransformOutput, error) {
		return &filter.TransformOutput{Key: in.KeyPath.Last(), Value: in.Value}, nil
	}
	for _, src := range []map[string]any{
		{"Not": []any{}},
		{"Name": []any{}},
		{"And": []any{map[string]any{"Not": []any{}}}},
		{"Company": map[string]any{"Name": []any{}}},
	} {
		_, err := filter.Transform(src, keep)
		require.Error(t, err, "%v", src)
	}

	m, err := filter.Transform(map[string]any{"And": []any{}, "Name": map[string]any{"NotIn": []any{}, "Eq": "x"}}, keep)
	require.NoError(t, err)
	require.Equal(t, filter.Map{"Name": map[string]any{"Eq": "x"}}, m)
}
