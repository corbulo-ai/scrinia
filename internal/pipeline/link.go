package pipeline

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/link"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// linkAll runs the Link stage and returns what publication needs and the steps' counters; nil when only planned.
// The stage runs in two rounds when link's parameter classes narrow a call or a nominal class member replaces an
// inherited one (link.ParamStep): the first round's call layer says which callables' callers are all known, the
// parameter-classes unit finds the classes those callers pass and, over the merged hierarchy, the member each
// nominal class member replaces, and the second round links the units holding a narrowed call or such a member again
// with them (every other unit's link, merge, nodes and calls units are the first round's, reused by their keys). The
// narrowing only removes candidates and an override row is no call, so the first round's closed caller sets stay
// closed in the second.
func linkAll(ctx context.Context, exec *run.Executor, recs []store.Unit, rd store.Reader, cat *catalog.Catalog,
	fileMods map[model.LanguageID]bool, routes catalog.UnitFileRoutes, lim *capacity.Limits, failed *failureLog) (*store.LinkResult, []run.CoverageLine, error) {
	in := link.Input{Units: recs, Reader: rd, Catalog: cat, FileModules: fileMods, Routes: routes, Limits: lim}
	sst, err := link.ScanStep(in)
	if err != nil {
		return nil, nil, err
	}
	scans, err := exec.Step(ctx, sst)
	if err != nil || planned(scans) {
		return nil, nil, err
	}
	r, err := linkRound(ctx, exec, in, scans, nil)
	if err != nil || r == nil {
		return nil, nil, err
	}
	ptst, err := link.PortionStep(in, r.links)
	if err != nil {
		return nil, nil, err
	}
	portions, err := exec.Step(ctx, ptst)
	if err != nil || planned(portions) {
		return nil, nil, err
	}
	pst, err := link.ParamStep(in, scans, r.links, portions, r.sr.Merged, r.sr.CallsPlan, r.sr.Calls)
	if err != nil {
		return nil, nil, err
	}
	pres, err := exec.Step(ctx, pst)
	if err != nil || planned(pres) {
		return nil, nil, err
	}
	var plines []run.CoverageLine
	failed.add(pres[0], nil, nil)
	if pres[0].State == run.StateFailed {
		// the parameter classes failed: every member call keeps its fallback (the first round stands), counted
		plines = append(plines, run.CoverageLine{Stage: model.StageLink, Label: "parameter classes failed: " + pres[0].Err.Reason.String(), N: 1})
	} else {
		n, err := link.ReadNarrowing(pres[0].Output)
		if err != nil {
			return nil, nil, err
		}
		plines = narrowingLines(n)
		if len(n.Units) > 0 || len(n.Overrides) > 0 {
			if r, err = linkRound(ctx, exec, in, scans, n); err != nil || r == nil {
				return nil, nil, err
			}
		}
	}
	n := len(recs)
	for i := 0; i < n; i++ {
		failed.add(scans[i], nil, []int{i})
		failed.add(r.links[i], nil, []int{i})
		failed.add(portions[i], nil, []int{i})
	}
	for _, x := range r.failedAdds {
		failed.add(x.r, nil, x.units)
	}
	lr, lines, err := link.Result(recs, r.sr)
	if err != nil {
		return nil, nil, err
	}
	lines = append(append(append(lines, r.failures.Lines()...), r.setCounts.Lines()...), plines...)
	// What a link or calls unit wrote counts only from the units that ran in this run; zero is a count too.
	written := run.Counts{}
	for _, c := range []run.Counter{run.CountLinkBlobsWritten, run.CountLinkBytesWritten, run.CountLayerBlobsWritten, run.CountLayerBytesWritten} {
		written.Add(c, "", 0)
	}
	for _, x := range append(append(append([]run.Result(nil), r.ran...), portions...), pres...) {
		written.Merge(x.Wrote) // what a unit that ran reported it wrote (run.Unit.Wrote): no output holds it
	}
	return lr, append(lines, written.Lines()...), nil
}

// narrowingLines are the parameter classes' coverage lines: the parameters and calls narrowed, the parameters a
// member call is made on that stayed open by why, the units the ParamClassWork fuse stopped (each an index defect),
// and the work and caller sites of the unit that charged the most (Written: the fuse's per-item measure).
func narrowingLines(n *link.Narrowing) []run.CoverageLine {
	overrides := int64(0)
	for _, os := range n.Overrides {
		overrides += int64(len(os))
	}
	lines := []run.CoverageLine{
		{Stage: model.StageLink, Label: "parameters whose classes the callers fix", N: n.Params},
		{Stage: model.StageLink, Label: "member calls narrowed to those classes' methods", N: n.Calls},
		{Stage: model.StageLink, Label: "member reads narrowed to the library classes' fields", N: n.Reads},
		{Stage: model.StageLink, Label: "nominal class members replacing an inherited member", N: overrides},
		{Stage: model.StageLink, Label: "nominal class members whose replaced member is not known (linearisation not all known)", N: n.OverridesOpen},
	}
	whys := make([]string, 0, len(n.Open))
	for w := range n.Open {
		whys = append(whys, w)
	}
	sort.Strings(whys)
	for _, w := range whys {
		lines = append(lines, run.CoverageLine{Stage: model.StageLink, Label: "member calls on a parameter left open: " + w, N: n.Open[w]})
	}
	for _, u := range n.Fused {
		lines = append(lines, run.CoverageLine{Stage: model.StageLink, Label: "parameter classes of a unit stopped at the ParamClassWork fuse (index defect): " + u, N: 1})
	}
	// the step's own measure of its work, never stored with a generation
	lines = append(lines, run.CoverageLine{Stage: model.StageLink, Label: "parameter classes work of the unit charging most", N: n.Work, Written: true},
		run.CoverageLine{Stage: model.StageLink, Label: "parameter classes caller sites of the unit charging most", N: n.Sites, Written: true})
	return lines
}

// linkResult is one round of the Link stage after its scans: the link units' results, what publication needs of
// the steps after them, the failures to record (once, of the round that stands) and the counters.
type linkResult struct {
	links      []run.Result
	sr         *link.StageResult
	failedAdds []failedAdd
	failures   run.Counts
	setCounts  run.Counts
	ran        []run.Result // the link and calls units' results (what they wrote in this run)
}

// failedAdd is one result whose failure the round records, with its units.
type failedAdd struct {
	r     run.Result
	units []int
}

// linkRound runs one round of the Link stage over the scans: the link units (narrowed by the parameter classes, nil
// in the first round), then the merges, nodes, accessor groups and calls units planned from them. nil when a step was
// only planned.
func linkRound(ctx context.Context, exec *run.Executor, in link.Input, scans []run.Result, narrowed *link.Narrowing) (*linkResult, error) {
	st, err := link.Step(in, scans, narrowed)
	if err != nil {
		return nil, err
	}
	links, err := exec.Step(ctx, st)
	if err != nil || planned(links) {
		return nil, err
	}
	n := len(in.Units)
	r := &linkResult{links: links, failures: run.Counts{}}
	// A failed scan or link unit fails alone: the unit's link facts are Absent with its reason.
	sr := &link.StageResult{Scans: scans, Outs: make([][]byte, n), Absent: make([]model.Reason, n)}
	for i := 0; i < n; i++ {
		if s := scans[i]; s.State == run.StateFailed {
			r.failures.Add(run.CountLinkScansFailed, s.Err.Class.String()+" "+s.Err.Reason.String(), 1)
		}
		if l := links[i]; l.State == run.StateFailed {
			sr.Absent[i] = l.Err.Reason
			r.failures.Add(run.CountLinkUnitsFailed, l.Err.Class.String()+" "+l.Err.Reason.String(), 1)
			continue
		}
		sr.Outs[i] = links[i].Output
	}
	if sr.In, err = link.IncomingOf(ctx, in, links); err != nil {
		return nil, err
	}
	ok, err := nodesAll(ctx, exec, in, scans, links, sr, r)
	if err != nil || !ok {
		return nil, err
	}
	ast, groups, err := link.AccessorStep(ctx, in, scans, links, sr.In)
	if err != nil {
		return nil, err
	}
	ares, err := exec.Step(ctx, ast)
	if err != nil || planned(ares) {
		return nil, err
	}
	sets, setsAbsent, setCounts, err := accessorResults(n, groups, ares, r.failures)
	if err != nil {
		return nil, err
	}
	r.setCounts = setCounts
	for g, x := range ares {
		r.failedAdds = append(r.failedAdds, failedAdd{r: x, units: groups[g]}) // accessorResults checked one group per result
	}
	sr.FieldSets, sr.FieldAbsent = sets, setsAbsent
	escapes := make([]run.Result, n) // per unit, its accessor group's result: the types reflection reaches
	for g, x := range ares {
		for _, u := range groups[g] {
			escapes[u] = x
		}
	}
	cst, cplan, release, err := link.CallsStep(ctx, in, scans, links, sr.Merged, sr.Nodes, sr.In, escapes)
	if err != nil {
		return nil, err
	}
	cres, err := exec.Step(ctx, cst)
	if err := errors.Join(err, release()); err != nil || planned(cres) {
		return nil, err
	}
	if len(cplan) != len(cres) {
		return nil, fmt.Errorf("%d calls units planned but %d results", len(cplan), len(cres))
	}
	for j, x := range cres {
		r.failedAdds = append(r.failedAdds, failedAdd{r: x, units: []int{cplan[j]}})
		if x.State == run.StateFailed {
			r.failures.Add(run.CountCallsUnitsFailed, x.Err.Class.String()+" "+x.Err.Reason.String(), 1)
		}
	}
	sr.CallsPlan, sr.Calls = cplan, cres
	r.sr, r.ran = sr, append(append([]run.Result(nil), links...), cres...)
	return r, nil
}

// nodesAll runs the steps after the link units that the calls units read: the merges
// of their portions and the nodes units, each planned from the outputs before it, into sr (ok false when a step was
// only planned). A failed merge range or nodes unit fails alone, counted in the round's failures.
func nodesAll(ctx context.Context, exec *run.Executor, in link.Input, scans, links []run.Result, sr *link.StageResult,
	r *linkResult) (bool, error) {
	mst, plan, err := link.MergeStep(ctx, in, links)
	if err != nil {
		return false, err
	}
	mres, err := exec.Step(ctx, mst)
	if err != nil || planned(mres) {
		return false, err
	}
	for _, x := range mres {
		r.failedAdds = append(r.failedAdds, failedAdd{r: x}) // a merge range: its unit name names the structure and the key range
		if x.State == run.StateFailed {
			r.failures.Add(run.CountMergeRangesFailed, x.Err.Class.String()+" "+x.Err.Reason.String(), 1)
		}
	}
	if sr.Merged, err = link.MergedOf(plan, mres); err != nil {
		return false, err
	}
	nst, nplan, err := link.NodesStep(ctx, in, scans, links, sr.Merged)
	if err != nil {
		return false, err
	}
	nres, err := exec.Step(ctx, nst)
	if err != nil || planned(nres) {
		return false, err
	}
	if len(nplan) != len(nres) {
		return false, fmt.Errorf("%d nodes units planned but %d results", len(nplan), len(nres))
	}
	for j, x := range nres {
		var units []int
		if u := nplan[j].Unit(); u >= 0 {
			units = []int{u}
		}
		r.failedAdds = append(r.failedAdds, failedAdd{r: x, units: units}) // a node range (no unit): its unit name names the key range
		if x.State == run.StateFailed {
			r.failures.Add(run.CountNodesUnitsFailed, x.Err.Class.String()+" "+x.Err.Reason.String(), 1)
		}
	}
	sr.Nodes, err = link.NodesOf(len(in.Units), sr.Merged, nplan, nres)
	return err == nil, err
}

// fileModules states per language and format whether it names a declaration under its declaring file's path
// (lang.Language.FileModules). A format's unit is one file and declares nothing: false.
func fileModules(langs []lang.Language, formats []lang.Format) map[model.LanguageID]bool {
	out := map[model.LanguageID]bool{}
	for _, l := range langs {
		out[l.ID()] = l.FileModules()
	}
	for _, f := range formats {
		out[f.ID()] = false
	}
	return out
}
