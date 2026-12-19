package protofilter_test

import (
	"strings"
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/filter/protofilter"
	testdatav1 "github.com/theplant/relay/protorelay/testdata/gen/testdata/v1"
)

func TestToMapOfANilFilter(t *testing.T) {
	m, err := protofilter.ToMap((*testdatav1.ProductFilter)(nil))
	require.NoError(t, err)
	assert.Nil(t, m)
}

func TestToMapComplexityLimits(t *testing.T) {
	deep := &testdatav1.ProductFilter{Id: &testdatav1.ProductFilter_IDFilter{Eq: lo.ToPtr("x")}}
	for range filter.DefaultLimits.MaxLogicalDepth + 1 {
		deep = &testdatav1.ProductFilter{Not: deep}
	}

	_, err := protofilter.ToMap(deep)
	require.Error(t, err, "the default limits apply")

	_, err = protofilter.ToMap(deep, protofilter.WithComplexityLimits(nil))
	require.NoError(t, err, "nil turns the check off")

	shallow := &filter.ComplexityLimits{MaxLogicalDepth: 1}
	_, err = protofilter.ToMap(&testdatav1.ProductFilter{Not: &testdatav1.ProductFilter{
		Not: &testdatav1.ProductFilter{Id: &testdatav1.ProductFilter_IDFilter{Eq: lo.ToPtr("x")}},
	}}, protofilter.WithComplexityLimits(shallow))
	require.Error(t, err, "custom limits apply")
}

// Fold changes how a condition compares; on its own it is no condition, and dropping
// the field filter around it would widen the query.
func TestToMapRefusesFoldAlone(t *testing.T) {
	_, err := protofilter.ToMap(&testdatav1.ProductFilter{Not: &testdatav1.ProductFilter{
		Name: &testdatav1.ProductFilter_NameFilter{Fold: true},
	}})
	require.ErrorContains(t, err, "no operators specified")
}

// proto3 enums are open: protojson accepts a number the enum does not define. Such a
// value must be refused, not handed to the database as a number.
func TestToMapRefusesAnUndefinedEnumNumber(t *testing.T) {
	tests := []struct {
		name string
		json string
		want string
	}{
		{name: "eq", json: `{"status":{"eq":99}}`, want: "field Status.Eq: invalid enum value 99"},
		{name: "in", json: `{"status":{"in":["PRODUCT_STATUS_DRAFT",99]}}`, want: "field Status.In index 1: invalid enum value 99"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var f testdatav1.ProductFilter
			require.NoError(t, protojson.Unmarshal([]byte(tt.json), &f))
			_, err := protofilter.ToMap(&f)
			require.ErrorContains(t, err, tt.want)
		})
	}
}

func TestToMapDecodesBytes(t *testing.T) {
	m, err := protofilter.ToMap(&testdatav1.PresenceFilter{Hash: &testdatav1.PresenceFilter_HashFilter{
		Eq: []byte{},
		In: [][]byte{{0x00}, {0xfe, 0xff}},
	}})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"Hash": map[string]any{
		"Eq": []byte{},
		"In": []any{[]byte{0x00}, []byte{0xfe, 0xff}},
	}}, map[string]any(m))
}

// A dynamicpb message has no exported Go fields to look into, so for it only the
// protojson pass finds a condition that is set but empty.
func TestToMapRefusesEmptyConditionsOfADynamicMessage(t *testing.T) {
	tests := []struct {
		json string
		want string
	}{
		{json: `{"not":{"or":[{},{"id":{"eq":"x"}}]}}`, want: "filter Not.Or has an empty item"},
		{json: `{"not":{"id":{}}}`, want: `field "Not.Id" filter has no operators specified`},
		{json: `{"and":[{"category":{}}]}`, want: `field "And.Category" filter has no operators specified`},
	}
	for _, tt := range tests {
		t.Run(tt.json, func(t *testing.T) {
			msg := dynamicpb.NewMessage((&testdatav1.ProductFilter{}).ProtoReflect().Descriptor())
			require.NoError(t, protojson.Unmarshal([]byte(tt.json), msg))
			_, err := protofilter.ToMap(msg)
			require.ErrorContains(t, err, tt.want)
		})
	}
}

// Field names follow the proto JSON name, and a hook sees the key path ToMap built.
func TestToMapNamesNestedFieldsByTheirJSONName(t *testing.T) {
	m, err := protofilter.ToMap(&testdatav1.ProductFilter{
		CategoryId: &testdatav1.ProductFilter_CategoryIDFilter{NotIn: []string{"a"}},
		Category: &testdatav1.CategoryFilter{Name: &testdatav1.CategoryFilter_NameFilter{
			StartsWith: lo.ToPtr("E"),
		}},
	})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{
		"CategoryId": map[string]any{"NotIn": []any{"a"}},
		"Category":   map[string]any{"Name": map[string]any{"StartsWith": "E"}},
	}, map[string]any(m))
	for k := range m {
		assert.False(t, strings.Contains(k, "_"), "key %s", k)
	}
}
