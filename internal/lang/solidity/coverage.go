package solidity

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// stageNames name the build stage a pending row waits for.
var stageNames = map[stage]string{stageGrammar: "grammar", stageDecls: "declarations S3", stageBodies: "bodies S6",
	stageExits: "exits S7", stageModifiers: "modifiers S5", stageCalls: "calls S9", stageEnv: "environment S10",
	stageYul: "inline assembly S11", stageCatalogue: "catalogue S15"}

// Coverage summarises the plan and the resolve results for the run report: projects by kind and refused,
// configuration files inside dependencies or below a project, units and failed units, files by class, unparsed,
// imports by how they resolved and unresolved by reason, files by arithmetic, syntax gaps, unread directives, and
// every construct row's occurrences in the units' files, translated or pending (by the stage whose code will
// translate it): the declarations' from the headers, the bodies' from the resolve records.
func (s *steps) Coverage(resolved []run.Result) ([]run.CoverageLine, error) {
	p := s.plan
	if p == nil {
		return nil, fmt.Errorf("coverage before the resolve plan")
	}
	counts := map[string]int64{}
	add := func(label string, n int64) { counts["Solidity "+label] += n }
	rows, pending := map[uint16]int64{}, map[uint16]int64{}
	for _, r := range resolved {
		if r.State == run.StateFailed {
			add("resolve units failed: "+r.Err.Reason.String(), 1)
			continue
		}
		rec, err := viewRecord(r.Output)
		if err != nil {
			return nil, err
		}
		for k, key := range rec.Counts.Key {
			text, err := rec.str(key)
			if err != nil {
				return nil, err
			}
			for _, c := range []struct {
				prefix string
				m      map[uint16]int64
			}{{countBodyRow, rows}, {countBodyPending, pending}} {
				if rest, ok := strings.CutPrefix(text, c.prefix); ok {
					no, err := strconv.ParseUint(rest, 10, 16)
					if err != nil {
						return nil, fmt.Errorf("resolve record counter %q: %w", text, err)
					}
					c.m[uint16(no)] += rec.Counts.N[k]
				}
			}
		}
	}
	for _, pr := range p.projects {
		add("projects: "+projKindNames[pr.kind], 1)
		if pr.err != "" {
			add("projects refused (Configuration)", 1)
		}
	}
	add("configuration files inside dependencies (not read)", int64(p.dependencyConfigs))
	add("remappings files below a project root (not read)", int64(p.unreadRemappings))
	add("resolve units", int64(len(p.units)))
	for _, u := range p.units {
		if len(u.files) > 1 {
			add("resolve units of an import cycle", 1)
		}
	}
	stubUnits := map[string]int64{}
	for i := p.nReal; i < len(p.files); i++ {
		sf := p.stubOf[i]
		if sf.from != nil {
			add("held library source units read: "+sf.module(), 1)
			continue
		}
		stubUnits[sf.module()+" "+standNames[sf.stand]]++
	}
	for _, k := range sortedKeys(stubUnits) {
		add("stub source units read: "+k, stubUnits[k])
	}
	if p.sharedIdentity > 0 {
		add(model.CoverageSharedIdentity, int64(p.sharedIdentity))
	}
	if len(p.unreadManifests) > 0 {
		add("package manifests that do not read", int64(len(p.unreadManifests)))
	}
	for i, f := range p.files[:p.nReal] {
		if p.failed[i] != "" {
			add("files that do not parse", 1)
		}
		h := p.headers[i]
		if h == nil {
			continue
		}
		add("files by class: "+f.Class.String(), 1)
		if h.ABI != nil {
			add("ABI files", 1)
			switch m := p.abiSrc[i]; {
			case m.found:
				add("ABI files implemented by the source contract they name", 1)
			case m.missing != "":
				add("ABI files naming a source not in the checkout (MissingDependency)", 1)
			}
			continue
		}
		add("files by arithmetic: "+arithNames[h.Arith], 1)
		add("syntax gaps (ParseRecovery)", int64(len(h.Gaps)))
		add("directives not read", int64(len(h.Unread)))
		for _, o := range p.outcomes[i] {
			if o.file >= 0 {
				add("imports resolved: "+methodNames[o.via], 1)
			} else {
				add("imports unresolved: "+o.reason.String(), 1)
			}
		}
		for no, n := range h.Rows {
			rows[no] += n
		}
		for no, n := range h.Pending {
			pending[no] += n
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
