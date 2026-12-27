package python

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
)

// Stores on classes. A class is a value: a name bound to it, a parameter given it, a loop's variable or an element of a
// container can hold it, and k.n = v then sets the class's attribute n as C.n = v does. Which class k is, the translation
// does not know, so the store reaches no class's variable (class_values.go), and a read of C.n that answered with that
// variable alone would leave the store's value out. The read is therefore open beside the variable where the unit has
// a store of that attribute's name on something whose class is not established. Every module of the unit is read, its
// own top level and class bodies too: when a store runs is not known, so where it stands does not matter.
//
// Established is what the translation types: an object of a class (k.n = v then sets the object's own attribute), a
// class by its name, a class method's receiver, a module, a function. An annotation is taken at its word, but for a
// Protocol's, which a class can satisfy as well as its objects. setattr and delattr with a name that is not a constant store every name.
//
// Not read are the stores of code outside the unit: a library that is given the class, and another unit of the repository.

// classStore is a store of an attribute on a class the source names.
type classStore struct {
	qn    string
	exact bool // that class alone; otherwise it or one deriving from it
	// takes: the store reaches no class's variable: a deletion, or a name that is not constant
	takes bool
}

// classStores are the unit's stores of the attributes class bodies give a value.
type classStores struct {
	all   bool                    // a name that is not constant, on something not established
	names map[string]bool         // the attributes stored on something not established
	on    map[string][]classStore // the stores on named classes, by attribute; "" one whose name is not constant
}

// receiver is the first parameter of a method: whether it holds an object of the class, as a plain method's does.
type receiver struct {
	name     string
	instance bool
}

// storeScan reads the unit's stores of the attributes in values.
type storeScan struct {
	u      *unit
	out    *classStores
	values map[string]bool
	holds  map[*Node]bool // the scopes with such a store in them: only these are typed
}

// classStoresOf are the unit's stores on classes, read on first use.
func (u *unit) classStoresOf() *classStores {
	if u.stores != nil {
		return u.stores
	}
	s := &storeScan{u: u, values: map[string]bool{}, holds: map[*Node]bool{},
		out: &classStores{names: map[string]bool{}, on: map[string][]classStore{}}}
	u.stores = s.out
	for _, c := range u.classNode {
		if c.mod.lib == nil {
			for name := range c.values {
				s.values[name] = true
			}
		}
	}
	for _, m := range u.order {
		if m.lib != nil || !s.mark(m.doc.Module) {
			continue
		}
		x := &fn{u: u, m: m, scope: m.doc.Scope, ids: map[string]ctree.LocalID{}, types: map[string]*ctree.TypeRef{}, top: true,
			caughtNames: map[string]int{}}
		s.visitAll(x, m.doc.Module.List("body"), receiver{})
	}
	return s.out
}

// storesAttribute reports a node that stores or deletes an attribute of values, or uses a builtin that does.
func (s *storeScan) storesAttribute(n *Node) bool {
	switch n.C {
	case "Attribute":
		return n.Str("attr") == "__setattr__" || n.Str("attr") == "__delattr__" || s.values[n.Str("attr")] && n.Node("ctx") != nil && n.Node("ctx").C != "Load"
	case "Name":
		return n.Str("id") == "setattr" || n.Str("id") == "delattr"
	}
	return false
}

// mark records in holds every scope of n with a store in it, and reports whether n has one.
func (s *storeScan) mark(n *Node) bool {
	found := s.storesAttribute(n)
	for _, c := range n.Children() {
		found = s.mark(c) || found
	}
	if found {
		s.holds[n] = true
	}
	return found
}

func (s *storeScan) visitAll(x *fn, ns []*Node, recv receiver) {
	for _, n := range ns {
		s.visit(x, n, recv)
	}
}

// visit records the stores of n, which runs in x's scope; recv is the receiver x's scope sees.
func (s *storeScan) visit(x *fn, n *Node, recv receiver) {
	if n == nil || !s.holds[n] {
		return
	}
	switch n.C {
	case "FunctionDef", "AsyncFunctionDef", "Lambda":
		s.visitAll(x, n.List("decorator_list"), recv)
		s.visit(x, n.Node("args"), recv) // the defaults run where the def stands
		in, own := s.scopeOf(x, n, recv)
		if n.C == "Lambda" {
			s.visit(in, n.Node("body"), own)
			return
		}
		s.visitAll(in, n.List("body"), own)
		return
	case "ClassDef":
		s.visitAll(x, n.List("decorator_list"), recv)
		s.visitAll(x, n.List("bases"), recv)
		s.visitAll(x, n.List("keywords"), recv)
		in, _ := x.child(n)
		in.inClass = true
		s.visitAll(in, n.List("body"), seen(n, recv))
		return
	case "ListComp", "SetComp", "DictComp", "GeneratorExp":
		in, _ := x.child(n)
		s.visitAll(in, n.Children(), seen(n, recv))
		return
	case "Call":
		if s.call(x, n, recv) {
			s.visitAll(x, n.List("args"), recv)
			s.visitAll(x, n.List("keywords"), recv)
			return
		}
	case "Name":
		if s.storesAttribute(n) && x.u.unbound(x.m, x.local, n.Str("id")) && !x.isLocal(n.Str("id")) {
			s.out.all = true // the builtin as a value: what calls it, and with what, is not known
		}
	case "Attribute":
		if ctx := n.Node("ctx"); s.values[n.Str("attr")] && ctx != nil && ctx.C != "Load" {
			s.store(x, n.Node("value"), n.Str("attr"), ctx.C == "Del", recv)
		}
	}
	s.visitAll(x, n.Children(), recv)
}

// seen is recv as the scope of n, inside the one it is seen in, sees it.
func seen(n *Node, recv receiver) receiver {
	if recv.name != "" && has(n.Scope[recv.name], "free") && !has(n.Scope[recv.name], "assigned") {
		return recv
	}
	return receiver{}
}

// scopeOf is the scope of def or lambda n, which stands in x's, typed as its translation types it.
func (s *storeScan) scopeOf(x *fn, n *Node, recv receiver) (*fn, receiver) {
	var in *fn
	params := positional(n)
	c := s.u.ownerOf(n)
	if c != nil || x.top && s.u.declaredDefs[n] {
		in, params = s.u.defScope(x.m, c, n)
	} else {
		in, _ = x.child(n)
	}
	in.paramTypes(n, params)
	in.inferLocals(n)
	own := seen(n, recv)
	if all := positional(n); (c != nil || x.inClass) && len(all) > 0 && !has(n.Scope[all[0].Str("arg")], "assigned") {
		own = receiver{name: all[0].Str("arg"), instance: !classReceivers[n.Str("name")] && s.keepsReceiver(x, n)}
	}
	return in, own
}

// keepsReceiver reports a def whose decorators leave its first argument the object it is called on: a property's, and
// those of the standard library's modules for functions. Any other may hand it the class.
func (s *storeScan) keepsReceiver(x *fn, n *Node) bool {
	for _, d := range n.List("decorator_list") {
		if d.C == "Call" {
			d = d.Node("func")
		}
		if d.C == "Name" && d.Str("id") == "property" && s.u.unbound(x.m, x.local, "property") {
			continue
		}
		if d.C == "Attribute" && accessorDecorators[d.Str("attr")] {
			continue
		}
		if b := s.u.dotted(x.m, x.local, d); b.kind != kLibrary || !methodDecorators[b.qn] {
			return false
		}
	}
	return true
}

// accessorDecorators are the decorators a property has for its other functions (Library Reference, property).
var accessorDecorators = map[string]bool{"getter": true, "setter": true, "deleter": true}

// methodDecorators are the standard library's decorators whose function is called with the object as its first argument.
var methodDecorators = map[string]bool{"abc.abstractmethod": true, "abc.abstractproperty": true, "contextlib.asynccontextmanager": true,
	"contextlib.contextmanager": true, "functools.cache": true, "functools.cached_property": true, "functools.lru_cache": true,
	"functools.singledispatchmethod": true, "functools.wraps": true, "typing.final": true, "typing.no_type_check": true,
	"typing.overload": true, "typing.override": true, "typing_extensions.final": true, "typing_extensions.overload": true,
	"typing_extensions.override": true}

// call records call n where it is setattr or delattr, or type's method of either, and reports whether it is.
func (s *storeScan) call(x *fn, n *Node, recv receiver) bool {
	f, args := n.Node("func"), n.List("args")
	name := ""
	switch {
	case f.C == "Name" && s.storesAttribute(f):
		if name = f.Str("id"); x.isLocal(name) || x.captured(name) || !x.u.unbound(x.m, x.local, name) {
			return false
		}
	case f.C == "Attribute" && f.Node("value").C == "Name" && f.Node("value").Str("id") == "type" && s.storesAttribute(f):
		name = f.Str("attr")
	default:
		return false
	}
	if len(args) < 2 || args[0].C == "Starred" || args[1].C == "Starred" {
		s.out.all = true
		return true
	}
	attr := ""
	if args[1].C == "Constant" && args[1].K == "str" {
		if attr = args[1].Value(); !s.values[attr] {
			return true
		}
	}
	s.store(x, args[0], attr, name == "delattr" || name == "__delattr__", recv)
	return true
}

// store records a store (a deletion: del) of attribute attr ("": a name that is not constant) on v.
func (s *storeScan) store(x *fn, v *Node, attr string, del bool, recv receiver) {
	if qn, exact := x.classNamed(v); qn != "" {
		at := classStore{qn: qn, exact: exact, takes: del || attr == ""}
		if !slices.Contains(s.out.on[attr], at) {
			s.out.on[attr] = append(s.out.on[attr], at)
		}
		return
	}
	switch {
	case v.C == "Name" && v.Str("id") == recv.name && recv.name != "":
		if recv.instance {
			return
		}
	case x.established(v):
		return
	}
	if attr == "" {
		s.out.all = true
		return
	}
	s.out.names[attr] = true
}

// established reports a value known to be no class of the unit: an object of a class, a module, a library's name, a function.
func (x *fn) established(v *Node) bool {
	if cls := x.classOf(v); cls != "" {
		c := x.u.classes[cls]
		return c == nil || !slices.Contains(c.libBases, "typing.Protocol") && !slices.Contains(c.libBases, "typing_extensions.Protocol")
	}
	if pkg, name := libraryClassOf(x.typeOf(v)); pkg != "" {
		return pkg != builtinsPkg || name != "type" && name != "object"
	}
	if v.C == "Name" && (x.isLocal(v.Str("id")) || x.captured(v.Str("id"))) {
		return false
	}
	switch x.u.dotted(x.m, x.local, v).kind {
	case kModule, kLibrary, kFunction:
		return true
	}
	return false
}

// storedUnseen reports that a read of attribute attr of class qn (exact: that class alone, else it or one deriving from
// it), whose value is the variable of class from, may give what a store put on a class without writing that variable:
//   - a store on something not established (classStores);
//   - a store on a class the lookup asks before from, or from itself where the store reaches no variable. One on a class
//     that inherits another value than qn's has written that other's variable (classValueWrite).
func (u *unit) storedUnseen(qn, attr string, from *class, exact bool) bool {
	st := u.classStoresOf()
	if st.all || st.names[attr] {
		return true
	}
	lin, _ := u.mro(qn)
	upTo := slices.Index(lin, from)
	for _, stores := range [][]classStore{st.on[attr], st.on[""]} {
		for _, s := range stores {
			c := u.classes[s.qn]
			at := slices.Index(lin, c)
			reaches := at >= 0 && (at <= upTo || !s.exact)
			if at < 0 && !exact {
				of, _ := u.mro(s.qn)
				reaches = slices.Contains(of, u.classes[qn])
			}
			if !reaches {
				continue
			}
			if into, _ := u.classValue(s.qn, attr); s.takes || into != from {
				return true
			}
		}
	}
	return false
}
