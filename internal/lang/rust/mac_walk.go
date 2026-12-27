package rust

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// The expansion walk (the Reference, "Macros By Example": "Scoping, Exporting, and Importing"): a unit's module
// tree is walked in textual order — each file's items in source order, a `mod m;` descending into its file where
// it stands — so a macro_rules! definition is visible after it in its module and the modules nested in it, and past
// a #[macro_use] module's end in the enclosing one. Item-position invocations expand where they stand: their items
// join the file's header (the expanded header the crate table and the declaration walk read) and their own
// definitions, invocations and `mod` items are walked in turn.

// fileExp is one member file as the unit's expansions extend it.
type fileExp struct {
	env      *macEnv // the unit's macros (a body's invocations expand in the declaration walk)
	size     uint32
	ext      []byte              // the file's text, then each expansion (offsets past the file's end)
	head     *header             // the file's header with its expansions' facts
	segs     []*segment          // in placement order
	byCall   map[span][]*segment // an expanded invocation's or derive's span (extended text) → its expansions
	expanded map[span]bool       // expanded invocations' spans (no longer hidden)
	marks    []mark              // textual positions of the walk in this file, by offset
	modPath  string
	bodies   map[span]bool // invocations in bodies whose expansion is a block (`fn __rsx_expansion() { … }`)
	// items are, by task (the file's bodyTasks), the items of its body the index declares, those its macros expand to
	// too: the last segment of their paths by their start in the extended text. The declaration walk writes them
	// (noteItems), the bodies read them.
	items map[int]map[uint32]string
	blank *blankText // the parse buffer of the file's parts parsed alone
	// generated are the items (by their start in the extended text) a derive of which the index does not expand into
	// bodies (a third-party derive the derive table states as declarations, or an unknown one): its generated code
	// may read and write the item's fields, and no row states it (DeclGeneratedAccess)
	generated map[uint32]bool
}

// maxExpansion is the text one file's macros may expand to, in bytes. A macro that takes its input a token at a time
// repeats what is left at every step, so the text grows with the square of the input: tokio's select! with 64 branches
// expands to over 98 MB. The recursion limit does not stop it, as each step is one level. Every expansion's text and tree
// are held until the file is written, at up to 256 bytes a byte (capacity.SyntaxTreeBytesPerSourceByte): 2 GB here.
// An invocation past it is left as it is written, as one past the recursion limit is.
var maxExpansion = 8 << 20

// full reports whether the file's expansions have reached maxExpansion.
func (fe *fileExp) full() bool { return len(fe.ext)-int(fe.size) >= maxExpansion }

// hides reports whether the file's header holds [start, end) as a place hiding declarations.
func (fe *fileExp) hides(start, end uint32) bool {
	for _, x := range fe.head.Hidden {
		if x.Start == start && x.End == end {
			return true
		}
	}
	return false
}

// mark is the walk's position seq reached at offset off of the file.
type mark struct {
	off uint32
	seq int
}

// seqAt is the textual position of offset off (a body's invocation): the last mark at or before it.
func (fe *fileExp) seqAt(off uint32) int {
	i := sort.Search(len(fe.marks), func(i int) bool { return fe.marks[i].off > off })
	if i == 0 {
		return 0
	}
	return fe.marks[i-1].seq
}

// segAt is the expansion holding offset off of the extended text (nil: the file's own text).
func (fe *fileExp) segAt(off uint32) *segment {
	if off < fe.size {
		return nil
	}
	i := sort.Search(len(fe.segs), func(i int) bool { return fe.segs[i].end > off })
	if i < len(fe.segs) && fe.segs[i].base <= off {
		return fe.segs[i]
	}
	return nil
}

// origin maps a span of the extended text to the file: itself, or what its expansion's tokens stand for.
func (fe *fileExp) origin(start, end uint32) (span, bool) {
	s := fe.segAt(start)
	if s == nil {
		return span{start, end}, false
	}
	o, exp := s.origin(start, end)
	for !exp && o.start >= fe.size { // a caller's tokens that themselves came from an outer expansion
		outer := fe.segAt(o.start)
		if outer == nil {
			break
		}
		o, exp = outer.origin(o.start, o.end)
	}
	if exp && s.call.start >= fe.size {
		return fe.origin(s.call.start, s.call.end)
	}
	return o, exp
}

// lineOf is the file line of an offset of the extended text.
func (fe *fileExp) lineOf(lines []uint32, off uint32) uint32 {
	if off >= fe.size {
		o, _ := fe.origin(off, off+1)
		off = o.start
	}
	return uint32(sort.Search(len(lines), func(i int) bool { return lines[i] > off }))
}

// unitExp is a unit's expansion walk: its member files, failures, and each member's extended file.
type unitExp struct {
	members []member
	fails   []modFail
	files   map[int]*fileExp
	env     *macEnv
}

// walkCtx is one walk.
type walkCtx struct {
	p    *plan
	ctx  context.Context
	env  *macEnv
	ux   *unitExp
	seen map[int]bool
	err  error
}

// expandUnit walks unit u's module tree from root with its macros: crates are the dependencies' surfaces (nil at
// planning, when only the crate's own macros expand: a dependency's macro declares no module of this crate).
func (p *plan) expandUnit(ctx context.Context, u *unit, root int, crates map[string]*surface) (*unitExp, error) {
	env := &macEnv{unit: u.id, defs: map[string][]*scopedDef{}, exported: map[string]*macroDef{}, crates: crates,
		prelude: p.prelude(u), limit: recursionLimit(p.header(root)), fails: map[string]int64{}, decl: map[string]map[string]*macroDef{},
		frag: newFragCache(ctx, p.lang.grammar)}
	for _, s := range []string{"core", "alloc", "std"} {
		if _, ok := crates[s]; ok && s != u.id {
			env.macroUse = append(env.macroUse, s) // the sysroot's exported macros are in every crate's macro_use prelude
		}
	}
	for _, x := range p.header(root).Externs {
		if x.MacroUse && x.Name != "std" && x.Name != "core" && x.Name != "alloc" {
			env.macroUseOther = true
			env.macroUseExterns = append(env.macroUseExterns, x.Name)
		}
	}
	w := &walkCtx{p: p, ctx: ctx, env: env, ux: &unitExp{files: map[int]*fileExp{}, env: env}, seen: map[int]bool{}}
	env.binds = func(mod string) []useFact {
		var out []useFact
		for _, fe := range w.ux.files {
			out = append(out, fe.bindsIn(p, mod)...)
		}
		return out
	}
	w.visit(visit{file: root, dirOwner: true, cond: p.header(root).FileCfg})
	if w.err == nil {
		w.err = env.frag.err
	}
	return w.ux, w.err
}

// recursionLimit is the crate's #![recursion_limit = "N"], else the Reference's default (referenceRecursionLimit):
// the depth of nested expansions rustc accepts, the fuse of this walk, and the auto-deref steps a method call takes
// (derefChain).
func recursionLimit(h *header) int {
	if h != nil {
		for _, a := range h.Attrs {
			if a.Name != "recursion_limit" {
				continue
			}
			if i := strings.Index(a.Text, "\""); i >= 0 {
				if j := strings.Index(a.Text[i+1:], "\""); j >= 0 {
					if n, err := strconv.Atoi(a.Text[i+1 : i+1+j]); err == nil {
						return n
					}
				}
			}
		}
	}
	return referenceRecursionLimit
}

// event is one item of a file the walk acts on, in source order.
type event struct {
	start  uint32
	kind   int // evMod, evDef, evCall, evDerive
	ix     int
	parent int32
}

const (
	evMod = iota + 1
	evDef
	evCall
	evDerive
)

// eventsOf are the header's facts from index from of each list on (the file's, or an expansion's just merged).
func eventsOf(h *header, mods, defs, calls, derives int) []event {
	var out []event
	for i := mods; i < len(h.Mods); i++ {
		out = append(out, event{start: h.Mods[i].Start, kind: evMod, ix: i, parent: h.Mods[i].Parent})
	}
	for i := defs; i < len(h.Defs); i++ {
		out = append(out, event{start: h.Defs[i].Start, kind: evDef, ix: i, parent: h.Defs[i].Parent})
	}
	for i := calls; i < len(h.Calls); i++ {
		out = append(out, event{start: h.Calls[i].Start, kind: evCall, ix: i, parent: h.Calls[i].Parent})
	}
	for i := derives; i < len(h.Derives); i++ {
		out = append(out, event{start: h.Derives[i].Start, kind: evDerive, ix: i, parent: h.Derives[i].Parent})
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].start < out[b].start })
	return out
}

// visit walks one module file.
func (w *walkCtx) visit(v visit) {
	p := w.p
	w.seen[v.file] = true
	w.ux.members = append(w.ux.members, member{file: v.file, modPath: v.modPath, cond: v.cond})
	h := p.header(v.file)
	if h == nil {
		return
	}
	fe := &fileExp{head: copyHeader(h), byCall: map[span][]*segment{}, expanded: map[span]bool{}, modPath: v.modPath,
		env: w.env, bodies: map[span]bool{}, generated: map[uint32]bool{}}
	w.ux.files[v.file] = fe
	if ds, ok := p.src.(declMacroSource); ok {
		texts, err := ds.declMacros(p.files[v.file].Path)
		if err != nil {
			w.err = err
			return
		}
		for _, t := range texts {
			d, err := readDeclMacro(t)
			if err != nil {
				w.env.fail("unreadable-definition")
				continue
			}
			d.crate = w.env.unit
			if w.env.decl[v.modPath] == nil {
				w.env.decl[v.modPath] = map[string]*macroDef{}
			}
			w.env.decl[v.modPath][d.name] = d
		}
	}
	if len(h.Defs)+len(h.Calls)+len(h.Derives) > 0 {
		content, err := p.src.Read(p.files[v.file].Path)
		if err != nil {
			w.err = fmt.Errorf("reading %s: %w", p.files[v.file].Path, err)
			return
		}
		fe.ext, fe.size = append([]byte(nil), content...), uint32(len(content))
	} else {
		fe.size = uint32(p.files[v.file].Size)
	}
	w.events(fe, v, eventsOf(fe.head, 0, 0, 0, 0), 0)
	fe.marks = append(fe.marks, mark{off: ^uint32(0), seq: w.env.seq})
}

// events acts on a file's events in order at expansion depth d.
func (w *walkCtx) events(fe *fileExp, v visit, evs []event, d int) {
	type open struct {
		ix  int32
		end uint32
	}
	var stack []open
	closeTo := func(off uint32) {
		for len(stack) > 0 && stack[len(stack)-1].end <= off {
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if fe.head.Mods[top.ix].MacroUse {
				w.lift(w.modPath(fe, v, top.ix), w.modPath(fe, v, fe.head.Mods[top.ix].Parent))
			}
		}
	}
	for _, e := range evs {
		if w.err != nil {
			return
		}
		closeTo(e.start)
		w.env.seq++
		switch e.kind {
		case evMod:
			m := fe.head.Mods[e.ix]
			if m.Inline {
				stack = append(stack, open{ix: int32(e.ix), end: m.End})
				continue
			}
			w.outOfLine(fe, v, int32(e.ix))
		case evDef:
			w.define(fe, v, e.ix)
		case evCall:
			w.call(fe, v, e.ix, d)
		case evDerive:
			w.derive(fe, v, e.ix, d)
		}
		if e.start < fe.size {
			// a body after this item sees what the walk has defined by now (its expansions' definitions too)
			fe.marks = append(fe.marks, mark{off: e.start, seq: w.env.seq})
		}
	}
	closeTo(^uint32(0))
}

// modPath is the module path of scope parent (an inline module index, -1 the file) of a file.
func (w *walkCtx) modPath(fe *fileExp, v visit, parent int32) string {
	if parent < 0 {
		return v.modPath
	}
	chain := append(w.p.inlineChain(fe.head, parent), parent)
	return modJoin(v.modPath, inlineNames(fe.head, chain)...)
}

// lift extends the definitions scoped to module from to the enclosing module to (#[macro_use]).
func (w *walkCtx) lift(from, to string) {
	for _, ds := range w.env.defs {
		for _, d := range ds {
			if d.scope == from {
				d.scope = to
			}
		}
	}
}

// outOfLine descends into a `mod m;` item's file (the module tree's rules: moduleFiles).
func (w *walkCtx) outOfLine(fe *fileExp, v visit, ix int32) {
	p := w.p
	m := fe.head.Mods[ix]
	inline := p.inlineChain(fe.head, ix)
	scope := modJoin(v.modPath, inlineNames(fe.head, inline)...)
	cond := and(v.cond, inlineCond(fe.head, inline), m.Cfg)
	if !p.target.holds(cond) {
		return // the shape generator's target does not compile it (its alternative arm may)
	}
	for _, c := range p.moduleFiles(p.files[v.file].Path, v.dirOwner, fe.head, inline, m) {
		if c.fail != "" {
			w.ux.fails = append(w.ux.fails, modFail{file: v.file, line: m.Line, name: m.Name, reason: c.fail})
			continue
		}
		f := p.byPath[c.path]
		switch {
		case p.header(f) == nil:
			w.ux.fails = append(w.ux.fails, modFail{file: v.file, line: m.Line, name: m.Name, reason: "file-does-not-parse"})
		case w.seen[f]:
			w.ux.fails = append(w.ux.fails, modFail{file: v.file, line: m.Line, name: m.Name, reason: "reached-twice"})
		default:
			w.visit(visit{file: f, modPath: modJoin(scope, m.Name), dirOwner: c.dirOwner,
				cond: and(cond, c.when, p.header(f).FileCfg)})
		}
	}
	if m.MacroUse {
		w.lift(modJoin(scope, m.Name), scope)
	}
}
