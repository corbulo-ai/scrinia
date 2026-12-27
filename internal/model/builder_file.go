package model

import (
	"errors"
	"fmt"
)

// FileBuilder assembles one FileFragment. It is a builder helper, never stored.
type FileBuilder struct {
	f       FileFragment
	strings *Interner
}

// NewFileBuilder returns a builder for one file's declarations.
func NewFileBuilder(h FileHeader, lineStarts []uint32) *FileBuilder {
	b := &FileBuilder{}
	b.f.Header, b.f.LineStarts = h, lineStarts
	b.f.Stamp.Model = ModelVersion
	b.strings = NewInterner(&b.f.Strings)
	return b
}

// String interns s in the fragment's string pool.
func (b *FileBuilder) String(s string) StrIx { return b.strings.Intern(s) }

// SetPath sets the file's path and package name (interned).
func (b *FileBuilder) SetPath(path, pkg string) {
	b.f.Header.Path, b.f.Header.Package = b.String(path), b.String(pkg)
}

// DeclSpec is the builder input for one Decls row.
type DeclSpec struct {
	Kind   DeclKind   // kind
	Sub    uint8      // kind-specific sub-kind
	Parent DeclIx     // enclosing declaration or NoDecl
	Name   StrIx      // name or NoStr
	Recv   StrIx      // receiver name or NoStr
	Ord    uint32     // StableKey ordinal
	Key    KeyHash    // StableKey hash
	Type   TypeIx     // declared type or NoType
	Order  uint32     // position among siblings
	Site   Site       // file-relative anchor
	Cond   CondIx     // own presence condition or NoCond
	Flags  DeclFlags  // flags
	Value  LitIx      // constant value or NoLit
	Target SymIx      // import target or NoSym
	Prov   Provenance // evidence
}

// AddDecl appends a declaration.
func (b *FileBuilder) AddDecl(s DeclSpec) DeclIx {
	d := &b.f.Decls
	ix := DeclIx(len(d.Kind))
	d.Kind, d.Sub, d.Parent = append(d.Kind, s.Kind), append(d.Sub, s.Sub), append(d.Parent, s.Parent)
	d.Name, d.Recv, d.Ord, d.Key = append(d.Name, s.Name), append(d.Recv, s.Recv), append(d.Ord, s.Ord), append(d.Key, s.Key)
	d.Type, d.Order, d.Site, d.Cond = append(d.Type, s.Type), append(d.Order, s.Order), append(d.Site, s.Site), append(d.Cond, s.Cond)
	d.Flags, d.Value, d.Target, d.Prov = append(d.Flags, s.Flags), append(d.Value, s.Value), append(d.Target, s.Target), append(d.Prov, s.Prov)
	d.Match = append(d.Match, NoStr) // SetMatch states it
	return ix
}

// SetMatch states the slot key of nominal member ix (Decls.Match).
func (b *FileBuilder) SetMatch(ix DeclIx, match StrIx) { b.f.Decls.Match[ix] = match }

// AddAttribute appends an attribute that names nothing (every kind but a decorator).
func (b *FileBuilder) AddAttribute(target DeclIx, kind AttributeKind, key, value StrIx, site Site) {
	b.AddAttributeRef(target, kind, key, value, site, AttributeRef{Scope: NoDecl, Call: NoOp, Ref: NoSym})
}

// AttributeRef is what an attribute names: the call that evaluates a decorator and the declaration it resolves to.
type AttributeRef struct {
	Scope DeclIx // the callable whose body evaluates the attribute, or NoDecl
	Call  OpIx   // the call op in that body, or NoOp
	Ref   SymIx  // the declaration it resolves to, or NoSym
}

// AddAttributeRef appends an attribute with what it names.
func (b *FileBuilder) AddAttributeRef(target DeclIx, kind AttributeKind, key, value StrIx, site Site, r AttributeRef) {
	a := &b.f.Attributes
	a.Target, a.Kind, a.Key, a.Value, a.Site = append(a.Target, target), append(a.Kind, kind), append(a.Key, key),
		append(a.Value, value), append(a.Site, site)
	a.Scope, a.Call, a.Ref = append(a.Scope, r.Scope), append(a.Call, r.Call), append(a.Ref, r.Ref)
}

// AddCond appends a presence-condition node with its children.
func (b *FileBuilder) AddCond(op CondOp, atom StrIx, children ...CondIx) CondIx {
	c := &b.f.Conds
	ix := CondIx(len(c.Op))
	c.Op, c.Atom = append(c.Op, op), append(c.Atom, atom)
	c.Args = append(c.Args, Span{Off: uint32(len(c.Children)), N: uint32(len(children))})
	c.Children = append(c.Children, children...)
	return ix
}

// SetCond sets the whole file's presence condition.
func (b *FileBuilder) SetCond(c CondIx) { b.f.Header.Cond = c }

// AddSym appends a symbolic reference.
func (b *FileBuilder) AddSym(kind SymKind, pkg, name, recv StrIx, ord uint32, match, seal, overload StrIx, flags SymFlags) SymIx {
	return appendSym(&b.f.Syms, kind, pkg, name, recv, ord, match, seal, overload, flags)
}

// AddType appends a type row with its members.
func (b *FileBuilder) AddType(t TypeSpec) TypeIx { return appendType(&b.f.Types, &b.f.TypeMembers, t) }

// AddLit appends a literal.
func (b *FileBuilder) AddLit(kind LitKind, bits uint64, text StrIx) LitIx {
	l := &b.f.Lits
	ix := LitIx(len(l.Kind))
	l.Kind, l.Bits, l.Text = append(l.Kind, kind), append(l.Bits, bits), append(l.Text, text)
	return ix
}

// AddCallable appends a callable with a body, its role and its nesting depth.
func (b *FileBuilder) AddCallable(decl DeclIx, bodyStart uint32, source, cacheKey Hash, role CallableRole, nesting uint32) {
	c := &b.f.Callables
	c.Decl, c.BodyStart, c.Source, c.CacheKey = append(c.Decl, decl), append(c.BodyStart, bodyStart),
		append(c.Source, source), append(c.CacheKey, cacheKey)
	c.Role, c.Nesting = append(c.Role, role), append(c.Nesting, nesting)
}

// AddOpaque appends a file-level not-modeled record.
func (b *FileBuilder) AddOpaque(s OpaqueSpec) OpaqueIx { return appendOpaque(&b.f.Opaques, s) }

// AddUnresolved appends a file-level unresolved reference.
func (b *FileBuilder) AddUnresolved(s UnresolvedSpec) {
	appendUnresolved(&b.f.Unresolveds, s, NoStr)
}

// AddUnresolvedIn appends a name that resolved to nothing with where the code it names is to be found
// (Unresolveds.Sought); NoStr for not known.
func (b *FileBuilder) AddUnresolvedIn(s UnresolvedSpec, sought StrIx) {
	appendUnresolved(&b.f.Unresolveds, s, sought)
}

// Fragment returns the fragment built so far, for reading back (conditions, strings) while building.
func (b *FileBuilder) Fragment() *FileFragment { return &b.f }

// Finish validates and returns the fragment.
func (b *FileBuilder) Finish() (*FileFragment, error) {
	f := b.f
	if err := ValidateFile(&f); err != nil {
		return nil, fmt.Errorf("building file fragment: %w", err)
	}
	if err := errors.Join(unexplainedDecls(&f)...); err != nil {
		return nil, fmt.Errorf("building file fragment: %w", err)
	}
	return &f, nil
}
