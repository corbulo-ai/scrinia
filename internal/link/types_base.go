package link

import "github.com/corbulo-ai/scrinia/internal/model"

// valueBase reports whether a base's declarations are values, not types: a repository variable, constant or
// callable an extends clause names (TypeScript `class D extends Mixed` with Mixed a const holding a constructor).
func (l *linker) valueBase(dsts []target) bool {
	for _, d := range dsts {
		if d.repo && l.lk.r.Exports.Kind[d.row] != model.DeclTypeDecl {
			return true
		}
	}
	return false
}

// classTaken writes the row of a repository class whose value global read i of body f (symbol s resolving to t)
// hands on — passed to a function, stored, returned, anything but the object of a member read or call
// (SAML.prototype, SAML.create(): the class's own members, run with it as their receiver): a
// HierarchyComputed row keyed by the class (reason UsedAsValue). Wherever the value goes, code may make a class
// extending it (a mixin: `class extends Base`, in the repository or in a library, held or not, whose code is never
// read as a class), and an instance of such a class runs its own methods where the class's would run, so the class's
// virtual nodes are Open. Library code names no repository class: a repository class reaches it only through such a
// value. The class's own declaration writes its value to its binding; that is no read.
//
// The read's writes below the class value are memberReplaced's: the class value itself is the object of a member
// write there, not handed on.
func (l *linker) classTaken(f *fn, i int, s sym, t target) {
	if !t.repo {
		return
	}
	ty, ok := l.lk.typ(s.pkg, joinOwner(s.recv, s.name))
	if !ok || l.lk.r.Types.Flags[ty]&model.SurfaceClass == 0 || l.lk.r.Types.Decl[ty] != t.key {
		return
	}
	if l.lk.r.Exports.Flags[t.row]&model.ExportNominal != 0 {
		return // a nominal class's subtypes are the types declaring it as a base: a value of it makes none
	}
	u := l.usesOf(f.body)
	for _, x := range u.of[i] {
		if !memberUse(f.body, x) && (f.body.Ops.Kind[x.op] != model.OpFieldWrite || x.slot != 0) {
			l.hier = append(l.hier, hierRow{key: t.key, kind: model.HierarchyComputed, reason: model.ReasonUsedAsValue})
			break
		}
	}
	l.memberReplaced(f, i, ty)
}

// memberReplaced writes the rows of the members of class ty that code replaces at run time through global read i of
// body f of the class's value: a write below the class value — a member written on it (X.m = f) or on one of its
// members' values (X.prototype.m = f), directly or through a local holding that member's value — replaces the
// methods of that name the class's method set reaches; such a member's value handed on whole (X.prototype passed to
// a call, stored, captured: Object.assign, Object.defineProperty, sinon.stub, any code) may have any of them
// replaced. Each replaced method gets a HierarchyComputed row keyed by its declaration (reason DynamicCode: the code
// a call of it runs is set at run time), which
// opens every virtual node an instance running it dispatches through: an instance of the class, or of a subclass not
// replacing it, runs what was stored. A write deeper (X.prototype.m.n = v) changes a member's value, not what a call
// of it runs.
func (l *linker) memberReplaced(f *fn, i, ty int) {
	b, u := f.body, l.usesOf(f.body)
	names := map[string]bool{}
	whole := false
	write := func(x opUse) bool { // a member write on the object: its name replaced
		if b.Ops.Kind[x.op] != model.OpFieldWrite || x.slot != 0 {
			return false
		}
		names[f.tab.sym(model.SymIx(b.Ops.B[x.op])).name] = true
		return true
	}
	for _, x := range u.of[i] {
		switch {
		case write(x):
		case b.Ops.Kind[x.op] == model.OpFieldRead && x.slot == 0:
			// a member's value of the class (its prototype): follow it and the locals holding it
			for _, v := range u.held(b, x.op) {
				for _, y := range u.of[v] {
					switch {
					case write(y), memberUse(b, y), u.aliases(b, y):
					default:
						whole = true
					}
				}
			}
			if u.capturedFrom(b, x.op) {
				whole = true
			}
		}
	}
	r := l.lk.r
	for m := r.Types.MethFirst[ty]; m < r.Types.MethFirst[ty]+r.Types.MethCount[ty]; m++ {
		if r.Methods.Unit[m] == model.NoIndex || !whole && !names[l.lk.str(r.Methods.Method[m])] {
			continue
		}
		l.hier = append(l.hier, hierRow{key: r.Methods.Key[m], kind: model.HierarchyComputed, reason: model.ReasonDynamicCode})
	}
}

// memberUse reports whether use x is the object of a member read or the callee or receiver of a call: the value's
// own members are read or run with it as their receiver, nothing receives the value itself.
func memberUse(b *model.Body, x opUse) bool {
	k := b.Ops.Kind[x.op]
	return k == model.OpFieldRead && x.slot == 0 || k == model.OpCall && x.slot <= 1
}

// opUse is one use of a value: the op using it and the operand slot (model.ValueOperands' numbering).
type opUse struct {
	op   int
	slot uint32
}

// bodyUses are a body's value uses, per op, and its locals' reads.
type bodyUses struct {
	of    [][]opUse        // per op: the ops using its value
	reads map[uint32][]int // local → the ops reading it (OpUse)
}

// usesOf is body b's use index, built once per body on the first question about it.
func (l *linker) usesOf(b *model.Body) *bodyUses {
	if u, ok := l.uses[b]; ok {
		return u
	}
	o := &b.Ops
	u := &bodyUses{of: make([][]opUse, len(o.Kind)), reads: map[uint32][]int{}}
	for j, k := range o.Kind {
		model.ValueOperands(b, j, func(v model.OpIx, slot uint32) { u.of[v] = append(u.of[v], opUse{op: j, slot: slot}) })
		if k == model.OpUse {
			u.reads[uint32(o.A[j])] = append(u.reads[uint32(o.A[j])], j)
		}
	}
	if l.uses == nil {
		l.uses = map[*model.Body]*bodyUses{}
	}
	l.uses[b] = u
	return u
}

// aliases reports whether use x stores the value in a local (OpDefine, OpAssign): followed by held.
func (u *bodyUses) aliases(b *model.Body, x opUse) bool {
	k := b.Ops.Kind[x.op]
	return (k == model.OpDefine || k == model.OpAssign) && x.slot == 1
}

// held are value v and every read of a local holding it, through locals holding those reads, each once.
func (u *bodyUses) held(b *model.Body, v int) []int {
	out, seen := []int{v}, map[int]bool{v: true}
	for q := 0; q < len(out); q++ {
		for _, x := range u.of[out[q]] {
			if !u.aliases(b, x) {
				continue
			}
			for _, r := range u.reads[uint32(b.Ops.A[x.op])] {
				if !seen[r] {
					seen[r] = true
					out = append(out, r)
				}
			}
		}
	}
	return out
}

// capturedFrom reports whether a local holding value v (held's locals) is captured by a closure of the body: code
// the index reads as another body then holds the value.
func (u *bodyUses) capturedFrom(b *model.Body, v int) bool {
	locals := map[uint32]bool{}
	for _, h := range u.held(b, v) {
		for _, x := range u.of[h] {
			if u.aliases(b, x) {
				locals[uint32(b.Ops.A[x.op])] = true
			}
		}
	}
	if len(locals) == 0 {
		return false
	}
	o := &b.Ops
	for j, k := range o.Kind {
		if k != model.OpClosure {
			continue
		}
		sp := o.Extra[j]
		for _, c := range b.Operands[sp.Off : sp.Off+sp.N] {
			if locals[uint32(c)] {
				return true
			}
		}
	}
	return false
}

// computedBase writes the rows of a class whose base is computed at run time: a HierarchyComputed row (the class may
// inherit from any class) and an Open relation to the opaque node with reason, never an Exact row to a declaration.
func (l *linker) computedBase(from model.FullRef, src model.KeyHash, name string, aux uint32, basis model.Basis, reason model.Reason) {
	if aux == 0 {
		l.bases[name] = classBase{reason: reason}
	}
	l.hier = append(l.hier, hierRow{kind: model.HierarchyComputed, sub: src})
	l.add(edge{kind: model.EdgeTInherits, src: from, dst: model.FullRef{Unit: l.unitRow(unitID{kind: model.LinkUnitOpaque})}, aux: aux,
		prov: model.Prov(basis, model.CompletenessOpen), reason: reason})
}

// unresolvedTypeReason is why a base type could not be established: the reason of the file's unresolved type record
// for its symbol, or, for a base with no symbol, of the record whose site lies inside the base's declaration; a type
// name nothing declares when no record says more.
func unresolvedTypeReason(fr *model.FileFragment, s model.SymIx, at model.Site) model.Reason {
	u := &fr.Unresolveds
	for k := range u.Kind {
		if u.Kind[k] != model.UnresolvedType || u.Reason[k] == model.ReasonInvalid {
			continue
		}
		if s != model.NoSym && u.Sym[k] == s || s == model.NoSym && u.Sym[k] == model.NoSym && u.Site[k].Start >= at.Start && u.Site[k].End <= at.End {
			return u.Reason[k]
		}
	}
	return model.ReasonMissingType
}

// declaredBases are the symbols of the types declaration x's DeclBase rows name: an interface whose language declares
// its bases (an extends clause) holds their members as embedded members of its structure, and those are its bases
// (EdgeTInherits), not embeddings.
func declaredBases(fr *model.FileFragment, x model.DeclIx) map[model.SymIx]bool {
	d := &fr.Decls
	out := map[model.SymIx]bool{}
	for i, k := range d.Kind {
		if k == model.DeclBase && d.Parent[i] == x {
			if s := baseSym(fr, d.Type[i]); s != model.NoSym {
				out[s] = true
			}
		}
	}
	return out
}

// baseSym is the symbol of the named type t (through one pointer) names; NoSym for any other type.
func baseSym(fr *model.FileFragment, t model.TypeIx) model.SymIx {
	ty := &fr.Types
	if t != model.NoType && int(t) < len(ty.Kind) && ty.Kind[t] == model.TypePointer {
		t = ty.Elem[t]
	}
	if t == model.NoType || int(t) >= len(ty.Kind) || ty.Kind[t] != model.TypeNamed && ty.Kind[t] != model.TypeInstance {
		return model.NoSym
	}
	return ty.Sym[t]
}
