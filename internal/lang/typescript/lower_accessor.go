package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// storageAccessor reports getter or setter d synthesised by an accessor field (accessor x = v: its source is the
// field).
func (m *mod) storageAccessor(d *declIR) bool {
	if d.kind != model.DeclCallable || d.parent < 0 {
		return false
	}
	p := &m.decls[d.parent]
	return p.kind == model.DeclField && p.sub == uint8(model.FieldAccessor) && d.body == p.node && m.s.k(p.node) != "method_definition"
}

// storageBody is the body of an accessor field's getter (return this.#x_accessor_storage) or setter
// (this.#x_accessor_storage = value), as ECMA-262 ClassFieldDefinitionEvaluation makes them for an accessor
// field; the storage is defined by the instance (static: class) initialisation.
func (g *group) storageBody(f *fn, d *declIR) (*model.Body, error) {
	acc := d.parent
	f.b.Start(f.b.Block())
	c := f.m.decls[acc].parent
	rt := f.w.receiver(c)
	if f.m.decls[acc].flags&model.DeclStatic != 0 {
		rt = f.meta(f.named(symOf(f.m.path, &f.m.decls[c])))
	}
	this := f.newSlot(localKey{kind: keyThis, id: -1}, "this", rt, model.LocalReceiver, f.node)
	recv := f.typed(f.b.Ops().Param(f.head(f.node, rt, syntaxExact), model.ParamReceiver, this, 0), rt)
	sym := f.tb.Sym(f.fieldSym(acc))
	if model.CallableKind(d.sub) == model.CallableGetter {
		v := f.typed(f.b.Ops().FieldRead(f.head(f.node, f.unknown(), syntaxExact), recv, sym), f.unknown())
		f.b.Ops().Return(f.site(f.node), syntaxExact, v)
		return f.finish(-1) // an accessor half is never async
	}
	l := f.b.Local(nil, "value", f.unknown(), model.LocalParam, f.site(f.node))
	f.ltype[l] = f.unknown()
	v := f.typed(f.b.Ops().Param(f.head(f.node, f.unknown(), syntaxExact), model.ParamPositional, l, 0), f.unknown())
	f.b.Ops().FieldWrite(f.stmtHead(f.node, syntaxExact), model.AssignReference, recv, sym, v)
	f.b.Ops().Return(f.site(f.node), syntaxExact)
	return f.finish(-1)
}

// objectAccessor is an object literal's getter or setter (get x() {…}, set x(v) {…}; ECMA-262
// MethodDefinitionEvaluation): its closure, which the literal defines as that half of accessor member x. The
// definition is written to the half's own declaring identity (an accessor half, not the data member x: a read
// of x runs the getter, it does not yield the function).
func (f *fn) objectAccessor(m nid) (model.ValIx, model.SymIx, bool) {
	for i := range f.m.decls {
		d := &f.m.decls[i]
		if d.kind == model.DeclCallable && d.body == m && (d.sub == uint8(model.CallableGetter) || d.sub == uint8(model.CallableSetter)) {
			return f.closure(i), f.tb.Sym(symOf(f.m.path, d)), true
		}
	}
	return model.NoOp, model.NoSym, false
}

// accessorProtocols adds the protocol rows of class c's instance accessors (TypeSurface.Protocols): a read of the accessor member (FieldRead, Overloadable) runs its getter, a write
// (FieldWrite) its setter — the class's own accessors, then those it inherits up its extends chain (the language's
// lookup order: a member the class or a nearer base declares hides a farther base's), each naming the base's
// getter or setter. An own member declaring one half only names the inherited other half it hides (Hides): its
// class's instances run no code there. A static accessor is a member of the class object, whose type is no named type of the surface:
// no row (link: the class object's protocols).
func accessorProtocols(s *translate.Surface, m *mod, c int, chain []tloc) error {
	cls := &m.decls[c]
	typ := s.Sym(symOf(m.path, cls))
	add := func(member translate.SymSpec, sub model.CallableKind, method translate.SymSpec, over, hides model.SymIx) error {
		p := model.ProtocolSpec{Type: typ, Op: model.OpFieldRead, Member: s.Sym(member), To: model.NoType, Method: s.Sym(method), Overrides: over, Hides: hides}
		if sub == model.CallableSetter {
			p.Op, p.Sub = model.OpFieldWrite, uint8(model.AssignReference)
		}
		return s.AddProtocol(p)
	}
	hidden := map[string]bool{} // instance member names a nearer declaration has
	for j := c + 1; j < len(m.decls); j++ {
		acc := &m.decls[j]
		if acc.parent != c || acc.flags&model.DeclStatic != 0 || (acc.kind != model.DeclField && acc.kind != model.DeclCallable) {
			continue
		}
		hidden[acc.name] = true
		if acc.kind != model.DeclField || acc.sub != uint8(model.FieldAccessor) {
			continue
		}
		member := translate.SymSpec{Kind: model.SymField, Pkg: m.path, Recv: acc.recv, Name: acc.name}
		var halves []int
		for k := j + 1; k < len(m.decls); k++ {
			if g := &m.decls[k]; g.parent == j && g.kind == model.DeclCallable {
				halves = append(halves, k)
			}
		}
		for _, k := range halves {
			g := &m.decls[k]
			over, hides := model.NoSym, model.NoSym
			if b, ok := inheritedAccessor(chain, acc.name, model.CallableKind(g.sub)); ok {
				over = s.Sym(b.symSpec())
			}
			// a member declaring one half hides the inherited other half: its instances run no code there
			if other := otherHalf[model.CallableKind(g.sub)]; len(halves) == 1 {
				if b, ok := inheritedAccessor(chain, acc.name, other); ok {
					hides = s.Sym(b.symSpec())
				}
			}
			if err := add(member, model.CallableKind(g.sub), symOf(m.path, g), over, hides); err != nil {
				return err
			}
		}
	}
	for _, a := range chain {
		var level []string
		for _, ch := range a.fr.children(model.DeclIx(a.row)) {
			acc := tloc{fr: a.fr, row: ch}
			if (acc.kind() != model.DeclField && acc.kind() != model.DeclCallable) || acc.flags()&model.DeclStatic != 0 || hidden[acc.name()] {
				continue
			}
			level = append(level, acc.name())
			if acc.kind() != model.DeclField || model.FieldKind(acc.sub()) != model.FieldAccessor {
				continue
			}
			member := acc.symSpec()
			for _, gc := range a.fr.children(model.DeclIx(acc.row)) {
				if g := (tloc{fr: a.fr, row: gc}); g.kind() == model.DeclCallable {
					if err := add(member, model.CallableKind(g.sub()), g.symSpec(), model.NoSym, model.NoSym); err != nil {
						return err
					}
				}
			}
		}
		for _, n := range level {
			hidden[n] = true
		}
	}
	return nil
}

// otherHalf is the accessor kind paired with each kind in one accessor member.
var otherHalf = map[model.CallableKind]model.CallableKind{model.CallableGetter: model.CallableSetter, model.CallableSetter: model.CallableGetter}

// inheritedAccessor is the accessor of kind k (getter or setter) of member name that an accessor of a class with
// extends chain of that member and kind replaces: the nearest base's accessor of kind k (the language's lookup order).
// A nearer base declaring the member as an accessor without kind k hides it from that base's instances but not from
// the class's: the search goes on above it. False when a nearer base declares the member as no accessor (a method or
// a field: no accessor of the name is inherited) or no base declares an accessor of kind k.
func inheritedAccessor(chain []tloc, name string, k model.CallableKind) (tloc, bool) {
	for _, a := range chain {
		for _, ch := range a.fr.children(model.DeclIx(a.row)) {
			acc := tloc{fr: a.fr, row: ch}
			if (acc.kind() != model.DeclField && acc.kind() != model.DeclCallable) || acc.flags()&model.DeclStatic != 0 || acc.name() != name {
				continue
			}
			if acc.kind() != model.DeclField || model.FieldKind(acc.sub()) != model.FieldAccessor {
				return tloc{}, false
			}
			for _, gc := range a.fr.children(model.DeclIx(acc.row)) {
				if g := (tloc{fr: a.fr, row: gc}); g.kind() == model.DeclCallable && model.CallableKind(g.sub()) == k {
					return g, true
				}
			}
			break // an accessor of the name without kind k: the next base up may declare it
		}
	}
	return tloc{}, false
}

// iteratorMethods are the method names of the iteration protocols (ECMA-262 GetIterator): for…of calls the
// [Symbol.iterator] method of the iterated value; for await…of its [Symbol.asyncIterator] method, else (a
// synchronous iterable iterated asynchronously) its [Symbol.iterator] method.
var iteratorMethods = map[string][]model.IterSource{
	"[Symbol.iterator]":      {model.IterProtocol, model.IterAsyncProtocol},
	"[Symbol.asyncIterator]": {model.IterAsyncProtocol},
}

// iteratorProtocols adds the protocol rows of class typ's iteration: an iteration step by the
// protocol (OpIterNext) on a value of the class runs the [Symbol.iterator] or [Symbol.asyncIterator] method its
// method set names (own or inherited: the first row of a name in methods, the language's lookup order), the
// asynchronous protocol preferring its own method.
func iteratorProtocols(s *translate.Surface, typ model.SymIx, methods []model.SurfaceMethod, names []string) error {
	chosen := map[model.IterSource]model.SymIx{}
	for _, name := range []string{"[Symbol.asyncIterator]", "[Symbol.iterator]"} {
		for k, me := range methods {
			if names[k] != name {
				continue
			}
			for _, src := range iteratorMethods[name] {
				if _, ok := chosen[src]; !ok {
					chosen[src] = me.Decl
				}
			}
			break
		}
	}
	for _, src := range []model.IterSource{model.IterProtocol, model.IterAsyncProtocol} {
		if m, ok := chosen[src]; ok {
			if err := s.AddProtocol(model.ProtocolSpec{Type: typ, Op: model.OpIterNext, Sub: uint8(src), Member: model.NoSym, To: model.NoType, Method: m, Overrides: model.NoSym, Hides: model.NoSym}); err != nil {
				return err
			}
		}
	}
	return nil
}
