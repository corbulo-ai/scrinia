package golang

import (
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// Coverage counts what resolution established and what it could not, by reason, for the run report (ST5).
func (s *steps) Coverage(resolved []run.Result) ([]run.CoverageLine, error) {
	p := s.plan
	if p == nil {
		return nil, fmt.Errorf("coverage before the resolve plan")
	}
	var lines []run.CoverageLine
	add := func(label string, n int) {
		if n > 0 {
			lines = append(lines, run.CoverageLine{Stage: model.StageResolve, Label: label, N: int64(n)})
		}
	}
	modules, broken := 0, 0
	for _, m := range p.mods.byDir {
		modules++
		if m.Err != "" {
			broken++
		}
	}
	add("modules", modules)
	add("modules whose go.mod does not parse", broken)
	stated := 0
	for _, d := range p.outside {
		if _, ok := p.inStatedTree(p.statedPath(d)); ok {
			stated++
		}
	}
	add("directories with Go files outside every module (import path stated by the imports of its tree)", stated)
	add("directories with Go files outside every module (import path = directory)", len(p.outside)-stated)
	variants := map[variant]int{}
	contexts := 0
	configsPerDir := map[string]map[string]bool{}
	for _, u := range p.units {
		variants[u.variant]++
		if u.context {
			contexts++
			continue
		}
		if configsPerDir[u.dir] == nil {
			configsPerDir[u.dir] = map[string]bool{}
		}
		configsPerDir[u.dir][u.config.String()] = true
	}
	add("units", len(p.units))
	add("units: production packages", variants[variantProd])
	add("units: packages with in-package tests", variants[variantInTest])
	add("units: external test packages", variants[variantXTest])
	add("units checked only as an importer's configuration context", contexts)
	hist := map[int]int{}
	for _, cs := range configsPerDir {
		hist[len(cs)]++
	}
	for _, k := range sortedInts(hist) {
		add(fmt.Sprintf("directories type-checked under %d configuration(s)", k), hist[k])
	}
	add("files in no configuration", len(p.uncovered))
	kinds := map[string]int{}
	unresolved := map[string]int{}
	convention, typeErrs, syntaxErrs, withErrs, cgoStd, noStd := 0, 0, 0, 0, 0, 0
	for _, r := range resolved {
		if r.State == run.StateFailed || r.Output == nil {
			continue
		}
		rec, err := decodeRecord(r.Output)
		if err != nil {
			return nil, err
		}
		for _, im := range rec.Imports {
			kinds[im.Kind]++
			if im.Kind == "unresolved" {
				unresolved[im.Reason]++
			}
			if im.Basis == model.BasisConvention.String() {
				convention++
			}
		}
		if len(rec.Errors) > 0 {
			withErrs++
		}
		for _, e := range rec.Errors {
			if e.Syntax {
				syntaxErrs++
			} else {
				typeErrs++
			}
		}
		if rec.CgoStd {
			cgoStd++
		}
		if rec.NoStd {
			noStd++
		}
	}
	for _, k := range sortedKeys(kinds) {
		add("imports resolved as "+k, kinds[k])
	}
	for _, k := range sortedKeys(unresolved) {
		add("imports unresolved: "+k, unresolved[k])
	}
	add("imports of a checkout package no go.mod/go.work wires (basis Convention, completeness Open)", convention)
	add("units with syntax or type errors", withErrs)
	add("syntax errors", syntaxErrs)
	add("type-check errors", typeErrs)
	add("cgo units typed with the cgo-off standard library", cgoStd)
	add("units on a platform the standard-library artifact lacks", noStd)
	for _, u := range p.uncovered {
		add("file in no configuration: "+u.Path+" ("+uncoveredNames[u.Reason]+")", 1)
	}
	vendored := make([]bool, len(p.units))
	for i, u := range p.units {
		vendored[i] = len(u.files) > 0 && p.files[u.files[0]].Class == model.CodeClassVendored
	}
	tl, err := translateCoverage(resolved, vendored)
	if err != nil {
		return nil, err
	}
	return append(lines, tl...), nil
}

func sortedInts(m map[int]int) []int {
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	return keys
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
