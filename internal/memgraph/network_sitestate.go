package memgraph

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The call-site state payloads (catalog.SiteState: a state hook's state, kept per call site across the site's calls —
// a state or reducer hook, a store's create), linked once at publication beside the publish-subscribe rows
// (PubSubPayloads), as the same payload rows (NetworkPayloads) of the same hop (FamPayload). A site is a library call
// whose rows state its state's positions (model.SitePass):
//   - its setters: a result member (PassSiteSetter at a result: the pair's setter) read in the call's callable, or a
//     parameter of the function the call invokes (PassSiteSetter at a callback parameter: a store's set); its getters
//     (PassSiteGetter) and hooks (PassSiteHook) alike;
//   - the calls of each such function value wherever it goes: the value-calls question from its value nodes, as for a
//     callable taken as a value (the reach run's question of who calls F);
//   - what a setter's call writes: its argument 0, or, when that is a function value (an updater), what that function
//     returns, its parameter 0 receiving the state; at a site with a reducer (a PassSiteAction parameter) the argument
//     is the action the reducer's parameter receives, and the reducer's result is the state (the call's own rows);
//   - the state's readers: the reads of the value member of the call's result in its callable (PassSiteState at a
//     result), a parameter receiving the state (PassSiteState at a callback parameter: a reducer's state), a getter
//     call's result, a hook call's selector's parameter 0 and the hook call's result (the selector's result; the
//     state when it passes no selector).
//
// Every reader receives every source of the state: the call's initial value (its rows into the value member), its
// initialiser's and reducer's results and what the setter's calls write (at a reducer's site the setter's arguments
// reach only the reducer's action parameter). A site whose writers are not all known — a setter whose trajectory
// breaks or ends anywhere but at a call of it (a library invoking it, a value stored where no read is followed), a
// result that leaves its callable other than through a member read (passed, returned, stored, captured by a closure,
// a member written: a ref's) — gives each reader a row of Reason OpenDispatch from that value (AuxSourcesOpen): the
// reader's answers are open, never a closed set missing a write. A memory read below a parameter that receives the
// state or the action is open too (memcaller.go libraryCallers: a call-site state's position binds no caller's cell).
//
// A setter may write memory instead of a site state (model.AcrossLibrary.SetterIntoMemory: a promise executor's
// resolve into the promise's fulfilled value, its reject into its rejection cell): what each call of it passes is a
// payload row into the definitions the call makes on its write row's cells (SetterWrite, NetworkPayloads.Written),
// and the setter's value is one (Reason OpenDispatch) where its calls are not all followed. A read of those cells
// reaching the definitions takes the rows (origins: "memory a library call writes").

// AuxSourcesOpen is the Aux bit of a FamPayload edge into a call-site state's reader from a value whose calls (the
// setter) or uses (the hook's result) the index does not all follow: the reader's other writers are not known.
const AuxSourcesOpen uint32 = 1 << 27

// siteReader is one reader of a site's state: the callable, and its parameter (NoIndex for a value op) or the op whose
// value receives the state.
type siteReader struct {
	fn, param uint32
	op        model.OpIx
}

// siteState is what one site's rows and trajectories give: its readers, the sources of its state and the values the
// index does not all follow (open).
type siteState struct {
	readers  []siteReader  // the readers of the state
	actions  []siteReader  // the reducer parameters receiving what the setter's calls pass
	initial  []operandSite // the call's initial value and its initialiser's and reducer's results
	written  []operandSite // what the setter's calls write (actions at a reducer's site)
	open     []operandSite // values whose calls or uses are not all followed
	selected []siteSelect  // a hook call's result: its selector's result
	reducer  bool
	// the memory a setter the call makes writes (model.AcrossLibrary.SetterIntoMemory): the call, and per write row
	// what the setter's calls pass, or the setter's value where its calls are not all followed (open)
	fn     uint32
	call   model.OpIx
	writes []siteWritten
}

// siteWritten is one source of the memory a site's write row (model.AcrossLibrary.SetterWrite) defines: what a call
// of its setter passes, or (why OpenDispatch) the setter's value whose calls the index does not all follow.
type siteWritten struct {
	row  uint32
	data operandSite
	why  model.Reason
}

// memSetter is a setter value a site's call passes an invoked callable whose calls write memory: its row (a
// SetterIntoMemory row) and the parameter's value node.
type memSetter struct {
	row   int
	value uint32
}

// siteSelect is a hook call reading the state through a selector: the call, whose result is the selector's.
type siteSelect struct {
	call   siteReader
	result operandSite
}

// siteCalls are the calls of f whose library rows state a call-site state position, in op order.
func siteCalls(f *fnInfo) []model.OpIx {
	l := &f.x.Library
	var out []model.OpIx
	for n := range l.Call {
		site := model.SitePass(l.Pass[n]) && (l.End[n] == model.EndResult || l.End[n] == model.EndCallbackParam)
		if site && (len(out) == 0 || out[len(out)-1] != l.Call[n]) {
			out = append(out, l.Call[n])
		}
	}
	return out
}

// siteStatePayloads appends to rec.Payload the call-site state rows of every site of the held generation (above). The
// value-calls answers of every site's setter, getter and hook values are one relation (valueCallsOf): a trajectory
// several values share (a setter handed on through the same functions) is expanded once, not once per value.
func (gr *Graph) siteStatePayloads(ctx context.Context, rec *model.NetworkRecord) error {
	q, err := Query("value-calls")
	if err != nil {
		return err
	}
	own, err := gr.networkOwnOf(ctx)
	if err != nil {
		return err
	}
	var sites []*siteGathered
	var values []uint32
	for c, f := range gr.fns {
		if f == nil || f.absent {
			continue
		}
		for _, h := range own.site[uint32(c)] { // siteCalls(f), from its unit's portion (network_portions.go)
			if err := ctx.Err(); err != nil {
				return err
			}
			sg := gr.siteOf(uint32(c), f, h)
			sites = append(sites, sg)
			values = append(values, sg.values()...)
		}
	}
	slices.Sort(values)
	calls, err := gr.valueCallsOf(ctx, q, slices.Compact(values))
	if err != nil {
		return fmt.Errorf("memgraph: the calls of the call-site states' values: %w", err)
	}
	for _, sg := range sites {
		gr.siteFinish(sg, calls)
		sg.st.rows(&rec.Payload)
	}
	return nil
}

// rows appends st's payload rows to p: each reader's sources, and per value not all followed a row of Reason
// OpenDispatch into each reader.
func (st *siteState) rows(p *model.NetworkPayloads) {
	for _, w := range st.writes {
		addWritten(p, w.data, st.fn, st.call, w.row, w.why)
	}
	add := func(rs []siteReader, data []operandSite) {
		for _, r := range rs {
			for _, d := range data {
				addPayload(p, model.NoIndex, d, r.fn, r.param, r.op, WholeMember, model.ReasonInvalid)
			}
			for _, d := range st.open {
				addPayload(p, model.NoIndex, d, r.fn, r.param, r.op, WholeMember, model.ReasonOpenDispatch)
			}
		}
	}
	for _, s := range st.selected {
		addPayload(p, model.NoIndex, s.result, s.call.fn, s.call.param, s.call.op, WholeMember, model.ReasonInvalid)
	}
	if st.reducer {
		// what the setter's calls pass is the reducer's action; the state is the initial value and the reducer's results
		add(st.actions, st.written)
		add(st.readers, st.initial)
		return
	}
	add(st.readers, append(append([]operandSite(nil), st.initial...), st.written...))
}

// siteGathered is one site as its call's rows give it (siteOf): its state so far, and the setter, getter and hook
// values (and the setters writing memory) whose calls complete it (siteFinish).
type siteGathered struct {
	st                      *siteState
	f                       *fnInfo
	lo, hi                  int
	setters, getters, hooks []uint32
	memSetters              []memSetter
}

// values are the function values whose calls the site reads.
func (sg *siteGathered) values() []uint32 {
	out := slices.Concat(sg.setters, sg.getters, sg.hooks)
	for _, s := range sg.memSetters {
		out = append(out, s.value)
	}
	return out
}

// siteOf reads the site of call op h of callable c (f): its positions from the call's rows, and the values at them
// whose trajectories give the readers and the setters' calls (siteFinish).
func (gr *Graph) siteOf(c uint32, f *fnInfo, h model.OpIx) *siteGathered {
	st := &siteState{fn: c, call: h}
	l := &f.x.Library
	lo, hi := cellbind.LibRows(f.x, uint32(h))
	reads, escaped := memberReads(f, h)
	opened := false
	var setters, getters, hooks []uint32
	var memSetters []memSetter
	valueKey := map[model.KeyHash]bool{}
	for n := lo; n < hi; n++ {
		if l.End[n] == model.EndResult && l.Pass[n] == model.PassSiteState {
			valueKey[siteKey(l, n)] = true
		}
	}
	for n := lo; n < hi; n++ {
		switch {
		case l.End[n] == model.EndResult && model.SitePass(l.Pass[n]):
			key := siteKey(l, n)
			var nodes []model.OpIx
			if key == (model.KeyHash{}) {
				nodes = []model.OpIx{resultOp(f, h)} // the call's result itself (a store's hook)
			} else {
				nodes = reads[key]
				if escaped && !opened {
					// the result leaves the callable other than by a member read: its member may be read, or its
					// function called, where no row links it
					opened = true
					st.open = append(st.open, operandSite{fn: c, op: resultOp(f, h), slot: model.NoIndex})
				}
			}
			for _, r := range nodes {
				switch l.Pass[n] {
				case model.PassSiteState:
					st.readers = append(st.readers, siteReader{fn: c, param: model.NoIndex, op: r})
				case model.PassSiteSetter:
					setters = append(setters, f.value(uint32(r)))
				case model.PassSiteGetter:
					getters = append(getters, f.value(uint32(r)))
				case model.PassSiteHook:
					hooks = append(hooks, f.value(uint32(r)))
				case model.PassInvalid, model.PassValue, model.PassElement, model.PassKey, model.PassBelow, model.PassMade,
					model.PassExternal, model.PassAnyInput, model.PassFromPosition, model.PassAbsent, model.PassIndex,
					model.PassElemElement, model.PassElemKey, model.PassSiteAction:
				}
			}
		case l.End[n] == model.EndCallbackParam && model.SitePass(l.Pass[n]):
			gr.invokedRowCallables(f, n, func(g *fnInfo) {
				p, ok := g.params[l.Slot[n]]
				if !ok {
					return
				}
				gc := gr.callableOf(g)
				if l.SetterIntoMemory(n) {
					memSetters = append(memSetters, memSetter{row: n, value: g.value(p)})
					return
				}
				switch l.Pass[n] {
				case model.PassSiteState:
					st.readers = append(st.readers, siteReader{fn: gc, param: l.Slot[n], op: noOp})
				case model.PassSiteAction:
					st.reducer = true
					st.actions = append(st.actions, siteReader{fn: gc, param: l.Slot[n], op: noOp})
				case model.PassSiteSetter:
					setters = append(setters, g.value(p))
				case model.PassSiteGetter:
					getters = append(getters, g.value(p))
				case model.PassInvalid, model.PassValue, model.PassElement, model.PassKey, model.PassBelow, model.PassMade,
					model.PassExternal, model.PassAnyInput, model.PassFromPosition, model.PassAbsent, model.PassIndex,
					model.PassElemElement, model.PassElemKey, model.PassSiteHook:
				}
			})
		case l.End[n] == model.EndResult && l.Pass[n] == model.PassValue && l.From[n] != model.NoIndex && valueKey[siteKey(l, n)]:
			st.initial = append(st.initial, operandSite{fn: c, op: h, slot: l.From[n]}) // the initial value
		case l.End[n] == model.EndCallbackResult && (l.To[n] == model.NoIndex && l.Pass[n] == model.PassSiteState ||
			l.To[n] != model.NoIndex && l.Flags[n]&model.LibToMemory == 0 && valueKey[siteKey(l, n)]):
			// an initialiser's or a reducer's result: the state
			gr.invokedCallables(f, uint32(h), l.From[n], func(g *fnInfo) {
				if l.Slot[n] < g.n[7] {
					st.initial = append(st.initial, operandSite{fn: gr.callableOf(g), op: noOp, slot: l.Slot[n]})
				}
			})
		}
	}
	return &siteGathered{st: st, f: f, lo: lo, hi: hi, setters: setters, getters: getters, hooks: hooks, memSetters: memSetters}
}

// siteFinish completes site sg from the calls of its values (valueCallsOf): what its setters' calls write, its getter
// calls' and hook calls' readers, and per value whose calls are not all known an open row.
func (gr *Graph) siteFinish(sg *siteGathered, calls map[uint32]valueCallsAns) {
	st, l, lo, hi := sg.st, &sg.f.x.Library, sg.lo, sg.hi
	for _, s := range sg.setters {
		a := calls[s]
		if !a.closed {
			st.open = append(st.open, gr.valueSite(s))
		}
		for _, cl := range a.calls {
			gr.siteWrite(st, cl)
		}
	}
	for _, g := range sg.getters {
		a := calls[g]
		if !a.closed {
			st.open = append(st.open, gr.valueSite(g))
		}
		for _, cl := range a.calls {
			st.readers = append(st.readers, siteReader{fn: cl.fn, param: model.NoIndex, op: cl.op})
		}
	}
	for _, k := range sg.hooks {
		a := calls[k]
		if !a.closed {
			st.open = append(st.open, gr.valueSite(k))
		}
		for _, cl := range a.calls {
			gr.hookCall(st, cl)
		}
	}
	for _, s := range sg.memSetters {
		a := calls[s.value]
		closed, calls := a.closed, a.calls
		for w := lo; w < hi; w++ {
			if !l.SetterWrite(s.row, w) {
				continue
			}
			if !closed {
				st.writes = append(st.writes, siteWritten{row: uint32(w), data: gr.valueSite(s.value), why: model.ReasonOpenDispatch})
			}
			for _, cl := range calls {
				// the setter's argument 0 (a call passing none writes the absent value, which no row states as a source)
				if a, ok := gr.fns[cl.fn].b.CallOperand(cl.op, 3); ok && int(a) < len(gr.fns[cl.fn].b.Ops.Kind) {
					st.writes = append(st.writes, siteWritten{row: uint32(w), data: operandSite{fn: cl.fn, op: cl.op, slot: 3}})
				}
			}
		}
	}
}

// siteKey is the member key of site row n of l (zero: the result itself).
func siteKey(l *model.AcrossLibrary, n int) model.KeyHash {
	if l.Flags[n]&model.LibFieldPath == 0 {
		return model.KeyHash{}
	}
	return l.Field[n]
}

// resultOp is the op whose value is call op h's result 0: its Extract of slot 0, or the call itself.
func resultOp(f *fnInfo, h model.OpIx) model.OpIx {
	o := &f.b.Ops
	for j := int(h) + 1; j < len(o.Kind); j++ {
		if o.Kind[j] == model.OpExtract && o.A[j] == model.Operand(h) && o.B[j] == 0 {
			return model.OpIx(j)
		}
	}
	return h
}

// memberReads are the reads of a member of call op h's result in f, by the member's key (catalog.Key("field:" +
// name), a constant index's decimal text as its name): field reads and element reads at a constant index of the
// result, of a local holding it, or of its Extract of slot 0. escaped reports a use of the result that is no such
// read nor a local's definition holding it (an argument, a return, a store, a computed index): its members may be
// read where no row says.
func memberReads(f *fnInfo, h model.OpIx) (map[model.KeyHash][]model.OpIx, bool) {
	o := &f.b.Ops
	held := make([]bool, len(o.Kind)) // per op: its value is the call's result
	held[h] = true
	locals := map[model.Operand]bool{}
	for changed := true; changed; {
		changed = false
		for i, k := range o.Kind {
			if held[i] {
				continue
			}
			from := func(x model.Operand) bool { return x != model.NoOperand && int(x) < len(o.Kind) && held[x] }
			switch {
			case k == model.OpExtract && from(o.A[i]) && o.B[i] == 0:
				held[i], changed = true, true
			case k == model.OpUse && locals[o.A[i]]:
				held[i], changed = true, true
			case defines[k] && from(o.B[i]) && !locals[o.A[i]]:
				locals[o.A[i]], changed = true, true
			}
		}
	}
	out := map[model.KeyHash][]model.OpIx{}
	escaped := false
	isHeld := func(x model.Operand) bool { return x != model.NoOperand && int(x) < len(o.Kind) && held[x] }
	for i, k := range o.Kind {
		if held[i] {
			continue // the result itself, through an Extract or a local's use
		}
		uses := false
		model.ValueOperands(f.b, i, func(v model.OpIx, _ uint32) { uses = uses || int(v) < len(held) && held[v] })
		if !uses {
			continue
		}
		switch {
		case defines[k] && isHeld(o.B[i]):
		case (k == model.OpFieldRead || k == model.OpElemRead) && isHeld(o.A[i]):
			key, ok := memberKey(f, uint32(i))
			if !ok {
				escaped = true
				continue
			}
			out[key] = append(out[key], model.OpIx(i))
		default:
			escaped = true
		}
	}
	for i, k := range o.Kind {
		if k != model.OpClosure {
			continue
		}
		for _, x := range f.b.Operands[o.Extra[i].Off : o.Extra[i].Off+o.Extra[i].N] {
			escaped = escaped || locals[x] // a closure capturing a local holding the result
		}
	}
	for _, sp := range f.b.Blocks.Args {
		for _, x := range f.b.Operands[sp.Off : sp.Off+sp.N] {
			escaped = escaped || isHeld(x) // a returned or thrown value, a branch's value
		}
	}
	return out, escaped
}

// memberKey is the member key of field or element read op i of f (fieldKey of the member's name): its field's name,
// a constant string key's text, or — the one rule relating a tuple's elements to the members a rule names (a
// catalogue endpoint's At("0")) — a constant index's decimal text on a tuple-typed value: a tuple's element at a
// constant index is its member of that name, never the elements of a collection. ok false for any other index.
func memberKey(f *fnInfo, i uint32) (model.KeyHash, bool) {
	b := f.b
	o := &b.Ops
	if o.Kind[i] == model.OpFieldRead {
		s := model.SymIx(o.B[i])
		if s == model.NoSym || int(s) >= len(b.Syms.Name) || b.Syms.Name[s] == model.NoStr {
			return model.KeyHash{}, false
		}
		return fieldKey(b.Strings.At(b.Syms.Name[s])), true
	}
	if o.Kind[i] != model.OpElemRead {
		return model.KeyHash{}, false
	}
	x := o.B[i]
	if x == model.NoOperand || int(x) >= len(o.Kind) || o.Kind[x] != model.OpLiteral {
		return model.KeyHash{}, false
	}
	l := &b.Lits
	r := uint32(o.A[x])
	if r >= uint32(len(l.Kind)) {
		return model.KeyHash{}, false
	}
	tuple := false
	if base := o.A[i]; base != model.NoOperand && int(base) < len(o.Kind) {
		t := o.Type[base]
		tuple = t != model.NoType && int(t) < len(b.Types.Kind) && b.Types.Kind[t] == model.TypeTuple
	}
	switch l.Kind[r] {
	case model.LitString:
		if l.Text[r] != model.NoStr {
			return fieldKey(b.Strings.At(l.Text[r])), true
		}
	case model.LitInt:
		if tuple {
			return fieldKey(strconv.FormatInt(int64(l.Bits[r]), 10)), true
		}
	case model.LitFloat: // a number's value: Bits holds its binary64
		if v := math.Float64frombits(l.Bits[r]); tuple && v >= 0 && v == math.Trunc(v) && v < 1<<53 {
			return fieldKey(strconv.FormatInt(int64(v), 10)), true
		}
	case model.LitInvalid, model.LitBool, model.LitImaginary, model.LitNil, model.LitRegex, model.LitRune, model.LitUndefined:
	}
	return model.KeyHash{}, false
}

// siteCall is one call of a site's function value: its callable and op.
type siteCall struct {
	fn uint32
	op model.OpIx
}

// valueCallsAns is one function value's value-calls answer: the calls it reaches as their callee, in the order of
// their ends' nodes, and whether every trajectory of it is known to end at such a call or nowhere (valueCallsClosed,
// no break).
type valueCallsAns struct {
	calls  []siteCall
	closed bool
}

// valueCallsOf are the value-calls answers of the function values of values (sorted, each once), as one relation
// (Relation, under the run's relation limits and scratch: UseRelations): its shared tabulation answers each value as
// its own run would, a value it cannot answer so is asked alone, and each value's answer is its rows (ORACLE by
// construction, relation.go). A value's rows are read together (Each: in start order) and dropped once read.
func (gr *Graph) valueCallsOf(ctx context.Context, q *Desc, values []uint32) (map[uint32]valueCallsAns, error) {
	if len(values) == 0 {
		return nil, nil
	}
	if gr.relations.lim == nil || gr.relations.scratch == "" {
		return nil, fmt.Errorf("the value calls of %d call-site state values need the run's relation limits and scratch (UseRelations)", len(values))
	}
	rr, err := gr.Relation(ctx, q, values, gr.relations.lim, RelationConfig{Scratch: gr.relations.scratch})
	if err != nil {
		return nil, err
	}
	out := make(map[uint32]valueCallsAns, len(values))
	var rows []RelationRow
	settle := func() {
		if len(rows) > 0 {
			out[rows[0].Start] = gr.valueCallsFrom(rows)
			rows = rows[:0]
		}
	}
	err = rr.Each(func(r RelationRow) error {
		if len(rows) > 0 && rows[0].Start != r.Start {
			settle()
		}
		rows = append(rows, r)
		return nil
	})
	settle()
	err = errors.Join(err, rr.Close())
	if err != nil {
		return nil, err
	}
	for _, v := range values {
		if _, ok := out[v]; !ok {
			out[v] = valueCallsAns{closed: true} // no row: no end and no break, as its own run answers
		}
	}
	gr.prof.Count("site-state value-calls facts expanded", rr.Expanded+rr.SubFacts)
	gr.prof.Count("site-state values asked alone", rr.Alone)
	return out, nil
}

// valueCallsFrom is a value's value-calls answer from its relation rows: per end row its node's calls when an end is
// called, each once; closed when no row is a break and every end is a closed one.
func (gr *Graph) valueCallsFrom(rows []RelationRow) valueCallsAns {
	a := valueCallsAns{closed: true}
	for _, r := range rows {
		if r.Frontier {
			continue // a scoped run's frontier: value-calls has no scope, and a frontier is no end nor break of its answer
		}
		if r.Break {
			a.closed = false
			continue
		}
		called := false
		for _, e := range strings.Split(r.Text, "; ") {
			name := endName(e)
			if !valueCallsClosed[name] {
				a.closed = false
			}
			called = called || name == endCalled
		}
		if !called {
			continue
		}
		for _, call := range gr.endSites(r.Node, endCalled, nil) {
			_, op, ok := gr.opOf(call)
			if !ok {
				a.closed = false
				continue
			}
			sc := siteCall{fn: gr.Owner[call], op: model.OpIx(op)}
			if !slices.Contains(a.calls, sc) {
				a.calls = append(a.calls, sc)
			}
		}
	}
	return a
}

// valueSite is the payload data naming value node v itself (its op's own value).
func (gr *Graph) valueSite(v uint32) operandSite {
	_, op, _ := gr.opOf(v)
	return operandSite{fn: gr.Owner[v], op: model.OpIx(op), slot: model.NoIndex}
}

// siteWrite records what setter call cl writes into st: its argument 0, an updater's result (the updater's parameter 0
// then reads the state), or at a reducer's site the action.
func (gr *Graph) siteWrite(st *siteState, cl siteCall) {
	f := gr.fns[cl.fn]
	a, ok := f.b.CallOperand(cl.op, 3)
	if !ok || int(a) >= len(f.b.Ops.Kind) {
		return // no argument: the state becomes the absent value, which no row states as a source
	}
	if st.reducer || !gr.funcValued(f.value(uint32(a))) {
		st.written = append(st.written, operandSite{fn: cl.fn, op: cl.op, slot: 3})
		return
	}
	gr.invokedCallables(f, uint32(cl.op), 3, func(g *fnInfo) {
		gc := gr.callableOf(g)
		if g.n[7] > 0 {
			st.written = append(st.written, operandSite{fn: gc, op: noOp, slot: 0})
		}
		if _, ok := g.params[0]; ok {
			st.readers = append(st.readers, siteReader{fn: gc, param: 0, op: noOp})
		}
	})
}

// hookCall records hook call cl's readers into st: its selector's parameter 0 and, from the selector's result, the
// call's own; with no selector, the call's result is the state.
func (gr *Graph) hookCall(st *siteState, cl siteCall) {
	f := gr.fns[cl.fn]
	whole := siteReader{fn: cl.fn, param: model.NoIndex, op: cl.op}
	a, ok := f.b.CallOperand(cl.op, 3)
	if !ok || int(a) >= len(f.b.Ops.Kind) {
		st.readers = append(st.readers, whole)
		return
	}
	gr.invokedCallables(f, uint32(cl.op), 3, func(g *fnInfo) {
		gc := gr.callableOf(g)
		if _, ok := g.params[0]; ok {
			st.readers = append(st.readers, siteReader{fn: gc, param: 0, op: noOp})
		}
		if g.n[7] > 0 {
			st.selected = append(st.selected, siteSelect{call: whole, result: operandSite{fn: gc, op: noOp, slot: 0}})
		}
	})
}
