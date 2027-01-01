package memgraph

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A call of a library interface's method that the catalogue has a rule of is linked as a call of the library (link.ruledLibraryMethod). The rule
// says what the library's own implementation does. The program may have put a type of its own behind the interface, one that wraps the library's and
// has the method itself, and then that may be what runs. Where this can be, its method is named beside the library's, for which the rule holds.
//
// What stands behind an interface is read of every turn of a value into an interface in the program's code outside tests, which Go's front end
// writes out wherever the language makes one:
//
//   - a value of a type of the program: that type;
//   - a value of another interface, turned into this one or asserted to be it: whatever stands behind that one, and so on;
//   - of these, one of which nothing is known to stand behind it: a value that came from where no turn is seen, a library or code that imports the
//     program. What it is may have any method.
//
// A turn in code that is not held is not seen (holdOwnInterfaces knows of it: unread). A library that is handed a type of the program as one interface
// may give it back as another, which no turn says: there the list stays open (handed).
//
// The program's methods are candidates of the library's (nameBehind), and the list is complete where nothing else may stand there.

// A file translated before the turns of one interface into another were kept (model.UnitTurnsStated) has only those of a library's into the program's.
// With such a file, where a type of the program with the method stands behind an interface of the program that has the method too, or nothing is known
// to stand behind such an interface, its values may go into the library's unseen: the list is open, and the gap says why. An index made anew may hold
// such files: what is unchanged is taken over.

// anyInterface stands for every interface without a name.
const anyInterface = ""

// turns is what the program's code puts into each interface, by key.
type turns struct {
	types map[string]map[string]uint32 // the program's types, each with the operation that first turns one into it
	given map[string]map[string]uint32 // of these, those that are turned into it for more than printing (handed.go)
	from  map[string]map[string]bool   // the other interfaces whose values go into it
	// library types that are interfaces as far as the program's code tells: a value of one may be nil, and the program makes none itself
	nilable, built map[string]bool
	templates      bool                  // the program executes a template, whose text names methods of what it is given
	declares       func(key string) bool // the program's own interfaces
}

func (b *turns) putFrom(to, what string) {
	if b.from[to] == nil {
		b.from[to] = map[string]bool{}
	}
	b.from[to][what] = true
}

func putType(into map[string]map[string]uint32, to, what string, at uint32) {
	if into[to] == nil {
		into[to] = map[string]uint32{}
	}
	if _, known := into[to][what]; !known {
		into[to][what] = at
	}
}

// note notes the turns into an interface that function f makes. own reports the program's own types.
func (h *turns) note(f *fnInfo, own func(key string) bool) {
	b := f.b
	ty := &b.Types
	kind := func(t model.TypeIx) model.TypeKind {
		if t == model.NoType || int(t) >= len(ty.Kind) {
			return model.TypeInvalid
		}
		return ty.Kind[t]
	}
	named := func(t model.TypeIx) string {
		if k := kind(t); (k == model.TypeNamed || k == model.TypeInstance) && ty.Sym[t] != model.NoSym {
			name, _ := symKey(b, ty.Sym[t])
			return name
		}
		return ""
	}
	for t, k := range ty.Kind {
		if k == model.TypeNamed && ty.Flags[t]&(model.TypeNoNil|model.TypeExact) == 0 && ty.Elem[t] == model.NoType {
			h.nilable[named(model.TypeIx(t))] = true
		}
	}
	printed := printedArguments(b)
	h.templates = h.templates || executesTemplate(b)
	for i, k := range b.Ops.Kind {
		if k == model.OpConstructCollection || k == model.OpClosure || k == model.OpConvert && model.ConvertKind(b.Ops.Sub[i]) == model.ConvertValue {
			h.built[named(b.Ops.Type[i])] = true
		}
		a := b.Ops.A[i]
		if int(a) >= len(b.Ops.Type) {
			continue
		}
		var to model.TypeIx
		switch {
		case k == model.OpConvert && model.ConvertKind(b.Ops.Sub[i]) == model.ConvertToInterface:
			to = b.Ops.Type[i]
		case k == model.OpTypeAssert:
			to = model.TypeIx(b.Ops.B[i])
		default:
			continue
		}
		into, src := named(to), b.Ops.Type[a]
		if into == "" && kind(to) != model.TypeInterface || into != "" && ty.Flags[to]&model.TypeNoNil != 0 {
			continue // asserted to be a type that is no interface: a pointer, a struct, a number
		}
		pointer := kind(src) == model.TypePointer
		if pointer {
			src = ty.Elem[src]
		}
		if k == model.OpConvert && named(src) != "" && !h.declares(into) {
			h.built[named(src)] = true // what is boxed is no interface, but for a library's that goes into one of the program
		}
		switch name := named(src); {
		case pointer && !own(name):
			// a pointer to an interface is no value of it, and a library's type is none of the program
		case kind(src) == model.TypeInterface:
			h.putFrom(into, anyInterface)
		case name == "" || name == into:
		case own(name):
			putType(h.types, into, name, f.value(uint32(i)))
			if !printed[uint32(i)] {
				putType(h.given, into, name, f.value(uint32(i)))
			}
		default:
			h.putFrom(into, name) // an interface of the program or of a library, or a library's type, behind which nothing is put
		}
	}
	for i, from := range b.InterfaceTurns.From {
		to := b.InterfaceTurns.To[i]
		if src, into := named(from), named(to); src == "" || src != into {
			h.putFrom(into, src)
		}
	}
}

// standing is what may stand behind the interface of key k: the program's types, each with the operation that turns it into an interface on the
// way there, and the interfaces of which it is not known.
func (h *turns) standing(k string, isInterface func(key string) bool) (types map[string]uint32, unknown []string) {
	types = map[string]uint32{}
	seen := map[string]bool{k: true}
	for next := []string{k}; len(next) > 0; next = next[1:] {
		at := next[0]
		for t, op := range h.types[at] {
			if _, known := types[t]; !known {
				types[t] = op
			}
		}
		if at != k && len(h.types[at])+len(h.from[at]) == 0 && isInterface(at) {
			unknown = append(unknown, at)
		}
		for _, j := range slices.Sorted(maps.Keys(h.from[at])) {
			if !seen[j] {
				seen[j], next = true, append(next, j)
			}
		}
	}
	slices.Sort(unknown)
	return types, unknown
}

// behindMethod is what may run in place of the library's method that a call names.
type behindMethod struct {
	iface string       // its key; shown by name
	own   []behindType // the program's, by type
	// not known: interfaces whose values nobody tells, and what an older file does not say (unseenTurns)
	unknown, mayTypes, mayUnknown []string
	// handed are the program's types with the method that no turn puts there and a library is handed values of that it may give back as the
	// interface (given_back.go)
	handed []string
	named  bool // own are candidate rows of the method's node
}

// behindType is a type of the program that stands behind a library's interface.
type behindType struct {
	typ    string
	method uint32 // its method
	turned uint32 // the operation that turns a value of it into an interface on the way there
}

// noteBehind settles what may run in place of each library interface's method, as far as the turns in the program's code tell.
func (gr *Graph) noteBehind() {
	o := &gr.ownIfaces
	if o.packages == nil {
		return // no Go code of its own
	}
	h := &turns{types: map[string]map[string]uint32{}, given: map[string]map[string]uint32{}, from: map[string]map[string]bool{}, nilable: map[string]bool{}, built: map[string]bool{},
		declares: func(key string) bool { return o.declared[key] != nil }}
	own := func(key string) bool { return o.own[key] && o.declared[key] == nil }
	methods := map[string]uint32{} // "type.Method" of the program → its node
	for n, f := range gr.fns {
		if f == nil || !gr.ownGo(f.fileNode) || gr.testCode(uint32(n)) {
			continue
		}
		if t, ok := gr.recvType(uint32(n)); ok {
			t, _, _ = strings.Cut(t, "[")
			if name := gr.keys[uint32(n)]; strings.HasPrefix(name, t+".") {
				methods[name] = uint32(n)
			}
		}
		if !f.absent {
			h.note(f, own)
		}
	}
	asked := map[string]map[string]bool{} // per library interface its methods that the program calls
	for n := range gr.cl.Nodes.Unit {
		if x := uint32(n); !gr.Fn(x) {
			if k, ok := gr.recvType(x); ok {
				if asked[k] == nil {
					asked[k] = map[string]bool{}
				}
				asked[k][methodName(gr.keys[x])] = true
			}
		}
	}
	unseen := func(string, string, []string) ([]string, []string) { return nil, nil }
	if o.turnsUnstated {
		unseen = o.unseenTurns(h, methods, asked)
	}
	isInterface := func(key string) bool { return o.declared[key] != nil || len(h.types[key])+len(h.from[key]) > 0 }
	named := map[string]bool{} // the names of the program's methods
	for m := range methods {
		named[methodName(m)] = true
	}
	type stands struct {
		types   map[string]uint32
		unknown []string
	}
	of := map[string]stands{}
	gr.behind, gr.turns, gr.turnMethods, gr.turnsAsked = map[uint32]*behindMethod{}, h, methods, asked
	for n := range gr.cl.Nodes.Unit {
		x := uint32(n)
		if gr.Fn(x) || gr.cl.Nodes.Kind[x] == model.LinkUnitDispatch {
			continue
		}
		k, ok := gr.recvType(x)
		if !ok || o.packages[packageOf(k)] || gr.declaredOther(k) || len(h.types[k])+len(h.from[k]) == 0 && !(h.nilable[k] && !h.built[k] && (o.turnsUnstated || named[methodName(gr.keys[x])])) {
			continue // nothing is put there, and no method of the program is called so that a library may have put there
		}
		s, ok := of[k]
		if !ok {
			s.types, s.unknown = h.standing(k, isInterface)
			of[k] = s
		}
		b := &behindMethod{iface: k, unknown: s.unknown}
		name := methodName(gr.keys[x])
		var has []string
		for _, t := range slices.Sorted(maps.Keys(s.types)) {
			if m, ok := methods[t+"."+name]; ok {
				b.own, has = append(b.own, behindType{typ: t, method: m, turned: s.types[t]}), append(has, t)
			}
		}
		b.mayTypes, b.mayUnknown = unseen(k, name, has)
		gr.behind[x] = b
	}
}

// declaredOther reports whether the type of key k is declared as no interface, where the library's declarations are held.
func (gr *Graph) declaredOther(k string) bool {
	t, ok := gr.typeByKey[k]
	return ok && t != noType && (gr.typeKinds[t] == model.TypeDeclStruct || gr.typeKinds[t] == model.TypeDeclDefined)
}

// methodName is the last part of a method's key.
func methodName(key string) string { return key[strings.LastIndexByte(key, '.')+1:] }

// nameBehind makes the program's methods candidates of the library's they may run in place of, as an interface's implementers are of its dispatch
// node, and callees of the functions whose calls print a value that has them (printed.go): every reader of the call layer goes on to them. recorded is
// how many call rows the stored reach record decides (0: it decides none, or there is none yet): one made before they were named decides none of them,
// and is read as it was made.
func (gr *Graph) nameBehind(recorded int) {
	more := map[uint32][]moreCall{}
	for x, b := range gr.behind {
		for _, t := range b.own {
			more[x] = append(more[x], moreCall{t.method, model.EdgeKInterface})
		}
	}
	for _, v := range slices.Sorted(maps.Keys(gr.printed)) {
		for _, m := range gr.printed[v].own {
			if c := (moreCall{m, model.EdgeKCallback}); !slices.Contains(more[gr.Owner[v]], c) {
				more[gr.Owner[v]] = append(more[gr.Owner[v]], c)
			}
		}
	}
	e, added := &gr.cl.Fwd, 0
	for _, cs := range more {
		added += len(cs)
	}
	if added == 0 || recorded != 0 && recorded == len(e.To) {
		return
	}
	n, size := len(gr.cl.Nodes.Unit), len(e.To)+added
	out := model.CallLayerEdges{Off: make([]uint32, 0, n+1), To: make([]uint32, 0, size), Kind: make([]model.EdgeKind, 0, size), Aux: make([]uint32, 0, size),
		Sites: make([]uint32, 0, size), Compl: make([]model.Completeness, 0, size)}
	for c := range n {
		lo, hi := e.Off[c], e.Off[c+1]
		out.Off = append(out.Off, uint32(len(out.To)))
		out.To, out.Kind, out.Aux = append(out.To, e.To[lo:hi]...), append(out.Kind, e.Kind[lo:hi]...), append(out.Aux, e.Aux[lo:hi]...)
		out.Sites, out.Compl = append(out.Sites, e.Sites[lo:hi]...), append(out.Compl, e.Compl[lo:hi]...)
		for _, m := range more[uint32(c)] {
			out.To, out.Kind, out.Aux = append(out.To, m.to), append(out.Kind, m.kind), append(out.Aux, 0)
			out.Sites, out.Compl = append(out.Sites, 0), append(out.Compl, model.CompletenessClosedSet)
		}
		if b := gr.behind[uint32(c)]; b != nil && len(b.own) > 0 {
			b.named = true
			for _, t := range b.own {
				gr.candUntyped[[2]uint32{uint32(c), t.method}] = true // which object it is for is not asked
			}
		}
	}
	out.Off = append(out.Off, uint32(len(out.To)))
	cl := *gr.cl // the generation's own is not written
	cl.Fwd = out
	gr.cl = &cl
}

// moreCall is a call row that link does not write.
type moreCall struct {
	to   uint32
	kind model.EdgeKind
}

// openRuledInterfaces opens the rows to the methods of library interfaces in place of which something may run that is not named. It runs after
// holdOwnInterfaces, which settles what libraries have values of, when every row is held.
func (gr *Graph) openRuledInterfaces(ctx context.Context) error {
	o, h := &gr.ownIfaces, gr.turns
	open := map[uint32]string{} // the library's method → what the gap says
	nodes := &gr.cl.Nodes
	compl, reason := slices.Clone(nodes.Compl), slices.Clone(nodes.Reason)
	var given *givenBack
	for x, b := range gr.behind {
		name := methodName(gr.keys[x])
		var may []string
		for t := range o.shared {
			if m, ok := gr.turnMethods[t+"."+name]; ok && !slices.ContainsFunc(b.own, func(of behindType) bool { return of.typ == t }) &&
				!slices.Contains(b.mayTypes, t) && gr.mayImplement(t, b.iface) && gr.fitsCallsOf(x, m) {
				may = append(may, t)
			}
		}
		if len(may) > 0 && given == nil {
			var err error
			if given, err = gr.givenBackOf(ctx, h); err != nil {
				return err
			}
		}
		for _, t := range may {
			if given.may(t, b.iface) {
				b.handed = append(b.handed, t)
			}
		}
		slices.Sort(b.handed)
		if said := b.gap(); said != "" {
			open[x] = said
			compl[x], reason[x] = model.CompletenessOpen, model.ReasonOpenDispatch
		} else if b.named {
			compl[x], reason[x] = model.CompletenessClosedSet, model.ReasonInvalid
		}
	}
	if err := gr.openHanded(ctx, h); err != nil {
		return err
	}
	gr.turns, gr.turnMethods, gr.turnsAsked = nil, nil, nil
	if h == nil || len(gr.behind) == 0 {
		return nil
	}
	nodes.Compl, nodes.Reason = compl, reason
	gr.behindLibrary = open
	for n := range gr.Kinds {
		for _, a := range []struct {
			adj    *Adj
			callee bool // the method is at this end
		}{{&gr.Fwd, false}, {&gr.Rev, true}} {
			if _, is := open[uint32(n)]; a.callee != is {
				continue
			}
			a.adj.Edges(uint32(n), graphaccess.FamLink, func(e uint32) {
				if _, is := open[a.adj.To[e]]; a.adj.Kind[e] == model.EdgeKStatic && (a.callee || is) && a.adj.Compl[e] != model.CompletenessOpen {
					a.adj.Compl[e], a.adj.Reason[e] = model.CompletenessOpen, model.ReasonOpenDispatch
				}
			})
		}
	}
	return nil
}

// mayImplement reports whether the program's type t may have all methods of library interface k that the program calls: it declares them, or holds
// a value of another named type, which may be embedded and give it the others.
func (gr *Graph) mayImplement(t, k string) bool {
	if len(gr.ownIfaces.reach.holds[t]) > 0 {
		return true
	}
	for m := range gr.turnsAsked[k] {
		if _, ok := gr.turnMethods[t+"."+m]; !ok {
			return false
		}
	}
	return true
}

// behindFlags marks open each call of a method that openRuledInterfaces opened: what it gives, and not only what it runs, may be another's.
func (gr *Graph) behindFlags() {
	if len(gr.behindLibrary) == 0 {
		return
	}
	for n, k := range gr.Kinds {
		if k != KindValue || gr.Op[n] != model.OpCall {
			continue
		}
		v := uint32(n)
		gr.Fwd.Edges(v, graphaccess.FamLink, func(e uint32) {
			if gr.behindLibrary[gr.Fwd.To[e]] != "" && gr.Fwd.Kind[e] == model.EdgeKStatic && gr.Fwd.Aux[e]&model.AuxCreation == 0 {
				gr.Flags[v] |= FlagOpenDispatch
				if gr.Why[v] == model.ReasonInvalid {
					gr.Why[v] = model.ReasonOpenDispatch
				}
			}
		})
	}
}

// calls reports whether call v names method m itself: what the callee calls back of its own accord (fmt.Errorf the Error of what it prints) has a row
// of another kind, and a reason of its own.
func (gr *Graph) calls(v, m uint32) (is bool) {
	gr.Fwd.Edges(v, graphaccess.FamLink, func(e uint32) {
		is = is || gr.Fwd.To[e] == m && gr.Fwd.Kind[e] == model.EdgeKStatic
	})
	return is
}

// gap says what else may run in place of the library's method, or "" where all of it is named.
func (b *behindMethod) gap() string {
	iface := b.name()
	some := func(names []string) string {
		if len(names) == 1 {
			return names[0]
		}
		return fmt.Sprintf("%d, the first %s", len(names), names[0])
	}
	var said []string
	if len(b.own) > 0 && !b.named {
		names := make([]string, len(b.own))
		for i, t := range b.own {
			names[i] = t.typ
		}
		said = append(said, "a type of the program that stands behind "+iface+" has this method itself: "+some(names))
	}
	if len(b.unknown) > 0 {
		said = append(said, "a value whose type is not known is made one of "+iface+", from "+some(b.unknown))
	}
	if len(b.handed) > 0 {
		said = append(said, "a library is handed a type of the program that has this method, and may give it back as "+iface+": "+some(b.handed))
	}
	if may := append(slices.Clone(b.mayTypes), b.mayUnknown...); len(said) == 0 && len(may) > 0 {
		said = append(said, "this index was made before turns from one interface to another were kept: through one of the program, "+iface+" may hold what has this method: "+some(may))
	}
	return strings.Join(said, "; ")
}

// name is the interface's name as a source has it: error is of no package.
func (b *behindMethod) name() string { return strings.TrimPrefix(b.iface, ".") }

// unseenTurns is, for an index that keeps no turn of one interface into another, what may stand behind library interface k with method name and is not
// known to (has is): types of the program that stand behind an interface of it whose values can go into k, and such interfaces of which nothing is
// known. A value goes from one interface into another that asks for no more methods: asked are those of k that the program calls, as far as an index
// that does not hold the library's declaration tells.
func (o *ownInterfaces) unseenTurns(h *turns, methods map[string]uint32, asked map[string]map[string]bool) func(k, name string, has []string) (types, unknown []string) {
	fits := func(j, k string) bool {
		own, seen := map[string]bool{}, map[string]bool{}
		for next := []string{j}; len(next) > 0; next = next[1:] {
			i := o.declared[next[0]]
			if seen[next[0]] {
				continue
			}
			if seen[next[0]] = true; i == nil {
				if next[0] == k || !h.built[next[0]] {
					return true // it embeds k, or an interface of a library whose methods are not read here
				}
				continue
			}
			for _, m := range i.methods {
				own[m] = true
			}
			next = append(next, i.embedded...)
		}
		return containsAll(own, asked[k])
	}
	into := map[string][]string{} // per library interface, the program's whose values can go there
	return func(k, name string, has []string) (types, unknown []string) {
		from, done := into[k]
		if !done {
			for j := range o.declared {
				if !h.from[k][j] && fits(j, k) {
					from = append(from, j)
				}
			}
			slices.Sort(from)
			into[k] = from
		}
		for _, j := range from {
			if len(h.types[j])+len(h.from[j]) == 0 {
				unknown = append(unknown, j)
			}
			for t := range h.types[j] {
				if _, ok := methods[t+"."+name]; ok && !slices.Contains(has, t) && !slices.Contains(types, t) {
					types = append(types, t)
				}
			}
		}
		slices.Sort(types)
		return types, unknown
	}
}

// ownBehind is whether methods of the program are candidates of a library's method (nameBehind): the method itself is then what a call of it runs
// too, which a dispatch node is not.
func init() {
	registerAttrs(&heldAttr{Name: "ownBehind", Carriers: kinds(KindCallable), Vocab: yesNo, Valid: yesNoValid,
		Has: func(gr *Graph, n uint32) bool { return gr.Kinds[n] == KindCallable },
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			if gr.Kinds[n] == KindCallable {
				b := gr.behind[n]
				visit(yesNoOf(b != nil && b.named))
			}
		}})
}
