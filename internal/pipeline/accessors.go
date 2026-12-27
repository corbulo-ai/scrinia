package pipeline

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/link"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// accessorResults reads the accessor groups' results (res, one per group; groups their members' rows of n units):
// each unit's field accessor sets' blob, or, for a member of a failed group, its reason (a failed group fails alone:
// its members' sets read Absent), counted in failures; and the sets' counters (closed or open by reason, per side).
func accessorResults(n int, groups [][]int, res []run.Result, failures run.Counts) (sets []store.Addr, absent []model.Reason, counts run.Counts, err error) {
	sets, absent, counts = make([]store.Addr, n), make([]model.Reason, n), run.Counts{}
	if len(groups) != len(res) {
		return nil, nil, nil, fmt.Errorf("%d accessor groups but %d results", len(groups), len(res))
	}
	for g, r := range res {
		if r.State == run.StateFailed {
			for _, u := range groups[g] {
				absent[u] = r.Err.Reason
			}
			failures.Add(run.CountAccessorUnitsFailed, r.Err.Class.String()+" "+r.Err.Reason.String(), 1)
			continue
		}
		addrs, c, err := link.AccessorSets(r.Output)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("%s: %w", r.ID.Name, err)
		}
		if len(addrs) != len(groups[g]) {
			return nil, nil, nil, fmt.Errorf("%w: %s holds %d members' sets, its group %d", store.ErrCorrupt, r.ID.Name, len(addrs), len(groups[g]))
		}
		// the sets are in member order: this run's group places them
		for k, u := range groups[g] {
			if u >= n {
				return nil, nil, nil, fmt.Errorf("%w: %s names unit %d of %d", store.ErrCorrupt, r.ID.Name, u, n)
			}
			sets[u] = addrs[k]
		}
		counts.Merge(c)
	}
	return sets, absent, counts, nil
}
