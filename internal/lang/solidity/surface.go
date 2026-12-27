package solidity

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// typeSurface is file f's type surface for link (model.TypeSurface), from its translated fragment fr: per contract
// (abstract or not; an interface or a library replaces nothing) the members it declares that a call names through
// its slot — functions, public state variable getters and modifiers — each with its signature. The contracts are
// nominal (DeclNominal): link dispatches their calls over the linearisation and finds the inherited member each
// replaces from it (the member of its slot the first base after the contract in its linearisation declares:
// Solidity documentation, "Inheritance", "Function Overriding"), so the surface states none (Overrides NoSym). nil
// when f declares no contract.
func (p *plan) typeSurface(f int, fr *model.FileFragment) (*model.TypeSurface, error) {
	d := &fr.Decls
	str := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return fr.Strings.At(x)
	}
	s := translate.NewSurface()
	listed := false
	for ci, k := range d.Kind {
		if k != model.DeclTypeDecl || model.TypeDeclKind(d.Sub[ci]) != model.TypeDeclClass || d.Parent[ci] != model.NoDecl {
			continue
		}
		contract := str(d.Name[ci])
		var methods []model.SurfaceMethod
		for mi, mk := range d.Kind {
			if mk != model.DeclCallable || d.Parent[mi] != model.DeclIx(ci) {
				continue
			}
			switch model.CallableKind(d.Sub[mi]) {
			case model.CallableMethod, model.CallableModifier, model.CallableImplicitGetter:
			case model.CallableInvalid, model.CallableFunction, model.CallableInterfaceMethod, model.CallableClosure,
				model.CallableInitFunc, model.CallablePackageInit, model.CallableConstructor, model.CallableGetter,
				model.CallableSetter, model.CallableReceive, model.CallableFallback:
				continue
			}
			name := str(d.Name[mi])
			sig, err := copyType(fr, s, d.Type[mi], 0)
			if err != nil {
				return nil, fmt.Errorf("%s.%s: %w", contract, name, err)
			}
			methods = append(methods, model.SurfaceMethod{Name: s.String(name), Pkg: model.NoStr, Match: s.String(name), Sig: sig,
				Decl: s.Sym(translate.SymSpec{Kind: model.SymMethod, Pkg: p.pkg(f), Recv: contract, Name: name, Ord: d.Ord[mi],
					Flags: model.SymOverload}),
				Overrides: model.NoSym})
		}
		sym := s.Sym(translate.SymSpec{Kind: model.SymType, Pkg: p.pkg(f), Name: contract})
		// the contract's type as its bodies spell it (namedType: a contract value is never nil), so its key is the one
		// derive across names a creation of it by
		named := s.Type(model.TypeSpec{Kind: model.TypeNamed, Elem: model.NoType, Key: model.NoType, Sym: sym, Len: -1, Lit: model.NoLit,
			Flags: model.TypeNoNil})
		s.AddNamed(sym, d.Key[ci], named, model.SurfaceClass, methods, nil)
		listed = true
	}
	if !listed {
		return nil, nil
	}
	return s.Finish(), nil
}

// copyType copies type t of fragment fr into surface s (the surface's own tables), with the symbols it names.
func copyType(fr *model.FileFragment, s *translate.Surface, t model.TypeIx, depth int) (model.TypeIx, error) {
	ts := &fr.Types
	if t == model.NoType {
		return model.NoType, nil
	}
	if int(t) >= len(ts.Kind) {
		return model.NoType, fmt.Errorf("type %d of %d", t, len(ts.Kind))
	}
	if depth > maxCopyDepth {
		return model.NoType, fmt.Errorf("type %d nests deeper than %d", t, maxCopyDepth)
	}
	sp := model.TypeSpec{Kind: ts.Kind[t], Basic: ts.Basic[t], Bits: ts.Bits[t], Flags: ts.Flags[t], Sym: model.NoSym, Len: ts.Len[t], Lit: model.NoLit}
	str := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return fr.Strings.At(x)
	}
	if x := ts.Sym[t]; x != model.NoSym && int(x) < len(fr.Syms.Kind) {
		y := &fr.Syms
		sp.Sym = s.Sym(translate.SymSpec{Kind: y.Kind[x], Pkg: str(y.Pkg[x]), Name: str(y.Name[x]), Recv: str(y.Recv[x]), Ord: y.Ord[x],
			Match: str(y.Match[x]), Seal: str(y.Seal[x]), Overload: str(y.Overload[x]), Flags: y.Flags[x]})
	}
	var err error
	if sp.Elem, err = copyType(fr, s, ts.Elem[t], depth+1); err != nil {
		return model.NoType, err
	}
	if sp.Key, err = copyType(fr, s, ts.Key[t], depth+1); err != nil {
		return model.NoType, err
	}
	if l := ts.Lit[t]; l != model.NoLit && int(l) < len(fr.Lits.Kind) {
		sp.Lit = s.Lit(fr.Lits.Kind[l], fr.Lits.Bits[l], str(fr.Lits.Text[l]))
	}
	ms := &fr.TypeMembers
	span := ts.Members[t]
	for j := span.Off; j < span.Off+span.N && int(j) < len(ms.Kind); j++ {
		name, tag := model.NoStr, model.NoStr
		if ms.Name[j] != model.NoStr {
			name = s.String(str(ms.Name[j]))
		}
		if ms.Tag[j] != model.NoStr {
			tag = s.String(str(ms.Tag[j]))
		}
		mt, err := copyType(fr, s, ms.Type[j], depth+1)
		if err != nil {
			return model.NoType, err
		}
		sp.Members = append(sp.Members, model.MemberSpec{Kind: ms.Kind[j], Name: name, Type: mt, Tag: tag, Flags: ms.Flags[j]})
	}
	return s.Type(sp), nil
}

// maxCopyDepth bounds copyType: a fragment's types are trees (a contract or struct is a named row, never expanded),
// so a deeper nesting is a corrupt fragment.
const maxCopyDepth = 64
