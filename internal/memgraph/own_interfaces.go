package memgraph

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// A call through an interface of the repository runs a method of one of its implementations. Which these are is known for the code that is
// held; that code outside has none is known where two things hold (ownInterface, closedWorld):
//
//  1. No library that does not know the repository can implement it. In Go a type implements an interface by having its methods, and such a
//     library declares no method whose signature names a type of the repository. One method that does is enough. A generic type of a
//     library is the exception: made with types of the repository (cache.Of[*store.User]) its methods name them. Its methods name no
//     others, so an interface that names a type which no such generic type is given is safe from it.
//  2. No module that does know it, for it imports one of its packages, can bring a type in (own_reach.go).
//
// With both, the dispatch is closed. With the first alone, only a type of a module that imports this one can be missing, and the gap says so
// (query.Break.OtherModules). A main.go in the root of a module does not count: its other packages can be imported. Neither holds where
// code of the repository is not read: what it declares is not known.
//
// An interface whose methods name only basic types and those of libraries (Run(addr ...string) error) stays open: a library's type may fit.

// goInterface is what an interface declared in Go names in its methods.
type goInterface struct {
	methods []string // its own methods
	names   []string // the types they name, by key
	embeds  []string // the interfaces it embeds
	// embedded are these alone, without the types that a generic one among them is given
	embedded []string
}

// ownInterfaces is what the repository's Go code declares of its interfaces, gathered while the declarations are read.
type ownInterfaces struct {
	declared map[string]*goInterface // by type key
	own      map[string]bool         // the types the repository declares, but for aliases
	packages map[string]bool         // the repository's, by import path: the methods of their generic types are declared in code that is held
	reach    ownReach                // what leads to an interface from outside (own_reach.go)
	unread   bool                    // some of it is not read
	// turnsUnstated: a file outside tests does not say which interfaces' values it makes another's (behind_library.go)
	turnsUnstated bool
	made          []madeGeneric
	proven        map[string]bool // ownInterface by type key
	shared        map[string]bool // inLibraries: whether a library is handed a value of the type itself
}

// noteUndeclared notes a file, by its row, of which no declaration is published: it declares nothing, or it is not read.
func (gr *Graph) noteUndeclared(ctx context.Context, r int) error {
	t := &gr.g.Manifest.Files
	if !gr.ownGoFile(r) {
		return nil
	}
	if t.Unit[r] == model.NoIndex {
		return nil // of no build: what it declares is in no program
	}
	row := store.FileRow{Path: t.Strings.At(t.Path[r]), Unit: t.Unit[r], Part: t.Part[r], Key: t.File[r]}
	if _, held, err := gr.g.FragmentBytes(ctx, row); err != nil {
		return fmt.Errorf("memgraph: the declarations of %s: %w", row.Path, err)
	} else if !held {
		gr.ownIfaces.unread = true
		return nil
	}
	f, err := gr.g.Fragment(ctx, row)
	if err != nil {
		return fmt.Errorf("memgraph: the declarations of %s: %w", row.Path, err)
	}
	gr.ownIfaces.unread = gr.ownIfaces.unread || skipsDeclarations(f)
	return nil
}

// skipsDeclarations reports whether the parser did not understand a part of f outside every function.
func skipsDeclarations(f *model.FileFragment) bool {
	o := &f.Opaques
	for i := range o.Kind {
		if o.Op[i] == model.NoOp && o.Reason[i] == model.ReasonParseRecovery {
			return true
		}
	}
	return false
}

// madeGeneric is a generic type as the program makes it.
type madeGeneric struct {
	of    string          // the generic type
	given map[string]bool // the named types it is given
	any   bool            // it is given a type parameter of the repository's own generic code: any type that code is given (ofParameters)
}

// genericMethods are the methods of the generic types of Go's standard library that have some: an interface with another method is
// implemented by none of them, whatever they are given.
var genericMethods = map[string][]string{
	"sync/atomic.Pointer": {"Load", "Store", "Swap", "CompareAndSwap"},
	"unique.Handle":       {"Value"},
	"weak.Pointer":        {"Value"},
	"unique.Make":         {}, // a function that makes the type above
	"weak.Make":           {},
	"iter.Seq":            {},
	"iter.Seq2":           {},
}

// functionsOnly are the packages of Go's standard library whose generic declarations are functions, and types without methods: what they
// are given is in no method of theirs. A generic of any other library counts as a type that may have them.
var functionsOnly = map[string]bool{"cmp": true, "maps": true, "math/rand/v2": true, "runtime": true, "slices": true, "sync": true}

// noteInterfaces notes the interfaces and types of the Go file f, a file of the repository's own code, of package pkg.
func (o *ownInterfaces) noteInterfaces(pkg string, f *model.FileFragment) {
	if o.declared == nil {
		o.declared, o.own, o.packages = map[string]*goInterface{}, map[string]bool{}, map[string]bool{}
	}
	o.packages[pkg] = true
	o.unread = o.unread || skipsDeclarations(f)
	o.turnsUnstated = o.turnsUnstated || f.Header.Class != model.CodeClassTest && f.Header.Semantics&model.UnitTurnsStated == 0
	d := &f.Decls
	key := func(x int) string {
		name := f.Strings.At(d.Name[x])
		if r := d.Recv[x]; r != model.NoStr && f.Strings.At(r) != "" {
			name = f.Strings.At(r) + "." + name
		}
		return pkg + "." + name
	}
	for x, k := range d.Kind {
		if k != model.DeclTypeDecl || d.Name[x] == model.NoStr {
			continue
		}
		if kind := model.TypeDeclKind(d.Sub[x]); kind != model.TypeDeclAlias {
			o.own[key(x)] = true
		} else {
			continue
		}
		t := d.Type[x]
		if t == model.NoType || int(t) >= len(f.Types.Kind) || f.Types.Kind[t] != model.TypeInterface {
			continue
		}
		i := &goInterface{}
		for m := f.Types.Members[t].Off; m < f.Types.Members[t].Off+f.Types.Members[t].N; m++ {
			names, _ := namedTypes(&f.Types, &f.TypeMembers, f.TypeMembers.Type[m], func(s model.SymIx) (string, bool) { return fragSymKey(f, s) })
			if f.TypeMembers.Kind[m] == model.MemberEmbedded {
				i.embeds = append(i.embeds, names...)
				if e := f.TypeMembers.Type[m]; e != model.NoType && int(e) < len(f.Types.Kind) && f.Types.Sym[e] != model.NoSym {
					if name, ok := fragSymKey(f, f.Types.Sym[e]); ok {
						i.embedded = append(i.embedded, name)
					}
				}
			} else if f.TypeMembers.Kind[m] == model.MemberMethod {
				i.names, i.methods = append(i.names, names...), append(i.methods, f.Strings.At(f.TypeMembers.Name[m]))
			}
		}
		o.declared[key(x)] = i
	}
	o.reach.note(pkg, f, key)
	o.noteGiven(&f.Types, &f.TypeMembers, func(s model.SymIx) (string, bool) { return fragSymKey(f, s) })
}

// noteGiven notes what the generic types among ty are given.
func (o *ownInterfaces) noteGiven(ty *model.Types, ms *model.TypeMembers, key func(model.SymIx) (string, bool)) {
	for t, k := range ty.Kind {
		if k != model.TypeInstance {
			continue
		}
		of, ok := key(ty.Sym[t])
		if !ok {
			continue
		}
		g := madeGeneric{of: of, given: map[string]bool{}}
		for m := ty.Members[t].Off; m < ty.Members[t].Off+ty.Members[t].N; m++ {
			names, param := namedTypes(ty, ms, ms.Type[m], key)
			g.any = g.any || param
			for _, n := range names {
				g.given[n] = true
			}
		}
		if (g.any || len(g.given) > 0) && !slices.ContainsFunc(o.made, func(h madeGeneric) bool { return h.of == g.of && h.any == g.any && maps.Equal(h.given, g.given) }) {
			o.made = append(o.made, g)
		}
	}
}

// namedTypes are the keys of the named types that type t is written with, through pointers, collections, functions and type arguments. param:
// one of them is a type parameter.
func namedTypes(ty *model.Types, ms *model.TypeMembers, t model.TypeIx, key func(model.SymIx) (string, bool)) (out []string, param bool) {
	seen := map[model.TypeIx]bool{}
	next := []model.TypeIx{t}
	for len(next) > 0 {
		t := next[len(next)-1]
		next = next[:len(next)-1]
		if t == model.NoType || int(t) >= len(ty.Kind) || seen[t] {
			continue
		}
		seen[t] = true
		param = param || ty.Kind[t] == model.TypeParam
		if k := ty.Kind[t]; (k == model.TypeNamed || k == model.TypeInstance) && ty.Sym[t] != model.NoSym {
			if n, ok := key(ty.Sym[t]); ok {
				out = append(out, n)
			}
		}
		next = append(next, ty.Elem[t], ty.Key[t])
		for m := ty.Members[t].Off; m < ty.Members[t].Off+ty.Members[t].N && int(m) < len(ms.Type); m++ {
			next = append(next, ms.Type[m])
		}
	}
	return out, param
}

// holdOwnInterfaces settles which interfaces are the repository's alone, and closes the dispatch of those where no module outside imports
// it: their nodes and the rows to them, which link leaves open. It runs when the absences and every row are held.
func (gr *Graph) holdOwnInterfaces() {
	o := &gr.ownIfaces
	if o.packages == nil {
		return // no Go code of its own
	}
	for _, f := range gr.fns {
		if f == nil || f.absent {
			o.unread = o.unread || f != nil && gr.ownGo(f.fileNode)
			continue
		}
		if gr.ownGo(f.fileNode) {
			key := func(s model.SymIx) (string, bool) { return symKey(f.b, s) }
			o.noteGiven(&f.b.Types, &f.b.TypeMembers, key)
			o.reach.noteAsserted(f.b, key)
			o.reach.noteBoxed(f.b, key)
		}
	}
	o.ofParameters()
	o.made = slices.DeleteFunc(o.made, func(g madeGeneric) bool {
		pkg := packageOf(g.of)
		return o.packages[pkg] || functionsOnly[pkg]
	})
	for _, a := range gr.absentUnits {
		o.unread = o.unread || gr.hidesOwnGo(a)
	}
	o.proven = map[string]bool{}
	for k := range o.declared {
		o.proven[k] = !o.unread && o.isOwn(k)
	}
	o.shared = o.inLibraries()
	closes := o.closed()
	nodes := &gr.cl.Nodes
	closed := map[uint32]bool{}
	for x, k := range nodes.Kind {
		if k == model.LinkUnitDispatch && nodes.Compl[x] == model.CompletenessOpen && nodes.Reason[x] == model.ReasonOutsideCode && gr.ownInterface(uint32(x)) != "" && closes[gr.ownInterface(uint32(x))] {
			closed[uint32(x)] = true
		}
	}
	if len(closed) == 0 {
		return
	}
	nodes.Compl, nodes.Reason = slices.Clone(nodes.Compl), slices.Clone(nodes.Reason) // the generation's own are not written
	for x := range closed {
		nodes.Compl[x], nodes.Reason[x] = model.CompletenessClosedSet, model.ReasonInvalid
	}
	gr.closedHere = closed
	for n := range gr.Kinds {
		for _, a := range []struct {
			adj  *Adj
			node bool // the dispatch node is at this end
		}{{&gr.Fwd, false}, {&gr.Rev, true}} {
			if a.node != closed[uint32(n)] {
				continue
			}
			a.adj.Edges(uint32(n), graphaccess.FamLink, func(e uint32) {
				if callKinds[a.adj.Kind[e]] && (a.node || closed[a.adj.To[e]]) && a.adj.Reason[e] == model.ReasonOutsideCode {
					a.adj.Compl[e], a.adj.Reason[e] = model.CompletenessExact, model.ReasonInvalid
				}
			})
		}
	}
}

// ofParameters gives each generic type that is given a type parameter all types that the repository gives to generic code of its own: the
// parameter is one of that code, a library does not know that code, and what a module that imports it gives is a case of the answer's own.
func (o *ownInterfaces) ofParameters() {
	all := map[string]bool{}
	for _, g := range o.made {
		if o.packages[packageOf(g.of)] {
			maps.Copy(all, g.given)
		}
	}
	for _, g := range o.made {
		if g.any {
			maps.Copy(g.given, all)
		}
	}
}

func packageOf(key string) string { return key[:max(strings.LastIndexByte(key, '.'), 0)] }

// ownGo reports whether file node n is Go code of the repository's own: of no library and no copy of one.
func (gr *Graph) ownGo(n uint32) bool {
	if n < gr.fileBase || n-gr.fileBase >= uint32(len(gr.g.Manifest.Files.Path)) {
		return false
	}
	return gr.ownGoFile(int(n - gr.fileBase))
}

// ownIn reports whether n is a file of the repository's own code in one of these languages.
func (gr *Graph) ownIn(n uint32, languages []string) bool {
	if n < gr.fileBase || n-gr.fileBase >= uint32(len(gr.g.Manifest.Files.Path)) {
		return false
	}
	r := n - gr.fileBase
	t := &gr.g.Manifest.Files
	if u, o := t.Unit[r], gr.g.Manifest.Units.Origin; u != model.NoIndex && int(u) < len(o) && o[u] == model.CodeOriginLibrary {
		return false
	}
	return t.Class[r] != model.CodeClassVendored && slices.ContainsFunc(languages, func(l string) bool { return gr.languageIs(t.Lang[r], l) })
}

func (gr *Graph) ownGoFile(r int) bool {
	t := &gr.g.Manifest.Files
	if u, o := t.Unit[r], gr.g.Manifest.Units.Origin; u != model.NoIndex && int(u) < len(o) && o[u] == model.CodeOriginLibrary {
		return false
	}
	return t.Class[r] != model.CodeClassVendored && gr.languageIs(t.Lang[r], "Go")
}

// languageIs reports whether l is the language of that name, by the generation's own table: langNames is held later.
func (gr *Graph) languageIs(l model.LanguageID, name string) bool {
	t := &gr.g.Manifest.Languages
	for i, id := range t.ID {
		if model.LanguageID(id) == l {
			return gr.g.Manifest.Strings.At(t.Name[i]) == name
		}
	}
	return false
}

// hidesOwnGo reports whether absence a leaves out Go code of the repository's own.
func (gr *Graph) hidesOwnGo(a unitAbsence) bool {
	switch gr.Kinds[a.node] {
	case KindFile:
		return gr.ownGo(a.node)
	case KindUnit:
		t, u := &gr.g.Manifest.Files, a.node-gr.unitBase
		for r := range t.Path {
			if t.Unit[r] == u && gr.ownGoFile(r) {
				return true
			}
		}
		return false
	default: // the generation's own absence names no code: it may be of any
		return true
	}
}

// asks are what the interface of key k asks of a type, with what the interfaces of the repository that it embeds do: the types of the
// repository that its methods name, and the names of its methods. A library's interface that it embeds names none of these types.
func (o *ownInterfaces) asks(k string) (names, methods map[string]bool) {
	names, methods = map[string]bool{}, map[string]bool{}
	seen := map[string]bool{}
	for next := []string{k}; len(next) > 0; next = next[1:] {
		i := o.declared[next[0]]
		if i == nil || seen[next[0]] {
			continue
		}
		seen[next[0]] = true
		for _, n := range i.names {
			if o.own[n] {
				names[n] = true
			}
		}
		for _, m := range i.methods {
			methods[m] = true
		}
		next = append(next, i.embeds...)
	}
	return names, methods
}

// isOwn reports whether no library that does not import the repository can implement the interface of key k.
func (o *ownInterfaces) isOwn(k string) bool {
	names, methods := o.asks(k)
	return len(names) > 0 && !slices.ContainsFunc(o.made, func(g madeGeneric) bool { return g.mayImplement(names, methods) })
}

// mayImplement reports whether the generic type may have methods that name the types names, among them methods.
func (g madeGeneric) mayImplement(names, methods map[string]bool) bool {
	if has, ok := genericMethods[g.of]; ok {
		for m := range methods {
			if !slices.Contains(has, m) {
				return false
			}
		}
	}
	for n := range names {
		if !g.given[n] {
			return false
		}
	}
	return true
}

// ownInterface is the interface of the repository that dispatch node x is of, where no library can implement it; else "".
func (gr *Graph) ownInterface(x uint32) string {
	if gr.Kinds[x] != KindCallable || gr.Fn(x) || gr.cl.Nodes.Kind[x] != model.LinkUnitDispatch {
		return ""
	}
	t, ok := gr.recvType(x)
	if !ok {
		return ""
	}
	if k, _, generic := strings.Cut(t, "["); generic {
		t = k
	}
	if !gr.ownIfaces.proven[t] {
		return ""
	}
	return t
}

// otherModules are the interfaces at which alone break b leaves open what runs, where only a type of a module that imports this one can be
// missing: nil where anything else can.
func (gr *Graph) otherModules(b ResBreak) (out []string) {
	if b.Kind == breakOpenCallers {
		if b.Reason == model.ReasonOutsideCode && gr.Kinds[b.At] == KindCallable && gr.onlyOtherCallers(b.At) {
			return []string{gr.keys[b.At]}
		}
		return nil
	}
	if b.Reason != model.ReasonOutsideCode && b.Reason != model.ReasonOpenDispatch || b.Kind != "open_dispatch" && b.Kind != "no_rule" {
		return nil
	}
	if gr.Kinds[b.At] == KindCallable {
		if k := gr.onlyModulesAdd(b.At); k != "" {
			return []string{k}
		}
		return nil
	}
	if gr.Kinds[b.At] != KindValue {
		return nil
	}
	at := b.At
	if gr.Op[at] == model.OpExtract { // one of a call's results
		gr.Rev.Edges(at, graphaccess.FamOperand, func(e uint32) {
			if gr.Rev.Slot[e] == 0 {
				at = gr.Rev.To[e]
			}
		})
	}
	if gr.Flags[at]&(FlagIndirect|FlagAbsentCandidate|FlagAbsent) != 0 || gr.directFallback(at) {
		return nil
	}
	bodiless := gr.Flags[at]&FlagBodilessCandidate != 0
	if bodiless && (b.Reason != model.ReasonOpenDispatch || gr.lacksCandidate(at)) {
		return nil // one of the types that come here has a method that is not held, and it may run what is not listed
	}
	other := false
	gr.Fwd.Edges(at, graphaccess.FamLink, func(e uint32) {
		x := gr.Fwd.To[e]
		if !callKinds[gr.Fwd.Kind[e]] || gr.Fwd.Aux[e]&model.AuxCreation != 0 {
			return
		}
		if gr.Kinds[x] != KindCallable { // a function that is declared and nowhere defined
			other = true
			return
		}
		// a closed one is where the call is open for a method without a body, which adds nothing to what is closed
		if gr.Fwd.Compl[e] != model.CompletenessOpen && !gr.openDispatch(x) && (!bodiless || gr.Fn(x)) {
			return
		}
		if k := gr.onlyModulesAdd(x); k == "" || bodiless && gr.candFromElsewhere[x] {
			other = true
		} else if !slices.Contains(out, k) {
			out = append(out, k)
		}
	})
	if other {
		return nil
	}
	slices.Sort(out)
	return out
}

// lacksCandidate reports whether what dispatch call n runs is held as that of the types its receiver can be, and an implementation that the
// repository has is not among it: a receiver with a method that is not held may run that one.
func (gr *Graph) lacksCandidate(n uint32) bool {
	lacks := false
	gr.Fwd.Edges(n, graphaccess.FamNarrow, func(uint32) { lacks = true })
	i, ok := gr.flow.site[n]
	if !ok || gr.flow.rec.SiteWhy[i] != model.ReasonInvalid {
		return lacks // all implementations are listed
	}
	code := ProductionCode
	if gr.testCode(n) {
		code = WithTestCode
	}
	rec := gr.flow.rec
	sp := rec.SiteCallees[i]
	listed := slices.DeleteFunc(slices.Clone(rec.Callee[sp.Off:sp.Off+sp.N]), func(t uint32) bool { return !gr.candidateRunsAt(n, t, code) })
	if len(listed) == 0 {
		return lacks // no object that comes here is known, and all implementations are listed (created_callee.go)
	}
	gr.Fwd.Edges(n, graphaccess.FamLink, func(e uint32) {
		if x := gr.Fwd.To[e]; callKinds[gr.Fwd.Kind[e]] && gr.dispatchNode(x) {
			gr.callRows(&gr.Fwd, x, code, func(r uint32) { lacks = lacks || !slices.Contains(listed, gr.Fwd.To[r]) })
		}
	})
	return lacks
}
