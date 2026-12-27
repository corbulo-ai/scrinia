package rust

import (
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// stageNames name the build stage a pending row waits for.
var stageNames = map[stage]string{stageGrammar: "grammar", stageDecls: "declarations R3", stageBodies: "bodies R6",
	stageExpand: "macro expansion R14/R15", stageCatalogue: "catalogue R12"}

// Coverage summarises the plan and the resolve results for the run report: packages, units by kind and failed,
// files by class, unparsed and unreached (by reason), module failures by reason, syntax gaps, cfg or path
// attributes not decomposed, and every construct row's occurrences in owned files, translated or pending (by the
// stage whose code will translate it).
func (s *steps) Coverage(resolved []run.Result) ([]run.CoverageLine, error) {
	p := s.plan
	if p == nil {
		return nil, fmt.Errorf("coverage before the resolve plan")
	}
	counts := map[string]int64{}
	add := func(label string, n int64) { counts["Rust "+label] += n }
	for _, r := range resolved {
		if r.State == run.StateFailed {
			add("resolve units failed: "+r.Err.Reason.String(), 1)
		}
	}
	for _, pk := range p.pkgs {
		add("packages", 1)
		if pk.err != "" {
			add("packages refused (Configuration)", 1)
		}
		if pk.ws != nil {
			add("packages in a workspace", 1)
		}
	}
	for _, l := range p.locks {
		add("lockfiles", 1)
		if l.err != "" {
			add("lockfiles that do not parse", 1)
		}
	}
	for _, u := range p.units {
		add("resolve units: "+kindNames[u.target.kind], 1)
		for _, f := range u.fails {
			add("module failures: "+f.reason, 1)
		}
	}
	for _, r := range p.unreached {
		add("files no target reaches: "+r.reason, 1)
	}
	rows, pending := map[uint16]int64{}, map[uint16]int64{}
	for i, f := range p.files {
		if p.failed[i] != "" {
			add("files that do not parse", 1)
		}
		h := p.headers[i]
		if h == nil {
			continue
		}
		add("files by class: "+f.Class.String(), 1)
		add("syntax gaps (ParseRecovery)", int64(len(h.Gaps)))
		add("cfg or path attributes not decomposed", int64(len(h.Unread)))
		if _, owned := p.owner[i]; owned {
			for no, n := range h.Rows {
				rows[no] += n
			}
			for no, n := range h.Pending {
				pending[no] += n
			}
		}
	}
	for no, n := range rows {
		r, ok := rowByNo(no)
		if !ok {
			return nil, fmt.Errorf("a header counted row %d, which the table does not have", no)
		}
		add("rows translated: "+r.Name, n)
	}
	for no, n := range pending {
		r, ok := rowByNo(no)
		if !ok {
			return nil, fmt.Errorf("a header counted row %d, which the table does not have", no)
		}
		add("rows pending ("+stageNames[r.pending]+"): "+r.Name, n)
	}
	stubs, err := stubVersionUses(resolved)
	if err != nil {
		return nil, err
	}
	add("stub crates read at another version than Cargo.lock's, per unit (Open StubVersion)", stubs)
	labels := make([]string, 0, len(counts))
	for k := range counts {
		labels = append(labels, k)
	}
	sort.Strings(labels)
	var lines []run.CoverageLine
	for _, k := range labels {
		if counts[k] > 0 {
			lines = append(lines, run.CoverageLine{Stage: model.StageResolve, Label: k, N: counts[k]})
		}
	}
	return lines, nil
}

// stubVersionUses sums, over the resolve units that settled, the stub crates each reads at another version than its
// Cargo.lock locks (countStubVersion): how often the run chose a stub by proximity (chooseStub).
func stubVersionUses(resolved []run.Result) (int64, error) {
	var n int64
	for _, r := range resolved {
		if r.State == run.StateFailed || r.Output == nil {
			continue
		}
		rec, err := viewRecord(r.Output)
		if err != nil {
			return 0, err
		}
		for k, key := range rec.Counts.Key {
			s, err := rec.str(key)
			if err != nil {
				return 0, err
			}
			if s == countStubVersion {
				n += rec.Counts.N[k]
			}
		}
	}
	return n, nil
}
