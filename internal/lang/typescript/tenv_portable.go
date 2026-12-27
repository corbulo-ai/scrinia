package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// ptype is a type outside any body's tables: what one body of a function group hands another (a closure's
// parameter types from the call that passes it, contextual typing).
type ptype struct {
	spec    model.TypeSpec // Kind, Basic, Bits, Flags, Len (the references below replace Elem, Key, Sym, Lit, Members)
	sym     *translate.SymSpec
	elem    *ptype
	key     *ptype
	lit     *plit
	members []pmember
}

// plit is a literal type's value.
type plit struct {
	kind model.LitKind
	bits uint64
	text string
}

// pmember is one member of a ptype.
type pmember struct {
	kind  model.MemberKind
	name  string
	flags model.MemberFlags
	t     *ptype
}

// export is body type t as a ptype (nil when it is not established), as deep as t is written.
func (f *fn) export(t model.TypeIx) *ptype {
	return f.exportIn(t, map[model.TypeIx]*ptype{})
}

// exportIn is export with done, the parts already exported: a part shared by several is one ptype (ptypes are only
// read), and the body's interned types never contain themselves.
func (f *fn) exportIn(t model.TypeIx, done map[model.TypeIx]*ptype) *ptype {
	if p, ok := done[t]; ok {
		return p
	}
	p := f.exportOne(t, done)
	done[t] = p
	return p
}

// exportOne is exportIn's ptype of t, its parts exported first.
func (f *fn) exportOne(t model.TypeIx, done map[model.TypeIx]*ptype) *ptype {
	sp, ok := f.tb.specs[t]
	if !ok || sp.Kind == model.TypeUnresolved && sp.Sym == model.NoSym {
		return nil
	}
	p := &ptype{spec: model.TypeSpec{Kind: sp.Kind, Basic: sp.Basic, Bits: sp.Bits, Flags: sp.Flags, Len: sp.Len}}
	if sp.Sym != model.NoSym {
		s := f.tb.syms[sp.Sym]
		p.sym = &s
	}
	if sp.Elem != model.NoType {
		p.elem = f.exportSlot(sp.Elem, done)
	}
	if sp.Key != model.NoType {
		p.key = f.exportSlot(sp.Key, done)
	}
	if sp.Lit != model.NoLit {
		l := f.tb.lits[sp.Lit]
		p.lit = &l
	}
	for _, m := range sp.Members {
		p.members = append(p.members, pmember{kind: m.Kind, name: f.tb.strs[m.Name], flags: m.Flags, t: f.exportIn(m.Type, done)})
	}
	return p
}

// exportSlot is the type in an element or key slot of an exported type: a slot whose type is not established stays
// a slot of the unresolved type, never an absent one (a slice of an unknown element imported as a slice with no
// element type is an op result with no type, which model.Validate refuses).
func (f *fn) exportSlot(t model.TypeIx, done map[model.TypeIx]*ptype) *ptype {
	if p := f.exportIn(t, done); p != nil {
		return p
	}
	return &ptype{spec: spec(model.TypeUnresolved)}
}

// imported is ptype p in the body's tables (nil: not established).
func (f *fn) imported(p *ptype) model.TypeIx {
	return f.importedIn(p, map[*ptype]model.TypeIx{})
}

// importedIn is imported with done, the parts already written (a part export shared is written once).
func (f *fn) importedIn(p *ptype, done map[*ptype]model.TypeIx) model.TypeIx {
	if p == nil {
		return f.unknown()
	}
	if t, ok := done[p]; ok {
		return t
	}
	t := f.importOne(p, done)
	done[p] = t
	return t
}

// importOne is importedIn's type of p, its parts written first.
func (f *fn) importOne(p *ptype, done map[*ptype]model.TypeIx) model.TypeIx {
	sp := spec(p.spec.Kind)
	sp.Basic, sp.Bits, sp.Flags, sp.Len = p.spec.Basic, p.spec.Bits, p.spec.Flags, p.spec.Len
	if p.sym != nil {
		sp.Sym = f.tb.Sym(*p.sym)
	}
	if p.elem != nil {
		sp.Elem = f.importedIn(p.elem, done)
	}
	if p.key != nil {
		sp.Key = f.importedIn(p.key, done)
	}
	if p.lit != nil {
		sp.Lit = f.tb.Lit(p.lit.kind, p.lit.bits, p.lit.text)
	}
	for _, m := range p.members {
		sp.Members = append(sp.Members, model.MemberSpec{Kind: m.kind, Name: f.tb.OptString(m.name), Type: f.importedIn(m.t, done), Tag: model.NoStr, Flags: m.flags})
	}
	return f.tb.Type(sp)
}
