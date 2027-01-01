package memgraph

import (
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog/imports"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Whether a caller that the repository does not have can only be in another module, one that imports it. An exported function of a package
// that can be imported is called by whoever imports that. A library that does not know the repository calls it in these ways only:
//
//   - by a value of it that the library is handed (Escapes), by its name (a registration, reflection), or because a rule says so (a route, a
//     handler, a callback): then link or the reach record has a reason of its own, or an entry kind;
//   - a method through an interface of the library's, as fmt calls String. That asks for a value of the type in such an interface, or in one
//     that a library can fill too: the code has a conversion to it, of the type or of what holds one. And it asks for a signature that the
//     library can write: one that names a type of the repository it cannot. On a value that it finds inside another it calls a few methods
//     alone (imports.Walked).

// otherCallersSince is the first model version whose call layer gives an exported function the reason of a library that calls it too, where
// that has one: before, that it is exported hid the other. Where a main.go stands in the root the index says of no function that it is
// exported, so there any version will do.
const otherCallersSince = 276

// noteMethod notes what tells whether a library can call method m of type t, whose signature names these types.
func (r *ownReach) noteMethod(t, m string, names []string) {
	if r.signatures == nil {
		r.signatures = map[string][]string{}
	}
	r.signatures[t+"."+m] = append(r.signatures[t+"."+m], names...)
}

// boxed is a conversion: values of what is written with these types are put into the interface to.
type boxed struct {
	to    string // "" where it is none with a name: any
	types []string
	// printed: it is only printed or encoded, by a call that says which methods that runs (model.Prints)
	printed bool
}

// noteBoxed notes the values that body b puts into interfaces.
func (r *ownReach) noteBoxed(b *model.Body, key func(model.SymIx) (string, bool)) {
	named := func(t model.TypeIx) []string {
		names, _ := namedTypes(&b.Types, &b.TypeMembers, t, key)
		return names
	}
	printed := printedArguments(b)
	for i, k := range b.Ops.Kind {
		a := b.Ops.A[i]
		if k != model.OpConvert || model.ConvertKind(b.Ops.Sub[i]) != model.ConvertToInterface || int(a) >= len(b.Ops.Type) {
			continue
		}
		x := boxed{types: named(b.Ops.Type[a]), printed: printed[uint32(i)]}
		if t := b.Ops.Type[i]; t != model.NoType && int(t) < len(b.Types.Kind) && b.Types.Kind[t] == model.TypeNamed && b.Types.Sym[t] != model.NoSym {
			x.to, _ = key(b.Types.Sym[t])
		}
		if len(x.types) > 0 {
			r.boxes = append(r.boxes, x)
		}
	}
}

// inLibraries are the types of the repository of which a library may have a value in an interface of its own: those that are put into an
// interface which is not the repository's alone, or given to a library's generic code (handed), and what these hold (false).
func (o *ownInterfaces) inLibraries() (handed map[string]bool) {
	r := &o.reach
	in := map[string]bool{}
	var next []string
	put := func(types []string, handed bool) {
		for _, t := range types {
			if _, known := in[t]; !known {
				in[t], next = handed, append(next, t)
			}
			in[t] = in[t] || handed
		}
	}
	into := map[string][]string{} // what an interface of the repository's alone may hold
	for _, b := range r.boxes {
		switch {
		case b.to != "" && o.proven[b.to]:
			into[b.to] = append(into[b.to], b.types...)
		case o.declared[b.to] != nil:
			put(b.types, false) // a library does not know the interface, but may get what is in it as an any
		default:
			put(b.types, true)
		}
	}
	for _, g := range o.made {
		for t := range g.given {
			put([]string{t}, true)
		}
	}
	for len(next) > 0 {
		t := next[0]
		next = next[1:]
		put(r.holds[t], false)
		put(into[t], false)
	}
	return in
}

// writable reports whether a library that does not know the repository can write a method with that signature: it names no type of the
// repository, or only types that generic code of a library is given.
func (o *ownInterfaces) writable(names []string) bool {
	for _, n := range names {
		if !o.own[n] {
			continue
		}
		given := false
		for _, g := range o.made {
			given = given || g.given[n]
		}
		if !given {
			return false
		}
	}
	return true
}

// onlyOtherCallers reports whether function c, which another module can call, has all other callers in the repository. Where a main.go stands
// in the root the index states that all callers are known (importable), and only that the function is exported is to be added. Elsewhere it
// is asked whether a library may call the function too.
func (gr *Graph) onlyOtherCallers(c uint32) bool {
	if gr.onlyImporters(c) {
		return true
	}
	if !gr.Fn(c) || gr.ownIfaces.proven == nil {
		return false
	}
	if gr.importable(c) {
		_, name := gr.exportedAs(c)
		t, method := gr.ownRecv(c)
		_, held := gr.ownIfaces.shared[t]
		return !method || !held || !imports.Walked(name)
	}
	return gr.noLibraryCalls(c)
}

// noLibraryCalls reports whether function c, of which the index says that code outside may call it, is called by no library that does not
// know the repository.
func (gr *Graph) noLibraryCalls(c uint32) bool {
	nodes, o := &gr.cl.Nodes, &gr.ownIfaces
	if gr.g.Pointer.Model < otherCallersSince || o.unread || !gr.ownGo(gr.fns[c].fileNode) || nodes.Flags[c]&model.CallableOutside == 0 ||
		nodes.Reason[c] != model.ReasonOutsideCode {
		return false
	}
	if gr.routeHandlers[c] || gr.registeredFns[c] || len(gr.entryCallables()[nodes.Key[c]]) > 0 {
		return false
	}
	if gr.reachLost() != model.ReasonInvalid || gr.reach == nil || int(c) >= len(gr.reach.Escapes) || gr.reach.Escapes[c] != 0 {
		return false
	}
	other := false
	gr.Rev.Edges(c, graphaccess.FamLink, func(e uint32) {
		other = other || gr.Rev.Kind[e] == model.EdgeKCallback // a library calls it back
	})
	gr.callRows(&gr.Rev, c, WithTestCode, func(r uint32) {
		x := gr.Rev.To[r]
		other = other || !gr.Fn(x) && gr.openDispatch(x) && gr.ownInterface(x) == "" // through an interface that others have too
	})
	_, name := gr.exportedAs(c)
	if other || name == "" { // a function that is not exported is linked to by its symbol: whoever does that need not import it
		return false
	}
	t, method := gr.ownRecv(c)
	if !method {
		return true
	}
	names, noted := o.reach.signatures[t+"."+name]
	handed, held := o.shared[t]
	return noted && (!o.writable(names) || !held || !handed && !imports.Walked(name))
}

// ownRecv is the type that function c is a method of, without what a generic one is given.
func (gr *Graph) ownRecv(c uint32) (t string, method bool) {
	t, method = gr.recvType(c)
	t, _, _ = strings.Cut(t, "[")
	return t, method
}

// ofCallers reports whether break rule br is of who calls the function a node is in: its caller set is open, or whoever imports it calls it.
// One at a slot, the values that a store keeps, is of the questions that are stored for the whole program.
func ofCallers(br *BreakRule) bool {
	return br.Kind == breakOpenCallers && !br.Below && !slices.Equal(br.When.Kinds, []Kind{KindSlot}) && (br.When.OwnerOpen == Yes ||
		br.Reason == model.ReasonOutsideCode && slices.ContainsFunc(br.When.Attrs, func(a AttrPred) bool { return a.Attr.Name == "entryKind" }))
}

// otherModuleCalls states that another module may call the function that node n is in. All callers that the repository has are known, so the
// question goes by these: nothing is left out of its answer, which says on what it rests (ResBreak.Said).
func (r *run) otherModuleCalls(n uint32) {
	c := r.gr.Owner[n]
	r.brkKey("", ResBreak{At: c, Kind: breakOpenCallers, Reason: model.ReasonOutsideCode, Far: c, NoneStored: true, Said: true,
		Detail: "whoever imports its package may call it too"})
}

// othersToo reports whether the function that node n is in has callers in the repository, and more only in other modules. Of one that has none
// here nothing can be decided by its callers. What is stored for a whole program has no place for such a condition: there it stays open.
func (r *run) othersToo(n uint32) bool {
	c := r.gr.Owner[n]
	return c != model.NoIndex && !r.wholeTabulation() && !r.relationTabulation() && r.gr.onlyOtherCallers(c) && r.gr.called(c)
}

// importable reports whether the function that node n is in is one that another module can call though the index takes its caller set for
// closed: it is exported by a package that can be imported, of a module with a main.go in its root.
func (r *run) importable(n uint32) bool {
	c := r.gr.Owner[n]
	return c != model.NoIndex && !r.wholeTabulation() && !r.relationTabulation() && r.gr.importable(c)
}

func (gr *Graph) importable(c uint32) bool {
	if !gr.Fn(c) || gr.cl.Nodes.Flags[c]&(model.CallableOutside|model.CallableTestFile) != 0 || !gr.ownGo(gr.fns[c].fileNode) || gr.callerSetOpen(c) {
		return false
	}
	pkg, name := gr.exportedAs(c)
	return name != "" && gr.ownIfaces.packages[pkg] && gr.ownIfaces.reach.importable(pkg)
}

// exportedAs are the package of function c and its name there, "" where it is not exported: a method of an unexported type is, for whoever has
// a value of it calls it.
func (gr *Graph) exportedAs(c uint32) (pkg, name string) {
	key := gr.keys[c]
	name = key[strings.LastIndexByte(key, '.')+1:]
	if !goExported(name) {
		return "", ""
	}
	pkg = packageOf(key)
	if t, method := gr.ownRecv(c); method {
		pkg = packageOf(t)
	}
	return pkg, name
}

// called reports whether code of the repository that is no test calls function c.
func (gr *Graph) called(c uint32) bool {
	found := false
	gr.callRows(&gr.Rev, c, ProductionCode, func(uint32) { found = true })
	return found
}
