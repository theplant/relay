package relay_test

import (
	"context"
	"testing"

	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/theplant/relay"
)

// The finders sort descending only for OrderDirectionDesc, so any other spelling
// ("desc", "descending") would silently sort ascending. paginate refuses it;
// an empty direction stays ascending.
func TestPaginateRefusesAnUnknownOrderDirection(t *testing.T) {
	apply := func(ctx context.Context, req *relay.ApplyCursorsRequest) (*relay.ApplyCursorsResponse[int], error) {
		return &relay.ApplyCursorsResponse[int]{}, nil
	}
	p := relay.New(apply)
	cases := []struct {
		direction relay.OrderDirection
		wantErr   bool
	}{
		{"", false},
		{relay.OrderDirectionAsc, false},
		{relay.OrderDirectionDesc, false},
		{"desc", true},
		{"DESCENDING", true},
	}
	for _, c := range cases {
		t.Run(string(c.direction), func(t *testing.T) {
			_, err := p.Paginate(context.Background(), &relay.PaginateRequest[int]{
				First:   lo.ToPtr(1),
				OrderBy: []relay.Order{{Field: "ID", Direction: c.direction}},
			})
			if c.wantErr {
				assert.ErrorContains(t, err, "invalid order direction")
			} else {
				require.NoError(t, err)
			}
		})
	}
}
