package rust

import (
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// env is a crate's declared signatures as bodies read them (R5: local types come from declared signatures only):
// functions and methods, the fields of every struct and variant, consts and statics, type aliases and enum variants.
// It is filled while the declarations of every member file are written, before any body is translated.
type env struct {
	fns      map[string]*fnSig
	fields   map[string][]fieldSig // owner (a struct's path, or <Enum>.<Variant>) → its fields in order
	vars     map[string]varSig     // a const's or static's declared path → its type
	aliases  map[string]*rt
	variants map[string][]string // an enum's path → its variants
	generics map[string][]string // a struct's or enum's path → its generic parameters' names, in order
	// paramDefaults: a generic item's path → its parameters' default types in order (nil: none), for an item
	// with any (type Result<T, E = Error>): a use writing fewer arguments takes the rest from them
	paramDefaults map[string][]*rt
	impls         []*implRec // every impl of the crate, in declaration order
	traits        map[string]*traitRec
	bounds        map[string][]*rt // a generic parameter (paramKey) → its trait bounds (bound list and where predicates)
	assoc         map[string]*rt   // an impl's associated type: <Owner as Trait>::Name (or Owner::Name) → its type
	// The indexes method lookup reads, built once the env is complete (index): the impls declaring a method by
	// name, the impls of a trait by its key, and the traits declaring a default method by the method's name.
	byAssoc    map[string][]*implRec  // the impls stating an associated type, by its name
	projBounds map[string][]projBound // a generic parameter (paramKey) → the bounds of its associated types (T::SqlType: B)
	byName     map[string][]*implRec
	byTrait    map[string][]*implRec
	defaults   map[string][]traitID
	crate      string // the crate this env is the signatures of
	// recursionLimit is the crate's #![recursion_limit] (recursionLimit), else the Reference's: the auto-deref steps a
	// method call takes before rustc refuses it
	recursionLimit int
}

// projSep separates a parameter's key from an associated type's name in the bounds of a projection (projKey).
const projSep = "\x00::"

// projKey is the bounds key of associated type assoc of the parameter of key param (T::SqlType).
func projKey(param, assoc string) string { return param + projSep + assoc }

// projBound is a bound of an associated type of a parameter: T::assoc: bound.
type projBound struct {
	assoc string
	bound *rt
}

// implRec is one impl as method lookup reads it.
type implRec struct {
	pat   *rt             // the self type, the impl's parameters as TypeParam (a const-parameter array length open)
	owner string          // the self type's owner name (its path in the crate, crate::path, or its written form)
	crate string          // the crate declaring the impl (its members are in that crate's env)
	trait string          // the trait as the members' Recv names it (<owner as trait>); "" for an inherent impl
	tid   traitID         // the trait's identity (declaring crate and path); zero for an inherent impl or an unresolved trait
	targs []*rt           // the trait's type arguments (From<E>: E)
	vars  map[string]bool // the impl's generic parameters (paramKey)
	// methods are the impl's own members by name (a type's impls of one trait at different arguments, or two
	// inherent impls of it, each keep theirs; env.fns keys them by Recv and name only).
	methods map[string]*fnSig
}

// traitID is a trait's identity: its declaring crate and its path there.
type traitID struct{ crate, path string }

// key is the identity as one string (crate identities hold no "::").
func (t traitID) key() string { return t.crate + "::" + t.path }

// recv is the Recv of the impl's members: the owner, or <owner as Trait> for a trait impl.
func (r *implRec) recv() string {
	if r.trait == "" {
		return r.owner
	}
	return "<" + r.owner + " as " + r.trait + ">"
}

// traitRec is a trait of the crate.
type traitRec struct {
	supers []*rt // its supertraits
}

// fnSig is a callable's signature.
type fnSig struct {
	sym    translate.SymSpec
	recv   *rt // the receiver's type (nil without self)
	form   recvForm
	params []*rt
	result *rt  // nil: returns ()
	body   bool // declared with a body (a trait's default method)
	// trait is, for an item of a trait impl this crate declares, the trait (zero otherwise; not encoded: only the
	// declaring crate's bodies read it, generatedRef)
	trait traitID
}

// recvForm is how a method takes its receiver relative to Self.
type recvForm uint8

const (
	recvNone   recvForm = iota // no self parameter
	recvValue                  // self, mut self
	recvRef                    // &self
	recvRefMut                 // &mut self
	recvTyped                  // self: T (Box<Self>, Rc<Self>, &Self written out, …): the written type
)

// paramKey is a generic parameter's identity: its owner key and name (a TypeParam's Recv and Name).
func paramKey(owner, name string) string { return owner + "\x00" + name }

// fieldSig is one field.
type fieldSig struct {
	name string
	t    *rt
}

// varSig is a const or static.
type varSig struct {
	t    *rt
	kind model.SymKind // SymConstant or SymGlobal
	// impl is the impl a const is an item of (nil: a module's, a trait's). several: more than one impl of the type states
	// the name (`impl M<8> { const B … }` beside `impl M<16> { const B … }`); the path the constant is kept by says no
	// arguments, so it does not say which one is meant. Neither is in the shapes: a library's are taken for one.
	impl    *implRec
	several bool
}

func newEnv() *env {
	return &env{fns: map[string]*fnSig{}, fields: map[string][]fieldSig{}, vars: map[string]varSig{}, aliases: map[string]*rt{},
		variants: map[string][]string{}, generics: map[string][]string{}, paramDefaults: map[string][]*rt{}, traits: map[string]*traitRec{},
		bounds: map[string][]*rt{}, assoc: map[string]*rt{}, recursionLimit: referenceRecursionLimit}
}

func (e *env) addFn(key string, s *fnSig) { e.fns[key] = s }

// fnKey is a free function's key; methodKey a method's (owner: the self type's name, or <T as Trait>, or a trait).
func fnKey(path string) string            { return "fn\x00" + path }
func methodKey(owner, name string) string { return "m\x00" + owner + "\x00" + name }

// field is owner's field name.
func (e *env) field(owner, name string) (fieldSig, bool) {
	for _, f := range e.fields[owner] {
		if f.name == name {
			return f, true
		}
	}
	return fieldSig{}, false
}

// sym is a callable's symbol.
func (cs callSpec) sym(unitID string) translate.SymSpec {
	switch cs.kind {
	case model.CallableFunction:
		return translate.SymSpec{Kind: model.SymFunction, Pkg: unitID, Name: cs.name}
	case model.CallableInvalid, model.CallableClosure, model.CallableInitFunc, model.CallablePackageInit, model.CallableConstructor,
		model.CallableGetter, model.CallableSetter, model.CallableMethod, model.CallableInterfaceMethod,
		model.CallableModifier, model.CallableImplicitGetter, model.CallableReceive, model.CallableFallback: // Rust makes none of the last four
	}
	return translate.SymSpec{Kind: model.SymMethod, Pkg: unitID, Name: cs.name, Recv: cs.recv}
}

// envKey is a callable's env key.
func (cs callSpec) envKey() string {
	if cs.kind == model.CallableFunction {
		return fnKey(cs.name)
	}
	return methodKey(cs.recv, cs.name)
}

// index builds the env's lookup indexes; the env is read-only afterwards (shared by every body of its unit, and a
// shape crate's by every unit).
func (e *env) index() {
	e.byName, e.byTrait, e.defaults = map[string][]*implRec{}, map[string][]*implRec{}, map[string][]traitID{}
	// the impls stating an associated type, by its name (projected); and each parameter's projection bounds
	e.byAssoc, e.projBounds = map[string][]*implRec{}, map[string][]projBound{}
	recvs := map[string]*implRec{}
	for _, r := range e.impls {
		recvs[r.recv()] = r
	}
	for k := range e.assoc {
		i := strings.LastIndex(k, "::")
		if i < 0 {
			continue
		}
		if r, ok := recvs[k[:i]]; ok {
			e.byAssoc[k[i+2:]] = append(e.byAssoc[k[i+2:]], r)
		}
	}
	for k, bs := range e.bounds {
		if param, assoc, ok := strings.Cut(k, projSep); ok {
			for _, b := range bs {
				e.projBounds[param] = append(e.projBounds[param], projBound{assoc: assoc, bound: b})
			}
		}
	}
	for _, rs := range e.byAssoc {
		sort.Slice(rs, func(i, j int) bool { return rs[i].recv() < rs[j].recv() })
	}
	for _, r := range e.impls {
		if r.tid != (traitID{}) {
			e.byTrait[r.tid.key()] = append(e.byTrait[r.tid.key()], r)
		}
		for _, name := range sortedNames(r.methods) {
			e.byName[name] = append(e.byName[name], r)
		}
	}
	for _, k := range sortedNames(e.fns) {
		rest, ok := strings.CutPrefix(k, "m\x00")
		if !ok {
			continue
		}
		owner, name, ok := strings.Cut(rest, "\x00")
		if !ok {
			continue
		}
		if _, isTrait := e.traits[owner]; isTrait && e.fns[k].body {
			e.defaults[name] = append(e.defaults[name], traitID{e.crate, owner})
		}
	}
}
