package memgraph

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// unparsedParts are the files holding a place the parser did not understand outside every function's body (a
// file-level syntax gap that leaves declarations open), in file-row order, one row per path: a declaration written
// there is in no list the index holds. A place inside a function's body is that body's own gap, stated at its
// operations. Only the files of the units link names as holding hidden declarations are read (hiddenUnits), so a
// generation without one reads none.
func (gr *Graph) unparsedParts(ctx context.Context) ([]unitAbsence, error) {
	hidden := map[uint32]bool{}
	for _, u := range gr.hiddenUnits {
		hidden[u] = true
	}
	if len(hidden) == 0 {
		return nil, nil
	}
	t := &gr.g.Manifest.Files
	var out []unitAbsence
	seen := map[string]bool{}
	for r := range t.Path {
		path := t.Strings.At(t.Path[r])
		if t.Unit[r] == model.NoIndex || !hidden[t.Unit[r]] || seen[path] {
			continue
		}
		row := store.FileRow{Path: path, Unit: t.Unit[r], Part: t.Part[r], Key: t.File[r]}
		if _, held, err := gr.g.FragmentBytes(ctx, row); err != nil {
			return nil, fmt.Errorf("memgraph: the declarations of %s: %w", path, err)
		} else if !held {
			continue // the file did not translate: its failure is its absence
		}
		frag, err := gr.g.Fragment(ctx, row)
		if err != nil {
			return nil, fmt.Errorf("memgraph: the declarations of %s: %w", path, err)
		}
		places, err := gr.unparsedPlaces(ctx, gr.fileBase+uint32(r), path, frag)
		if err != nil {
			return nil, err
		}
		if len(places) == 0 {
			continue
		}
		seen[path] = true
		more := ""
		if n := len(places) - 1; n > 0 {
			more = fmt.Sprintf(" and %d more place%s", n, plural(n))
		}
		out = append(out, unitAbsence{node: gr.fileBase + uint32(r), reason: model.ReasonParseRecovery, places: places,
			detail: fmt.Sprintf("the parser did not understand lines %d to %d%s of %s: what is declared there is not known",
				places[0][0], places[0][1], more, path)})
	}
	return out, nil
}

// unparsedPlaces are the first and last lines of a file's syntax gaps that leave declarations open and lie in no
// function's body; node is the file's.
func (gr *Graph) unparsedPlaces(ctx context.Context, node uint32, path string, frag *model.FileFragment) ([][2]uint32, error) {
	var gaps []model.Site
	o := &frag.Opaques
	for i := range o.Kind {
		if o.Op[i] == model.NoOp && o.Reason[i] == model.ReasonParseRecovery && o.Open[i]&model.LayerDecl != 0 {
			gaps = append(gaps, o.Site[i])
		}
	}
	if len(gaps) == 0 {
		return nil, nil
	}
	for _, c := range gr.fileCallables[node] {
		at, err := gr.g.Callable(ctx, gr.cl.Nodes.Unit[c], gr.cl.Nodes.Row[c])
		if err != nil {
			return nil, fmt.Errorf("memgraph: a function of %s: %w", path, err)
		}
		if model.CallableKind(frag.Decls.Sub[frag.Callables.Decl[at.Row]]) == model.CallablePackageInit {
			continue // the file's own statements: a declaration skipped among them is the file's
		}
		start, o := frag.Callables.BodyStart[at.Row], &gr.fns[c].b.Opaques
		for i, why := range o.Reason {
			if s := o.Site[i]; why == model.ReasonParseRecovery {
				gaps = slices.DeleteFunc(gaps, func(g model.Site) bool { return start+s.Start <= g.Start && g.End <= start+s.End })
			}
		}
	}
	line := func(off uint32) uint32 {
		l, _ := lineCol(frag.LineStarts, off)
		return l
	}
	places := make([][2]uint32, len(gaps))
	for i, g := range gaps {
		places[i] = [2]uint32{line(g.Start), line(max(g.Start, g.End-min(g.End, 1)))}
	}
	return places, nil
}

// withGaps are the callables whose body states a syntax gap that may hold a read, a write or a call.
func (gr *Graph) withGaps() (out []uint32) {
	for c, f := range gr.fns {
		if f == nil || f.b == nil {
			continue
		}
		for i := range f.b.Opaques.Kind {
			if hiddenAccess(&f.b.Opaques, i) {
				out = append(out, uint32(c))
				break
			}
		}
	}
	return out
}

// hiddenAccess reports whether not-modelled record i of a body is code the parser did not understand that may read,
// write or call.
func hiddenAccess(o *model.Opaques, i int) bool {
	return o.Reason[i] == model.ReasonParseRecovery && o.Open[i]&(model.LayerValue|model.LayerCall) != 0
}

// hidesCode reports whether the generation holds a place the parser did not understand that may hide code.
func (gr *Graph) hidesCode() bool { return len(gr.hiddenUnits) > 0 || len(gr.gapFns) > 0 }

// unparsedBodies are the files with a function that has such a gap (gapFns), one row per file in file order. The
// function states the gap at its own ops, and no declaration is hidden there, so a list of what is declared leaves
// these out; the accesses and the calls hidden there are in no other declaration's lists (unparsedOf).
func (gr *Graph) unparsedBodies() []unitAbsence {
	n := map[uint32]int{}
	for _, c := range gr.gapFns {
		n[gr.fns[c].fileNode]++
	}
	t := &gr.g.Manifest.Files
	var out []unitAbsence
	for _, node := range slices.Sorted(maps.Keys(n)) {
		out = append(out, unitAbsence{node: node, reason: model.ReasonParseRecovery, places: [][2]uint32{},
			detail: fmt.Sprintf("the parser did not understand a part of %d function%s of %s: what is read, written and called there is not known",
				n[node], plural(n[node]), t.Strings.At(t.Path[node-gr.fileBase]))})
	}
	return out
}

// declares reports whether file path is a declaration file, which holds no code: what is hidden in it reads, writes and
// calls nothing.
func declares(path string) bool {
	for _, ext := range []string{".d.ts", ".d.mts", ".d.cts", ".pyi"} {
		if strings.HasSuffix(path, ext) {
			return true
		}
	}
	return false
}

// whole keeps the absences of facts that are not held at all, and leaves out the places of a file that is otherwise
// read (unparsedParts): a read of what is held at a known node misses nothing by them.
func whole(a unitAbsence) bool { return a.places == nil }

// wholeOnly narrows an absence filter (nil: every absence) to the whole ones.
func wholeOnly(only func(unitAbsence) bool) func(unitAbsence) bool {
	return func(a unitAbsence) bool { return whole(a) && (only == nil || only(a)) }
}

// layoutKinds are the node kinds that are the repository's layout and not what its files declare.
var layoutKinds = kinds(KindFile, KindUnit, KindModule, KindGeneration)

// unseenEnd reports whether code the index did not see may hold an edge of fam at the known node n, followed in the
// direction of adj. An edge is the row of the body that makes it, so what a known body calls, passes on, reads and
// writes is whole (a subtype hidden there opens the call itself, at link); what other code does to n is not: the
// calls and registrations of a callable, the values given to its parameters, the uses of what it returns, what its
// callers hold in the state it reads, and every access of a declaration.
func (gr *Graph) unseenEnd(fam graphaccess.Family, adj Adjacency, n uint32) bool {
	d := familyDecl(fam)
	if d.UnitLocal || !codeFamily(d) {
		return false
	}
	switch fam {
	case FamArg:
		f, op, ok := gr.opOf(n)
		return adj == In && ok && f.b.Ops.Kind[op] == model.OpParam
	case FamRet:
		return adj == Out
	case FamCellCaller:
		f, ok := gr.fnAt(n)
		return ok && gr.Kinds[n] == KindMemory && f.keys[n-f.off[2]].kind == model.MemEntry
	}
	switch gr.Kinds[n] {
	case KindDecl, KindElems, KindType:
		return adj != In || !gr.declPlaces[n].constant // nobody writes a constant
	case KindCallable:
		return adj == In
	}
	return false
}

// nameReach is which code can name a declaration, by its stored row.
type nameReach uint8

const (
	reachAll  nameReach = iota // code of any unit
	reachUnit                  // code of its build unit (no model.DeclExported)
	reachFile                  // code of its file, and of the files that take the file in (model.VisibilityPrivate besides)
)

// reachOf is the reach of declaration x of fragment f. It is reachAll where no place hides code, since
// nothing asks then.
func (gr *Graph) reachOf(f *model.FileFragment, x uint32) nameReach {
	if !gr.hidesCode() || f.Decls.Flags[x]&model.DeclExported != 0 {
		return reachAll
	}
	v := &f.Visibility
	for i, d := range v.Decl {
		if uint32(d) == x && v.Vis[i] == model.VisibilityPrivate {
			if slices.Contains(f.Decls.Kind, model.DeclNamespace) {
				return reachUnit // private to a module, it is named in the modules inside too, whose code may be other files
			}
			return reachFile
		}
	}
	return reachUnit
}

// holdNameReach keeps the reach of the callables of fragment f of repository unit u that not all code can name.
func (gr *Graph) holdNameReach(u uint32, f *model.FileFragment) {
	if !gr.hidesCode() {
		return
	}
	if gr.callableReach == nil {
		gr.callableReach = map[uint32]nameReach{}
	}
	d := &f.Decls
	for x, k := range d.Kind {
		if k != model.DeclCallable {
			continue
		}
		if n, ok := gr.repo[unitKey{u, d.Key[x]}]; ok {
			if to := gr.reachOf(f, uint32(x)); to != reachAll {
				gr.callableReach[n] = to
			}
		}
	}
}

// takesIn reports whether file node from is one of the files to, or takes one in through its recorded imports, one
// after another (FamFileImport: an include, which brings the names the included file sees).
func (gr *Graph) takesIn(from uint32, to []uint32) bool {
	seen := map[uint32]bool{from: true}
	for queue := []uint32{from}; len(queue) > 0; queue = queue[1:] {
		if slices.Contains(to, queue[0]) {
			return true
		}
		gr.Fwd.Edges(queue[0], FamFileImport, func(k uint32) {
			if n := gr.Fwd.To[k]; !seen[n] {
				seen[n] = true
				queue = append(queue, n)
			}
		})
	}
	return false
}

// unparsedOf are the files with unparsed places (unparsedParts, unparsedBodies) whose hidden code can name what node n is of, its
// function or declaration (nameReach): code of n's language, and no library's code where n is the repository's. n of
// no known unit is any code's. A test file is none of them where the question leaves test code out (tests: whether it
// reads it) and n is not test code: a hop from n into that file would be left out too.
func (gr *Graph) unparsedOf(n uint32, tests bool) []unitAbsence {
	if !gr.unparsed {
		return nil
	}
	files, units := &gr.g.Manifest.Files, &gr.g.Manifest.Units
	nodesOf := func(path string) (out []uint32) { // a file several units own has a row for each
		for _, r := range gr.fileRows(path) {
			out = append(out, gr.fileBase+r)
		}
		return out
	}
	unit, reach := model.NoIndex, reachAll
	var own []uint32 // the file declaring it
	if d, ok := gr.Decl(n); ok {
		p := gr.declPlaces[n]
		unit, reach, own = d.Unit, p.reach, nodesOf(p.file)
	} else {
		c := gr.Owner[n]
		if gr.Kinds[n] == KindCallable {
			c = n
		}
		if c != model.NoIndex && gr.Kinds[c] == KindCallable {
			unit, reach = gr.cl.Nodes.Unit[c], gr.callableReach[c]
			if gr.Fn(c) {
				own = nodesOf(files.Strings.At(files.Path[gr.fns[c].fileNode-gr.fileBase]))
			}
		}
	}
	library := func(u uint32) bool { return int(u) < len(units.Origin) && units.Origin[u] == model.CodeOriginLibrary }
	names := func(file uint32) bool { // whether code of the file can name n
		u := files.Unit[file-gr.fileBase]
		switch {
		case unit == model.NoIndex:
			return true
		case u == model.NoIndex:
			return false
		case reach == reachFile && len(own) > 0:
			return gr.takesIn(file, own)
		case reach != reachAll:
			return u == unit
		}
		return u == unit || units.Lang[u] == units.Lang[unit] && (library(unit) || !library(u))
	}
	tests = tests || gr.testCode(n)
	accessed := gr.Kinds[n] != KindType && gr.declPlaces[n].kind != model.DeclTypeDecl
	var out []unitAbsence
	for _, a := range gr.hiddenCode {
		if accessed && declares(files.Strings.At(files.Path[a.node-gr.fileBase])) || !tests && files.Class[a.node-gr.fileBase] == model.CodeClassTest {
			continue
		}
		if slices.ContainsFunc(nodesOf(files.Strings.At(files.Path[a.node-gr.fileBase])), names) {
			out = append(out, a)
		}
	}
	return out
}

// meetsUnparsed records the unparsed places that may hold a further edge of rule ru at the node of fact f (unseenEnd).
// A call hidden there may have run any code before the read of a package variable that f carries, and that leaves what
// one of the variable's writers stored (variableStated): the writers answer for it, and only a place that can name the
// variable hides another.
func (r *run) meetsUnparsed(ru *Rule, f fact) {
	gr, n := r.gr, f.node
	if !gr.unparsed || !gr.unseenEnd(ru.Fam, ru.Adj, n) {
		return
	}
	places := gr.unparsedOf(n, r.res.TestCode)
	if d, ok := gr.variableRead(f.read); ok && ru.Fam == FamCellCaller && len(places) > 0 && r.variableStated(f) {
		places = gr.unparsedOf(d, r.res.TestCode)
	}
	for _, a := range places {
		r.brkKey(a.detail, a.gap())
	}
}

// unparsedForHop are the breaks of the unparsed places that may hold a further edge of a hop over families (none
// named: every one) from starts, followed in the direction of adj (unseenEnd).
func (gr *Graph) unparsedForHop(starts []uint32, families []string, adj Adjacency) []ResBreak {
	if !gr.unparsed {
		return nil
	}
	fams := Families
	if len(families) > 0 {
		voc := familyVocab()
		fams = make([]graphaccess.Family, len(families))
		for i, f := range families {
			fams[i] = voc[f]
		}
	}
	var out []ResBreak
	seen := map[uint32]bool{}
	for _, n := range starts {
		if !slices.ContainsFunc(fams, func(f graphaccess.Family) bool { return gr.unseenEnd(f, adj, n) }) {
			continue
		}
		for _, a := range gr.unparsedOf(n, true) {
			if !seen[a.node] {
				seen[a.node] = true
				out = append(out, a.gap())
			}
		}
	}
	return out
}
