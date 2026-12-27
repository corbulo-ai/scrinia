package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// baseArgsSince is the model version from which a body states for which base's constructor an argument is written (model.ArgBaseConstructor).
const baseArgsSince = 265

// holdConstructors keeps the type each constructor of fragment f constructs, in a file that states effects (the language whose
// contracts give their bases' arguments so).
func (gr *Graph) holdConstructors(u uint32, f *model.FileFragment) {
	if len(f.Effects.Decl) == 0 {
		return
	}
	d := &f.Decls
	for x, k := range d.Kind {
		if k != model.DeclCallable || model.CallableKind(d.Sub[x]) != model.CallableConstructor || d.Parent[x] == model.NoDecl {
			continue
		}
		c, ok := gr.repo[unitKey{u, d.Key[x]}]
		t, typed := gr.Decls[DeclKey{Unit: u, Key: d.Key[d.Parent[x]], Plane: KindDecl}]
		if ok && typed {
			gr.constructorOf[c] = t
		}
	}
}

// givesBases reports a call whose arguments are written for the constructors of base types (model.ArgBaseConstructor).
func (gr *Graph) givesBases(site uint32) bool {
	f, i, ok := gr.opOf(site)
	if !ok {
		return false
	}
	_, _, given := f.b.BaseArg(model.OpIx(i), 0)
	return given
}

// baseInputFlags marks the parameters and receivers of constructors of which the index does not tell what they are given (FlagInputOutside,
// FlagInputUnrecorded), and the values given to a base whose constructor it does not hold (FlagGivenOutside).
func (gr *Graph) baseInputFlags() {
	older := gr.g.Pointer.Model < baseArgsSince
	for c, t := range gr.constructorOf {
		f := gr.fns[c]
		if f == nil || f.absent {
			continue
		}
		var mark Flag
		switch {
		case older && gr.hasSubtype(t):
			mark = FlagInputUnrecorded
		case !older && gr.abstractType[t]:
			mark = FlagInputOutside
		}
		for _, p := range f.params {
			gr.Flags[f.value(p)] |= mark
		}
		// no row tells which contract is being made where the constructor before this one is a library's, or one no argument names
		if gr.abstractType[t] && f.recv != model.NoIndex {
			gr.Flags[f.value(f.recv)] |= FlagInputUnrecorded
		}
		a := &f.b.CallArgs
		for r, op := range a.Op {
			if a.Form[r] != model.ArgBaseConstructor {
				continue
			}
			bound := false
			gr.Fwd.Edges(f.value(uint32(op)), graphaccess.FamLink, func(k uint32) {
				bound = bound || gr.Fwd.Kind[k] == model.EdgeVArgParam && gr.Fwd.Aux[k]&model.ArgIndexMask == a.Index[r]
			})
			if v := uint32(f.b.Operands[f.b.Ops.Extra[op].Off+a.Index[r]]); !bound && v < uint32(len(f.b.Ops.Kind)) {
				gr.Flags[f.value(v)] |= FlagGivenOutside
			}
		}
	}
}

// hasSubtype reports a type another one of the repository inherits from.
func (gr *Graph) hasSubtype(t uint32) bool {
	found := false
	gr.Rev.Edges(t, graphaccess.FamLink, func(k uint32) { found = found || gr.Rev.Kind[k] == model.EdgeTInherits })
	return found
}
