package memgraph

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// The repository's type declarations, a load join of the published files' stored declaration rows
// (Decls), read in the same pass as the package constants (constants.go):
//   - every DeclTypeDecl of a repository file is a declaration node (FlagTypeDecl), on the key the link rows use, so
//     its declared ancestry — the stored EdgeTInherits, EdgeTEmbeds and EdgeTImplements link rows, held as FamLink —
//     meets on it. Its kind (TypeDeclKind) is the held attribute typeKind, and an alias's aliased type, as the
//     stored type table states it (translate.Names), aliasOf; a defined type's underlying type, the same way,
//     underlying.
//   - FamTypeField is a type's declaration → each field declaration it declares (a DeclField whose Parent is the
//     type), Aux its position among the type's fields (Decls.Order). Every declared field is a node, accessed or not,
//     with its declaration's line (declPlaces).
//   - FamTypeUse is a declaration that names a repository type in its declared type → that type: a field, or the
//     callable a parameter or result belongs to (Aux the DeclKind of the declaring row: Field, Param, Result). The
//     declared type expression is walked through its constructors (pointer, slice, map, function, instance
//     arguments …); a named type is joined to the type declaration by its stored symbol (package, receiver, name),
//     exactly, as constants are (symKey). A name no repository type declares (a library type, a type parameter) has
//     no row.
//   - an implementation written apart from its type (a DeclBase row with no Parent naming the type by Recv: Rust's
//     impl Trait for T) is a FamImplements row T → Trait (held_types.go holds the method-set ones), both joined by
//     name as the uses are.
//   - FamTypeHeld is a field → each type that a value in it has, or that is in a pointer, a collection or a type argument
//     there: a type-use row without those of a function's parameters and results, which the field is not given.
const (
	FamTypeField graphaccess.Family = 93 + iota
	FamTypeUse
)

// FamTypeHeld: see above.
const FamTypeHeld graphaccess.Family = 103

func init() {
	Families = append(Families, FamTypeField, FamTypeUse, FamTypeHeld)
	familyNames[FamTypeField] = "type-field"
	familyNames[FamTypeUse] = "type-use"
	familyNames[FamTypeHeld] = "type-held"
	familyDecls[FamTypeHeld] = famDecl{Fanout: PerNode, Pairs: []pair{{KindDecl, KindDecl}}}
	familyDecls[FamTypeField] = famDecl{Fanout: PerNode, Pairs: []pair{{KindDecl, KindDecl}}, AuxData: "the field's position among its type's fields"}
	familyDecls[FamTypeUse] = famDecl{Fanout: PerNode, Pairs: []pair{{KindDecl, KindDecl}, {KindCallable, KindDecl}},
		AuxValues: enumVocab(model.DeclKindValues())()}
	registerAttrs(&heldAttr{Name: "typeKind", Carriers: kinds(KindDecl), Vocab: enumVocab(model.TypeDeclKindValues()),
		Valid: func(v uint32) bool { return model.TypeDeclKind(v).Valid() },
		Has:   func(gr *Graph, n uint32) bool { return gr.isTypeDecl(n) },
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			if k, ok := gr.typeKinds[n]; ok {
				visit(uint32(k))
			}
		}}, &heldAttr{Name: "aliasOf", Carriers: kinds(KindDecl), Keys: func(gr *Graph, n uint32, visit func(string)) {
		if t := gr.aliasOf[n]; t != "" {
			visit(t)
		}
	}}, &heldAttr{Name: "underlying", Carriers: kinds(KindDecl), Keys: func(gr *Graph, n uint32, visit func(string)) {
		if t := gr.underlyingOf[n]; t != "" {
			visit(t)
		}
	}})
}

// isTypeDecl reports whether node n is a repository type declaration.
func (gr *Graph) isTypeDecl(n uint32) bool {
	_, ok := gr.typeKinds[n]
	return ok
}

// noType marks a type key two declarations share in typeByKey.
const noType = ^uint32(0)

// typeUse is a declared type naming a type by its symbol key, from node user, of declaration kind kind; or, with
// implementer set, an implementation of contract key by the type of that key.
type typeUse struct {
	user        uint32
	kind        model.DeclKind
	key         string
	implementer string
	held        bool // the row is one of FamTypeHeld
}

// typeDecls interns the type declarations and declared fields of fragment f of repository unit u (package pkg),
// appends their FamTypeField rows, and records the type uses of its declarations for typeUseRows.
func (gr *Graph) typeDecls(u uint32, pkg string, f *model.FileFragment, rows *[]row, uses *[]typeUse, under map[uint32]underlying) {
	d := &f.Decls
	names := translate.FileNames(f)
	isType := func(x model.DeclIx) bool {
		return x != model.NoDecl && int(x) < len(d.Kind) && d.Kind[x] == model.DeclTypeDecl
	}
	node := func(x int) uint32 { return gr.intern(DeclKey{Unit: u, Key: d.Key[x], Plane: KindDecl}) }
	for x, k := range d.Kind {
		switch k {
		case model.DeclTypeDecl:
			if d.Name[x] == model.NoStr {
				continue // an anonymous type: no name a declared type names it by
			}
			n := node(x)
			gr.typeKinds[n] = model.TypeDeclKind(d.Sub[x])
			if t := d.Type[x]; t != model.NoType && int(t) < len(f.Types.Kind) {
				switch gr.typeKinds[n] {
				case model.TypeDeclAlias:
					gr.aliasOf[n] = names.Type(t)
				case model.TypeDeclDefined:
					gr.underlyingOf[n] = names.Type(t)
				case model.TypeDeclInvalid, model.TypeDeclStruct, model.TypeDeclInterface, model.TypeDeclClass, model.TypeDeclEnum,
					model.TypeDeclEvent, model.TypeDeclError:
					// its stored type is its own body (its fields, its members), no other type it stands for
				}
			}
			name := f.Strings.At(d.Name[x])
			if r := d.Recv[x]; r != model.NoStr && f.Strings.At(r) != "" {
				name = f.Strings.At(r) + "." + name
			}
			if was, dup := gr.typeByKey[pkg+"."+name]; dup && was != n {
				gr.typeByKey[pkg+"."+name] = noType // two declarations of one name (C's per-file types): a use names neither
			} else if !dup {
				gr.typeByKey[pkg+"."+name] = n
			}
			if ud, ok := declUnderlying(f, d.Type[x]); ok {
				k := gr.typeKinds[n]
				ud.transparent = k == model.TypeDeclDefined || k == model.TypeDeclAlias
				under[n] = ud
			}
		case model.DeclField:
			if !isType(d.Parent[x]) || d.Name[x] == model.NoStr {
				continue
			}
			fn := node(x)
			if d.Flags[x]&model.DeclReadOnly != 0 {
				gr.readOnly[fn] = true // variables.go's readOnly
			}
			*rows = append(*rows, row{from: node(int(d.Parent[x])), to: fn, fam: FamTypeField, aux: d.Order[x]})
			gr.declaredTypeUses(f, d.Type[x], fn, k, uses)
			heldTypes(f, d.Type[x], fn, uses)
		case model.DeclBase:
			// an implementation written apart from the type (Rust's impl Trait for T): Recv names the implementing type,
			// Type the contract; held as the implements row the type states (typeUseRows resolves both names)
			if d.Parent[x] != model.NoDecl || d.Recv[x] == model.NoStr || model.BaseKind(d.Sub[x]) == model.BaseDefines {
				continue
			}
			if t := d.Type[x]; t != model.NoType && int(t) < len(f.Types.Kind) && f.Types.Sym[t] != model.NoSym && int(f.Types.Sym[t]) < len(f.Syms.Name) {
				if key, ok := fragSymKey(f, f.Types.Sym[t]); ok {
					*uses = append(*uses, typeUse{implementer: pkg + "." + f.Strings.At(d.Recv[x]), key: key})
				}
			}
		case model.DeclParam, model.DeclResult:
			p := d.Parent[x]
			if p == model.NoDecl || int(p) >= len(d.Kind) || d.Kind[p] != model.DeclCallable {
				continue
			}
			if c, ok := gr.repo[unitKey{u, d.Key[p]}]; ok {
				gr.declaredTypeUses(f, d.Type[x], c, k, uses)
			}
		case model.DeclCallable, model.DeclImport, model.DeclNamespace, model.DeclTypeParam, model.DeclVariable,
			model.DeclVariant:
			// none declares a type, a type's field or a declared type that answers a type question: a callable's type
			// uses are its parameter and result rows (above), an import names a unit or a member (imports.go), a namespace is a
			// scope, a type parameter's constraint is not a use of a type by a member, a package variable is no
			// member of a type, and a variant's type is its enumeration's own declaration
		case model.DeclInvalid:
			// never stored
		}
	}
}

// underlying is what a type declaration's underlying type (its stored Type, primitive T5) states: a function
// signature's arity, the basic type it is, or the key of the named type it is (an alias of an alias, a defined type
// over a defined type), resolved by typeUnderlyings once every declaration is read.
type underlying struct {
	ar    arity
	basic basicType // the basic type the underlying type is; its kind is BasicInvalid when it is none
	named string    // the symbol key of the named type the underlying type is; "" when it is a signature or a basic type
	// transparent: the declaration is a defined type or an alias, whose values are values of its underlying type. A
	// struct, a class or an enumeration is not: its stored type is its own body.
	transparent bool
}

// basicType is a basic type as the type table states it: its kind and its width in bits (0: the platform's, or none).
type basicType struct {
	kind model.BasicKind
	bits uint16
}

// declUnderlying is the underlying record of a type declaration of fragment f whose stored Type is t: a function
// signature's arity, a basic type, or the named type t names; false for any other type (no signature a value of it
// can be called through, no number it is).
func declUnderlying(f *model.FileFragment, t model.TypeIx) (underlying, bool) {
	if t == model.NoType || int(t) >= len(f.Types.Kind) {
		return underlying{}, false
	}
	if f.Types.Kind[t] == model.TypeBasic {
		return underlying{basic: basicType{kind: f.Types.Basic[t], bits: f.Types.Bits[t]}}, true
	}
	if f.Types.Kind[t] == model.TypeNamed {
		if s := f.Types.Sym[t]; s != model.NoSym && int(s) < len(f.Syms.Name) {
			if key, ok := fragSymKey(f, s); ok {
				return underlying{named: key}, true
			}
		}
		return underlying{}, false
	}
	a, ok := sigArity(&f.Types, &f.TypeMembers, t)
	return underlying{ar: a}, ok
}

// typeUnderlyings holds typeArity and typeBasic from the type declarations' underlying records: a signature's arity
// or a basic type directly, an alias's or a defined type's through the declaration its key names (typeByKey). Each
// declaration is resolved once: a chain is followed to the first declaration already resolved or holding a signature
// or a basic type, and every declaration on it takes that answer. A chain that reaches a name no single repository
// declaration states (a library type, a shared key), a type that is neither, or itself (a circular alias, which the
// languages reject) resolves nothing. A basic type is taken only through defined types and aliases: a declaration
// that is neither, or that reaches the basic type through one that is neither, is built on no number.
func (gr *Graph) typeUnderlyings(under map[uint32]underlying) {
	gr.typeArity, gr.typeBasic = map[uint32]arity{}, map[uint32]basicType{}
	type end struct {
		at          *underlying // the record the chain ends at; nil when it resolves nothing
		transparent bool        // every declaration from here to the end is a defined type or an alias
	}
	ends := map[uint32]end{}
	for n := range under {
		var path []uint32
		on := map[uint32]bool{}
		e, cur := end{}, n
		for {
			if known, done := ends[cur]; done {
				e = known
				break
			}
			u, has := under[cur]
			if !has || on[cur] {
				break
			}
			path, on[cur] = append(path, cur), true
			if u.named == "" {
				e = end{at: &u, transparent: true}
				break
			}
			next, found := gr.typeByKey[u.named]
			if !found || next == noType {
				break
			}
			cur = next
		}
		for _, p := range slices.Backward(path) {
			e.transparent = e.transparent && under[p].transparent
			ends[p] = e
			switch {
			case e.at == nil:
			case e.at.basic.kind == model.BasicInvalid:
				gr.typeArity[p] = e.at.ar
			case e.transparent:
				gr.typeBasic[p] = e.at.basic
			}
		}
	}
}

// declaredTypeUses records a use by user of every named type type expression t names, through its constructors.
func (gr *Graph) declaredTypeUses(f *model.FileFragment, t model.TypeIx, user uint32, kind model.DeclKind, uses *[]typeUse) {
	ty, seen := &f.Types, map[model.TypeIx]bool{}
	var walk func(t model.TypeIx)
	walk = func(t model.TypeIx) {
		if t == model.NoType || int(t) >= len(ty.Kind) || seen[t] {
			return
		}
		seen[t] = true
		switch ty.Kind[t] {
		case model.TypeNamed, model.TypeInstance:
			if s := ty.Sym[t]; s != model.NoSym && int(s) < len(f.Syms.Name) {
				if key, ok := fragSymKey(f, s); ok {
					*uses = append(*uses, typeUse{user: user, kind: kind, key: key})
				}
			}
		case model.TypeBasic, model.TypeLiteral, model.TypeUnresolved:
			// names no repository type: a basic type, a literal's value (its Elem, a basic type, is walked below), or a
			// type the front end could not establish — a name that did not resolve is not a use of the type
		case model.TypeParam:
			// names its type parameter's declaration, not a type; its constraint is the parameter's, not a use here
		case model.TypeVariant, model.TypeMemberType, model.TypeMeta:
			// its Sym is a variant or a type member, not a type; the type it belongs to is Elem, walked below
		case model.TypePointer, model.TypeSlice, model.TypeArray, model.TypeMap, model.TypeChan, model.TypeFunc,
			model.TypeStruct, model.TypeInterface, model.TypeTuple, model.TypeUnion, model.TypeIntersection:
			// a constructor: the types it names are its Elem, Key and Members, walked below
		case model.TypeInvalid:
			// never stored
		}
		walk(ty.Elem[t])
		walk(ty.Key[t])
		if sp := ty.Members[t]; sp.N > 0 {
			for m := sp.Off; m < sp.Off+sp.N && int(m) < len(f.TypeMembers.Type); m++ {
				walk(f.TypeMembers.Type[m])
			}
		}
	}
	walk(t)
}

// heldTypes records the types that a value of type t has or holds, by field user (FamTypeHeld).
func heldTypes(f *model.FileFragment, t model.TypeIx, user uint32, uses *[]typeUse) {
	ty, seen := &f.Types, map[model.TypeIx]bool{}
	var walk func(t model.TypeIx)
	walk = func(t model.TypeIx) {
		if t == model.NoType || int(t) >= len(ty.Kind) || seen[t] {
			return
		}
		seen[t] = true
		k := ty.Kind[t]
		if k == model.TypeNamed || k == model.TypeInstance {
			if s := ty.Sym[t]; s != model.NoSym && int(s) < len(f.Syms.Name) {
				if key, ok := fragSymKey(f, s); ok {
					*uses = append(*uses, typeUse{user: user, key: key, held: true})
				}
			}
		}
		if k == model.TypeNamed || k == model.TypeFunc || k == model.TypeStruct || k == model.TypeInterface {
			return
		}
		walk(ty.Elem[t])
		if sp := ty.Members[t]; sp.N > 0 {
			for m := sp.Off; m < sp.Off+sp.N && int(m) < len(f.TypeMembers.Type); m++ {
				walk(f.TypeMembers.Type[m])
			}
		}
	}
	walk(t)
}

// fragSymKey is symbol s of fragment f as symKey names it: package, receiver and name.
func fragSymKey(f *model.FileFragment, s model.SymIx) (string, bool) {
	sy := &f.Syms
	if sy.Pkg[s] == model.NoStr || sy.Name[s] == model.NoStr {
		return "", false
	}
	name := f.Strings.At(sy.Name[s])
	if r := sy.Recv[s]; r != model.NoStr && f.Strings.At(r) != "" {
		name = f.Strings.At(r) + "." + name
	}
	return f.Strings.At(sy.Pkg[s]) + "." + name, true
}

// typeUseRows appends the FamTypeUse row of every recorded use whose key a repository type declares, once per
// (user, kind, type).
func (gr *Graph) typeUseRows(uses []typeUse, rows *[]row) {
	type k struct {
		user, to uint32
		kind     model.DeclKind
	}
	seen := map[k]bool{}
	implemented := map[[2]uint32]bool{}
	for _, u := range uses {
		to, ok := gr.typeByKey[u.key]
		if !ok || to == noType {
			continue
		}
		if u.implementer != "" {
			from, ok := gr.typeByKey[u.implementer]
			if ok && from != noType && !implemented[[2]uint32{from, to}] {
				implemented[[2]uint32{from, to}] = true
				*rows = append(*rows, row{from: from, to: to, fam: FamImplements})
			}
			continue
		}
		if u.held {
			*rows = append(*rows, row{from: u.user, to: to, fam: FamTypeHeld})
			continue
		}
		if seen[k{u.user, to, u.kind}] {
			continue
		}
		seen[k{u.user, to, u.kind}] = true
		*rows = append(*rows, row{from: u.user, to: to, fam: FamTypeUse, aux: uint32(u.kind)})
	}
}
