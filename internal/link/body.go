package link

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// fn is one callable body of a unit with what identifies it.
type fn struct {
	key  model.KeyHash
	name string // callable name in its unit ("f", "T.M", "f.func1")
	file uint32
	row  uint32
	part uint32
	decl model.DeclIx
	kind model.CallableKind
	frag *model.FileFragment
	body *model.Body
	tab  *tables
}

// partView is one mapped body part: its file fragments and bodies.
type partView struct {
	files  map[uint32]*model.FileFragment
	bodies []*fn
	unit   *model.UnitFragment // the unit's own fragment, in the part that holds it
}

// viewPart reads a part's file fragments and bodies (zero-copy views).
func viewPart(b *store.Blob, part uint32, names map[[2]uint32]string) (*partView, error) {
	pv := &partView{files: map[uint32]*model.FileFragment{}}
	if i, ok := b.First(store.SecUnit); ok {
		pv.unit = &model.UnitFragment{}
		if err := b.View(i, store.SecUnit, pv.unit); err != nil {
			return nil, err
		}
	}
	for i, e := range b.Entries() {
		if e.Kind != store.SecFile {
			continue
		}
		var f model.FileFragment
		if err := b.View(i, store.SecFile, &f); err != nil {
			return nil, err
		}
		pv.files[e.File] = &f
	}
	for i, e := range b.Entries() {
		if e.Kind != store.SecBody {
			continue
		}
		f, ok := pv.files[e.File]
		if !ok || int(e.Key) >= len(f.Callables.Decl) {
			return nil, fmt.Errorf("%w: body %d/%d has no declaration", store.ErrCorrupt, e.File, e.Key)
		}
		var body model.Body
		if err := b.View(i, store.SecBody, &body); err != nil {
			return nil, err
		}
		d := f.Callables.Decl[e.Key]
		if int(d) >= len(f.Decls.Key) {
			return nil, fmt.Errorf("%w: callable %d/%d names declaration %d", store.ErrCorrupt, e.File, e.Key, d)
		}
		name, ok := names[[2]uint32{e.File, e.Key}]
		if !ok {
			return nil, fmt.Errorf("%w: body %d/%d is not in the unit's callables", store.ErrCorrupt, e.File, e.Key)
		}
		pv.bodies = append(pv.bodies, &fn{key: f.Decls.Key[d], name: name, file: e.File, row: e.Key, part: part, decl: d,
			kind: model.CallableKind(f.Decls.Sub[d]), frag: f, body: &body, tab: bodyTables(&body)})
	}
	return pv, nil
}

// callableNames maps (file, row) to the unit's callable names.
func callableNames(r *store.UnitRecord) map[[2]uint32]string {
	out := map[[2]uint32]string{}
	for i, n := range r.Callables.Name {
		out[[2]uint32{r.Callables.File[i], r.Callables.Row[i]}] = r.Strings.At(n)
	}
	return out
}

// closureCreation adds the creation rows of closure op i of body f: to the closure it makes (spec 1 row 33).
func (l *linker) closureCreation(f *fn, i int) {
	if s := f.tab.sym(model.SymIx(f.body.Ops.A[i])); s.kind == model.SymMethod {
		l.memberCreation(f, i, s)
		return
	}
	for _, t := range l.closureTargets(f, i) {
		l.add(edge{kind: model.EdgeKStatic, src: self(f, uint32(i)), dst: l.ref(t, 0), aux: model.AuxCreation, prov: exact})
	}
}

// closureTargets are the declarations of the closure op i of body f makes.
func (l *linker) closureTargets(f *fn, i int) []target {
	s := f.tab.sym(model.SymIx(f.body.Ops.A[i]))
	if s.kind == model.SymMethod {
		return nil // a half of an accessor: reading the member runs it, no call of the member does
	}
	s.recv = l.closureOwner(f)
	ts := l.lk.resolve(nil, s)
	repo := 0
	for _, t := range ts {
		if t.repo {
			repo++
		}
	}
	if repo < 2 {
		return ts
	}
	// two top callables of one name in two files (a Python module's function p.X.m and the method m of a class
	// p.X) each have a closure of this ordinal: the op makes one its own file declares
	own := ownClosures(f, s.ord)
	if len(own) == 0 {
		return ts
	}
	var out []target
	for _, t := range ts {
		if !t.repo || own[t.key] {
			out = append(out, t)
		}
	}
	return out
}

// memberCreation adds the creation row of closure op i of body f whose symbol s is a member, not a closure (an
// object literal's getter or setter half): the member is declared under the receiver its declaration carries, not
// under the maker's group, and the two halves of one member share its name, so the declaration is the member
// export of that receiver, name and ordinal (as capture.go finds the op from the member). Resolved under the
// maker's group instead, the op named a closure of that name and ordinal (a wrong creation row) or none.
func (l *linker) memberCreation(f *fn, i int, s sym) {
	e := &l.lk.r.Exports
	for _, t := range l.lk.resolve(nil, s) {
		if t.repo && (e.Ord[t.row] != s.ord || e.Kind[t.row] == model.DeclCallable && model.CallableKind(e.Sub[t.row]) == model.CallableClosure) {
			continue // the other half, another overload, or a closure of the name
		}
		prov, reason := l.targetProv(t)
		l.add(edge{kind: model.EdgeKStatic, src: self(f, uint32(i)), dst: l.ref(t, 0), aux: model.AuxCreation, prov: prov, reason: reason})
	}
}

// ownClosures are the keys of the closures of ordinal ord that body f's file declares under f's top callable (one,
// or one per build condition).
func ownClosures(f *fn, ord uint32) map[model.KeyHash]bool {
	d := &f.frag.Decls
	top := topCallable(d, f.decl)
	out := map[model.KeyHash]bool{}
	for di, k := range d.Kind {
		if k == model.DeclCallable && model.CallableKind(d.Sub[di]) == model.CallableClosure && d.Ord[di] == ord &&
			topCallable(d, model.DeclIx(di)) == top {
			out[d.Key[di]] = true
		}
	}
	return out
}

// closureOwner is the receiver the export rows give a closure made in body f (scan's exports): the name of the
// top-level callable enclosing f, or "" when the unit has no body of that callable (a module's initialiser). A
// closure is declared in its maker's file, so the closure op's symbol is resolved under it whatever owner its
// language's symbol names (a TypeScript closure's symbol names its binding, not its group).
func (l *linker) closureOwner(f *fn) string {
	if g, ok := l.fns[[2]uint32{f.file, uint32(topCallable(&f.frag.Decls, f.decl))}]; ok {
		return g.name
	}
	return ""
}

// topCallable is the top-level callable enclosing declaration di: up the language's closure parents.
func topCallable(d *model.Decls, di model.DeclIx) model.DeclIx {
	for d.Kind[di] == model.DeclCallable && model.CallableKind(d.Sub[di]) == model.CallableClosure && d.Parent[di] != model.NoDecl {
		di = d.Parent[di]
	}
	return di
}

// sym is a symbol of a body or fragment in text form.
type sym struct {
	kind            model.SymKind
	pkg, recv, name string
	ord             uint32
	match           string         // an anonymous interface's method: the language's match key
	seal            string         // a sealed one's sealing package (model.Syms.Seal)
	overload        string         // the target's overload key (model.Syms.Overload); "" when the name is it
	flags           model.SymFlags // the language's facts about the target
}

// catalogueName is the name the catalogue keys the target by: its overload key when the language states one, else
// its name.
func (s sym) catalogueName() string {
	if s.overload != "" {
		return s.overload
	}
	return s.name
}

func (t *tables) sym(s model.SymIx) sym {
	if s == model.NoSym || int(s) >= len(t.syms.Kind) {
		return sym{}
	}
	return sym{kind: t.syms.Kind[s], pkg: t.str(t.syms.Pkg[s]), recv: t.str(t.syms.Recv[s]), name: t.str(t.syms.Name[s]), ord: t.syms.Ord[s],
		match: t.str(t.syms.Match[s]), seal: t.str(t.syms.Seal[s]), overload: t.str(t.syms.Overload[s]), flags: t.syms.Flags[s]}
}

// partWriter is a write below a field held in place (spec 2 C7): the write op storing below it, or a call whose
// receiver is the field's implicit address (call).
type partWriter struct {
	op   uint32
	call bool
}

// changedInPlace are the field-address ops of body b through which this body only changes the field in place, each
// with the writes below it (spec 2 C7): an address the language takes (OpImplicit) whose every use is a call's
// receiver, or the base of a field or element read or write, or the base of another implicit field or element
// address that is itself used only so. Its writers are the field and element writes and the calls at the end of
// those uses, at any depth (a read below writes nothing). An address used any other way (stored, passed as an
// argument, returned, the base of an address the code takes) is kept by someone: it is an address taken, not in
// the map.
func changedInPlace(b *model.Body) map[uint32][]partWriter {
	o := &b.Ops
	implicitAddr := func(v uint32) bool {
		k := o.Kind[v]
		return (k == model.OpAddrField || k == model.OpAddrElem) && o.Flags[v]&model.OpImplicit != 0
	}
	kept := map[uint32]bool{}           // an implicit address with a use that keeps it
	below := map[uint32][]uint32{}      // an implicit address → the implicit addresses taken below it
	direct := map[uint32][]partWriter{} // an implicit address → the writes and calls using it directly
	for i, k := range o.Kind {
		model.ValueOperands(b, i, func(v model.OpIx, slot uint32) {
			x := uint32(v)
			if x >= uint32(len(o.Kind)) || !implicitAddr(x) {
				return
			}
			switch {
			case k == model.OpCall && slot == 1: // the receiver
				direct[x] = append(direct[x], partWriter{op: uint32(i), call: true})
			case slot == 0 && (k == model.OpFieldWrite || k == model.OpElemWrite):
				direct[x] = append(direct[x], partWriter{op: uint32(i)})
			case slot == 0 && (k == model.OpFieldRead || k == model.OpElemRead):
			case slot == 0 && implicitAddr(uint32(i)):
				below[x] = append(below[x], uint32(i))
			default:
				kept[x] = true
			}
		})
	}
	for _, sp := range b.Blocks.Args {
		for _, a := range b.Operands[sp.Off : sp.Off+sp.N] {
			kept[uint32(a)] = true
		}
	}
	type state struct {
		in      bool
		writers []partWriter
	}
	done := map[uint32]*state{}
	var visit func(v uint32) *state
	visit = func(v uint32) *state {
		if s, ok := done[v]; ok {
			return s
		}
		s := &state{in: !kept[v], writers: direct[v]}
		done[v] = s // an address is taken below itself in no body: the ops are in order
		for _, c := range below[v] {
			cs := visit(c)
			s.in = s.in && cs.in
			s.writers = append(s.writers, cs.writers...)
		}
		return s
	}
	out := map[uint32][]partWriter{}
	for i, k := range o.Kind {
		if k == model.OpAddrField && implicitAddr(uint32(i)) {
			if s := visit(uint32(i)); s.in {
				out[uint32(i)] = s.writers
			}
		}
	}
	return out
}
