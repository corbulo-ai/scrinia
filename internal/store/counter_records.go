package store

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// CounterRows are a step unit's typed counters, each with the detail it prints with (run.Counts).
type CounterRows struct {
	Counter []run.Counter
	Detail  []model.StrIx
	N       []int64
}

// CounterRowsOf stores counts, details interned by in. A count of what this run wrote (Counter.Written) is refused:
// a unit's output is a function of its inputs, the same whichever run computes it, and what a run wrote is its
// report's (run.Unit.Wrote).
func CounterRowsOf(c run.Counts, in *model.Interner) (CounterRows, error) {
	var r CounterRows
	for _, k := range c.Keys() {
		if k.Counter.Written() {
			return CounterRows{}, fmt.Errorf("store: counter %q counts this run's writes: it is the run report's (run.Unit.Wrote), never a stored output's",
				k.Counter.Label(k.Detail))
		}
		r.Counter, r.Detail, r.N = append(r.Counter, k.Counter), append(r.Detail, in.Intern(k.Detail)), append(r.N, c[k])
	}
	return r, nil
}

// Counts reads stored counter rows back; s holds their details.
func (r *CounterRows) Counts(s *model.Strings) (run.Counts, error) {
	if len(r.Detail) != len(r.Counter) || len(r.N) != len(r.Counter) {
		return nil, corrupt("counter columns differ")
	}
	c := run.Counts{}
	for i, id := range r.Counter {
		if !id.Valid() || int(r.Detail[i]) >= s.Len() {
			return nil, corrupt("counter row %d: counter %d", i, id)
		}
		c.Add(id, s.At(r.Detail[i]), r.N[i])
	}
	return c, nil
}
