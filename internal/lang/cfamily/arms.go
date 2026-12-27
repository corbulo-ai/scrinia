package cfamily

import (
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// arms gathers the preprocessor arms each translation unit skipped in each checkout file it entered. An arm is
// unselected only when every unit that entered its file skipped it: a header's arm another unit compiled is
// translated there (its declarations come from that unit's output).
type arms struct {
	entered map[string]int             // per file, the units that entered it
	skipped map[string]map[Skipped]int // per file, each arm and the units that skipped it
	byUnit  map[string][]Skipped       // per unit, the arms it skipped, in its order
}

func newArms() *arms {
	return &arms{entered: map[string]int{}, skipped: map[string]map[Skipped]int{}, byUnit: map[string][]Skipped{}}
}

func (a *arms) add(unit string, u *unitDoc) {
	for _, f := range u.Files {
		a.entered[f]++
	}
	seen := map[Skipped]bool{}
	for _, s := range u.Skipped {
		if seen[s] {
			continue
		}
		seen[s] = true
		a.byUnit[unit] = append(a.byUnit[unit], s)
		if a.skipped[s.File] == nil {
			a.skipped[s.File] = map[Skipped]int{}
		}
		a.skipped[s.File][s]++
	}
}

// differ reports an arm in file between s and e that some units entering the file skipped and others did not.
func (a *arms) differ(file string, s, e uint32) bool {
	for sk, n := range a.skipped[file] {
		if n < a.entered[file] && s <= sk.S && sk.E <= e {
			return true
		}
	}
	return false
}

// unselected are the arms every unit entering their file skipped, in file and offset order.
func (a *arms) unselected() []Skipped {
	var out []Skipped
	for f, m := range a.skipped {
		for s, n := range m {
			if n >= a.entered[f] {
				out = append(out, s)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].File != out[j].File {
			return out[i].File < out[j].File
		}
		return out[i].S < out[j].S
	})
	return out
}

// bodies are file f's callables with a body: its functions and its types' methods.
func bodies(f *ctree.File) []*ctree.Func {
	fns := slices.Clone(f.Funcs)
	for _, t := range f.Types {
		fns = append(fns, t.Methods...)
	}
	return slices.DeleteFunc(fns, func(fn *ctree.Func) bool { return fn.Body == nil })
}

// holds reports whether arm a lies inside callable fn's body.
func holds(fn *ctree.Func, a Skipped) bool {
	return fn.Body.Site.Start <= a.S && a.E <= fn.Body.Site.End
}

// inBody reports whether arm a lies inside a body of file f.
func inBody(f *ctree.File, a Skipped) bool {
	return slices.ContainsFunc(bodies(f), func(fn *ctree.Func) bool { return holds(fn, a) })
}

// placeArms records in each body the arms the unit it was read from skipped there, as opaque statements of the
// innermost block around each: the body is that unit's, and another unit may select what it skipped (a header's
// function read under different macros), so the arm leaves the body open there, never a guess of the other arm.
func placeArms(f *ctree.File, units map[*ctree.Func]string, a *arms) {
	for _, fn := range bodies(f) {
		for _, s := range a.byUnit[units[fn]] {
			if s.File != f.Path || !holds(fn, s) {
				continue
			}
			blk := innermostBlock(fn.Body, s)
			at := sort.Search(len(blk.List), func(i int) bool { return blk.List[i].Site.Start >= s.E })
			blk.List = slices.Insert(blk.List, at, &ctree.Stmt{Kind: ctree.StmtOpaque, Site: ctree.Site{Start: s.S, End: s.E},
				Row: RowSkippedArm, Reason: model.ReasonPreprocessorArmUnselected})
		}
	}
}

// innermostBlock is the innermost block statement under s whose range holds arm a (s itself when none deeper does).
func innermostBlock(s *ctree.Stmt, a Skipped) *ctree.Stmt {
	best := s
	var visit func(x *ctree.Stmt)
	visit = func(x *ctree.Stmt) {
		if x == nil || x.Site.Start > a.S || a.E > x.Site.End {
			return
		}
		if x.Kind == ctree.StmtBlock && !x.Group {
			best = x
		}
		for _, c := range x.List {
			visit(c)
		}
		for _, c := range []*ctree.Stmt{x.Then, x.Else, x.Init, x.Body, x.Finally} {
			visit(c)
		}
		for _, c := range x.Catches {
			visit(c.Body)
		}
	}
	for _, c := range s.List {
		visit(c)
	}
	return best
}

// markDiffering marks each body holding an arm the units entering its file select differently (Decl.ArmsDiffer).
func (a *arms) markDiffering(decls []*Decl) {
	for _, d := range decls {
		if d.Body != nil {
			d.ArmsDiffer = a.differ(d.File, d.S, d.E)
		}
		for _, m := range d.Methods {
			if m.Body != nil {
				m.ArmsDiffer = a.differ(d.File, m.S, m.E)
			}
		}
	}
}

// record places the arms: in each body, the ones the unit it was read from skipped (placeArms); outside every body,
// the ones no unit selected, as file-level records that leave the file's declarations open.
func (a *arms) record(files map[string]*ctree.File, file func(string) *ctree.File, units map[*ctree.Func]string) {
	for _, f := range files {
		placeArms(f, units, a)
	}
	for _, s := range a.unselected() {
		if inBody(file(s.File), s) {
			continue // placed in the body by the unit it was read from
		}
		file(s.File).Opaque = append(file(s.File).Opaque, ctree.FileOpaque{Site: ctree.Site{Start: s.S, End: s.E}, Row: RowSkippedArm,
			Reason: model.ReasonPreprocessorArmUnselected, Open: model.LayerDecl | model.LayerControl | model.LayerValue | model.LayerCall})
	}
}
