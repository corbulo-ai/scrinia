package typescript

import "sort"

// scopeKind is what introduces a lexical scope (phase B).
type scopeKind uint8

const (
	scModule    scopeKind = iota + 1 // the module (or script)
	scFunction                       // a function, method, constructor, accessor or static block: own this and var scope
	scArrow                          // an arrow function: own parameters and var scope, its enclosing this and arguments
	scBlock                          // a block: let, const, class and (strict) function declarations
	scFor                            // a for head: its let/const bindings are fresh per iteration
	scCatch                          // a catch clause: its parameter
	scClass                          // a class body: the class expression's own name, type parameters, this of field initialisers
	scWith                           // a with body: every name inside is looked up on an object first
	scNamespace                      // a namespace or ambient module body (emitted as a function)
	scType                           // the type parameters of an interface, type alias or signature
	scEnum                           // an enum body: its members are in scope in its initialisers
)

var scopeNames = map[scopeKind]string{scModule: "module", scFunction: "function", scArrow: "arrow", scBlock: "block",
	scFor: "for", scCatch: "catch", scClass: "class", scWith: "with", scNamespace: "namespace", scType: "type", scEnum: "enum"}

// bindKind is how a name is bound.
type bindKind uint8

const (
	bVar bindKind = iota + 1
	bLet
	bConst
	bUsing
	bFunction
	bClass
	bParam
	bCatch
	bImport
	bEnum
	bNamespace
	bType      // an interface or type alias
	bTypeParam // a type parameter (or a mapped type's key)
	bMember    // an enum member inside its enum
)

var bindNames = map[bindKind]string{bVar: "var", bLet: "let", bConst: "const", bUsing: "using", bFunction: "function",
	bClass: "class", bParam: "param", bCatch: "catch", bImport: "import", bEnum: "enum", bNamespace: "namespace",
	bType: "type", bTypeParam: "type-param", bMember: "member"}

// spaces a binding occupies: TypeScript keeps values and types apart.
const (
	spValue uint8 = 1 << iota
	spType
)

func spacesOf(k bindKind) uint8 {
	switch k {
	case bType, bTypeParam:
		return spType
	case bClass, bEnum, bNamespace, bImport:
		return spValue | spType
	}
	return spValue
}

// tdzKind reports a binding read before its initialisation throws (let, const, class, using, and a parameter,
// initialised after its own default: ECMA-262 FunctionDeclarationInstantiation leaves it uninitialised until
// IteratorBindingInitialization reaches it).
func (k bindKind) tdzKind() bool {
	return k == bLet || k == bConst || k == bClass || k == bUsing || k == bParam
}

// scope is one lexical scope.
type scope struct {
	kind    scopeKind
	node    nid
	parent  int // -1 for the module
	name    string
	dynamic bool // a direct eval inside it, or a with body: names inside resolve at run time
}

// bound is one bound name.
type bound struct {
	name         string
	kind         bindKind
	scope        int
	node         nid       // the name's node
	initEnd      uint32    // where the binding is initialised (TDZ ends)
	dflt         [2]uint32 // a parameter's own default, evaluated before its pattern: uninitialised there too
	own          bool      // a named function expression's own name: any binding of that name in the function hides it
	written      bool      // assigned anywhere but its declaration
	perIteration bool      // a for (let/const …) head binding: fresh per iteration
	dynamic      bool      // visible to a direct eval or a with body: it may be read or written by a run-time name
}

// refKind is what an identifier occurrence resolves to.
type refKind uint8

const (
	refBinding   refKind = iota + 1 // a binding of the file
	refGlobal                       // nothing in the file binds it: a global of the environment
	refThis                         // this: the scope that provides it
	refArguments                    // the implicit arguments object of a function scope
)

// ref is one identifier occurrence that names a binding (a read, a write or a type reference).
type ref struct {
	node    nid
	name    string
	kind    refKind
	binding int // refBinding
	scope   int // the scope the occurrence is in; refThis/refArguments: the providing scope
	write   bool
	typ     bool // a type reference
	tdz     bool // read before its binding is initialised, in the same function: it throws
	tdzOpen bool // textually before the declaration, from a closure: it throws if the closure runs first
	dynamic bool // inside a scope with a direct eval or a with: the name may resolve to something else
}

// label is a break or continue naming a label, with the statement the label marks.
type label struct{ use, target nid }

// bindings is phase B's table for one file: every scope, binding and reference, so body translation (stage 3)
// resolves any identifier by its node without walking the file again. Refs are in source order: a callable's refs
// are the contiguous run inside its byte range.
type bindings struct {
	scopes  []scope
	binds   []bound
	refs    []ref
	labels  []label
	scopeAt map[nid]int         // node → the scope it introduces
	bindAt  map[nid]int         // name node → its binding
	refAt   map[nid]int         // occurrence node → its ref
	byName  map[scopeName][]int // the bindings of a name in a scope, in order
}

// scopeName keys the bindings of one name in one scope.
type scopeName struct {
	scope int
	name  string
}

// lookup finds name in space from scope sc outwards; ok is false when nothing in the file binds it.
func (b *bindings) lookup(sc int, name string, space uint8) (int, bool) {
	for ; sc >= 0; sc = b.scopes[sc].parent {
		if i, ok := b.in(sc, name, space); ok {
			return i, true
		}
	}
	return 0, false
}

// in finds name in space among scope sc's own bindings; a function expression's own name only where nothing in the
// function binds that name (ECMA-262 gives it a scope of its own around the function's).
func (b *bindings) in(sc int, name string, space uint8) (int, bool) {
	own, found := 0, false
	for _, i := range b.byName[scopeName{sc, name}] {
		if spacesOf(b.binds[i].kind)&space == 0 {
			continue
		}
		if !b.binds[i].own {
			return i, true
		}
		own, found = i, true
	}
	return own, found
}

// moduleBinding is the module-scope binding of name in space.
func (b *bindings) moduleBinding(name string, space uint8) (int, bool) { return b.in(0, name, space) }

// refsIn returns the refs whose occurrence lies in [start, end).
func (b *bindings) refsIn(s *syntax, start, end uint32) []ref {
	i := sort.Search(len(b.refs), func(i int) bool { return s.start[b.refs[i].node] >= start })
	j := sort.Search(len(b.refs), func(i int) bool { return s.start[b.refs[i].node] >= end })
	return b.refs[i:j]
}

// functionContext is the nearest scope at or above sc that runs as its own call (a function, arrow, static block,
// class field initialiser or the module): TDZ checks compare positions only within one context.
func (b *bindings) functionContext(sc int) int {
	for ; sc > 0; sc = b.scopes[sc].parent {
		switch b.scopes[sc].kind {
		case scFunction, scArrow, scClass:
			return sc
		}
	}
	return 0
}
