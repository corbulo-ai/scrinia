package link

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Narrowing is what ParamStep found over the first round's merged facts: per unit (canonical position), its
// narrowed member calls (params_value.go), in (body key, op) order, and its nominal classes' members' overrides
// (params_overrides.go), in the order of its hierarchy rows. A unit with none is absent from each. The link units of
// the second round read their unit's (Step), each one's key holding them.
type Narrowing struct {
	Units     map[int][]NarrowedSite
	Overrides map[int][]NominalOverride
	// OverridesOpen counts the members of nominal classes whose linearisation is not all known and gives them no
	// replaced member.
	OverridesOpen int64
	// Open counts the parameters a member call is made on that stayed open, by why (for the run's coverage).
	Open map[string]int64
	// Narrowed counts the parameters whose classes the callers fix, the calls narrowed on them and the member reads
	// narrowed on them (a library class's field: params_rules.go).
	Params, Calls, Reads int64
	// Fused names the units whose parameter-classes work reached the ParamClassWork fuse, in unit order: a defect of
	// the index on that unit alone. Its parameters are open by the fuse (paramFused); a parameter of another unit is
	// open only when it takes from one of them.
	Fused []string
	// Work and Sites are those of the unit that charged the most work: its work units and the caller sites of its
	// parameters it visited (ParamClassWork's per-item measure).
	Work, Sites int64
}

// NarrowedSite is one member call on an untyped parameter whose classes the callers fix: the call op of the body,
// and per class the method its lookup finds by the call's member name (a repository method by its declaring
// symbol and key; a library class's method by the symbol a typed call of it names).
type NarrowedSite struct {
	Body    model.KeyHash
	Op      uint32
	Targets []NarrowedTarget
}

// NarrowedTarget is one method a narrowed call runs.
type NarrowedTarget struct {
	Pkg, Recv, Name string
	Ord             uint32
	Repo            bool
	Key             model.KeyHash // a repository method's declaration key
}

// paramLimits are the limits the step reads.
var paramLimits = []capacity.LimitID{capacity.ParamClassWork}

// ParamStep plans the parameter-classes unit over the units' parameter-class portions (portions, PortionStep), the
// first round's link outputs (links: the hierarchy rows the nominal overrides read), call layer (calls, one per plan
// position) and merged hierarchy (m): one unit for the repository, since a class passes from caller to callee across
// units. It reads no body: what it needs of one is in the body's unit's portion. Its output is the Narrowing (decoded
// with ReadNarrowing).
func ParamStep(in Input, scans, links, portions []run.Result, m *Merged, plan []int, calls []run.Result) (run.Step, error) {
	st, err := stamp()
	if err != nil {
		return run.Step{}, err
	}
	if len(plan) != len(calls) {
		return run.Step{}, fmt.Errorf("%d calls units planned but %d results", len(plan), len(calls))
	}
	if len(portions) != len(in.Units) {
		return run.Step{}, fmt.Errorf("%d units but %d parameter-class portions", len(in.Units), len(portions))
	}
	parts := append([][]byte{[]byte("link params"), capacity.KeyOf(paramLimits...)}, st...)
	// a result's failure, never its state: a reused unit and the one that ran are one output
	failed := func(r run.Result) []byte { return []byte{boolByte(r.State == run.StateFailed)} }
	for i := range in.Units {
		parts = append(parts, []byte(in.Units[i].Name), failed(links[i]), links[i].Output, failed(scans[i]), scans[i].Output,
			failed(portions[i]), portions[i].Output)
	}
	for k, r := range calls {
		parts = append(parts, []byte(fmt.Sprint(plan[k])), failed(r), r.Output)
	}
	for _, a := range m.Parts[structHierarchy] {
		parts = append(parts, a[:])
	}
	key := run.KeyOf(parts...)
	cost := int64(0)
	for i := range in.Units {
		cost += unitCost(&in.Units[i])
	}
	spec := run.Spec{
		ID:   run.UnitID{Step: model.StageLink, Kind: run.UnitGeneration, Name: "params"},
		Cost: cost,
		Key:  func([]run.Result) (run.Key, error) { return key, nil },
		Work: func(ctx context.Context, ru run.Unit, _ []run.Result) ([]byte, error) {
			n, err := paramClasses(ctx, ru, in, scans, links, portions, m, plan, calls)
			if err != nil {
				return nil, err
			}
			return json.Marshal(n)
		},
	}
	return run.Step{Stage: model.StageLink, Phase: "params", Memory: capacity.ResolveMemory, Units: []run.Spec{spec}}, nil
}

// ReadNarrowing decodes ParamStep's output.
func ReadNarrowing(out []byte) (*Narrowing, error) {
	var n Narrowing
	if err := json.Unmarshal(out, &n); err != nil {
		return nil, fmt.Errorf("%w: parameter classes: %w", store.ErrCorrupt, err)
	}
	return &n, nil
}

// demand is a parameter of a callable whose classes a narrowing needs: the callable's unit, key and position.
type demand struct {
	unit int
	key  model.KeyHash
	pos  uint32
}

// callSite is a call op of a body of a unit.
type callSite struct {
	unit int
	body model.KeyHash
	op   uint32
}

// candidate is a member call on a parameter: its site, the parameter and the member's name.
type candidate struct {
	site callSite
	of   demand
	name string
}

// paramState is a parameter's classes as the fixpoint has them, and the parameters whose classes join them.
type paramState struct {
	classes map[classRef]bool
	deps    map[demand]bool
	open    string // why it is open by itself; "" while it is not
	// via is the smallest own reason (open) among the open parameters it takes from, transitively; "" while none is.
	via string
}

// root is the parameter's own reason, else the one it takes from (via); "" when it is not open.
func (s *paramState) root() string {
	if s.open != "" {
		return s.open
	}
	return s.via
}

// why is why the parameter is open, as the run's coverage counts it; "" when it is not. One taken from another
// parameter states the root reason once, however long the chain it came through.
func (s *paramState) why() string {
	switch {
	case s.open != "":
		return s.open
	case s.via != "":
		return "a caller's parameter is open (" + s.via + ")"
	}
	return ""
}

// paramRun is one ParamStep run's state.
type paramRun struct {
	ru   run.Unit
	in   Input
	ux   *unitIndex
	repo map[string]bool
}

// paramClassWork is the work fuse of one unit's parameters (capacity.ParamClassWork); tests lower it.
var paramClassWork = capacity.Constant(capacity.ParamClassWork)

// paramFused is why a parameter of a unit whose work reached the fuse is open.
const paramFused = "work fuse of its unit (index defect)"

// paramFuse is the ParamClassWork fuse of each unit: the work its parameters charge, each visit of a caller site
// while they are expanded and each parameter they take from while they settle. A unit reaching it is a defect of the
// index on that unit alone (P7): every parameter of it is open (paramFused), and the trip is reported as a fuse
// defect. Reading the units' portions and the call layer is linear in the stored rows and charges nothing.
type paramFuse struct {
	ru      run.Unit // nil in tests: no report
	limit   int64
	work    []int64 // per unit position
	sites   []int64 // caller sites visited per unit position
	tripped []bool
}

func newParamFuse(ru run.Unit, units int) *paramFuse {
	return &paramFuse{ru: ru, limit: paramClassWork, work: make([]int64, units), sites: make([]int64, units), tripped: make([]bool, units)}
}

// charge charges n work units to unit u; false once its fuse has tripped (reported once).
func (f *paramFuse) charge(u int, n int64) bool {
	if f.tripped[u] {
		return false
	}
	f.work[u] += n
	if f.work[u] > f.limit {
		f.tripped[u] = true
		if f.ru != nil {
			f.ru.LimitHit(capacity.ParamClassWork, run.OutcomeFuseDefect)
		}
		return false
	}
	return true
}

// open makes every parameter of a tripped unit open by the fuse, whatever it settled to before its unit tripped:
// the same parameters are open on every run, wherever in the unit's work the fuse stopped it.
func (f *paramFuse) open(states map[demand]*paramState) {
	for d, s := range states {
		if f.tripped[d.unit] {
			s.open, s.via = paramFused, ""
		}
	}
}

// chargeSettle charges each parameter's unit the work settle does for it (one per parameter it takes from), in
// sorted order, before settle runs: a unit tripping here is open whole (open) before any class passes through it.
func (f *paramFuse) chargeSettle(states map[demand]*paramState) {
	for _, d := range sortedDemands(states) {
		if s := states[d]; s.open == "" && len(s.deps) > 0 {
			f.charge(d.unit, int64(len(s.deps)))
		}
	}
	f.open(states)
}

// report records in out the tripped units' names, and the work and caller sites of the unit that charged the most
// (the fuse's per-item measure: capacity.ParamClassWork's derivation).
func (f *paramFuse) report(in Input, out *Narrowing) {
	for u, t := range f.tripped {
		if t {
			out.Fused = append(out.Fused, in.Units[u].Name)
		}
		if f.work[u] > out.Work {
			out.Work, out.Sites = f.work[u], f.sites[u]
		}
	}
}

// unitFacts is one unit's portion as the step reads it: its direct calls by call site, and per body its arity and
// its member reads on a parameter.
type unitFacts struct {
	p     *paramPortion
	calls map[callOp]*argCall
	arity map[model.KeyHash]uint32
	reads map[model.KeyHash][]memberRow
}

// paramClasses runs the step over the units' portions (PortionStep): the candidates (member calls on a parameter, in
// the units whose calls name a fallback node), the direct call sites of every callable, the caller sets the call
// layer closes, the classes the callers pass (a fixpoint over the parameters callers pass on), then each candidate's
// methods.
func paramClasses(ctx context.Context, ru run.Unit, in Input, scans, links, portions []run.Result, m *Merged, plan []int,
	calls []run.Result) (out *Narrowing, err error) {
	pr := &paramRun{ru: ru, in: in, ux: newUnitIndex(in.Units), repo: map[string]bool{}}
	mods, err := newModules(in.Units, in.FileModules)
	if err != nil {
		return nil, err
	}
	for p := range mods.units {
		pr.repo[p] = true
	}
	out = &Narrowing{Units: map[int][]NarrowedSite{}, Open: map[string]int64{}}
	if out.Overrides, out.OverridesOpen, err = pr.nominalOverrides(ctx, scans, links, m); err != nil {
		return nil, err
	}
	// the direct call sites into each callable, the creations of each callable's value, the handings of a callable's
	// value to library calls whose rules invoke it, and the candidates: member calls on a parameter
	sites := map[demand][]callSite{} // pos 0: the callable's sites
	creations := map[demand][]callSite{}
	regs := map[demand][]ruleReg{}
	facts := make([]*unitFacts, len(portions))
	var cands []candidate
	for u, r := range portions {
		if r.State == run.StateFailed {
			continue // its link unit failed, or its portion: its calls pass no class (its callees' callers stay open)
		}
		p, err := readPortion(ctx, in.Reader, r.Output)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", r.ID.Name, err)
		}
		fx := &unitFacts{p: p, calls: map[callOp]*argCall{}, arity: map[model.KeyHash]uint32{}, reads: map[model.KeyHash][]memberRow{}}
		facts[u] = fx
		callee := func(e uint32) (demand, bool) {
			c := p.Callees[e]
			row, ok := pr.ux.row(c.Unit.id())
			return demand{unit: row, key: c.Key}, ok
		}
		for i := range p.Calls {
			c := &p.Calls[i]
			d, ok := callee(c.Callee)
			if !ok {
				continue
			}
			at := callOp{body: p.Bodies[c.Body], op: c.Op}
			fx.calls[at] = c
			sites[d] = append(sites[d], callSite{unit: u, body: at.body, op: at.op})
		}
		for _, c := range p.Creations {
			if d, ok := callee(c.Callee); ok {
				creations[d] = append(creations[d], callSite{unit: u, body: p.Bodies[c.Body], op: c.Op})
			}
		}
		for _, g := range p.Regs {
			if d, ok := callee(g.Callee); ok {
				regs[d] = append(regs[d], ruleReg{site: callSite{unit: u, body: p.Bodies[g.Body], op: g.Op}, passed: g.Passed, errorParams: g.ErrorParams})
			}
		}
		if p.Fallback {
			for _, x := range p.Members {
				k := p.Bodies[x.Body]
				cands = append(cands, candidate{site: callSite{unit: u, body: k, op: x.Op}, of: demand{unit: u, key: k, pos: x.Pos}, name: x.Name})
			}
		}
		for _, x := range p.Reads {
			k := p.Bodies[x.Body]
			fx.reads[k] = append(fx.reads[k], x)
		}
		for _, a := range p.Arity {
			fx.arity[p.Bodies[a.Body]] = a.Params
		}
	}
	// the member reads on the parameters of the functions handed to library calls whose rules invoke them
	// (params_rules.go)
	var reads []candidate
	for _, x := range sortedDemands(regKeys(regs)) {
		fx := facts[x.unit]
		if fx == nil {
			continue
		}
		for _, r := range fx.reads[x.key] {
			reads = append(reads, candidate{site: callSite{unit: x.unit, body: x.key, op: r.Op}, of: demand{unit: x.unit, key: x.key, pos: r.Pos}, name: r.Name})
		}
	}
	if len(cands) == 0 && len(reads) == 0 {
		return out, nil
	}
	closed, byValue, err := closedCallers(ctx, in, plan, calls)
	if err != nil {
		return nil, err
	}
	var seeds []demand
	for _, c := range cands {
		seeds = append(seeds, c.of)
	}
	for _, c := range reads {
		seeds = append(seeds, c.of)
	}
	fuse := newParamFuse(ru, len(in.Units))
	g := &callerGraph{closed: closed, byValue: byValue, sites: sites, creations: creations, regs: regs, facts: facts}
	states := pr.expand(seeds, g, fuse)
	fuse.chargeSettle(states)
	settle(states)
	fuse.report(in, out)
	res, err := newClassResolver(ctx, in, scans, m)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, res.close()) }()
	params := map[demand]bool{}
	for _, c := range cands {
		s := states[c.of]
		if why := s.why(); why != "" {
			out.Open[why]++
			continue
		}
		if len(s.classes) == 0 {
			out.Open["no class"]++
			continue
		}
		ts, why, err := res.methods(sortedClasses(s.classes), c.name)
		if err != nil {
			return nil, err
		}
		if why != "" {
			out.Open[why]++
			continue
		}
		params[c.of] = true
		out.Calls++
		out.Units[c.site.unit] = append(out.Units[c.site.unit], NarrowedSite{Body: c.site.body, Op: c.site.op, Targets: ts})
	}
	// a member read on such a parameter reads the member of each class: a library class's declared field, as a
	// typed read of it names it (a repository class's members are found by shape: not narrowed here)
	for _, c := range reads {
		s := states[c.of]
		if why := s.why(); why != "" {
			out.Open[why]++
			continue
		}
		if len(s.classes) == 0 {
			out.Open["no class"]++
			continue
		}
		var ts []NarrowedTarget
		for _, cl := range sortedClasses(s.classes) {
			if cl.Repo {
				ts = nil
				break
			}
			ts = append(ts, NarrowedTarget{Pkg: cl.Pkg, Recv: cl.Name, Name: c.name})
		}
		if len(ts) == 0 {
			out.Open["member read of a repository class"]++
			continue
		}
		params[c.of] = true
		out.Reads++
		out.Units[c.site.unit] = append(out.Units[c.site.unit], NarrowedSite{Body: c.site.body, Op: c.site.op, Targets: ts})
	}
	for _, ss := range out.Units {
		sort.Slice(ss, func(a, b int) bool {
			if ss[a].Body != ss[b].Body {
				return string(ss[a].Body[:]) < string(ss[b].Body[:])
			}
			return ss[a].Op < ss[b].Op
		})
	}
	out.Params = int64(len(params))
	return out, nil
}

// callerGraph is what the expansion reads of the units' portions and the call layer: per callable whose caller set
// the call layer closes (closed) or closes but for its value taken (byValue), its number of direct call sites; per
// callable, its direct call sites, the creations of its value and the handings of it to library rules; per unit, its
// portion's facts (nil for a failed one).
type callerGraph struct {
	closed, byValue  map[demand]int
	sites, creations map[demand][]callSite
	regs             map[demand][]ruleReg
	facts            []*unitFacts
}

// expand demands each seed parameter and expands every demanded one over its callers' arguments, in demand order: a
// caller's parameter passed on is demanded too. Each caller site visited is charged to the expanded parameter's unit
// (fuse); a parameter of a unit whose fuse has tripped is open by it (paramFused).
func (pr *paramRun) expand(seeds []demand, g *callerGraph, fuse *paramFuse) map[demand]*paramState {
	repo := func(p string) bool { return pr.repo[p] }
	states := map[demand]*paramState{}
	var work []demand
	need := func(d demand) {
		if _, ok := states[d]; !ok {
			states[d] = &paramState{classes: map[classRef]bool{}, deps: map[demand]bool{}}
			work = append(work, d)
		}
	}
	for _, d := range seeds {
		need(d)
	}
	for len(work) > 0 {
		d := work[0]
		work = work[1:]
		s := states[d]
		if fuse.tripped[d.unit] {
			s.open = paramFused
			continue
		}
		at := demand{unit: d.unit, key: d.key}
		n, ok := g.closed[at]
		if nv, taken := g.byValue[at]; !ok && taken && handedToRules(g.creations[at], g.regs[at]) {
			// open only for its value taken, and every value taken handed to a rule that invokes it: the rules'
			// invocations are callers passing the classes they state
			var arity uint32
			var has bool
			if fx := g.facts[at.unit]; fx != nil {
				arity, has = fx.arity[at.key]
			}
			if !has {
				s.open = "callee without a body"
				continue
			}
			cs, why := pr.ruleClasses(g.regs[at], d.pos, arity)
			if why != "" {
				s.open = why
				continue
			}
			for _, c := range cs {
				s.classes[c] = true
			}
			n, ok = nv, true
		}
		switch {
		case !ok:
			s.open = "callers not closed"
			continue
		case n != len(g.sites[at]):
			s.open = "callers not direct calls"
			continue
		case n == 0 && len(s.classes) == 0:
			s.open = "no caller"
			continue
		}
		for _, cs := range g.sites[at] {
			if !fuse.charge(d.unit, 1) {
				s.open = paramFused
				break
			}
			fuse.sites[d.unit]++
			c := g.facts[cs.unit].calls[callOp{body: cs.body, op: cs.op}]
			if c.NoBody {
				s.open = "caller without a body"
				break
			}
			if d.pos >= uint32(len(c.Args)) {
				s.open = "argument not bound by position"
				break
			}
			a := &c.Args[d.pos]
			cls, open := make([]classRef, 0, len(a.Classes)), a.Open
			for _, t := range a.Classes {
				cl, ok := t.resolve(repo)
				open = open || !ok
				cls = append(cls, cl)
			}
			if open {
				s.open = "argument of no class"
				break
			}
			for _, cl := range cls {
				s.classes[cl] = true
			}
			for _, q := range a.Params {
				dep := demand{unit: cs.unit, key: cs.body, pos: q}
				s.deps[dep] = true
				need(dep)
			}
		}
	}
	return states
}

// settle is the fixpoint: a parameter is open when one it takes from is; else it holds its own classes and those of
// the parameters it takes from. An open one takes the smallest root reason among the open parameters it takes from,
// transitively, stopping at a parameter open by its own reason (whose own dependencies it does not pass on).
//
// It is one semi-naive pass over the condensation of the take-from graph: the components (paramSCCs), each
// settled once after every component it takes from, so each dependency is charged once and the work is linear in the
// graph, where a pass of every parameter in sorted order repeated until nothing changed moved a class one step a
// pass. The members of a component take from each other, so they settle to one reason and one set of classes. The
// components are found and settled in sorted order (sortedDemands), so the result is the same on every run. Its work
// (one per parameter taken from) is charged before it runs (paramFuse.chargeSettle); it returns that work.
func settle(states map[demand]*paramState) (work int64) {
	for _, comp := range paramSCCs(states) {
		root, classes := "", map[classRef]bool{}
		in := make(map[demand]bool, len(comp))
		for _, d := range comp {
			in[d] = true
		}
		if len(comp) == 1 && states[comp[0]].open != "" {
			continue // open by its own reason: it takes nothing on
		}
		for _, d := range comp {
			s := states[d]
			for c := range s.classes {
				classes[c] = true
			}
			for _, dep := range sortedDemands(s.deps) {
				work++
				if in[dep] {
					continue
				}
				t := states[dep]
				if r := t.root(); r != "" {
					if root == "" || r < root {
						root = r
					}
					continue
				}
				for c := range t.classes {
					classes[c] = true
				}
			}
		}
		for _, d := range comp {
			s := states[d]
			if root != "" {
				s.via = root
			}
			for c := range classes {
				s.classes[c] = true
			}
		}
	}
	return work
}

// paramSCCs are the strongly connected components of the take-from graph of states (a parameter → each it takes
// from; one open by its own reason takes nothing on, so it has no edge out), in Tarjan's completion order: every
// component after each it takes from. Parameters and their dependencies are visited in sorted order; each
// component's members are sorted.
func paramSCCs(states map[demand]*paramState) [][]demand {
	ds := sortedDemands(states)
	ix := make(map[demand]int, len(ds))
	for i, d := range ds {
		ix[d] = i
	}
	succs := make([][]int, len(ds))
	for i, d := range ds {
		if s := states[d]; s.open == "" {
			for _, dep := range sortedDemands(s.deps) {
				if j, ok := ix[dep]; ok {
					succs[i] = append(succs[i], j)
				}
			}
		}
	}
	const none = -1
	index, low := make([]int, len(ds)), make([]int, len(ds))
	for i := range index {
		index[i] = none
	}
	onStack := make([]bool, len(ds))
	var stack []int
	next := 0
	var out [][]demand
	type frame struct{ v, i int }
	for root := range ds {
		if index[root] != none {
			continue
		}
		call := []frame{{v: root}}
		index[root], low[root] = next, next
		next++
		stack = append(stack, root)
		onStack[root] = true
		for len(call) > 0 {
			f := &call[len(call)-1]
			if f.i < len(succs[f.v]) {
				w := succs[f.v][f.i]
				f.i++
				switch {
				case index[w] == none:
					index[w], low[w] = next, next
					next++
					stack = append(stack, w)
					onStack[w] = true
					call = append(call, frame{v: w})
				case onStack[w]:
					low[f.v] = min(low[f.v], index[w])
				}
				continue
			}
			v := f.v
			call = call[:len(call)-1]
			if len(call) > 0 {
				p := call[len(call)-1].v
				low[p] = min(low[p], low[v])
			}
			if low[v] != index[v] {
				continue
			}
			var comp []demand
			for {
				w := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				onStack[w] = false
				comp = append(comp, ds[w])
				if w == v {
					break
				}
			}
			sort.Slice(comp, func(a, b int) bool { return ix[comp[a]] < ix[comp[b]] })
			out = append(out, comp)
		}
	}
	return out
}

// regKeys are the functions of rule registrations, as demands of no position.
func regKeys(regs map[demand][]ruleReg) map[demand]*paramState {
	out := make(map[demand]*paramState, len(regs))
	for d := range regs {
		out[d] = nil
	}
	return out
}

// handedToRules reports whether every creation of a function's value (creations) is one a library rule invokes
// (regs).
func handedToRules(creations []callSite, regs []ruleReg) bool {
	if len(regs) == 0 {
		return false
	}
	handed := map[callSite]bool{}
	for _, r := range regs {
		handed[r.site] = true
	}
	for _, c := range creations {
		if !handed[c] {
			return false
		}
	}
	return true
}

// positionalParams is how many positional parameters body f declares.
func positionalParams(f *fn) uint32 {
	n := uint32(0)
	o := &f.body.Ops
	for i, k := range o.Kind {
		if k == model.OpParam && model.ParamKind(o.Sub[i]) == model.ParamPositional {
			n++
		}
	}
	return n
}

// argAt is the argument call op c of body f binds to its callee's parameter at pos by position, as link's argument
// rows bind it (values): the call's pos-th argument, when no spread or keyword argument comes at or before it and
// its callee is a function or a method called on its receiver (a method expression passes its receiver among the
// arguments).
func argAt(f *fn, c, pos uint32) (uint32, bool) {
	o, b := &f.body.Ops, f.body
	if c >= uint32(len(o.Kind)) || o.Kind[c] != model.OpCall {
		return 0, false
	}
	ref := uint32(o.A[c])
	if ref >= uint32(len(o.Kind)) || o.Kind[ref] != model.OpFuncRef {
		return 0, false
	}
	if form := model.FuncRefForm(o.Sub[ref]); form != model.FuncRefFunction && form != model.FuncRefMethod {
		return 0, false
	}
	sp := o.Extra[c]
	if pos >= sp.N {
		return 0, false // no argument: the parameter's default or undefined
	}
	if k := b.FirstSpread(model.OpIx(c)); k >= 0 && uint32(k) <= pos {
		return 0, false
	}
	if k := b.FirstKeyword(model.OpIx(c)); k >= 0 && uint32(k) <= pos {
		return 0, false
	}
	return uint32(b.Operands[sp.Off+pos]), true
}

// closedCallers are, per callable whose caller set the call layer closes and whose callers are all direct calls
// (static rows from repository callables, no creation, no dispatch node, no library), the number of its call sites;
// and per callable whose caller set is open only because its value is taken (ReasonUsedAsValue: the call layer marks
// that reason last), the number of its direct call sites when its other rows are all creations of its value.
func closedCallers(ctx context.Context, in Input, plan []int, calls []run.Result) (closed, byValue map[demand]int, err error) {
	closed, byValue = map[demand]int{}, map[demand]int{}
	add := func(out map[demand]int, d demand, n int, direct bool) {
		if !direct {
			out[d] = -1 // a shard of it is not direct: never matches a count of sites
			return
		}
		if prev, ok := out[d]; ok {
			if prev >= 0 {
				out[d] = prev + n // a callable continued from the shard before
			}
			return
		}
		out[d] = n
	}
	for k, r := range calls {
		if r.State == run.StateFailed {
			continue
		}
		u := plan[k]
		c, err := readCalls(r.Output)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", r.ID.Name, err)
		}
		for _, a := range c.Reverse {
			if err := reversePortion(ctx, in.Reader, a, func(p *model.CallPortion) {
				nd, e := &p.Nodes, &p.Edges
				for j := range nd.Key {
					taken := nd.CallerCompl[j] == model.CompletenessOpen && nd.CallerReason[j] == model.ReasonUsedAsValue
					if nd.CallerCompl[j] == model.CompletenessOpen && !taken {
						continue
					}
					n, direct := 0, true
					for x := e.Off[j]; x < e.Off[j+1]; x++ {
						if taken && e.Aux[x]&model.AuxCreation != 0 {
							continue // a creation of its value: the rules handed it decide (handedToRules)
						}
						if e.Unit[x] == model.NoIndex || e.Kind[x] != model.EdgeKStatic || e.Compl[x] != model.CompletenessExact ||
							e.Aux[x]&(model.AuxCreation|model.AuxAlternative|model.AuxImplicit|model.AuxIterate) != 0 {
							direct = false
							break
						}
						n += int(e.Sites[x])
					}
					d := demand{unit: u, key: nd.Key[j]}
					if taken {
						add(byValue, d, n, direct)
					} else {
						add(closed, d, n, direct)
					}
				}
			}); err != nil {
				return nil, nil, err
			}
		}
	}
	return closed, byValue, nil
}

// reversePortion reads one reverse call-layer shard.
func reversePortion(ctx context.Context, rd store.Reader, a store.Addr, f func(*model.CallPortion)) error {
	m, err := rd.Source.Open(ctx, rd.Project, a)
	if err != nil {
		return &run.ToolError{Err: fmt.Errorf("opening call-layer portion %s: %w", a, err)}
	}
	i, ok := m.First(store.SecCallLayer)
	if !ok {
		return errors.Join(fmt.Errorf("%w: call-layer blob %s without its section", store.ErrCorrupt, a), m.Close())
	}
	var p model.CallPortion
	if err := m.View(i, store.SecCallLayer, &p); err != nil {
		return errors.Join(err, m.Close())
	}
	if len(p.Edges.Off) != len(p.Nodes.Key)+1 {
		return errors.Join(fmt.Errorf("%w: call-layer portion %s: %d offsets for %d callables", store.ErrCorrupt, a, len(p.Edges.Off), len(p.Nodes.Key)), m.Close())
	}
	f(&p)
	return m.Close()
}

func sortedDemands[V any](m map[demand]V) []demand {
	out := make([]demand, 0, len(m))
	for d := range m {
		out = append(out, d)
	}
	sort.Slice(out, func(a, b int) bool {
		x, y := out[a], out[b]
		if x.unit != y.unit {
			return x.unit < y.unit
		}
		if x.key != y.key {
			return string(x.key[:]) < string(y.key[:])
		}
		return x.pos < y.pos
	})
	return out
}

func sortedClasses(m map[classRef]bool) []classRef {
	out := make([]classRef, 0, len(m))
	for c := range m {
		out = append(out, c)
	}
	sort.Slice(out, func(a, b int) bool {
		x, y := out[a], out[b]
		if x.Pkg != y.Pkg {
			return x.Pkg < y.Pkg
		}
		if x.Name != y.Name {
			return x.Name < y.Name
		}
		return !x.Repo && y.Repo
	})
	return out
}
