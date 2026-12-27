package gql

import (
	"context"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// compiledIn answers into which of the programs a known command builds function n is compiled (query.Reader CompiledIn).
func (e *Engine) compiledIn(ctx context.Context, n *query.Node, a map[string]any) (any, error) {
	all, from, err := e.rn.rd.CompiledIn(ctx, n.Handle)
	if err != nil {
		return nil, fmt.Errorf("gql: the programs %s is compiled into: %w", place(n), err)
	}
	gaps, rows, want := e.startGaps(from), []query.CompiledIn{}, strArg(a, "inBuild")
	seen := map[query.StartGap]bool{}
	for i := range all {
		for _, g := range all[i].Build.Gaps { // what is not known of the command, its features among it: each row is of the command as far as it was read
			if !seen[g] {
				seen[g] = true
				gaps = append(gaps, e.startGaps([]query.StartGap{g})...)
			}
		}
		if all[i].InBuild == "Unknown" {
			gaps = append(gaps, e.startGaps([]query.StartGap{{Reason: "Configuration", Place: all[i].Build.Place, Read: all[i].Read}})...)
		}
		if want == "" || all[i].InBuild == want {
			rows = append(rows, all[i])
		}
	}
	return pagedList("CompiledInList", rows, gaps, func(r query.CompiledIn) *obj {
		o := newObj("CompiledIn")
		o.vals["program"], o.vals["build"] = e.functionRow(&r.Program, nil), e.programBuild(r.Build)
		o.vals["inBuild"], o.vals["when"], o.vals["read"] = r.InBuild, nilIfEmpty(r.When), nilIfEmpty(r.Read)
		return o
	}), nil
}
