package derive

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// CallKey is the key a static call names its callee by: the KeyHash of the callee's StableKey without its
// presence condition (a call names a declaration by package, receiver, name and ordinal; which of several
// conditional declarations it binds is the build unit's configuration).
func CallKey(pkg, recv, name string, ord uint32) model.KeyHash {
	return model.StableKey{Package: pkg, Name: name, Receiver: recv, Ordinal: ord}.Hash()
}

// PkgKey is the key of a callee's package: the KeyHash of a StableKey naming the package only.
func PkgKey(pkg string) model.KeyHash { return model.StableKey{Package: pkg}.Hash() }

// Ruled is the set of library callees the catalogue has a rule of, by call key: none of them calls recover (no rule
// states that it does), so deferring one never makes the recovered-return block reachable. A library callee with no
// rule may recover.
type Ruled map[model.KeyHash]bool

// canonical is the sorted keys of r, for unit keys.
func (r Ruled) canonical() []byte {
	keys := make([]model.KeyHash, 0, len(r))
	for k := range r {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return string(keys[i][:]) < string(keys[j][:]) })
	out := []byte("ruled")
	for _, k := range keys {
		out = append(out, k[:]...)
	}
	return out
}

// Catches is the set of library callees a catalogue rule states stop every panic raised inside their call (by a
// function value they invoke before returning), by call key: a call of one covers a raise at it (recoverCovers).
type Catches map[model.KeyHash]bool

// canonical is the sorted keys of c, for unit keys.
func (c Catches) canonical() []byte { return append([]byte("catches"), Ruled(c).canonical()...) }

// NoReturn is the set of callees that never return, with how they leave, by call key (the catalogue's, the computed
// library summaries' and the repository's own never-returning functions).
type NoReturn map[model.KeyHash]model.NoReturnKind

// Unknown is the set of callees whose never-return status is unknown, by call key, with the reason (the
// never-returns unit holding them failed).
type Unknown map[model.KeyHash]model.Reason

// StaticCallee is the call key of call op i's callee when it is a direct call of a named function or method (a
// FuncRef callee: not a function value, not a deferred or spawned call). ok is false otherwise.
func StaticCallee(b *model.Body, i int) (k model.KeyHash, ok bool) {
	k, _, ok = staticCallee(b, i)
	return k, ok
}

// staticCallee is StaticCallee with the callee's package key.
func staticCallee(b *model.Body, i int) (k, pkg model.KeyHash, ok bool) {
	o := &b.Ops
	if o.Kind[i] != model.OpCall || model.CallMode(o.Sub[i]) != model.CallPlain {
		return k, pkg, false
	}
	f := uint32(o.A[i])
	if f >= uint32(len(o.Kind)) || o.Kind[f] != model.OpFuncRef {
		return k, pkg, false
	}
	sym := model.SymIx(o.A[f])
	if int(sym) >= len(b.Syms.Kind) {
		return k, pkg, false
	}
	at := func(s model.StrIx) string {
		if s == model.NoStr {
			return ""
		}
		return b.Strings.At(s)
	}
	p := at(b.Syms.Pkg[sym])
	return CallKey(p, at(b.Syms.Recv[sym]), at(b.Syms.Name[sym]), b.Syms.Ord[sym]), PkgKey(p), true
}

// cutAt is where and how a block is cut.
type cutAt struct {
	kind model.NoReturnKind
	op   int
}

// cuts finds, per block, the first call that never returns. A hook kind is recorded Open and cuts nothing; a call
// whose status is unknown is recorded Invalid, Open with its reason, and cuts nothing; so is a call of a callee
// that never returns under a condition the body's does not imply (ReasonBuildModeDependent: under another
// configuration compiling this body the call may bind another declaration); any other kind ends the block there.
func cuts(b *model.Body, x Input, w *work) (t model.CutTable, cut map[int]cutAt) {
	nr, unknown := x.NoReturn, x.Unknown
	cut = map[int]cutAt{}
	if len(nr) == 0 && len(unknown) == 0 {
		return t, cut
	}
	for v, sp := range b.Blocks.Ops {
		for i := sp.Off; i < sp.Off+sp.N; i++ {
			w.Add(1)
			c, ok := StaticCallee(b, int(i))
			if !ok {
				continue
			}
			k, reason := nr[c], model.ReasonInvalid
			if k != model.LeaveInvalid && k != model.LeaveHook && !implies(x.Cond, x.Conds[c]) {
				k, reason = model.LeaveInvalid, model.ReasonBuildModeDependent
			}
			if k == model.LeaveInvalid && reason == model.ReasonInvalid {
				r, unk := unknown[c]
				if !unk {
					continue
				}
				reason = r
			}
			compl := model.CompletenessExact
			if k == model.LeaveHook || k == model.LeaveInvalid {
				compl = model.CompletenessOpen
			}
			t.Block, t.Op, t.Kind = append(t.Block, model.BlockIx(v)), append(t.Op, model.OpIx(i)), append(t.Kind, k)
			t.Prov, t.Reason = append(t.Prov, derivedFrom(b, compl, i)), append(t.Reason, reason)
			if k != model.LeaveHook && k != model.LeaveInvalid {
				cut[v] = cutAt{kind: k, op: int(i)}
				break
			}
		}
	}
	return t, cut
}

// Ways is how a callable leaves: whether some reachable block returns normally (or a panic is reachable that a
// deferred call registered in a reachable block may stop: the callable resumes and returns), whether a panic (a
// panic exit or a Panic cut) is reachable, and the kinds of the reachable cuts that end the process or the
// goroutine.
type Ways struct {
	Returns, Panics bool
	Exit            model.NoReturnKind // Process, Goroutine or Mixed of the reachable cuts that are neither; Invalid if none
}

// Never is the kind of a callable that never returns, for its callers' cuts: Panic when it only panics, the
// cuts' kind when it only exits, Mixed when both; Invalid when it may return or leaves by no way at all.
func (w Ways) Never() model.NoReturnKind {
	switch {
	case w.Returns:
		return model.LeaveInvalid
	case w.Panics && w.Exit != model.LeaveInvalid:
		return model.LeaveMixed
	case w.Panics:
		return model.LeavePanic
	}
	return w.Exit
}

// Graph is the block structure Leave reads: a block's exit kind, successors and cut (Invalid: none), its catcher
// (the block a raise in it goes to first, -1 when it leaves the callable: the routing rule of newGraph), and
// whether it registers a deferred call that may stop a panic.
type Graph interface {
	Blocks() int
	Exit(v int) model.ExitKind
	Succs(v int) []uint32
	Cut(v int) model.NoReturnKind
	Catch(v int) int
	Recovers(v int) bool
}

// Leave walks the blocks reachable from the entry, stopping at cuts. A raise in a protected block goes to its
// catcher, which is reachable (newGraph's edge from the region's head; every protected block's catcher is its
// innermost region's, whose head dominates it): a protected panic exit or Panic cut is no panic of the callable,
// a protected Mixed cut may still exit the process.
func Leave(g Graph) Ways {
	var w Ways
	n := g.Blocks()
	if n == 0 {
		return w
	}
	seen := make([]bool, n)
	seen[0] = true
	stack := []int{0}
	recovers := false
	for len(stack) > 0 {
		v := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		recovers = recovers || g.Recovers(v) // a defer before the block's cut is registered too
		c := g.Catch(v)
		push := func(s int) {
			if s >= 0 && s < n && !seen[s] {
				seen[s] = true
				stack = append(stack, s)
			}
		}
		push(c)
		if k := g.Cut(v); k != model.LeaveInvalid && k != model.LeaveHook {
			e := cutWays[k]
			w.Panics = w.Panics || (e.panics && c < 0)
			if e.exit != model.LeaveInvalid {
				w.Exit = mix(w.Exit, e.exit)
			}
			continue
		}
		e := g.Exit(v)
		w.Returns = w.Returns || e == model.ExitReturn
		w.Panics = w.Panics || (e == model.ExitPanic && c < 0)
		for _, s := range g.Succs(v) {
			push(int(s))
		}
	}
	w.Returns = w.Returns || (w.Panics && recovers)
	return w
}

func mix(a, b model.NoReturnKind) model.NoReturnKind {
	if a == model.LeaveInvalid || a == b {
		return b
	}
	return model.LeaveMixed
}

// cutWays is how a cut of each kind leaves: whether it panics, and the exit it is otherwise (a Mixed cut may do
// either).
var cutWays = map[model.NoReturnKind]struct {
	panics bool
	exit   model.NoReturnKind
}{
	model.LeaveProcessExit:   {exit: model.LeaveProcessExit},
	model.LeaveGoroutineExit: {exit: model.LeaveGoroutineExit},
	model.LeavePanic:         {panics: true},
	model.LeaveMixed:         {panics: true, exit: model.LeaveProcessExit},
}

// BodyGraph is a body's blocks with its derived cuts and the blocks registering a deferred call that may recover.
type BodyGraph struct {
	B        *model.Body
	cut      map[int]model.NoReturnKind
	recovers map[int]bool
}

// NewBodyGraph reads the cuts of d (hook rows and rows of an unknown status cut nothing) and its recover edges (a
// deferred call derive lists as one that may stop a panic).
func NewBodyGraph(b *model.Body, d *model.Derived) BodyGraph {
	g := BodyGraph{B: b, cut: map[int]model.NoReturnKind{}, recovers: map[int]bool{}}
	if d == nil {
		return g
	}
	for r, blk := range d.Cuts.Block {
		if k := d.Cuts.Kind[r]; k != model.LeaveHook && k != model.LeaveInvalid {
			g.cut[int(blk)] = k
		}
	}
	ops := map[uint32]bool{}
	for r, k := range d.Edges.Kind {
		if k == model.EdgeCRecover {
			ops[d.Edges.To[r]] = true
		}
	}
	if len(ops) == 0 {
		return g
	}
	for v, sp := range b.Blocks.Ops {
		for i := sp.Off; i < sp.Off+sp.N; i++ {
			if ops[i] {
				g.recovers[v] = true
			}
		}
	}
	return g
}

// Blocks is the number of blocks.
func (g BodyGraph) Blocks() int { return len(g.B.Blocks.Exit) }

// Exit is block v's exit kind.
func (g BodyGraph) Exit(v int) model.ExitKind { return g.B.Blocks.Exit[v] }

// Succs are block v's successors.
func (g BodyGraph) Succs(v int) []uint32 {
	sp := g.B.Blocks.Succs[v]
	out := make([]uint32, sp.N)
	for i, t := range g.B.Succs.To[sp.Off : sp.Off+sp.N] {
		out[i] = uint32(t)
	}
	return out
}

// Cut is block v's cut.
func (g BodyGraph) Cut(v int) model.NoReturnKind { return g.cut[v] }

// Catch is block v's catcher, -1 when a raise in it leaves the callable.
func (g BodyGraph) Catch(v int) int { return catcher(g.B, v) }

// Recovers reports whether block v registers a deferred call that may stop a panic.
func (g BodyGraph) Recovers(v int) bool { return g.recovers[v] }
