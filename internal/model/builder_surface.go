package model

import "fmt"

// SurfaceBuilder assembles one TypeSurface.
type SurfaceBuilder struct {
	s       TypeSurface
	strings *Interner
}

// NewSurfaceBuilder returns an empty builder.
func NewSurfaceBuilder() *SurfaceBuilder {
	b := &SurfaceBuilder{}
	b.strings = NewInterner(&b.s.Strings)
	return b
}

// String interns s.
func (b *SurfaceBuilder) String(s string) StrIx { return b.strings.Intern(s) }

// AddSym appends a symbol.
func (b *SurfaceBuilder) AddSym(kind SymKind, pkg, name, recv StrIx, ord uint32, match, seal, overload StrIx, flags SymFlags) SymIx {
	return appendSym(&b.s.Syms, kind, pkg, name, recv, ord, match, seal, overload, flags)
}

// AddType appends a type row with its members.
func (b *SurfaceBuilder) AddType(t TypeSpec) TypeIx {
	return appendType(&b.s.Types, &b.s.TypeMembers, t)
}

// AddLit appends a literal.
func (b *SurfaceBuilder) AddLit(kind LitKind, bits uint64, text StrIx) LitIx {
	l := &b.s.Lits
	ix := LitIx(len(l.Kind))
	l.Kind, l.Bits, l.Text = append(l.Kind, kind), append(l.Bits, bits), append(l.Text, text)
	return ix
}

// SurfaceMethod is one method of a method set.
type SurfaceMethod struct {
	Name, Pkg StrIx  // name; the package qualifying an unexported name (NoStr if exported)
	Match     StrIx  // the key two methods match on (SurfaceMethods.Match)
	Sig       TypeIx // signature without the receiver
	Decl      SymIx  // the declaring method
	Overrides SymIx  // the inherited method it replaces (SurfaceMethods.Overrides); NoSym for none
}

// AddNamed appends a named type (its symbol, its declaration's key — zero for a type the unit does not declare —
// and its own type row) with its value and pointer method sets.
func (b *SurfaceBuilder) AddNamed(sym SymIx, key KeyHash, typ TypeIx, flags SurfaceFlags, value, pointer []SurfaceMethod) {
	n, m := &b.s.Named, &b.s.Methods
	span := func(ms []SurfaceMethod) Span {
		sp := Span{Off: uint32(len(m.Name)), N: uint32(len(ms))}
		for _, x := range ms {
			m.Name, m.Pkg, m.Sig, m.Decl = append(m.Name, x.Name), append(m.Pkg, x.Pkg), append(m.Sig, x.Sig), append(m.Decl, x.Decl)
			m.Match, m.Overrides = append(m.Match, x.Match), append(m.Overrides, x.Overrides)
		}
		return sp
	}
	n.Sym, n.Key, n.Type, n.Flags = append(n.Sym, sym), append(n.Key, key), append(n.Type, typ), append(n.Flags, flags)
	n.Value = append(n.Value, span(value))
	n.Pointer = append(n.Pointer, span(pointer))
}

// SetInternal records that no code outside the module can import the unit.
func (b *SurfaceBuilder) SetInternal() { b.s.Internal = 1 }

// SetByName records that the unit's member calls on a value of no established type name the member only
// (TypeSurface.ByName).
func (b *SurfaceBuilder) SetByName() { b.s.ByName = 1 }

// Finish returns the surface.
func (b *SurfaceBuilder) Finish() *TypeSurface { return &b.s }

// ProtocolSpec is the builder input for one Protocols row.
type ProtocolSpec struct {
	Type   SymIx  // the named type
	Op     OpKind // the op kind implemented
	Sub    uint8  // its sub-kind; 0 when the kind has none
	Member SymIx  // the member of an accessor, or NoSym
	To     TypeIx // the conversion's target type, or NoType
	Method SymIx  // the callable that runs
	// Overrides is the inherited accessor an accessor the type declares replaces, or NoSym
	Overrides SymIx
	// Hides is the inherited accessor of the other kind the type's member hides without declaring one, or NoSym
	Hides SymIx
}

// AddProtocol appends a protocol row. It refuses a row whose op kind cannot be overloadable, whose sub-kind is not
// a value of the kind's Sub enum, or whose symbols or type are not rows of the surface.
func (b *SurfaceBuilder) AddProtocol(p ProtocolSpec) error {
	s, ok := OpSchemaOf(p.Op)
	switch {
	case !ok || s.Flags&OpOverloadable == 0:
		return fmt.Errorf("protocol of %v: the kind is not overloadable", p.Op)
	case subValidator == nil || !subValidator(s.Sub, p.Sub):
		return fmt.Errorf("protocol of %v: sub-kind %d is not a value of its enum", p.Op, p.Sub)
	case int(p.Type) >= len(b.s.Syms.Kind) || int(p.Method) >= len(b.s.Syms.Kind):
		return fmt.Errorf("protocol of %v: type %d or method %d outside %d symbols", p.Op, p.Type, p.Method, len(b.s.Syms.Kind))
	case p.Member != NoSym && int(p.Member) >= len(b.s.Syms.Kind):
		return fmt.Errorf("protocol of %v: member %d outside %d symbols", p.Op, p.Member, len(b.s.Syms.Kind))
	case (p.To != NoType) != (p.Op == OpConvert) || (p.To != NoType && int(p.To) >= len(b.s.Types.Kind)):
		return fmt.Errorf("protocol of %v: target type %d (set exactly for a conversion, inside %d types)", p.Op, p.To, len(b.s.Types.Kind))
	case p.Member != NoSym && p.Op != OpFieldRead && p.Op != OpFieldWrite:
		return fmt.Errorf("protocol of %v: a member applies only to field reads and writes", p.Op)
	case p.Overrides != NoSym && (p.Member == NoSym || int(p.Overrides) >= len(b.s.Syms.Kind)):
		return fmt.Errorf("protocol of %v: overrides %d (an accessor's, inside %d symbols)", p.Op, p.Overrides, len(b.s.Syms.Kind))
	case p.Hides != NoSym && (p.Member == NoSym || int(p.Hides) >= len(b.s.Syms.Kind)):
		return fmt.Errorf("protocol of %v: hides %d (an accessor's, inside %d symbols)", p.Op, p.Hides, len(b.s.Syms.Kind))
	}
	r := &b.s.Protocols
	r.Type, r.Op, r.Sub, r.Member = append(r.Type, p.Type), append(r.Op, p.Op), append(r.Sub, p.Sub), append(r.Member, p.Member)
	r.To, r.Method, r.Overrides, r.Hides = append(r.To, p.To), append(r.Method, p.Method), append(r.Overrides, p.Overrides), append(r.Hides, p.Hides)
	return nil
}
