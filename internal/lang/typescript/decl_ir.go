package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// typeHow is how a declaration's type is built from its syntax when the fragment is written.
type typeHow uint8

const (
	tyNone      typeHow = iota // no declared type
	tyNode                     // the type node typeNode (an annotation's type)
	tyFunc                     // the signature of the function-like node typeNode (receiver excluded)
	tyCtor                     // a constructor's signature: parameters, and a result when it returns an object (ctorReturnsObject)
	tySetter                   // a setter's: its parameters, no result
	tyObject                   // the interface or object type body typeNode, with the heritage of extendsNode
	tyReceiver                 // the receiver of a member of class decl owner: the class, applied to its type parameters
	tyStatic                   // the receiver of a static member: the class object
	tyGetter                   // a synthesised getter of an accessor field: func() ?
	tySynthSet                 // a synthesised setter: func(?)
	tyBool                     // a type predicate's result (x is T)
	tyVoid                     // an assertion function's result (asserts x …)
	tyHeritage                 // a class's base: the class an extends clause (typeNode) names, with its type arguments
	tyAccessor                 // an accessor field: its getter's result, else its setter's parameter
	tyNew                      // the class that the new expression typeNode makes an instance of
	tySynthCtor                // a synthesised constructor: func(), a derived class's (typeNode its heritage) func(...?)
)

// declIR is one declaration as phase D finds it, before the fragment is written: its identity (kind, name,
// owner, ordinal), place, flags and how to build its type. Export surfaces read the identities, the fragment
// writes every row.
type declIR struct {
	kind     model.DeclKind
	sub      uint8
	name     string // "" for an anonymous declaration (printed _)
	recv     string // the printed owner (a class, namespace path or object owner); "" for none
	owner    string // the StableKey receiver: the owner's key path
	ord      uint32 // StableKey ordinal among the file's declarations of one owner and name
	gord     uint32 // a closure's ordinal in its function group (groupOrdinals); 0 for any other declaration
	mord     uint32 // added to ord in the row and symbol of a class member callable or a type a callable declares (memberOrdinals); 0 for any other
	parent   int    // index of the parent declaration; -1 for none
	order    uint32 // position among siblings (parameters, results, fields, type parameters)
	flags    model.DeclFlags
	vis      model.Visibility // its declared visibility (zero: none, a local, an anonymous function value)
	node     nid              // the declaration's node (its site)
	typ      typeHow
	typeNode nid
	extends  nid // tyObject: the interface's extends clause
	owner2   int // tyReceiver/tyStatic: the class declaration
	value    *constant
	target   importTarget // DeclImport: what it binds
	body     nid          // a callable with a body: the node whose source is its body (none otherwise)
	binding  int          // the module or namespace binding it declares; -1 for none
	prov     model.Provenance
	synth    bool // a constructor the class does not write (synthCtor): its node is the class
}

// path is a declaration's own key path: the owner path of its members.
func (d *declIR) path() string {
	p := d.name
	if d.owner != "" {
		p = d.owner + "." + d.name
	}
	if d.ord > 0 || d.name == "" {
		p += "#" + itoa(d.ord)
	}
	return p
}

// constant is an enum member's value.
type constant struct {
	str   bool
	num   float64
	text  string
	isNum bool
	// lit: a variable's initialiser that is a boolean or null literal (LitBool, LitNil), whose value is bits; zero
	// for a number or string
	lit  model.LitKind
	bits uint64
}

// importTarget is what an import declaration binds, resolved when the fragment is written: the fact and binding
// of the header it comes from, or (an import alias) a namespace member of the file.
type importTarget struct {
	fact    int // header fact; -1 for none
	binding int // the fact's binding; -1 for a blank or star import
	alias   nid // import x = N.y: the dotted name
	module  bool
}

// symKindOf is the symbol kind a reference to a declaration carries.
func symKindOf(d *declIR) model.SymKind { return symKind(d.kind, d.sub) }

// symKind is the symbol kind of a declaration of kind and sub-kind.
func symKind(kind model.DeclKind, sub uint8) model.SymKind {
	switch kind {
	case model.DeclTypeDecl, model.DeclTypeParam:
		return model.SymType
	case model.DeclCallable:
		switch model.CallableKind(sub) {
		case model.CallableFunction, model.CallableClosure, model.CallablePackageInit, model.CallableInitFunc:
			return model.SymFunction
		case model.CallableInvalid, model.CallableMethod, model.CallableInterfaceMethod, model.CallableConstructor,
			model.CallableGetter, model.CallableSetter, model.CallableModifier, model.CallableImplicitGetter, model.CallableReceive, model.CallableFallback:
		}
		return model.SymMethod
	case model.DeclField:
		return model.SymField
	case model.DeclVariant:
		return model.SymConstant
	case model.DeclVariable, model.DeclNamespace:
		return model.SymGlobal
	case model.DeclInvalid, model.DeclImport, model.DeclParam, model.DeclResult, model.DeclBase:
	}
	return model.SymUnknown
}

// key is declaration d's StableKey in module path: its owner's key path, not its printed owner (symOf's).
func (d *declIR) key(path string) model.KeyHash {
	return model.StableKey{Package: path, Name: d.name, Receiver: d.owner, Ordinal: d.ord}.Hash()
}

// symOf is the declaring identity of declaration i of a file: what references to it name.
func symOf(pkg string, d *declIR) translate.SymSpec {
	return translate.SymSpec{Kind: symKindOf(d), Pkg: pkg, Name: d.name, Recv: d.recv, Ord: d.rowOrd()}
}

// closureRef is the symbol a reference to closure declaration d of module m names it by, as link resolves closures
// (its export rows): under the name of the top-level callable that makes it (the module init's init:<path> for a
// closure the module makes, else that callable's name), by its own name and its ordinal in its function group.
func (m *mod) closureRef(d int) translate.SymSpec {
	top := d
	for m.decls[top].kind == model.DeclCallable && m.decls[top].sub == uint8(model.CallableClosure) && m.decls[top].parent >= 0 {
		top = m.decls[top].parent
	}
	return translate.SymSpec{Kind: model.SymFunction, Pkg: m.path, Recv: m.index().names[top], Name: m.decls[d].name,
		Ord: m.decls[d].rowOrd()}
}

// closureOfBinding is the closure declaration binding b's declarator is initialised with (-1: none).
func (m *mod) closureOfBinding(b int) int {
	s := m.s
	p := s.parent[m.b.binds[b].node]
	if s.k(p) != "variable_declarator" {
		return -1
	}
	v := s.unwrapParens(s.child(p, "value"))
	switch s.k(v) {
	case "arrow_function", "function_expression", "generator_function":
		if d, ok := m.index().declAt[v]; ok {
			return d
		}
	}
	return -1
}

// heldMembers are, for module variable declaration d whose const binding is never written and whose declarator is
// initialised with an object literal, the closures that literal's members are made by, by member name: a pair whose
// value is a function expression or arrow, a method. A member the literal writes twice (two pairs of one name, or a
// spread that may bring one) holds none for good. nil when d holds no such literal.
func (m *mod) heldMembers(d int) map[string]int {
	if m.decls[d].kind != model.DeclVariable {
		return nil
	}
	s := m.s
	for b, x := range m.of {
		bd := &m.b.binds[b]
		if x != d || bd.kind != bConst || bd.written {
			continue
		}
		p := s.parent[bd.node]
		if s.k(p) != "variable_declarator" {
			return nil
		}
		o := s.unwrapParens(s.child(p, "value"))
		if s.k(o) != "object" {
			return nil
		}
		out, seen := map[string]int{}, map[string]bool{}
		for _, c := range s.children(o) {
			var key, fn nid
			switch s.k(c) {
			case "pair":
				key, fn = s.child(c, "key"), s.unwrapParens(s.child(c, "value"))
			case "method_definition":
				if s.tokenBefore(c, "get", "name") || s.tokenBefore(c, "set", "name") {
					continue // an accessor: reading the member runs it
				}
				key, fn = s.child(c, "name"), c
			case "spread_element":
				return nil // a spread may bring any member: which value a name holds is the source's
			case "shorthand_property_identifier":
				key = c
			default:
				continue
			}
			if s.k(key) == "computed_property_name" {
				return nil // a computed key may be any name
			}
			name := propertyName(s, key)
			if seen[name] {
				delete(out, name)
				continue
			}
			seen[name] = true
			if fn == noNode {
				continue
			}
			switch s.k(fn) {
			case "arrow_function", "function_expression", "generator_function", "method_definition":
				if cd, ok := m.index().declAt[fn]; ok && m.decls[cd].kind == model.DeclCallable {
					out[name] = cd
				}
			}
		}
		return out
	}
	return nil
}

// heldClosure is the closure module variable declaration d holds for good: a const binding never written whose
// declarator is initialised with a function expression or arrow (the only value it ever holds), -1 otherwise.
func (m *mod) heldClosure(d int) int {
	if m.decls[d].kind != model.DeclVariable {
		return -1
	}
	for b, x := range m.of {
		if bd := &m.b.binds[b]; x == d && bd.kind == bConst && !bd.written {
			return m.closureOfBinding(b)
		}
	}
	return -1
}

// rowOrd is the ordinal a declaration's row and its symbol carry: a closure's ordinal in its function group (what
// derive and link match a Closure op's symbol on), a class member callable's ordinal among the members of one
// printed owner and name that its enclosing callable declares (memberOrdinals), the StableKey ordinal for every
// other declaration.
func (d *declIR) rowOrd() uint32 {
	if d.kind == model.DeclCallable && d.sub == uint8(model.CallableClosure) {
		return d.gord
	}
	return d.ord + d.mord
}

// memberOrdinals tells apart the member callables of classes callables declare under one printed owner: two
// classes of one name in different blocks or functions, or two anonymous class expressions, print one owner, and a
// method of one name in each has one StableKey ordinal under its own class's key path. A member's row and symbol
// carry that ordinal counted on from the same-named members of the file's earlier such classes, in declaration order,
// so each member of a printed owner and name has its own ordinal in the file: link finds the Closure op that makes
// each member (capture.go), and a call naming one class's member names that member only (SymOverload). A type a
// callable declares is numbered the same way among the file's types printing its name, so its symbol is its own (two
// class A in two functions are two types). A class no callable evaluates keeps its members' ordinals, and the local
// classes' count on past them.
func memberOrdinals(decls []declIR) {
	type scope struct{ recv, name string }
	next := map[scope]uint32{}     // the first ordinal no member of the scope carries yet
	base := map[[2]string]uint32{} // a class's key path and a member name: where that class's ordinals start
	local := map[int]bool{}        // the member callables of classes a callable declares
	for i := range decls {
		d := &decls[i]
		c := memberClass(decls, i)
		if d.kind == model.DeclTypeDecl {
			c = i
		} else if c < 0 {
			continue
		}
		if e := enclosingCallable(decls, c); e >= 0 {
			local[i] = true
			continue
		}
		sc := scope{d.recv, d.name}
		next[sc] = max(next[sc], d.ord+1)
	}
	for i := range decls {
		if !local[i] {
			continue
		}
		d := &decls[i]
		if d.kind == model.DeclTypeDecl {
			sc := scope{d.recv, d.name}
			at := max(next[sc], d.ord) // its row ordinal: ord+mord, past every earlier one of the scope
			d.mord, next[sc] = at-d.ord, at+1
			continue
		}
		sc, of := scope{d.recv, d.name}, [2]string{d.owner, d.name}
		b, ok := base[of]
		if !ok {
			b = next[sc]
			base[of] = b
		}
		d.mord = b
		next[sc] = max(next[sc], d.ord+b+1)
	}
}

// memberClass is the class declaration member callable i is a member of (directly, or as the half of an accessor
// field), -1 when i is no class member callable.
func memberClass(decls []declIR, i int) int {
	d := &decls[i]
	if d.kind != model.DeclCallable || d.sub == uint8(model.CallableClosure) {
		return -1
	}
	c := d.parent
	for c >= 0 && decls[c].kind != model.DeclTypeDecl && decls[c].kind != model.DeclCallable {
		c = decls[c].parent
	}
	if c < 0 || decls[c].kind != model.DeclTypeDecl || decls[c].path() != d.owner {
		return -1
	}
	return c
}

// enclosingCallable is the callable whose code declares declaration c (-1: the module's top level).
func enclosingCallable(decls []declIR, c int) int {
	e := decls[c].parent
	for e >= 0 && decls[e].kind != model.DeclCallable {
		e = decls[e].parent
	}
	return e
}

// groupOrdinals numbers the closures of each function group (a callable and every closure its parent chain of
// callables leads to, as derive groups them, derive/step.go groupsOf) from 1 in declaration order, so a closure's
// ordinal is larger than the ordinal of the closure that creates it.
func groupOrdinals(decls []declIR) {
	next := map[int]uint32{}
	for i := range decls {
		d := &decls[i]
		if d.kind != model.DeclCallable || d.sub != uint8(model.CallableClosure) {
			continue
		}
		root := i
		for p := decls[root].parent; p >= 0 && decls[p].kind == model.DeclCallable; p = decls[p].parent {
			root = p
		}
		next[root]++
		d.gord = next[root]
	}
}

func itoa(n uint32) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}
