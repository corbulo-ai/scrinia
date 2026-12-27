package memgraph

import (
	"context"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/capacity"
)

// inRanges runs work over [0, n) in contiguous ranges, one per slot of the run's width (a load pass costs alike per
// item, so equal ranges keep every slot busy), and commits each range's result in range order: a pass whose commit
// keeps the first of what it finds gives what one pass in item order gives. work reads only; commit writes the graph.
func inRanges[R any](ctx context.Context, lim *capacity.Limits, lane string, n int, work func(ctx context.Context, lo, hi int) (R, error),
	commit func(r R) error) error {
	ranges := int(max(1, min(lim.Get(capacity.UnitWidth).Value, int64(n))))
	units := make([]capacity.Unit, ranges)
	for r := range units {
		units[r] = capacity.Unit{Name: fmt.Sprintf("%s range %d of %d", lane, r+1, ranges)}
	}
	return capacity.Ordered(ctx, lim, capacity.QuestionMemory, lane, units, nil,
		func(ctx context.Context, r int) (R, error) {
			if err := ctx.Err(); err != nil {
				var zero R
				return zero, err
			}
			return work(ctx, r*n/ranges, (r+1)*n/ranges)
		},
		func(_ int, res R) error { return commit(res) })
}
