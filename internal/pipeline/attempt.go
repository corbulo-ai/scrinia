package pipeline

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// attempt is a publication unit's work whose lines and built count are kept only when an attempt of it returns its
// output: an attempt that fails, panics or is asked to yield (capacity.ErrYield, after which the executor runs the
// work again from the start) leaves nothing of itself in lines or built, so a unit that ran twice reports what one
// run reports.
func attempt(lines *[]run.CoverageLine, built *int64, work func(context.Context, run.Unit, []run.Result) ([]byte, error)) func(context.Context, run.Unit, []run.Result) ([]byte, error) {
	return func(ctx context.Context, u run.Unit, deps []run.Result) (out []byte, err error) {
		n, b := len(*lines), *built
		ok := false
		defer func() {
			if !ok {
				*lines, *built = (*lines)[:n], b
			}
		}()
		out, err = work(ctx, u, deps)
		ok = err == nil
		return out, err
	}
}

// chargeUnit charges what gr's publication runs hold beyond the held generation to unit u as they make it, until
// gr.UseCharge(nil, nil).
func chargeUnit(ctx context.Context, gr *memgraph.Graph, u run.Unit) {
	gr.UseCharge(func(n int64) error { return u.Grow(ctx, n) }, u.Shrink)
}
