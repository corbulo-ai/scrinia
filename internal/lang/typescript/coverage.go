package typescript

import (
	"fmt"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// Coverage counts what resolution established and what it could not, by reason, for the run report (ST5). Its
// labels are the language's own, distinct from every other language's.
func (s *steps) Coverage(resolved []run.Result) ([]run.CoverageLine, error) {
	p := s.plan
	if p == nil {
		return nil, fmt.Errorf("coverage before the resolve plan")
	}
	counts := map[string]int64{}
	add := func(label string, n int64) { counts["TS/JS "+label] += n }
	bodies := map[string]int64{} // the Translate section: body translation's counters
	maxOps := int64(0)
	failedUnits := 0
	for _, r := range resolved {
		if r.State == run.StateFailed {
			failedUnits++
			continue
		}
		rec, err := viewRecord(r.Output)
		if err != nil {
			return nil, fmt.Errorf("coverage of %s: %w", r.ID.Name, err)
		}
		for k := range rec.Counts.Key {
			key, err := rec.str(rec.Counts.Key[k])
			if err != nil {
				return nil, err
			}
			if rest, ok := strings.CutPrefix(key, countBody); ok {
				if rest == bodyMaxOps {
					maxOps = max(maxOps, rec.Counts.N[k])
					continue
				}
				bodies["TS/JS "+rest] += rec.Counts.N[k]
				continue
			}
			for prefix, label := range map[string]string{countDecl: "declarations: ", countUnresolved: "fragment records unresolved ",
				countExport: "exported names ", countRole: "callables with role ", countOpenDecl: "declarations Open: "} {
				if rest, ok := strings.CutPrefix(key, prefix); ok {
					add(label+rest, rec.Counts.N[k])
				}
			}
		}
	}
	add("resolve units failed", int64(failedUnits))
	gaps := int64(0)
	for i, f := range p.files {
		if p.failed[i] != "" {
			add("files that do not parse", 1)
		}
		h := p.headers[i]
		if h == nil {
			continue
		}
		add("files by dialect: "+dialectNames[h.Dialect], 1)
		add("files by class: "+f.Class.String(), 1)
		add("files by module format: "+formatNames[p.m.formatOf(f.Path)], 1)
		gaps += int64(len(h.Gaps))
		n := 0
		for ci := range p.configs {
			if _, ok := p.members[ci][i]; ok {
				n++
			}
		}
		if n > 1 {
			add("files in more than one configuration", 1)
		}
	}
	add("syntax gaps (ParseRecovery)", gaps)
	p.libraryCoverage(add)
	for ci, c := range p.configs {
		if len(p.members[ci]) == 0 {
			continue
		}
		add("configurations", 1)
		add("configurations resolving with "+algorithmNames[c.algorithm()], 1)
		if c.err != "" {
			add("configurations unreadable: "+c.errReason.String(), 1)
		}
		for _, mb := range c.missing {
			add(fmt.Sprintf("configurations completed without a base not in the checkout (MissingDependency): %s extends %q", mb.config, mb.spec), 1)
		}
		for f, hw := range p.members[ci] {
			add("files in a configuration by "+howNames[hw], 1)
			for _, o := range p.res[ci][f] {
				switch o.kind {
				case outUnresolved, outOpen:
					add("dependencies "+outcomeNames[o.kind]+": "+o.reason.String(), 1)
				case outStub:
					k := "dependencies stub"
					if o.reason != model.ReasonInvalid {
						k += ": " + o.reason.String()
					}
					add(k, 1)
				default:
					add("dependencies "+outcomeNames[o.kind], 1)
				}
			}
		}
	}
	add("config files that are no project (extended only)", int64(len(p.others)))
	for _, w := range p.m.workspaces {
		add("workspace globs matching no package", int64(len(w.unmatched)))
		if w.err != "" {
			add("workspace manifests that do not parse", 1)
		}
	}
	sizes := map[int]int64{}
	for _, u := range p.units {
		sizes[len(u.files)]++
	}
	add("resolve units", int64(len(p.units)))
	keys := make([]int, 0, len(sizes))
	for k := range sizes {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	for _, k := range keys {
		add(fmt.Sprintf("resolve units of %d file(s)", k), sizes[k])
	}
	var lines []run.CoverageLine
	for _, k := range sortedKeys(counts) {
		if counts[k] > 0 {
			lines = append(lines, run.CoverageLine{Stage: model.StageResolve, Label: k, N: counts[k]})
		}
	}
	bodies["TS/JS ops of the largest callable"] = maxOps
	for _, k := range sortedKeys(bodies) {
		if bodies[k] > 0 {
			lines = append(lines, run.CoverageLine{Stage: model.StageTranslate, Label: k, N: bodies[k]})
		}
	}
	return lines, nil
}
