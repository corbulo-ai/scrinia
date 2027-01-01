package memgraph

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A library that is handed a value of the program's type T may give the same value back as an interface k of its own, which no turn in the program
// says. It can where a call that hands it over leads to k: a result of the call is k, or a function given to the library takes k, or the library
// keeps the value in what the call gives or is called on, and a method of that, which the program calls, leads to k in turn. Results of another
// interface do not count: the program makes them k by an assertion, which is a turn. Where a rule describes the library's function, or its source
// was read to the end (model.LibraryCallRecord), only the ways that it states count. A library that keeps the value in a variable of its own, and a value inside another one that is handed over, are not followed.

// handover is a call of the program that hands values of its types to a library.
type handover struct {
	types map[string]bool // the program's types, by key
	leads map[string]bool // the types of what it may give, or keep the value in
}

// givenBack is what the program's calls of libraries tell of it.
type givenBack struct {
	handed []handover
	leads  map[string]map[string]bool // a library's type → the types its methods that are called lead to
	// record is what the sources of the libraries say at the calls; site is its summary at one
	record *model.LibraryCallRecord
	site   map[[2]uint32]uint32
	flows  map[uint32][]int // per summary its rows of Flows
	writes map[uint32][]int // and of Writes
	gives  map[uint32][]int // and of CallbackArgs
}

func (g *givenBack) lead(from string, to map[string]bool) {
	if from == "" || len(to) == 0 {
		return
	}
	if g.leads[from] == nil {
		g.leads[from] = map[string]bool{}
	}
	for t := range to {
		g.leads[from][t] = true
	}
}

// may reports whether a library may give a value of type t back as interface k.
func (g *givenBack) may(t, k string) bool {
	seen := map[string]bool{}
	var next []string
	for _, h := range g.handed {
		if h.types[t] {
			for l := range h.leads {
				next = append(next, l)
			}
		}
	}
	for len(next) > 0 {
		at := next[len(next)-1]
		next = next[:len(next)-1]
		if at == k {
			return true
		}
		if seen[at] {
			continue
		}
		seen[at] = true
		for l := range g.leads[at] {
			next = append(next, l)
		}
	}
	return false
}

// givenBackOf reads the calls of libraries in the program's code outside tests; h tells what stands behind an interface.
func (gr *Graph) givenBackOf(ctx context.Context, h *turns) (*givenBack, error) {
	own := func(key string) bool { return gr.ownIfaces.own[key] || h.declares(key) }
	behind := map[string]map[string]uint32{}
	standing := func(k string) map[string]uint32 {
		if _, ok := behind[k]; !ok {
			behind[k], _ = h.standing(k, func(string) bool { return false })
		}
		return behind[k]
	}
	g := &givenBack{leads: map[string]map[string]bool{}}
	if err := gr.readSummaries(ctx, g); err != nil {
		return nil, err
	}
	for c, f := range gr.fns {
		if f == nil || f.absent || !gr.ownGo(f.fileNode) || gr.testCode(uint32(c)) {
			continue
		}
		for i, k := range f.b.Ops.Kind {
			if k != model.OpCall {
				continue
			}
			gr.Fwd.Edges(f.value(uint32(i)), graphaccess.FamLink, func(e uint32) {
				x := gr.Fwd.To[e]
				if gr.Fwd.Kind[e] == model.EdgeKStatic && gr.Kinds[x] == KindCallable && !gr.Fn(x) && gr.Fwd.Aux[e]&model.AuxCreation == 0 {
					gr.noteHandover(g, f, uint32(i), x, own, standing)
				}
			})
		}
	}
	return g, nil
}

// readSummaries holds what the record of the library calls says, for the time that the calls are read.
func (gr *Graph) readSummaries(ctx context.Context, g *givenBack) error {
	r, _, err := gr.libraryCallRecord(ctx) // absent, or none yet: what the types say counts
	if err != nil || r == nil {
		return err
	}
	sites, err := gr.librarySites(r)
	if err != nil {
		return err
	}
	g.record, g.site = r, make(map[[2]uint32]uint32, len(sites))
	for s, at := range sites {
		g.site[at] = r.SiteSummary[s]
	}
	rows := func(of []uint32) map[uint32][]int {
		out := map[uint32][]int{}
		for i, s := range of {
			out[s] = append(out[s], i)
		}
		return out
	}
	g.flows, g.writes = rows(r.Flows.Summary), rows(r.Writes.Summary)
	given := make([]uint32, len(r.CallbackArgs.Callback))
	for i, c := range r.CallbackArgs.Callback {
		given[i] = r.Callbacks.Summary[c]
	}
	g.gives = rows(given)
	return nil
}

// noteHandover notes call i of function f, which calls x of a library.
func (gr *Graph) noteHandover(g *givenBack, f *fnInfo, i, x uint32, own func(key string) bool, standing func(k string) map[string]uint32) {
	b := f.b
	key := func(s model.SymIx) (string, bool) { return symKey(b, s) }
	names := func(t model.TypeIx) []string {
		out, _ := namedTypes(&b.Types, &b.TypeMembers, t, key)
		return out
	}
	set := func(ns []string) map[string]bool {
		out := map[string]bool{}
		for _, n := range ns {
			if !own(n) {
				out[n] = true
			}
		}
		return out
	}
	recv, _ := gr.recvType(x)
	results := gr.resultTypes(f, i)
	all := map[string]bool{} // what the call gives, and what a function it is given takes
	for _, t := range results {
		for n := range set(names(t)) {
			all[n] = true
		}
	}
	calls := map[string]bool{}
	handed := map[uint32]map[string]bool{} // by operand slot
	args := f.argCount(i)
	for s := uint32(3); s < 3+args+uint32(len(b.PackedElems(model.OpIx(i)))); s++ {
		a, ok := b.CallOperand(model.OpIx(i), s)
		if !ok || b.Ops.Kind[a] == model.OpLiteral || b.Ops.Kind[a] == model.OpZero { // nil is no value of a type
			continue
		}
		t := b.Ops.Type[a]
		if b.Ops.Kind[a] == model.OpConvert && model.ConvertKind(b.Ops.Sub[a]) == model.ConvertToInterface && uint32(b.Ops.A[a]) < uint32(len(b.Ops.Type)) {
			t = b.Ops.Type[b.Ops.A[a]]
		}
		if t == model.NoType || int(t) >= len(b.Types.Kind) {
			continue
		}
		has := map[string]bool{}
		for _, n := range names(t) {
			if own(n) {
				has[n] = true
			}
			for st := range standing(n) {
				has[st] = true
			}
		}
		if b.Types.Kind[t] == model.TypeInterface {
			for st := range standing(anyInterface) {
				has[st] = true
			}
		}
		if b.Types.Kind[t] == model.TypeFunc {
			for m := b.Types.Members[t].Off; m < b.Types.Members[t].Off+b.Types.Members[t].N; m++ {
				if b.TypeMembers.Kind[m] == model.MemberParam {
					for n := range set(names(b.TypeMembers.Type[m])) {
						calls[n] = true
					}
				}
			}
		}
		if len(has) > 0 {
			handed[s] = has
		}
	}
	for n := range all {
		g.lead(n, calls) // the function may be kept in what the call gives
	}
	for n := range calls {
		all[n] = true
	}
	g.lead(recv, all)
	for s, types := range handed {
		leads := all
		if stated, ruled := gr.statedWays(f, i, s, 2+args, results, names, recv); ruled {
			leads = stated
		} else if read, ok := gr.readWays(g, f, i, s, args, results, names, recv, calls); ok {
			leads = read
		} else if recv != "" {
			leads = map[string]bool{recv: true}
			for n := range all {
				leads[n] = true
			}
		}
		if len(leads) > 0 {
			g.handed = append(g.handed, handover{types: types, leads: leads})
		}
	}
}

// statedWays are the types of what the operand in slot s of call i goes into by the rule of what it calls, where last is the slot of the last argument,
// into which the operands past it are packed. ruled: there is a rule.
func (gr *Graph) statedWays(f *fnInfo, i, s, last uint32, results []model.TypeIx, names func(model.TypeIx) []string, recv string) (to map[string]bool, ruled bool) {
	lo, hi := cellbind.LibRows(f.x, i)
	l := &f.x.Library
	to = map[string]bool{}
	for r := lo; r < hi; r++ {
		if l.From[r] != s && (s <= last || l.From[r] != last) {
			continue
		}
		switch l.End[r] {
		case model.EndResult:
			if int(l.To[r]) < len(results) {
				for _, n := range names(results[l.To[r]]) {
					to[n] = true
				}
			}
		case model.EndMemory:
			if l.To[r] == 1 {
				to[recv] = true
			} else if a, ok := f.b.CallOperand(model.OpIx(i), l.To[r]); ok {
				for _, n := range names(f.b.Ops.Type[a]) {
					to[n] = true
				}
			}
		case model.EndCallbackParam:
			if a, ok := f.b.CallOperand(model.OpIx(i), l.To[r]); ok {
				for _, n := range names(f.b.Ops.Type[a]) {
					to[n] = true
				}
			}
		case model.EndCallback, model.EndCallbackResult, model.EndIndex, model.EndMethod, model.EndRead: // it goes nowhere by them
		}
	}
	return to, hi > lo
}

// readWays are the types of what the operand in slot s of call i goes into by the source of what it calls. ok: that was read to the end.
func (gr *Graph) readWays(g *givenBack, f *fnInfo, i, s, args uint32, results []model.TypeIx, names func(model.TypeIx) []string, recv string, calls map[string]bool) (to map[string]bool, ok bool) {
	if g.record == nil {
		return nil, false
	}
	sum, ok := g.site[[2]uint32{gr.Owner[f.value(i)], i}]
	if !ok || g.record.Flags[sum]&model.LibSumComplete == 0 {
		return nil, false
	}
	input := int32(min(s-3, args-1)) // what is packed into the last argument is that one
	to = map[string]bool{}
	add := func(t model.TypeIx) {
		for _, n := range names(t) {
			to[n] = true
		}
	}
	for _, r := range g.flows[sum] {
		if slot := g.record.Flows.To[r]; g.record.Flows.From[r] == input && int(slot) < len(results) {
			add(results[slot])
		}
	}
	for _, r := range g.writes[sum] {
		if g.record.Writes.From[r] != input {
			continue
		}
		if below := g.record.Writes.Below[r]; below == model.InputReceiver {
			to[recv] = true
		} else if a, ok := f.b.CallOperand(model.OpIx(i), uint32(3+below)); ok && below >= 0 {
			add(f.b.Ops.Type[a])
		}
	}
	for _, r := range g.gives[sum] {
		if g.record.CallbackArgs.From[r] == input {
			for n := range calls {
				to[n] = true
			}
		}
	}
	return to, true
}

// resultTypes are the types of the results of call i of f, by slot.
func (gr *Graph) resultTypes(f *fnInfo, i uint32) []model.TypeIx {
	t, ty := f.b.Ops.Type[i], &f.b.Types
	if t == model.NoType || int(t) >= len(ty.Kind) {
		return nil
	}
	if ty.Kind[t] != model.TypeTuple {
		return []model.TypeIx{t}
	}
	var out []model.TypeIx
	for m := ty.Members[t].Off; m < ty.Members[t].Off+ty.Members[t].N; m++ {
		out = append(out, f.b.TypeMembers.Type[m])
	}
	return out
}

// argCount is how many arguments call i of f has, those that it packs into a slice counted as one.
func (f *fnInfo) argCount(i uint32) uint32 {
	n := uint32(0)
	packed := uint32(len(f.b.PackedElems(model.OpIx(i))))
	for {
		if _, ok := f.b.CallOperand(model.OpIx(i), 3+n); !ok {
			return n - min(packed, n)
		}
		n++
	}
}

// fitsCallsOf reports whether method m of the program may be library interface's method x, as a call of x in the program has it.
func (gr *Graph) fitsCallsOf(x, m uint32) bool {
	fits, known := false, false
	gr.Rev.Edges(x, graphaccess.FamLink, func(e uint32) {
		if known || gr.Rev.Kind[e] != model.EdgeKStatic || gr.Rev.Aux[e]&model.AuxCreation != 0 {
			return
		}
		if f, i, ok := gr.opOf(gr.Rev.To[e]); ok && f.b.Ops.Kind[i] == model.OpCall {
			known, fits = true, gr.fitsCall(m, f, i)
		}
	})
	return fits || !known
}

// fitsCall reports whether method m of the program may be the method that call i of f names, by its parameters: as many, a last one that takes
// any number where the call gives more, and none of a kind of type that the argument there cannot be.
func (gr *Graph) fitsCall(m uint32, f *fnInfo, i uint32) bool {
	g := gr.fns[m]
	if g == nil || g.absent {
		return true
	}
	if uint32(len(g.positions)) != f.argCount(i) || g.rest == model.NoIndex && len(f.b.PackedElems(model.OpIx(i))) > 0 {
		return false
	}
	kind := func(b *model.Body, t model.TypeIx) model.TypeKind {
		if t == model.NoType || int(t) >= len(b.Types.Kind) {
			return model.TypeInvalid
		}
		return b.Types.Kind[t]
	}
	for n, p := range g.positions {
		a, ok := f.b.CallOperand(model.OpIx(i), 3+uint32(n))
		if !ok {
			return true
		}
		is, has := kind(g.b, g.b.Ops.Type[g.params[p]]), kind(f.b, f.b.Ops.Type[a])
		if unnamedKinds[is] && unnamedKinds[has] && is != has {
			return false
		}
	}
	return true
}

// unnamedKinds are the kinds of types of which a value is never assigned to one of another of them.
var unnamedKinds = map[model.TypeKind]bool{model.TypeBasic: true, model.TypePointer: true, model.TypeSlice: true, model.TypeMap: true, model.TypeFunc: true}
