package protorelay_test

import (
	"context"
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay/filter"
	"github.com/theplant/relay/protorelay"
	relayv1 "github.com/theplant/relay/protorelay/gen/relay/v1"
	testdatav1 "github.com/theplant/relay/protorelay/testdata/gen/testdata/v1"
)

// The example service's model uses Go naming, so ordering by ID must reach the database.
func TestProductService_ListProductsOrderedByID(t *testing.T) {
	resetDB(t)

	resp, err := (&ProductService{db: db}).ListProducts(context.Background(), &testdatav1.ListProductsRequest{
		OrderBy: []*testdatav1.ProductOrder{{
			Field:     testdatav1.ProductOrderField_PRODUCT_ORDER_FIELD_ID,
			Direction: relayv1.OrderDirection_ORDER_DIRECTION_DESC,
		}},
		Pagination: &relayv1.Pagination{First: lo.ToPtr(int32(3))},
	})
	require.NoError(t, err)
	require.Len(t, resp.Edges, 3)
	assert.Greater(t, resp.Edges[0].Node.Id, resp.Edges[1].Node.Id)
}

// The default spelling matches proto-generated Go code ("Id", "ApiKey"); a model that
// follows Go naming ("ID") passes the name function it wants, as filters do with
// filter.WithSmartPascalCase.
func TestParseOrderByWithFieldName(t *testing.T) {
	orderBy := []*testdatav1.ProductOrder{{
		Field:     testdatav1.ProductOrderField_PRODUCT_ORDER_FIELD_ID,
		Direction: relayv1.OrderDirection_ORDER_DIRECTION_ASC,
	}}

	got, err := protorelay.ParseOrderBy(orderBy, nil)
	require.NoError(t, err)
	assert.Equal(t, "Id", got[0].Field)

	got, err = protorelay.ParseOrderBy(orderBy, nil, protorelay.WithOrderFieldName(filter.SmartPascalCase))
	require.NoError(t, err)
	assert.Equal(t, "ID", got[0].Field)
}
