package model

import (
	"errors"
	"fmt"
	"slices"
)

// ValidateFile checks a file fragment's column lengths, enum values and index ranges.
func ValidateFile(f *FileFragment) error {
	var c checker
	c.strings(&f.Strings)
	ns := f.Strings.Len()
	c.syms(&f.Syms, ns)
	c.types(&f.Types, &f.TypeMembers, len(f.Syms.Kind), len(f.Lits.Kind), ns)
	c.lits(&f.Lits, ns)
	c.opaques(&f.Opaques, len(f.Syms.Kind), 0)
	c.unresolveds(&f.Unresolveds, ns, len(f.Syms.Kind), 0)
	c.decls(f, ns)
	c.attributes(f, ns)
	c.conds(&f.Conds, ns)
	c.data(f, ns)
	c.access(f)
	if f.Header.Cond != NoCond && int(f.Header.Cond) >= len(f.Conds.Op) {
		c.failf("file condition %d outside %d", f.Header.Cond, len(f.Conds.Op))
	}
	c.enum("file class", f.Header.Class)
	c.enum("file declared access", f.Header.Access)
	if f.Header.Access == DeclaredAccessNone && len(f.Visibility.Decl) > 0 {
		c.failf("a file whose language declares no visibility states %d visibilities", len(f.Visibility.Decl))
	}
	if c.table("Callables", &f.Callables) {
		for i, d := range f.Callables.Decl {
			if int(d) >= len(f.Decls.Kind) || f.Decls.Kind[d] != DeclCallable {
				c.failf("callable %d: decl %d is not a callable declaration", i, d)
			}
		}
	}
	if err := errors.Join(c.errs...); err != nil {
		return fmt.Errorf("invalid file fragment: %w", err)
	}
	return nil
}

func (c *checker) decls(f *FileFragment, ns int) {
	d := &f.Decls
	if !c.table("Decls", d) {
		return
	}
	for i := range d.Kind {
		w := fmt.Sprintf("decl %d", i)
		c.enum(w, d.Kind[i])
		if subValidator != nil && !subValidator(DeclSubEnum(d.Kind[i]), d.Sub[i]) {
			c.failf("%s: sub-kind %d is not a defined value of its enum", w, d.Sub[i])
		}
		c.enum(w, d.Flags[i])
		if !d.Prov[i].Valid() {
			c.failf("%s: invalid provenance %+v", w, d.Prov[i])
		}
		c.optIndex(w+" parent", uint32(d.Parent[i]), len(d.Kind))
		c.optIndex(w+" type", uint32(d.Type[i]), len(f.Types.Kind))
		c.optIndex(w+" value", uint32(d.Value[i]), len(f.Lits.Kind))
		c.optIndex(w+" target", uint32(d.Target[i]), len(f.Syms.Kind))
		c.optIndex(w+" cond", uint32(d.Cond[i]), len(f.Conds.Op))
		c.str(w, d.Name[i], ns, true)
		c.str(w, d.Recv[i], ns, true)
		c.str(w, d.Match[i], ns, true)
		c.declShape(f, w, i)
	}
	c.bases(d)
}

// bases checks the declared bases: each names its type by exactly one of Parent (a type declaration) and Recv,
// is anonymous, has a base type and no flags (but DeclExpanded), value or target, and the bases of one parent and kind are in Order
// 0, 1, … in row order.
func (c *checker) bases(d *Decls) {
	next := map[[2]uint32]uint32{}
	for i := range d.Kind {
		if d.Kind[i] != DeclBase {
			continue
		}
		w := fmt.Sprintf("decl %d", i)
		p := d.Parent[i]
		switch {
		case p != NoDecl && d.Recv[i] != NoStr:
			c.failf("%s: a base names its type by both its parent and its receiver", w)
		case p == NoDecl && d.Recv[i] == NoStr:
			c.failf("%s: a base names no type", w)
		case p != NoDecl && int(p) < len(d.Kind) && d.Kind[p] != DeclTypeDecl &&
			(d.Kind[p] != DeclCallable || CallableKind(d.Sub[p]) != CallableClosure):
			c.failf("%s: a base's parent is not a type declaration or a closure", w)
		case p != NoDecl && BaseKind(d.Sub[i]) == BaseDefines:
			c.failf("%s: a definition block names its type by its receiver, never by a parent", w)
		}
		if d.Name[i] != NoStr || d.Type[i] == NoType || d.Flags[i]&^DeclExpanded != 0 || d.Value[i] != NoLit || d.Target[i] != NoSym {
			c.failf("%s: a base is anonymous, has a base type and no flags, value or target", w)
		}
		if p == NoDecl {
			continue
		}
		k := [2]uint32{uint32(p), uint32(d.Sub[i])}
		if d.Order[i] != next[k] {
			c.failf("%s: base order %d, want %d (the bases of a type and kind are in order, in row order)", w, d.Order[i], next[k])
		}
		next[k]++
	}
}

// declShape checks the parents the newer declaration kinds require.
func (c *checker) declShape(f *FileFragment, w string, i int) {
	d := &f.Decls
	parentIs := func(k DeclKind, sub uint8) bool {
		p := d.Parent[i]
		return p != NoDecl && int(p) < len(d.Kind) && d.Kind[p] == k && d.Sub[p] == sub
	}
	switch {
	case d.Kind[i] == DeclVariant && !parentIs(DeclTypeDecl, uint8(TypeDeclEnum)):
		c.failf("%s: a variant's parent is not an enum type", w)
	case d.Kind[i] == DeclCallable && (d.Sub[i] == uint8(CallableGetter) || d.Sub[i] == uint8(CallableSetter)) &&
		!parentIs(DeclField, uint8(FieldAccessor)):
		c.failf("%s: an accessor callable's parent is not an accessor field", w)
	case d.Kind[i] == DeclResult && (d.Sub[i] == uint8(ResultTypeGuard) || d.Sub[i] == uint8(ResultAssertion)) &&
		(d.Name[i] == NoStr || d.Parent[i] == NoDecl || int(d.Parent[i]) >= len(d.Kind) || d.Kind[d.Parent[i]] != DeclCallable):
		c.failf("%s: a type predicate result names no parameter of a callable", w)
	}
}

func (c *checker) attributes(f *FileFragment, ns int) {
	a := &f.Attributes
	if !c.table("Attributes", a) {
		return
	}
	for i := range a.Kind {
		w := fmt.Sprintf("attribute %d", i)
		c.enum(w, a.Kind[i])
		c.optIndex(w+" target", uint32(a.Target[i]), len(f.Decls.Kind))
		c.str(w, a.Key[i], ns, true)
		c.str(w, a.Value[i], ns, true)
		c.attributeRef(f, w, i)
	}
}

// attributeRef checks what an attribute names: only a decorator names the call that evaluates it, in the body of
// a callable of the same fragment; a decorator, a declared upgrade and an attribute macro name the declaration they
// resolve to.
func (c *checker) attributeRef(f *FileFragment, w string, i int) {
	a := &f.Attributes
	k := a.Kind[i]
	if k != AttributeDecorator && (a.Scope[i] != NoDecl || a.Call[i] != NoOp || a.Ref[i] != NoSym && k != AttributeUpgradesFrom && k != AttributeMacro) {
		c.failf("%s: attribute kind %v cannot name an evaluating call or a declaration", w, k)
	}
	if (a.Scope[i] == NoDecl) != (a.Call[i] == NoOp) {
		c.failf("%s: an evaluating call needs both its callable and its op", w)
	}
	if s := a.Scope[i]; s != NoDecl && !slices.Contains(f.Callables.Decl, s) {
		c.failf("%s: scope %d is not a callable with a body in this file", w, s)
	}
	c.optIndex(w+" ref", uint32(a.Ref[i]), len(f.Syms.Kind))
}

func (c *checker) conds(k *Conds, ns int) {
	n := len(k.Op)
	if len(k.Atom) != n || len(k.Args) != n {
		c.failf("Conds: columns Op %d, Atom %d, Args %d differ", n, len(k.Atom), len(k.Args))
		return
	}
	for i := 0; i < n; i++ {
		w := fmt.Sprintf("condition %d", i)
		c.enum(w, k.Op[i])
		c.str(w, k.Atom[i], ns, true)
		if c.span(w+" children", k.Args[i], len(k.Children)) {
			for _, ch := range k.Children[k.Args[i].Off : k.Args[i].Off+k.Args[i].N] {
				if int(ch) >= n {
					c.failf("%s: child %d outside %d", w, ch, n)
				}
			}
		}
	}
}
