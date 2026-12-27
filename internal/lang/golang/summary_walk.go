package golang

import (
	"cmp"
	"context"
	"go/ast"
	"go/types"
	"reflect"
	"slices"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The walk of one library body line. What it tracks, flow-insensitively (a may-relation: a value
// carries a source when some path gives it that source):
//   - sources: the callee's inputs (the receiver, each parameter) and the results of the repository's callbacks the
//     body invokes — the repository's values; per value, which sources reach it and whether unchanged (Copy);
//   - out: the values that reach a return of the body or a write below an input (backward).
// A call is followed — its callee's body read the same way and its summary composed at the call — when it is handed a
// source or its result is out; every other static call is named. A followed call stops at a catalogue rule (the
// standard library, a ruled library callee: the rule's statement), at an outside effect (a rule's labels), at an
// unruled standard-library callee (open StdUnruled), at an interface or function-value call (a callback of the input
// it comes from; open when it comes from none), and where the code is not there (open, with why). Package
// initialisation is never read.

// sumKey identifies one callable of a held package under one configuration.
type sumKey struct {
	module, version, path, config, recv, name string
}

func (k sumKey) callee() lang.CalleeName {
	return lang.CalleeName{Pkg: k.path, Recv: k.recv, Name: k.name}
}

func (k sumKey) text() string {
	if k.recv != "" {
		return k.path + "." + k.recv + "." + k.name
	}
	return k.path + "." + k.name
}

// declName is the callable's name among its package's declarations (loadedPkg.funcs): Recv.Name for a method.
func (k sumKey) declName() string {
	if k.recv != "" {
		return k.recv + "." + k.name
	}
	return k.name
}

// cbBase numbers the source of a callback invocation's result: cbBase + 64*callback + result slot.
const cbBase int32 = 1 << 24

// root summarises demanded callable c (lang.LibrarySummarizer.Summarize).
func (sm *summarizer) root(ctx context.Context, c lang.LibraryCallable) (*lang.LibrarySummary, error) {
	m, cfg, err := sm.rootModule(c)
	if err != nil {
		return nil, err
	}
	k := sumKey{module: m.src, version: m.version, path: c.Pkg, config: cfg.String(), recv: c.Recv, name: c.Name}
	s, _, err := sm.summary(ctx, k, m, cfg, &sumSearch{on: map[sumKey]int{}, held: map[pkgKey]bool{}})
	if err != nil {
		return nil, err
	}
	out := *s
	out.Callable = c
	return &out, nil
}

// sumSearch is one root's search of the callables its walk reaches (summary). A recursive group of library callables
// (each reaching every other through followed calls) is summarised once for the run, not once per path into it:
// a summary computed while a callable of its group was on the stack depends on which were, and keeping one per
// stack made a group of n callables cost about 2^n walks (a group of ten that each call all ten: 6 s; of eleven: 27
// s; the Go library summary pass of cloudreve, sigstore/cosign, updatecli, tyk and projectdiscovery/httpx ran more
// than 25 minutes).
//
// The search finds the groups as it walks (Tarjan): a callee met before in this search and not settled yet (on the
// stack, or ended and waiting for its group's first callable to end) is not walked again; the call is stated as a
// recursion (open NotBuilt). When the first callable of a group ends, the group's callables are walked again in
// rounds, each call into the group composing the summary its callee had at the end of the round before (sofar), until
// a round changes none. Each round walks every callable of the group once. A fact crosses one call of the group per
// round, and a fact can cross a call more than once (an argument handed on in another position each time round the
// group): the rounds are not bounded by the group's size (rotated arguments between two callables need six;
// TestLibrarySummaryGroupRoundsPastItsSize), and a group whose summaries still change at the end of its last allowed
// round (groupRounds) keeps them open, NotBuilt "recursion through" each callable, never as converged.
type sumSearch struct {
	on    map[sumKey]int // the callables met and not settled, by the order they were met
	order []pending      // those callables, in that order
	// sofar are the summaries of a group's callables at the end of its last round (nil before its first)
	sofar map[sumKey]*lang.LibrarySummary
	// met are the group's callables each callable's walks met: what its summary is of beside its body
	met map[sumKey]map[sumKey]bool
	// taken is what each callable's last walk took of the group's others (walk.take)
	taken map[sumKey][]taken
	// held are the packages whose lock (summarizer.pkgLock) the search holds; a group's rounds share their root
	// search's
	held map[pkgKey]bool
}

// pending is a callable of the search not settled yet, with what walking it again reads.
type pending struct {
	k   sumKey
	m   *heldModule
	cfg Config
}

// noHit is the hit of a summary that met no unsettled callable.
const noHit = int(^uint(0) >> 1)

// summary is callable k's summary in search st, and hit: the smallest order of an unsettled callable its walk met
// (noHit when none). A summary with hit noHit is the callable's for the run; another is its group's first walk,
// composed by its caller in the group, whose group's first callable walks it again (sumSearch).
func (sm *summarizer) summary(ctx context.Context, k sumKey, m *heldModule, cfg Config, st *sumSearch) (_ *lang.LibrarySummary, hit int, _ error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	sm.mu.Lock()
	s, ok := sm.sums[k]
	sm.mu.Unlock()
	if ok {
		return s, noHit, nil
	}
	// One search at a time summarises a package's callables (summarizer.pkgLock): a second root reaching a callable
	// another search has not kept yet waits for it, then reads the kept summary, so every body is walked by one search
	// only, whatever the roots' interleaving (two roots reaching the same recursive group each walked it).
	if pk := (pkgKey{module: k.module, version: k.version, path: k.path, config: k.config}); !st.held[pk] {
		unlock, err := sm.pkgLock(ctx, pk)
		if err != nil {
			return nil, 0, err
		}
		st.held[pk] = true
		defer func() {
			delete(st.held, pk)
			unlock()
		}()
		sm.mu.Lock()
		s, ok = sm.sums[k]
		sm.mu.Unlock()
		if ok {
			return s, noHit, nil
		}
	}
	at := len(st.order)
	st.on[k] = at
	st.order = append(st.order, pending{k: k, m: m, cfg: cfg})
	s, hit, err := sm.walkOne(ctx, k, m, cfg, st)
	if err != nil {
		return nil, 0, err
	}
	if hit < at {
		return s, hit, nil // a callable met before k reaches k: their group's first callable settles it
	}
	group := st.order[at:]
	st.order = st.order[:at]
	for _, g := range group {
		delete(st.on, g.k)
	}
	if len(group) > 1 {
		gr := &sumSearch{on: make(map[sumKey]int, len(group)), sofar: make(map[sumKey]*lang.LibrarySummary, len(group)),
			met: make(map[sumKey]map[sumKey]bool, len(group)), taken: make(map[sumKey][]taken, len(group)), held: st.held}
		for i, g := range group {
			gr.on[g.k] = i
			gr.order = append(gr.order, g)
		}
		err := gr.settle(sm.groupRounds(group), func(g pending) (*lang.LibrarySummary, error) {
			gs, _, err := sm.walkOne(ctx, g.k, g.m, g.cfg, gr)
			return gs, err
		})
		if err != nil {
			return nil, 0, err
		}
		for _, g := range group {
			sm.keep(g.k, gr.sofar[g.k])
		}
		s = gr.sofar[k]
	}
	return sm.keep(k, s), noHit, nil
}

// settle reads the search's callables, a recursive group, by walk in rounds over their summaries so far until a round
// changes none, then closes what they state over their calls of each other (share). A round walks the callables that
// met one the round before changed: any other would read what its last walk read. A group that has not settled in fuse
// rounds has no summary of its own, only what its last round found: each then says so by an open (recursion through
// it), so that none reads as complete.
func (st *sumSearch) settle(fuse int, walk func(pending) (*lang.LibrarySummary, error)) error {
	var changed map[sumKey]bool // by the round before
	for round := 0; round == 0 || len(changed) > 0 && round < fuse; round++ {
		next, now := make(map[sumKey]*lang.LibrarySummary, len(st.order)), map[sumKey]bool{}
		for _, g := range st.order {
			if round > 0 && !anyOf(st.met[g.k], changed) {
				next[g.k] = st.sofar[g.k] // of the same summaries as its last walk
				continue
			}
			gs, err := walk(g)
			if err != nil {
				return err
			}
			next[g.k] = gs
			if !reflect.DeepEqual(gs, st.sofar[g.k]) {
				now[g.k] = true
			}
		}
		st.sofar, changed = next, now
	}
	st.share()
	if len(changed) > 0 {
		for _, g := range st.order {
			st.sofar[g.k] = withOpen(st.sofar[g.k], lang.SummaryOpen{Reason: model.ReasonNotBuilt, About: "recursion through " + g.k.text()})
		}
	}
	return nil
}

func anyOf(a, b map[sumKey]bool) bool {
	for k := range a {
		if b[k] {
			return true
		}
	}
	return false
}

// taken is one call of a recursive group's callable to a callable of the group: the caller states what the callee does
// (its effects alone where effects is set). in is the inputs of the caller each input of the callee is given, below
// those a write below that input is below.
type taken struct {
	callee  sumKey
	in      map[int32]map[int32]bool
	below   map[int32][]int32
	effects bool
}

// share adds to each summary of a settled group what the group's callables it calls state beside their flows, callbacks
// and writes of an input: effects, callees read, stopped at and named, opens, writes of no input. The rounds leave
// these out, each summary stating its own body's alone (with those of the callees outside the group), because not all
// of them only grow: a value of no known source is open ("invokes a library value"), or stored as no input's, until a
// later round finds its source. Handed on in the rounds, such a row outlives the round it held in: two callables that
// call each other pass it back and forth, and the group never settles. What each summary states is settled
// here, so the rows only grow: share takes them over the group's calls again and again until no summary gains one, the
// closure over those calls, whatever the order of the callables. A row reaches a callable any number of calls away.
func (st *sumSearch) share() {
	all := make(map[sumKey]*sumBuild, len(st.order))
	for _, g := range st.order {
		b := newSumBuild()
		b.take(st.sofar[g.k], func(i int32) map[int32]bool { return map[int32]bool{i: true} })
		for _, wr := range st.sofar[g.k].Writes {
			b.writes[[2]int32{wr.Below, wr.From}] = true
		}
		all[g.k] = &b
	}
	for grown := true; grown; {
		grown = false
		for _, g := range st.order {
			b := all[g.k]
			before := b.size()
			for _, t := range st.taken[g.k] {
				in := func(i int32) map[int32]bool { return t.in[i] }
				if s := st.sofar[t.callee]; t.effects {
					b.takeEffects(s.Effects, in)
				} else {
					b.take(s, in)
					for _, wr := range s.Writes {
						if wr.From == model.InputNone {
							for _, i := range t.below[wr.Below] {
								b.writes[[2]int32{i, model.InputNone}] = true
							}
						}
					}
				}
			}
			if b.size() > before {
				grown = true
				s := *st.sofar[g.k]
				b.state(&s)
				st.sofar[g.k] = &s
			}
		}
	}
}

// pkgLock takes the lock of held package k (one search summarises its callables at a time) and returns its release;
// it returns ctx's error, holding nothing, when ctx ended while it waited (the holder stops on the same ctx, so the
// wait ends with it).
//
// It cannot deadlock. A search takes a package's lock on entering one of its callables and holds it until that
// entry's summary returns, so the locks a search holds are the packages of the callables on its stack. A followed
// call goes from a body to a callable of the body's own package (the lock already held) or of a package that package
// imports, directly or through the types of the values it handles; Go's import graph is acyclic, so every search
// takes its locks in one order (importer before imported) and no two searches can each wait for a lock the other
// holds. For the same reason a recursive group never spans two packages: its search holds the one lock throughout.
func (sm *summarizer) pkgLock(ctx context.Context, k pkgKey) (func(), error) {
	sm.mu.Lock()
	l, ok := sm.locks[k]
	if !ok {
		l = new(sync.Mutex)
		sm.locks[k] = l
	}
	sm.mu.Unlock()
	l.Lock()
	if err := ctx.Err(); err != nil {
		l.Unlock()
		return nil, err
	}
	return l.Unlock, nil
}

// groupRounds is the fuse of a recursive group's rounds: beyond the first, one per row a round can add, which the
// group's bodies bound many times over (the operation summaries' recursionRounds, lang/opsummary_recursion.go, states
// the same bound per body). A summary only grows from one round to the next: each round is the same walk over
// summaries so far that grew.
func (sm *summarizer) groupRounds(group []pending) int {
	nodes := 0
	for _, g := range group {
		lp := sm.load(pkgKey{module: g.k.module, version: g.k.version, path: g.k.path, config: g.k.config}, g.m, g.cfg, true)
		if fd := lp.funcs[g.k.declName()]; fd != nil {
			ast.Inspect(fd, func(n ast.Node) bool {
				if n != nil {
					nodes++
				}
				return true
			})
		}
	}
	return 2*nodes + 64
}

// withOpen is s with open o added, in the summary's order of its opens.
func withOpen(s *lang.LibrarySummary, o lang.SummaryOpen) *lang.LibrarySummary {
	out := *s
	out.Open = append(slices.Clone(s.Open), o)
	slices.SortFunc(out.Open, func(a, b lang.SummaryOpen) int {
		return cmp.Or(cmp.Compare(a.Reason, b.Reason), cmp.Compare(a.About, b.About))
	})
	out.Open = slices.Compact(out.Open)
	return &out
}

// keep records s as callable k's summary for the run and returns the one recorded (another root's search may have
// recorded it meanwhile: the same summary).
func (sm *summarizer) keep(k sumKey, s *lang.LibrarySummary) *lang.LibrarySummary {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	if prev, ok := sm.sums[k]; ok {
		return prev
	}
	sm.sums[k] = s
	return s
}

// walkOne is callable k's summary from its body in search st, and the smallest order of an unsettled callable the
// walk met (noHit when none); a callable with no body to walk has an open summary.
func (sm *summarizer) walkOne(ctx context.Context, k sumKey, m *heldModule, cfg Config, st *sumSearch) (*lang.LibrarySummary, int, error) {
	lp := sm.load(pkgKey{module: k.module, version: k.version, path: k.path, config: k.config}, m, cfg, true)
	var fd *ast.FuncDecl
	// an open summary of a declared callable states its declared signature: a summary of the same callee under
	// another configuration, where it has a body, names its results (mergeSummaries)
	open := func(why model.Reason, about string) *lang.LibrarySummary {
		s := &lang.LibrarySummary{Read: []lang.CalleeName{k.callee()}, Open: []lang.SummaryOpen{{Reason: why, About: about}}}
		if fd != nil {
			s.Params, s.Variadic, s.Results = declaredSignature(lp.info, fd)
		}
		return s
	}
	if lp.pkg == nil {
		return open(lp.absent, lp.about), noHit, nil
	}
	if fd = lp.funcs[k.declName()]; fd == nil {
		return open(model.ReasonMissingDependency, k.text()+": the held package declares no such callable under "+k.config), noHit, nil
	}
	if fd.Body == nil {
		return open(model.ReasonDeclarationWithoutBody, k.text()+": declared without a body (assembly or a linkname)"), noHit, nil
	}
	if why, about, bad := lp.errorIn(fd); bad {
		// the body holds a syntax or type error: what it leaves untyped is not known
		return open(why, about), noHit, nil
	}
	sm.walked.Add(1)
	w := newWalk(ctx, sm, k, lp, fd, st)
	s, err := w.run()
	if err != nil {
		return nil, 0, err
	}
	if st.taken != nil {
		st.taken[k], st.met[k] = w.taken, w.met
	}
	return s, w.hit, nil
}

// cbInfo is one callback the body makes of an input.
type cbInfo struct {
	input  int32
	method *lang.CalleeName
	args   map[[2]int32]bool // (param, from)
	later  bool
}

// callbackKey is what makes two invocations of one call the same callback: the input, what of it is invoked (function:
// the value itself, else method) and whether after the call returned. A callee that invokes two methods of one input is
// two callbacks: were they one, the caller would state the first alone, and in a recursive group, where each round finds
// the rows in the order the round before left, which one is first would change with every round.
type callbackKey struct {
	call     *ast.CallExpr
	input    int32
	function bool
	method   lang.CalleeName
	later    bool
}

// walk is the summary of one body being computed.
type walk struct {
	ctx   context.Context
	sm    *summarizer
	key   sumKey
	lp    *loadedPkg
	fd    *ast.FuncDecl
	info  *types.Info
	stack *sumSearch // the root's search (summary)
	hit   int        // the smallest order of an unsettled callable of the search the walk met (noHit: none)
	// err is an error met where the walk has no error return (a concrete method's summary, concreteEffects): the pass
	// returns it
	err      error
	inputs   map[types.Object]int32
	vars     map[types.Object]srcs
	results  []types.Object // named results, in order
	callRes  map[*ast.CallExpr]map[int]srcs
	litRet   map[*ast.FuncLit]map[int]srcs
	outVars  map[types.Object]bool
	outCalls map[*ast.CallExpr]bool
	follow   map[*ast.CallExpr]bool
	callees  map[*ast.CallExpr]*lang.LibrarySummary // the followed library callees' summaries
	shapes   map[*ast.CallExpr]callShape            // their receivers and arguments
	met      map[sumKey]bool                        // the callables of its group it met, whose summaries so far it read
	taken    []taken                                // what it takes of its group's callables, in the emitting pass
	cbs      []*cbInfo
	cbAt     map[callbackKey]int // → callback index
	inGo     map[*ast.CallExpr]bool
	lits     []*ast.FuncLit                  // the body's function literals, in source order
	litsOf   map[types.Object][]*ast.FuncLit // the literals each local variable is assigned
	changed  bool
	emit     bool
	sum      sumBuild
}

func newWalk(ctx context.Context, sm *summarizer, k sumKey, lp *loadedPkg, fd *ast.FuncDecl, stack *sumSearch) *walk {
	w := &walk{ctx: ctx, sm: sm, key: k, lp: lp, fd: fd, info: lp.info, stack: stack, hit: noHit, inputs: map[types.Object]int32{},
		vars: map[types.Object]srcs{}, callRes: map[*ast.CallExpr]map[int]srcs{}, litRet: map[*ast.FuncLit]map[int]srcs{},
		outVars: map[types.Object]bool{}, outCalls: map[*ast.CallExpr]bool{}, follow: map[*ast.CallExpr]bool{},
		callees: map[*ast.CallExpr]*lang.LibrarySummary{}, shapes: map[*ast.CallExpr]callShape{}, cbAt: map[callbackKey]int{}, inGo: map[*ast.CallExpr]bool{}}
	w.met = map[sumKey]bool{}
	w.sum = newSumBuild()
	w.sum.read[k.callee()] = true
	if fd.Recv != nil {
		for _, n := range fd.Recv.List[0].Names {
			if o := w.info.Defs[n]; o != nil {
				w.inputs[o] = model.InputReceiver
			}
		}
	}
	i := int32(0)
	for _, f := range fd.Type.Params.List {
		if len(f.Names) == 0 {
			i++
			continue
		}
		for _, n := range f.Names {
			if o := w.info.Defs[n]; o != nil {
				w.inputs[o] = i
			}
			i++
		}
	}
	if fd.Type.Results != nil {
		for _, f := range fd.Type.Results.List {
			for _, n := range f.Names {
				w.results = append(w.results, w.info.Defs[n])
			}
		}
	}
	for o, in := range w.inputs {
		w.vars[o] = srcs{in: true}
	}
	w.litsOf = map[types.Object][]*ast.FuncLit{}
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			w.lits = append(w.lits, x)
		case *ast.AssignStmt:
			for i, l := range x.Lhs {
				id, isID := l.(*ast.Ident)
				if !isID || i >= len(x.Rhs) || len(x.Lhs) != len(x.Rhs) {
					continue
				}
				if fl, isLit := ast.Unparen(x.Rhs[i]).(*ast.FuncLit); isLit {
					o := w.info.Defs[id]
					if o == nil {
						o = w.info.Uses[id]
					}
					if o != nil {
						w.litsOf[o] = append(w.litsOf[o], fl)
					}
				}
			}
		case *ast.ValueSpec:
			for i, id := range x.Names {
				if i < len(x.Values) {
					if fl, isLit := ast.Unparen(x.Values[i]).(*ast.FuncLit); isLit && w.info.Defs[id] != nil {
						w.litsOf[w.info.Defs[id]] = append(w.litsOf[w.info.Defs[id]], fl)
					}
				}
			}
		}
		return true
	})
	return w
}

// run computes the summary: passes until no value gains a source, no value becomes out and no call becomes followed;
// then one emitting pass.
func (w *walk) run() (*lang.LibrarySummary, error) {
	for {
		if err := w.ctx.Err(); err != nil {
			return nil, err
		}
		w.changed = false
		if err := w.pass(); err != nil {
			return nil, err
		}
		w.backward()
		if !w.changed {
			break
		}
	}
	w.emit = true
	if err := w.pass(); err != nil {
		return nil, err
	}
	w.sum.noRet = w.neverReturns()
	return w.build(), nil
}

// pass walks every statement of the body (function literals' bodies included: their calls run when the literal is
// invoked).
func (w *walk) pass() error {
	var err error
	ast.Inspect(w.fd.Body, func(n ast.Node) bool {
		if err != nil {
			return false
		}
		switch x := n.(type) {
		case *ast.AssignStmt:
			w.assign(x)
		case *ast.ValueSpec:
			for i, name := range x.Names {
				if i < len(x.Values) {
					w.bind(w.info.Defs[name], w.eval(x.Values[i]), true)
				} else if len(x.Values) == 1 {
					w.bind(w.info.Defs[name], w.tuple(x.Values[0], i), true)
				}
			}
		case *ast.IncDecStmt:
			w.store(x.X, srcs{}, false)
		case *ast.RangeStmt:
			s := derived(w.eval(x.X))
			for _, e := range []ast.Expr{x.Key, x.Value} {
				if e != nil {
					w.store(e, s, false)
				}
			}
		case *ast.SendStmt:
			w.store(&ast.StarExpr{X: x.Chan}, w.eval(x.Value), false)
		case *ast.TypeSwitchStmt:
			w.typeSwitch(x)
		case *ast.ReturnStmt:
			w.ret(x)
		case *ast.GoStmt:
			w.inGo[x.Call] = true
		case *ast.CallExpr:
			if e := w.call(x); e != nil {
				err = e
			}
		case *ast.StarExpr, *ast.IndexExpr, *ast.SliceExpr, *ast.TypeAssertExpr, *ast.BinaryExpr, *ast.SelectorExpr:
			w.implicitPanic(n)
		}
		return true
	})
	if err == nil {
		err = w.err
	}
	return err
}
