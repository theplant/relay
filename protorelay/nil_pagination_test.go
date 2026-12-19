package protorelay_test

import (
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay"
	"github.com/theplant/relay/protorelay"
	relayv1 "github.com/theplant/relay/protorelay/gen/relay/v1"
)

func TestParsePagination(t *testing.T) {
	orderBy := []relay.Order{{Field: "ID", Direction: relay.OrderDirectionAsc}}

	t.Run("nil pagination", func(t *testing.T) {
		req := protorelay.ParsePagination[*Product](nil, orderBy...)
		require.NotNil(t, req)
		assert.Equal(t, orderBy, req.OrderBy)
		assert.Nil(t, req.After)
		assert.Nil(t, req.Before)
		assert.Nil(t, req.First)
		assert.Nil(t, req.Last)
	})

	t.Run("fields are copied", func(t *testing.T) {
		req := protorelay.ParsePagination[*Product](&relayv1.Pagination{
			After: lo.ToPtr("a"),
			First: lo.ToPtr[int32](10),
		}, orderBy...)
		assert.Equal(t, lo.ToPtr("a"), req.After)
		assert.Nil(t, req.Before)
		assert.Equal(t, lo.ToPtr(10), req.First)
		assert.Nil(t, req.Last)
	})
}
