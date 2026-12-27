package golang

import (
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// translateCoverage sums the translation counters of every resolve unit: ops by basis, call sites by how their
// callee resolved, not-modeled records by reason and by construct row, and the unresolved modules by call sites.
func translateCoverage(resolved []run.Result, vendored []bool) ([]run.CoverageLine, error) {
	total, vend := newStats(), newStats()
	for i, r := range resolved {
		if r.State == run.StateFailed || r.Output == nil {
			continue
		}
		rec, err := decodeRecord(r.Output)
		if err != nil {
			return nil, err
		}
		if rec.Translate != nil {
			total.add(rec.Translate)
			if i < len(vendored) && vendored[i] {
				vend.add(rec.Translate)
			}
		}
	}
	var lines []run.CoverageLine
	add := func(label string, n int64) {
		if n > 0 {
			lines = append(lines, run.CoverageLine{Stage: model.StageTranslate, Label: label, N: n})
		}
	}
	add("callable bodies", total.Bodies)
	add("ops", total.Ops)
	add("ops of the largest callable", total.MaxOps)
	add(fmt.Sprintf("bodies Absent at the MaxOpsPerCallable fuse (%d ops; index defects)", capacity.Constant(capacity.MaxOpsPerCallable)), total.Truncated)
	for _, k := range sortedKeys64(total.ByBasis) {
		add("ops with basis "+k, total.ByBasis[k])
	}
	var calls int64
	for _, n := range total.Calls {
		calls += n
	}
	add("call sites", calls)
	for _, k := range sortedKeys64(total.Calls) {
		add("call sites: "+k, total.Calls[k])
	}
	if md := total.Calls["opaque "+model.ReasonMissingDependency.String()]; calls > 0 {
		add(fmt.Sprintf("call sites opaque for a missing dependency: %.1f%% of call sites", 100*float64(md)/float64(calls)), md)
	}
	for _, k := range sortedKeys64(total.Opaque) {
		add("not-modeled records: "+k, total.Opaque[k])
	}
	for _, k := range sortedKeys64(total.NotModeled) {
		add("not modeled: "+k, total.NotModeled[k])
	}
	var vendCalls int64
	for _, n := range vend.Calls {
		vendCalls += n
	}
	add("callable bodies in vendored code", vend.Bodies)
	add("ops in vendored code", vend.Ops)
	add("call sites in vendored code", vendCalls)
	add("call sites in vendored code opaque for a missing dependency", vend.Calls["opaque "+model.ReasonMissingDependency.String()])
	add("distinct modules of unresolved call sites", int64(len(total.Modules)))
	for _, m := range topModules(total.Modules, int(capacity.Constant(capacity.ReportUnresolvedModules))) {
		add("unresolved call sites in "+m, total.Modules[m])
	}
	return lines, nil
}

func sortedKeys64(m map[string]int64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
