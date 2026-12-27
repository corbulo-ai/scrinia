package across

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// assertions adds the rows of body b's conversions to a catalogued entry interface (at file, row).
func (po *partOutput) assertions(nr *nodeReader, b *model.Body, file, row uint32, lib *Library) error {
	o, ty := &b.Ops, &b.Types
	var keys *model.TypeKeys
	named := func(t model.TypeIx) (model.SymIx, bool) {
		if t == model.NoType || int(t) >= len(ty.Kind) || ty.Kind[t] != model.TypeNamed && ty.Kind[t] != model.TypeInstance {
			return model.NoSym, false
		}
		s := ty.Sym[t]
		return s, s != model.NoSym && int(s) < len(b.Syms.Kind)
	}
	str := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return b.Strings.At(x)
	}
	for i, k := range o.Kind {
		po.w.Add(1)
		if k != model.OpConvert || model.ConvertKind(o.Sub[i]) != model.ConvertToInterface {
			continue
		}
		s, ok := named(o.Type[i])
		if !ok || b.Syms.Recv[s] != model.NoStr {
			continue
		}
		rule, _ := lib.Interface(str(b.Syms.Pkg[s]), str(b.Syms.Name[s]))
		other := rule == nil
		if other {
			rule = lib.OtherMajor(str(b.Syms.Pkg[s]), str(b.Syms.Name[s]))
		}
		if rule == nil || rule.Func {
			continue
		}
		x := o.A[i]
		if int(x) >= len(o.Kind) {
			return fmt.Errorf("%w: conversion %d converts operand %d of %d", store.ErrCorrupt, i, x, len(o.Kind))
		}
		t := o.Type[x]
		if t != model.NoType && int(t) < len(ty.Kind) && ty.Kind[t] == model.TypePointer {
			t = ty.Elem[t]
		}
		if _, ok := named(t); !ok {
			continue // an interface value, or no named type: which type is converted is not stated here
		}
		if other || rule.Fork != nil && rule.Fork.Unread {
			// the interface at a major version, or of a framework, no rule was read at: which methods are called is
			// not stated
			po.addOpenKinds(rule, model.ReasonNotBuilt, file, row)
			continue
		}
		if keys == nil {
			keys = model.NewTypeKeys(&b.Syms, ty, &b.TypeMembers, &b.Strings, &b.Lits)
		}
		recv := keys.Key(t)
		nodes, part, absent, err := nr.nodes(rule.Pkg, rule.Name)
		if err != nil {
			return err
		}
		switch {
		case absent != model.ReasonInvalid:
			po.addOpenKinds(rule, absent, file, row)
			continue
		case len(nodes) == 0:
			// no unit built the interface's nodes: a library interface the Go surfaces do not list (they list the
			// standard library's only), so which method of the type the framework calls is not stated
			po.addOpenKinds(rule, model.ReasonNotBuilt, file, row)
			continue
		}
		reason := model.ReasonOutsideCode
		if isPartial(part, recv, po.w) {
			reason = model.ReasonMissingType // the type may not implement the interface
		}
		for _, n := range nodes {
			po.w.Add(1)
			entry, called := rule.MethodEntry(n.name)
			if !called {
				continue
			}
			found := false
			for _, c := range n.cands {
				po.w.Add(1)
				if c.recv == recv {
					found = true
					po.addConvention(rule, entry, c.key, reason, file, row)
				}
			}
			switch {
			case found:
			case n.libRecv[recv]:
				po.addConvention(rule, entry, model.KeyHash{}, model.ReasonOutsideCode, file, row) // the library's own method
			default:
				po.addConvention(rule, entry, model.KeyHash{}, model.ReasonMissingType, file, row)
			}
		}
	}
	return nil
}
