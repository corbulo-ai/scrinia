package memgraph

import (
	"context"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// holdAsync holds whether each repository callable with a body is async, whether it is synthetic (gr.synthetic:
// DeclSynthetic, or an initialiser scope by its kind) and whether it is anonymous (gr.anonymous: its declaration has
// no name): its declaration's DeclAsync flag (an async
// function, method, closure or block: its call yields a computation the caller awaits), read from the fragment of
// the file declaring it, once per file. The await of such a computation is an Await op, its operand the awaited value
// (the operand family), so "does the caller await this call" is a hop from the call's value.
func (gr *Graph) holdAsync(ctx context.Context) error {
	nd := &gr.cl.Nodes
	gr.async = make([]uint8, len(nd.Unit))
	gr.coroutine = make([]bool, len(nd.Unit))
	gr.synthetic = make([]bool, len(nd.Unit))
	gr.madeByIndex = map[uint32]bool{}
	gr.anonymous = make([]uint8, len(nd.Unit))
	gr.initOrdered = map[uint32]bool{}
	frags := map[[2]uint32]*model.FileFragment{}
	unit := model.NoIndex
	for c := range nd.Unit {
		n := uint32(c)
		u := nd.Unit[c]
		if u == model.NoIndex || !gr.Fn(n) {
			continue
		}
		if u != unit {
			unit, frags = u, map[[2]uint32]*model.FileFragment{} // callables are numbered unit by unit
			order, err := gr.g.InitOrder(ctx, u)
			if err != nil {
				return fmt.Errorf("memgraph: the initialisation order of unit %d: %w", u, err)
			}
			if len(order.Kind) > 0 {
				gr.initOrdered[u] = true
			}
		}
		row, err := gr.g.Callable(ctx, u, nd.Row[c])
		if err != nil {
			return fmt.Errorf("memgraph: callable %s: %w", gr.NodeID(n), err)
		}
		p, ok := gr.pathOf(n)
		if !ok {
			return fmt.Errorf("memgraph: callable %s has no file path", gr.NodeID(n))
		}
		fk := [2]uint32{row.Part, row.File}
		frag, ok := frags[fk]
		if !ok {
			if frag, err = gr.g.Fragment(ctx, store.FileRow{Path: p, Unit: u, Part: row.Part, Key: row.File}); err != nil {
				return fmt.Errorf("memgraph: the declarations of callable %s: %w", gr.NodeID(n), err)
			}
			frags[fk] = frag
		}
		if int(row.Row) >= len(frag.Callables.Decl) {
			return fmt.Errorf("%w: callable %s names row %d of %d callables of its file", store.ErrCorrupt, gr.NodeID(n), row.Row,
				len(frag.Callables.Decl))
		}
		d := frag.Callables.Decl[row.Row]
		if int(d) >= len(frag.Decls.Flags) || int(d) >= len(frag.Decls.Name) {
			return fmt.Errorf("%w: callable %s names declaration %d of %d", store.ErrCorrupt, gr.NodeID(n), d, len(frag.Decls.Flags))
		}
		fl := frag.Decls.Flags[d]
		gr.async[n] = uint8(yesNoOf(fl&model.DeclAsync != 0))
		gr.noteCalledUnseen(n, fl)
		gr.coroutine[n] = fl&model.DeclAsync != 0 && model.LazyCall(fl)
		initScope := frag.Decls.Kind[d] == model.DeclCallable && model.CallableKind(frag.Decls.Sub[d]) == model.CallablePackageInit
		gr.synthetic[n] = fl&model.DeclSynthetic != 0 || initScope
		if frag.MadeByIndex(row.Row) {
			gr.madeByIndex[n] = true
		}
		gr.anonymous[n] = uint8(yesNoOf(frag.Decls.Name[d] == model.NoStr))
	}
	return nil
}

// coroutineCallees visits the repository callables call op i of f calls that are coroutines (gr.coroutine): its call
// rows' callees, through a dispatch node every candidate the call layer stores.
func (gr *Graph) coroutineCallees(f *fnInfo, i uint32, visit func(t uint32)) {
	gr.Fwd.Edges(f.value(i), graphaccess.FamLink, func(k uint32) {
		x, kind, aux := gr.Fwd.To[k], gr.Fwd.Kind[k], callFlags(gr.Fwd.Kind[k], gr.Fwd.Aux[k])
		if !callKinds[kind] || kind == model.EdgeKCallback || gr.Kinds[x] != KindCallable || aux&(model.AuxCreation|model.AuxSpawn) != 0 {
			return
		}
		if gr.Fn(x) {
			if gr.isCoroutine(x) {
				visit(x)
			}
			return
		}
		gr.callRows(&gr.Fwd, x, WithTestCode, func(r uint32) {
			if t := gr.Fwd.To[r]; gr.Fn(t) && gr.isCoroutine(t) {
				visit(t)
			}
		})
	})
}

// coroutinesRunElsewhere are the call ops of f making a coroutine (a call of a coroutine, coroutineCallees) whose body
// does not run at the call: every use of its value — directly, or through the reads of a local it is stored in — is
// the operand of an await (the await runs it: awaitedCallables) or an operand a library call invokes (an EndCallback
// row on the operand's slot: asyncio.create_task, gather, run, whose callback rows run the coroutine's function when
// the rule says: callbackRows, through invokedMade); or its value is not used at all (a coroutine never awaited runs
// nothing). A coroutine used in any other way (returned, stored in memory, handed to repository code, held in a local
// a closure captures) is not among them: its call keeps its step into the body, as running before the next op. The
// uses are the derived Uses rows, a local's reads its DefUse rows (through the merges its definition reaches); a body
// whose derived facts are not complete has none.
func (gr *Graph) coroutinesRunElsewhere(f *fnInfo) map[uint32]bool {
	if f.d.Head.Status != model.DeriveComplete {
		return nil
	}
	b := &f.b.Ops
	var calls []uint32
	for i, k := range b.Kind {
		if k != model.OpCall {
			continue
		}
		made := false
		gr.coroutineCallees(f, uint32(i), func(uint32) { made = true })
		if made {
			calls = append(calls, uint32(i))
		}
	}
	if len(calls) == 0 {
		return nil
	}
	gr.Stats.BodyWalks[FamCflowCall].Add(1) // the uses of its calls' values, through locals (spec 8 §10.2)
	// invoked: (library call, operand slot) pairs a rule states the library invokes
	invoked := map[[2]uint32]bool{}
	if f.x != nil {
		l := &f.x.Library
		for n := range l.Call {
			if l.End[n] == model.EndCallback {
				invoked[[2]uint32{uint32(l.Call[n]), l.To[n]}] = true
			}
		}
	}
	captured := map[uint32]bool{} // the locals a closure captures
	for i, k := range b.Kind {
		if k == model.OpClosure {
			sp := b.Extra[i]
			for e := sp.Off; e < sp.Off+sp.N; e++ {
				captured[uint32(f.b.Operands[e])] = true
			}
		}
	}
	out := map[uint32]bool{}
	for _, c := range calls {
		if gr.onlyAwaitedOrRun(f, c, invoked, captured) {
			out[c] = true
		}
	}
	return out
}

// onlyAwaitedOrRun reports whether every use of op c's value, followed through the locals it is stored in, is an
// await's operand or an operand a library call invokes (coroutinesRunElsewhere).
func (gr *Graph) onlyAwaitedOrRun(f *fnInfo, c uint32, invoked map[[2]uint32]bool, captured map[uint32]bool) bool {
	b, u, nops := &f.b.Ops, &f.d.Uses, uint32(len(f.b.Ops.Kind))
	seen := map[uint32]bool{}
	work := []uint32{c}
	for len(work) > 0 {
		v := work[len(work)-1]
		work = work[:len(work)-1]
		if seen[v] {
			continue
		}
		seen[v] = true
		lo := sort.Search(len(u.Value), func(r int) bool { return uint32(u.Value[r]) >= v })
		for r := lo; r < len(u.Value) && uint32(u.Value[r]) == v; r++ {
			op := u.Op[r]
			switch {
			case op == model.NoOp: // returned, raised, branched on
				return false
			case b.Kind[op] == model.OpAwait && u.Slot[r] == 0,
				b.Kind[op] == model.OpCall && invoked[[2]uint32{uint32(op), u.Slot[r]}]:
			case (b.Kind[op] == model.OpDefine || b.Kind[op] == model.OpAssign) && u.Slot[r] == 1:
				if captured[uint32(b.A[op])] {
					return false // a closure reads the local where this body cannot see
				}
				work = append(work, localReads(f, uint32(op), nops)...)
			default:
				return false
			}
		}
	}
	return true
}

// localReads are the Use ops of f a local's definition d reaches (DefUse rows), directly or through the merges its
// value flows into (a merge's derived value is nops + its row).
func localReads(f *fnInfo, d, nops uint32) []uint32 {
	defs := map[uint32]bool{d: true}
	m := &f.d.Merges
	for grew := true; grew; {
		grew = false
		for k := range m.Block {
			if defs[nops+uint32(k)] {
				continue
			}
			sp := m.In[k]
			for in := sp.Off; in < sp.Off+sp.N; in++ {
				if defs[f.d.In.Value[in]] {
					defs[nops+uint32(k)], grew = true, true
					break
				}
			}
		}
	}
	var out []uint32
	du := &f.d.DefUse
	for r, from := range du.From {
		if defs[from] {
			out = append(out, uint32(du.To[r]))
		}
	}
	return out
}

// awaitedCallables visits the repository callables await op a of f runs or waits for, by the objects the awaited
// value's closed origin set holds that are results of calls: a coroutine (its call made it, coroutineCallees) runs
// there; a task or future a library call returns while it runs a function value after it returns (an EndCallback row
// of timing Later or Repeated: asyncio.create_task, a promise's then) is waited for, the function's run ending before
// the await resumes. kind is how it runs: a coroutine's body as a static call's, a function a task runs as a call
// through a function value (the await resumes after it: no callback the library may never make).
func (gr *Graph) awaitedCallables(f *fnInfo, a uint32, visit func(t uint32, kind model.EdgeKind)) {
	x := f.x
	if x == nil {
		return
	}
	set, ok := cellbind.OriginSet(x, a, 0)
	if !ok || x.Sets.Reason[set] != model.ReasonInvalid {
		return
	}
	l := &x.Library
	for _, m := range cellbind.Members(x, set) {
		if x.Objects.Kind[m] != model.ObjResult {
			continue
		}
		op := uint32(x.Objects.Op[m])
		gr.coroutineCallees(f, op, func(t uint32) { visit(t, model.EdgeKStatic) })
		lo, hi := cellbind.LibRows(x, op)
		for n := lo; n < hi; n++ {
			if l.End[n] == model.EndCallback && n < len(l.When) && !l.When[n].Before() {
				gr.invokedMade(f, op, l.To[n], func(g *fnInfo, _ uint32) {
					visit(gr.callableOf(g), model.EdgeKFuncValue)
				})
			}
		}
	}
}

// isSynthetic reports whether node n is a repository callable its language declares (gr.synthetic).
func (gr *Graph) isSynthetic(n uint32) bool {
	return int(n) < len(gr.synthetic) && gr.synthetic[n]
}

// isCoroutine reports whether node n is a repository callable that is a coroutine (gr.coroutine).
func (gr *Graph) isCoroutine(n uint32) bool { return int(n) < len(gr.coroutine) && gr.coroutine[n] }

// async: a repository callable with a body is async (yes) or not (no) — holdAsync.
func init() {
	registerAttrs(&heldAttr{Name: "async", Carriers: kinds(KindCallable), Vocab: yesNo, Valid: yesNoValid,
		Has: func(gr *Graph, n uint32) bool {
			return gr.Kinds[n] == KindCallable && int(n) < len(gr.async) && gr.async[n] != 0
		},
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			if gr.Kinds[n] == KindCallable && int(n) < len(gr.async) && gr.async[n] != 0 {
				visit(uint32(gr.async[n]))
			}
		}})
	// synthetic: a callable is one the language declares (yes: holdAsync, of a repository callable with a body) or not
	// (no: every other callable, a body the program writes, an interface method, a library's function); decided for
	// every callable.
	registerAttrs(&heldAttr{Name: "synthetic", Carriers: kinds(KindCallable), Vocab: yesNo, Valid: yesNoValid,
		Has: func(gr *Graph, n uint32) bool { return gr.Kinds[n] == KindCallable },
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			if gr.Kinds[n] == KindCallable {
				visit(yesNoOf(gr.isSynthetic(n)))
			}
		}})
	// madeByIndex: a callable is one that holds what the index states of its type (gr.madeByIndex), or not (every other callable).
	registerAttrs(&heldAttr{Name: "madeByIndex", Carriers: kinds(KindCallable), FromOwner: ownedK, Vocab: yesNo, Valid: yesNoValid,
		Has: func(gr *Graph, n uint32) bool { return gr.Kinds[n] == KindCallable },
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			if gr.Kinds[n] == KindCallable {
				visit(yesNoOf(gr.madeByIndex[n]))
			}
		}})
	// anonymous: a repository callable with a body has no declared name (yes: a function value written inline that no
	// binding, key or export names — a callback, an argument) or has one (no) — holdAsync; none for any other node
	registerAttrs(&heldAttr{Name: "anonymous", Carriers: kinds(KindCallable), Vocab: yesNo, Valid: yesNoValid,
		Has: func(gr *Graph, n uint32) bool {
			return gr.Kinds[n] == KindCallable && int(n) < len(gr.anonymous) && gr.anonymous[n] != 0
		},
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			if gr.Kinds[n] == KindCallable && int(n) < len(gr.anonymous) && gr.anonymous[n] != 0 {
				visit(uint32(gr.anonymous[n]))
			}
		}})
}
