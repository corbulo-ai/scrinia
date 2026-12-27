package model

// AddLocal appends a local storage slot.
func (b *BodyBuilder) AddLocal(name StrIx, typ TypeIx, role LocalRole, flags LocalFlags, site Site) LocalIx {
	l := &b.body.Locals
	ix := LocalIx(len(l.Role))
	l.Name = append(l.Name, name)
	l.Type = append(l.Type, typ)
	l.Role = append(l.Role, role)
	l.Flags = append(l.Flags, flags)
	l.Site = append(l.Site, site)
	return ix
}

// AddSym appends a symbolic reference.
func (b *BodyBuilder) AddSym(kind SymKind, pkg, name, recv StrIx, ord uint32, match, seal, overload StrIx, flags SymFlags) SymIx {
	return appendSym(&b.body.Syms, kind, pkg, name, recv, ord, match, seal, overload, flags)
}

func appendSym(s *Syms, kind SymKind, pkg, name, recv StrIx, ord uint32, match, seal, overload StrIx, flags SymFlags) SymIx {
	ix := SymIx(len(s.Kind))
	s.Kind = append(s.Kind, kind)
	s.Pkg = append(s.Pkg, pkg)
	s.Name = append(s.Name, name)
	s.Recv = append(s.Recv, recv)
	s.Ord = append(s.Ord, ord)
	s.Match = append(s.Match, match)
	s.Seal = append(s.Seal, seal)
	s.Overload = append(s.Overload, overload)
	s.Flags = append(s.Flags, flags)
	return ix
}

// TypeSpec is the builder input for one Types row and its members.
type TypeSpec struct {
	Kind    TypeKind     // constructor
	Basic   BasicKind    // for TypeBasic
	Bits    uint16       // width in bits for basic numbers; 0 = platform-dependent width
	Flags   TypeFlags    // flags
	Elem    TypeIx       // element type or NoType
	Key     TypeIx       // key type or NoType
	Sym     SymIx        // declaration or NoSym
	Len     int64        // array length or -1
	Lit     LitIx        // for TypeLiteral: its value (read only for that kind; the row stores NoLit for every other kind)
	Members []MemberSpec // members in order
}

// MemberSpec is the builder input for one TypeMembers row.
type MemberSpec struct {
	Kind  MemberKind  // role
	Name  StrIx       // name or NoStr
	Type  TypeIx      // member type
	Tag   StrIx       // tag or NoStr
	Flags MemberFlags // flags
}

// AddType appends a type row with its members.
func (b *BodyBuilder) AddType(t TypeSpec) TypeIx {
	return appendType(&b.body.Types, &b.body.TypeMembers, t)
}

func appendType(ts *Types, ms *TypeMembers, t TypeSpec) TypeIx {
	ix := TypeIx(len(ts.Kind))
	ts.Kind = append(ts.Kind, t.Kind)
	ts.Basic = append(ts.Basic, t.Basic)
	ts.Bits = append(ts.Bits, t.Bits)
	ts.Flags = append(ts.Flags, t.Flags)
	ts.Elem = append(ts.Elem, t.Elem)
	ts.Key = append(ts.Key, t.Key)
	ts.Sym = append(ts.Sym, t.Sym)
	ts.Len = append(ts.Len, t.Len)
	lit := NoLit
	if t.Kind == TypeLiteral {
		lit = t.Lit
	}
	ts.Lit = append(ts.Lit, lit)
	ts.Members = append(ts.Members, Span{Off: uint32(len(ms.Kind)), N: uint32(len(t.Members))})
	for _, m := range t.Members {
		ms.Kind = append(ms.Kind, m.Kind)
		ms.Name = append(ms.Name, m.Name)
		ms.Type = append(ms.Type, m.Type)
		ms.Tag = append(ms.Tag, m.Tag)
		ms.Flags = append(ms.Flags, m.Flags)
	}
	return ix
}

// AddLit appends a literal.
func (b *BodyBuilder) AddLit(kind LitKind, bits uint64, text StrIx) LitIx {
	l := &b.body.Lits
	ix := LitIx(len(l.Kind))
	l.Kind = append(l.Kind, kind)
	l.Bits = append(l.Bits, bits)
	l.Text = append(l.Text, text)
	return ix
}

// AddRegion appends a structured control region other than a RegionTry (AddTryRegion) and returns its row.
func (b *BodyBuilder) AddRegion(kind RegionKind, head, after BlockIx, label StrIx, flags RegionFlags, site Site) RegionIx {
	return b.appendRegion(kind, head, after, label, flags, site, NoBlock, NoBlock, NoRegion)
}

// OpaqueSpec is the builder input for one not-modeled record.
type OpaqueSpec struct {
	Kind      OpaqueKind  // kind
	Reason    Reason      // why
	Construct ConstructID // construct table row
	Open      Layers      // layers left open
	Site      Site        // anchor
	Sym       SymIx       // the callee or member named; NoSym if none
}

// AddOpaque appends a not-modeled record; SetOpaqueOp later links it to the op standing for it.
func (b *BodyBuilder) AddOpaque(s OpaqueSpec) OpaqueIx {
	return appendOpaque(&b.body.Opaques, s)
}

func appendOpaque(o *Opaques, s OpaqueSpec) OpaqueIx {
	ix := OpaqueIx(len(o.Kind))
	o.Kind = append(o.Kind, s.Kind)
	o.Reason = append(o.Reason, s.Reason)
	o.Construct = append(o.Construct, s.Construct)
	o.Open = append(o.Open, s.Open)
	o.Site = append(o.Site, s.Site)
	o.Sym = append(o.Sym, s.Sym)
	o.Op = append(o.Op, NoOp)
	return ix
}

// SetOpaqueOp records the op that stands for a not-modeled record.
func (b *BodyBuilder) SetOpaqueOp(o OpaqueIx, op OpIx) { b.body.Opaques.Op[o] = op }

// UnresolvedSpec is the builder input for one unresolved reference.
type UnresolvedSpec struct {
	Kind   UnresolvedKind // kind
	Name   StrIx          // the name as written
	Reason Reason         // why
	Site   Site           // anchor
	Sym    SymIx          // the symbol spelled at the site; NoSym if none
	Op     OpIx           // the op at the site; NoOp if none
}

// AddUnresolved appends an unresolved reference.
func (b *BodyBuilder) AddUnresolved(s UnresolvedSpec) {
	appendUnresolved(&b.body.Unresolveds, s, NoStr)
}

func appendUnresolved(u *Unresolveds, s UnresolvedSpec, sought StrIx) {
	u.Kind = append(u.Kind, s.Kind)
	u.Name = append(u.Name, s.Name)
	u.Reason = append(u.Reason, s.Reason)
	u.Site = append(u.Site, s.Site)
	u.Sym = append(u.Sym, s.Sym)
	u.Op = append(u.Op, s.Op)
	u.Sought = append(u.Sought, sought)
}

// MarkLocal adds flags to a local slot (a closure found later captures or writes it).
func (b *BodyBuilder) MarkLocal(l LocalIx, flags LocalFlags) { b.body.Locals.Flags[l] |= flags }

// LiveBlock reports the open block, or NoBlock when the last block was closed by an exit.
func (b *BodyBuilder) LiveBlock() BlockIx { return b.cur }

// KindOf returns the kind and sub-kind of an op already appended.
func (b *BodyBuilder) KindOf(v OpIx) (kind OpKind, sub uint8) {
	return b.body.Ops.Kind[v], b.body.Ops.Sub[v]
}

// NumOps reports how many ops the body holds so far (a translator's work budget counts them).
func (b *BodyBuilder) NumOps() int { return len(b.body.Ops.Kind) }

// NumBlocks is the number of blocks reserved so far.
func (b *BodyBuilder) NumBlocks() int { return len(b.body.Blocks.Exit) }

// AddCallArg records that argument index of call op binds by form. Rows are added in call order, then argument
// order.
func (b *BodyBuilder) AddCallArg(op OpIx, index uint32, form ArgForm) {
	a := &b.body.CallArgs
	a.Op, a.Index, a.Form, a.Name = append(a.Op, op), append(a.Index, index), append(a.Form, form), append(a.Name, NoStr)
	a.Base, a.Param = append(a.Base, NoSym), append(a.Param, 0)
}

// AddExpansion records that op's token is spelled at offset at, on line line, of file (a repository-relative path;
// "" outside the repository) by the definition of macro, in the expansion the front end identifies by key (any
// number it gives every op of one expansion and no op of another: the body numbers the expansions in the order of
// their first row), and marks the op OpExpanded. Rows are added in op order, each op once.
func (b *BodyBuilder) AddExpansion(op OpIx, macro, file string, at, line, key uint32) {
	e := &b.body.Expansions
	if int(op) >= len(b.body.Ops.Kind) {
		b.fail("expansion row of op %d outside %d ops", op, len(b.body.Ops.Kind))
		return
	}
	if n := len(e.Op); n > 0 && e.Op[n-1] >= op {
		b.fail("expansion row of op %d after op %d's", op, e.Op[n-1])
		return
	}
	if b.expansions == nil {
		b.expansions = map[uint32]uint32{}
	}
	x, ok := b.expansions[key]
	if !ok {
		x = uint32(len(b.expansions))
		b.expansions[key] = x
	}
	f := NoStr
	if file != "" {
		f = b.String(file)
	} else {
		at, line = 0, 0
	}
	e.Op, e.Macro, e.File, e.At, e.Line = append(e.Op, op), append(e.Macro, b.String(macro)), append(e.File, f), append(e.At, at), append(e.Line, line)
	e.Expansion = append(e.Expansion, x)
	b.body.Ops.Flags[op] |= OpExpanded
}

// AddKeywordArg records that argument index of call op is a keyword argument naming keyword (ArgKeyword).
func (b *BodyBuilder) AddKeywordArg(op OpIx, index uint32, keyword string) {
	b.AddCallArg(op, index, ArgKeyword)
	b.body.CallArgs.Name[len(b.body.CallArgs.Name)-1] = b.String(keyword)
}

// AddBaseArg records that argument index of call op is written for parameter param of the constructor ctor names (ArgBaseConstructor).
func (b *BodyBuilder) AddBaseArg(op OpIx, index uint32, ctor SymIx, param uint32) {
	b.AddCallArg(op, index, ArgBaseConstructor)
	a := &b.body.CallArgs
	a.Base[len(a.Base)-1], a.Param[len(a.Param)-1] = ctor, param
}
