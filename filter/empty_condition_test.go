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
