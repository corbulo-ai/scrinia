package memgraph

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// Which objects are looked up by one name of a request and again by another while the same request is answered: a check asks for the object
// that project_id names, the action works on the one that id names. Read in four steps, each over stored rows alone:
//   - the calls that are given what a request holds under a name (keyedValue: back from each argument, inside the function);
//   - the kind of object each looks up: the collection its callee reads with that argument, through the functions that pass it on, else the
//     last function it is passed to (lookupKinds);
//   - the routes whose handler, or what runs in front of it, comes to the function the call is in (routesTo: up the calls);
//   - per kind, the lookups of one route whose names differ.
//
// A value that a call gets in a way the steps do not follow (kept in a field, given to another function first) is no lookup here: the answer
// lists what it found and is never said to be all.

// keyed is what an argument holds of a request.
type keyed struct {
	keys   map[query.RequestKey]bool
	either bool
}

func (k *keyed) add(o keyed) {
	for r := range o.keys {
		if k.keys == nil {
			k.keys = map[query.RequestKey]bool{}
		}
		k.keys[r] = true
	}
	k.either = k.either || o.either
}

// twoKeyer is one run of the question.
type twoKeyer struct {
	gr     *Graph
	routes []uint32 // the route items, by their index in every set below
	serves map[uint32][]int
	front  map[uint32][]int
	kinds  map[uint32]map[string]bool // paramKinds of each parameter asked
	uses   map[uint32]paramUse
	// formed are the parameters of functions that answer a request by their form (readForms)
	formed map[uint32]bool
	from   map[uint32]keyedPart // fromRequest of each value asked
}

// lookup is a call given a part of a request by name.
type lookup struct {
	call   uint32
	keys   []query.RequestKey
	either bool
	kinds  map[string]bool
	routes map[int]bool // true: in front of the handler
}

// TwoKeys answers query.TwoKeysAnswer for the files whose path begins with in ("": all).
func (r *reader) TwoKeys(ctx context.Context, in string) (*query.TwoKeysAnswer, error) {
	return r.gr.twoKeys(ctx, in)
}

func (gr *Graph) twoKeys(ctx context.Context, in string) (*query.TwoKeysAnswer, error) {
	t := &twoKeyer{gr: gr, serves: map[uint32][]int{}, front: map[uint32][]int{}, kinds: map[uint32]map[string]bool{}, uses: map[uint32]paramUse{}, formed: map[uint32]bool{}, from: map[uint32]keyedPart{}}
	t.readRoutes()
	t.readForms()
	ans := &query.TwoKeysAnswer{}
	var all []*lookup
	for c, f := range gr.fns {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if f == nil || f.absent || f.x == nil || gr.testCode(uint32(c)) {
			continue
		}
		found := t.lookupsOf(f)
		if len(found) == 0 {
			continue
		}
		if in != "" {
			if _, file, _, err := gr.callableNames(ctx, uint32(c)); err != nil {
				return nil, err
			} else if !strings.HasPrefix(file, in) {
				continue
			}
		}
		ans.Lookups += len(found)
		routes := t.routesTo(uint32(c))
		if len(routes) == 0 {
			ans.Unrouted += len(found)
			continue
		}
		for _, l := range found {
			l.routes = routes
			all = append(all, l)
		}
	}
	rows, paired := t.pairs(all)
	ans.Single = len(all) - paired
	for _, r := range rows {
		ans.Rows = append(ans.Rows, t.rowOf(r))
	}
	return ans, nil
}

// readRoutes reads the HTTP routes: which function serves each, and which run in front of it.
func (t *twoKeyer) readRoutes() {
	gr := t.gr
	handlers := func(item uint32, visit func(c uint32)) {
		gr.Fwd.Edges(item, FamHandler, func(e uint32) {
			if c := gr.Fwd.To[e]; gr.Kinds[c] == KindCallable {
				visit(c)
			}
		})
	}
	for n, k := range gr.Kinds {
		if k != KindWiring {
			continue
		}
		w, i, ok := gr.wiringOf(uint32(n))
		if !ok {
			continue
		}
		served := false
		handlers(uint32(n), func(c uint32) { served = served || gr.routeHandlers[c] && w.Entry[i] == model.EntryHTTPRoute })
		if !served {
			continue
		}
		at := len(t.routes)
		t.routes = append(t.routes, uint32(n))
		handlers(uint32(n), func(c uint32) { t.serves[c] = append(t.serves[c], at) })
		gr.Fwd.Edges(uint32(n), FamWrappedBy, func(e uint32) {
			handlers(gr.Fwd.To[e], func(c uint32) { t.front[c] = append(t.front[c], at) })
		})
	}
}

// requestParts are the members by which a request is read in parts, whoever declares it: a router of the program's own, a procedure of a library
// that no rule is of ({ input, ctx }).
var requestParts = map[string]model.InputSource{"params": model.InputPath, "query": model.InputQuery, "searchParams": model.InputQuery, "body": model.InputBody,
	"input": model.InputBody, "rawInput": model.InputBody, "headers": model.InputHeader, "cookies": model.InputCookie}

// readForms adds the functions that answer a request by their form: no function of the program calls it, no route names it, and a parameter of it is
// read in the parts of a request. It is a form, never proof. Each is a route of its own, with nothing known to run in front of it.
func (t *twoKeyer) readForms() {
	gr := t.gr
	for c, f := range gr.fns {
		n := uint32(c)
		if f == nil || f.absent || f.x == nil || gr.testCode(n) || len(t.serves[n]) > 0 {
			continue
		}
		var of []uint32
		for i, k := range f.b.Ops.Kind {
			if k != model.OpFieldRead {
				continue
			}
			if name, ok := gr.memberName(f.value(uint32(i))); !ok || requestParts[name] == model.InputInvalid {
				continue
			}
			if p, ok := t.paramRead(f, uint32(f.b.Ops.A[i])); ok {
				of = append(of, f.value(p))
			}
		}
		if len(of) == 0 {
			continue
		}
		called := false
		gr.eachEdge(&gr.Rev, n, graphaccess.FamCall, func(a *Adj, e uint32) { // where it is made is no call of it
			called = called || a.Aux[e]&model.AuxCreation == 0 && !gr.testCode(a.To[e])
		})
		if called {
			continue
		}
		for _, p := range of {
			t.formed[p] = true
		}
		t.serves[n] = append(t.serves[n], len(t.routes))
		t.routes = append(t.routes, n)
	}
}

// paramRead is the parameter that value v of f is, through locals set once.
func (t *twoKeyer) paramRead(f *fnInfo, v uint32) (uint32, bool) {
	gr := t.gr
	for seen := map[uint32]bool{}; !seen[v]; {
		seen[v] = true
		if int(v) >= len(f.b.Ops.Kind) {
			return 0, false
		}
		k := f.b.Ops.Kind[v]
		if k == model.OpParam {
			return v, true
		}
		if k != model.OpUse && k != model.OpDefine && k != model.OpAssign {
			return 0, false
		}
		to, n := uint32(0), 0
		gr.Rev.Edges(f.value(v), graphaccess.FamDefUse, func(e uint32) { to, n = gr.Rev.To[e], n+1 })
		if n != 1 || gr.Owner[to] != gr.Owner[f.value(v)] || gr.Kinds[to] != KindValue {
			return 0, false
		}
		v = to - f.off[0]
	}
	return 0, false
}

// routesTo are the routes that come to callable c: by what serves them, or by what runs in front of it (true).
func (t *twoKeyer) routesTo(c uint32) map[int]bool {
	out := map[int]bool{}
	seen, queue := map[uint32]bool{c: true}, []uint32{c}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		for _, r := range t.front[n] {
			out[r] = true
		}
		for _, r := range t.serves[n] {
			out[r] = out[r]
		}
		t.gr.eachEdge(&t.gr.Rev, n, graphaccess.FamCall, func(a *Adj, e uint32) {
			if m := a.To[e]; t.gr.Kinds[m] == KindCallable && !seen[m] && !t.gr.testCode(m) {
				seen[m] = true
				queue = append(queue, m)
			}
		})
	}
	return out
}

// lookupsOf are f's calls that are given a part of a request by name.
func (t *twoKeyer) lookupsOf(f *fnInfo) []*lookup {
	var out []*lookup
	memo := map[uint32]map[query.RequestKey]bool{}
	for i, k := range f.b.Ops.Kind {
		if k != model.OpCall {
			continue
		}
		call := f.value(uint32(i))
		if _, _, read := t.fromRequest(f, uint32(i)); read {
			continue // the read itself, not a store's get(id)
		}
		var held keyed
		kinds := map[string]bool{}
		for j, s := range shapeOf(f.b, uint32(i), false).args {
			v, ok := f.b.CallOperand(model.OpIx(i), s)
			if !ok {
				continue
			}
			got := t.keyedValue(f, uint32(v), memo)
			if len(got.keys) == 0 {
				continue
			}
			of := t.lookupKinds(f, uint32(i), uint32(j))
			if len(of) == 0 {
				continue // it looks nothing up
			}
			held.add(got)
			maps.Copy(kinds, of)
		}
		if len(held.keys) == 0 {
			continue
		}
		keys := slices.Collect(maps.Keys(held.keys))
		slices.SortFunc(keys, func(a, b query.RequestKey) int {
			return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Source, b.Source))
		})
		out = append(out, &lookup{call: call, keys: keys, either: held.either, kinds: kinds})
	}
	return out
}

// keyedValue is what value v of f holds of a request by name: a read by name of the request, whatever is computed from one, one of several (a
// join), and what is put into an object or a list that is handed on ({where: {id: x}}). Every value it is made of is visited once, however far.
func (t *twoKeyer) keyedValue(f *fnInfo, v uint32, memo map[uint32]map[query.RequestKey]bool) keyed {
	out := keyed{keys: t.namesIn(f, v, memo, func(uint32) {})}
	if len(out.keys) < 2 {
		return out
	}
	t.namesIn(f, v, nil, func(join uint32) { // one of several: two values of a join each hold a name that those before do not
		held, more := map[query.RequestKey]bool{}, 0
		for _, in := range t.madeOf(f, join).from {
			n := len(held)
			maps.Copy(held, t.namesIn(f, in, memo, func(uint32) {}))
			if len(held) > n {
				more++
			}
		}
		out.either = out.either || more > 1
	})
	return out
}

// namesIn are the names of a request that value v of f holds, and joined is called for each join among the values it is made of. memo holds the
// answers of f (nil: visit them again).
func (t *twoKeyer) namesIn(f *fnInfo, v uint32, memo map[uint32]map[query.RequestKey]bool, joined func(uint32)) map[query.RequestKey]bool {
	if got, ok := memo[v]; ok {
		return got
	}
	out := map[query.RequestKey]bool{}
	seen, queue := map[uint32]bool{v: true}, []uint32{v}
	for len(queue) > 0 {
		u := queue[0]
		queue = queue[1:]
		if src, prefix, ok := t.fromRequest(f, u); ok {
			if name := strings.ReplaceAll(prefix, nameEnd, "."); name != "" {
				out[query.RequestKey{Source: src, Name: name}] = true
			}
			continue
		}
		of := t.madeOf(f, u)
		if of.join {
			joined(u)
		}
		for _, w := range of.from {
			if !seen[w] {
				seen[w] = true
				queue = append(queue, w)
			}
		}
	}
	if memo != nil {
		memo[v] = out
	}
	return out
}

// made is what a value is made of: the values of the same function that it holds, and whether it is one of them (a join).
type made struct {
	from []uint32
	join bool
}

// madeOf is what value v of f is made of, one step back.
func (t *twoKeyer) madeOf(f *fnInfo, v uint32) made {
	gr, o := t.gr, &f.b.Ops
	n := f.value(v)
	var out made
	from := func(to uint32) {
		if gr.Owner[to] == gr.Owner[n] && gr.Kinds[to] == KindValue {
			out.from = append(out.from, to-f.off[0])
		}
	}
	back := func(fam graphaccess.Family) {
		gr.Rev.Edges(n, fam, func(e uint32) { from(gr.Rev.To[e]) })
	}
	operands := func(roles ...model.OperandRole) {
		gr.Rev.Edges(n, graphaccess.FamOperand, func(e uint32) {
			if slices.Contains(roles, model.OperandRole(gr.Rev.Aux[e])) {
				from(gr.Rev.To[e])
			}
		})
	}
	if int(v) >= len(o.Kind) || o.Kind[v] == model.OpMerge { // a local that the branches before set each has no operation
		out.join = true
		back(graphaccess.FamMerge)
		operands(model.RoleFlow)
		return out
	}
	switch o.Kind[v] {
	case model.OpUse, model.OpConvert, model.OpOperator, model.OpExtract, model.OpAwait, model.OpTypeAssert, model.OpDefine, model.OpAssign:
		back(graphaccess.FamDefUse)
		operands(model.RoleFlow, model.RoleStored)
	case model.OpCall:
		back(FamLibFlow) // a library's: params[:id].to_i
	case model.OpConstructObject, model.OpConstructCollection:
		back(FamPutInto)
		gr.Fwd.Edges(n, graphaccess.FamOperand, func(e uint32) { // the members a literal sets
			w := gr.Fwd.To[e]
			if g, i, ok := gr.opOf(w); ok && g == f && o.Kind[i] == model.OpFieldWrite && uint32(o.A[i]) == v {
				from(f.value(uint32(o.C[i])))
			}
		})
		gr.Rev.Edges(n, graphaccess.FamOperand, func(e uint32) { from(gr.Rev.To[e]) })
	case model.OpInvalid, model.OpAddrElem, model.OpAddrField, model.OpAddrGlobal, model.OpAddrLocal, model.OpAppend, model.OpCaptureIn,
		model.OpCatch, model.OpChanClose, model.OpChanMake, model.OpChanRecv, model.OpChanSend, model.OpCleanup, model.OpClosure, model.OpCopyElems,
		model.OpCopyMembers, model.OpElemRead, model.OpElemWrite, model.OpFieldRead, model.OpFieldWrite, model.OpFuncRef,
		model.OpGlobalRead, model.OpGlobalWrite, model.OpInvalidate, model.OpIterDerived, model.OpIterElem, model.OpIterKey, model.OpIterNext, model.OpLiteral,
		model.OpLoad, model.OpMerge, model.OpOpaqueCall, model.OpOpaqueStmt, model.OpOpaqueValue, model.OpParam, model.OpRecover, model.OpSlice, model.OpStore,
		model.OpYield, model.OpZero:
	}
	return out
}

// fromRequest reports whether value v of f is a request, a part of it, or what was read out of one by name: where from, and the names, the
// outermost first ("": the whole of it).
func (t *twoKeyer) fromRequest(f *fnInfo, v uint32) (source, names string, ok bool) {
	n := f.value(v)
	if got, done := t.from[n]; done {
		return got.source, got.names, got.ok
	}
	t.from[n] = keyedPart{} // one that is made of itself is none
	source, names, ok = t.partOf(f, v)
	t.from[n] = keyedPart{source, names, ok}
	return source, names, ok
}

// keyedPart is what fromRequest says of a value.
type keyedPart struct {
	source, names string
	ok            bool
}

// partOf is fromRequest of a value not asked before.
func (t *twoKeyer) partOf(f *fnInfo, v uint32) (source, names string, ok bool) {
	if int(v) >= len(f.b.Ops.Kind) {
		return "", "", false
	}
	gr, o := t.gr, &f.b.Ops
	n := f.value(v)
	if in := gr.inputOf[n]; len(in) > 0 && requestSource(in) {
		return sourceName(in), gr.readName(n), true
	}
	base := model.NoOperand
	switch k := o.Kind[v]; {
	case k == model.OpFieldRead || k == model.OpElemRead || k == model.OpConvert || k == model.OpAwait:
		base = o.A[v]
	case k == model.OpUse:
		var only []uint32
		gr.Rev.Edges(n, graphaccess.FamDefUse, func(e uint32) { only = append(only, gr.Rev.To[e]) })
		if len(only) == 1 && gr.Owner[only[0]] == gr.Owner[n] && gr.Kinds[only[0]] == KindValue {
			return t.fromRequest(f, only[0]-f.off[0])
		}
		return "", "", false
	case k == model.OpDefine || k == model.OpAssign: // a local, or a name that a parameter is taken apart into
		var only []uint32
		gr.Rev.Edges(n, graphaccess.FamOperand, func(e uint32) {
			if model.OperandRole(gr.Rev.Aux[e]) == model.RoleStored {
				only = append(only, gr.Rev.To[e])
			}
		})
		if len(only) == 1 && gr.Owner[only[0]] == gr.Owner[n] && gr.Kinds[only[0]] == KindValue {
			return t.fromRequest(f, only[0]-f.off[0])
		}
		return "", "", false
	case k == model.OpParam:
		if t.formed[n] {
			return "", "", true
		}
		if !gr.routeHandlers[gr.Owner[n]] {
			return "", "", false
		}
		return "", gr.boundName(f, v), true // a handler's own parameter: a request, or what the framework binds to its name
	case k == model.OpCall && gr.readName(n) != "":
		base = o.B[v]
		if base == model.NoOperand {
			if a := shapeOf(f.b, v, false).args; len(a) > 1 { // getQuery(event, "name"); in get(id) the one argument is the name
				x, _ := f.b.CallOperand(model.OpIx(v), a[0])
				base = x
			}
		}
	case k == model.OpCall: // what a library takes out of the request and is read by name again (permit), or a helper of the program gives
		if src, names, ok := t.givenBack(f, v); ok {
			return src, names, true
		}
		if lo, hi := cellbind.LibRows(f.x, v); lo == hi || o.B[v] == model.NoOperand {
			return "", "", false
		}
		base = o.B[v]
		if src, names, ok := t.fromRequest(f, uint32(base)); ok && names == "" {
			return src, names, true
		}
		return "", "", false
	}
	if base == model.NoOperand {
		return "", "", false
	}
	src, above, ok := t.fromRequest(f, uint32(base))
	if !ok {
		return "", "", false
	}
	name := gr.readName(n)
	if p, ok := t.paramRead(f, uint32(base)); ok && t.formed[f.value(p)] && above == "" && o.Kind[v] == model.OpFieldRead {
		member, _ := gr.memberName(n)
		if part := requestParts[member]; part != model.InputInvalid {
			return part.String(), "", true // the part, not yet a name in it
		}
		return "", "", false // another member of what the function is given: the session, the context
	}
	switch {
	case name == "":
		return src, above, true
	case above == "":
		return src, name, true
	}
	return src, above + nameEnd + name, true
}

// givenBack is fromRequest of what call v of f gives, where its one callee is a function of the repository that gives a part of the request.
func (t *twoKeyer) givenBack(f *fnInfo, v uint32) (source, names string, ok bool) {
	gr := t.gr
	var of []*fnInfo
	gr.bindCallees(f.value(v), func(c callee) { of = append(of, c.f) })
	if len(of) != 1 {
		return "", "", false
	}
	g := of[0]
	n := 0
	gr.eachReturned(g, func(r uint32) {
		if n++; n == 1 {
			source, names, ok = t.fromRequest(g, r)
		}
	})
	return source, names, ok && n == 1
}

// eachReturned visits the ops of g whose values its first result is.
func (gr *Graph) eachReturned(g *fnInfo, visit func(op uint32)) {
	for i := range g.b.Ops.Kind {
		n := g.value(uint32(i))
		gr.Fwd.Edges(n, FamReturn, func(e uint32) {
			if gr.Fwd.Slot[e] == 0 {
				visit(uint32(i))
			}
		})
	}
}

// requestSources are the parts of a request, and the whole of it.
var requestSources = []model.InputSource{model.InputPath, model.InputQuery, model.InputBody, model.InputHeader, model.InputCookie, model.InputForm, model.InputRequest}

// requestSource reports whether inputs are of a request, and sourceName their name where there is one.
func requestSource(in []model.InputSource) bool {
	return slices.ContainsFunc(in, func(s model.InputSource) bool { return slices.Contains(requestSources, s) })
}

func sourceName(in []model.InputSource) string {
	if len(in) != 1 {
		return ""
	}
	return in[0].String()
}

// lookupNames begin the names of functions that give the object which a value names, where no collection that is read is known.
var lookupNames = []string{"find", "get", "load", "fetch", "lookup", "retrieve", "resolve", "read", "query", "by", "select", "require"}

// lookupKinds are the kinds of object that call i of f looks up by its argument j: by their collections, as far as they are known, else by the
// functions that are named as if they did ("" of none: the call looks nothing up).
func (t *twoKeyer) lookupKinds(f *fnInfo, i, j uint32) map[string]bool {
	gr := t.gr
	call := f.value(i)
	out := map[string]bool{}
	gr.Fwd.Edges(call, FamStoreTouch, func(e uint32) { out[gr.persistName(gr.Fwd.To[e])] = true })
	if len(out) > 0 {
		return out
	}
	slots := shapeOf(f.b, i, false).args
	if int(j) >= len(slots) {
		return nil
	}
	v, ok := f.b.CallOperand(model.OpIx(i), slots[j])
	if !ok {
		return nil
	}
	gr.eachEdge(&gr.Fwd, f.value(uint32(v)), FamArg, func(a *Adj, e uint32) { // a call of one of several candidates too
		if a.Slot[e] == call {
			maps.Copy(out, t.paramKinds(a.To[e]))
		}
	})
	return stored(out)
}

// stored are the collections among kinds, where there are any; else the functions (marked by functionKind).
func stored(kinds map[string]bool) map[string]bool {
	of := map[string]bool{}
	for k := range kinds {
		if !strings.HasPrefix(k, functionKind) {
			of[k] = true
		}
	}
	if len(of) > 0 {
		return of
	}
	return kinds
}

// functionKind stands before the name of a function that is a kind: no collection that it reads is known.
const functionKind = "function "

// paramKinds are the kinds of object that parameter p (an op's value node) names where it is used: in its function, and in each function it is
// handed on to, however many.
func (t *twoKeyer) paramKinds(p uint32) map[string]bool {
	if got, ok := t.kinds[p]; ok {
		return got
	}
	out := map[string]bool{}
	seen, queue := map[uint32]bool{p: true}, []uint32{p}
	for len(queue) > 0 {
		of := t.usesOf(queue[0])
		queue = queue[1:]
		maps.Copy(out, of.kinds)
		for _, q := range of.to {
			if !seen[q] {
				seen[q] = true
				queue = append(queue, q)
			}
		}
	}
	t.kinds[p] = stored(out)
	return t.kinds[p]
}

// paramUse is what one function does with its parameter: the kinds of object it names there, and the parameters it is handed on to.
type paramUse struct {
	kinds map[string]bool
	to    []uint32
}

func (t *twoKeyer) usesOf(p uint32) paramUse {
	if got, ok := t.uses[p]; ok {
		return got
	}
	gr := t.gr
	out := paramUse{kinds: map[string]bool{}}
	f, _, ok := gr.opOf(p)
	if !ok || f.absent || f.x == nil {
		return out
	}
	held, queue := map[uint32]bool{p: true}, []uint32{p}
	take := func(m uint32) {
		if gr.Kinds[m] == KindValue && gr.Owner[m] == gr.Owner[p] && !held[m] {
			held[m] = true
			queue = append(queue, m)
		}
	}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		gr.Fwd.Edges(n, graphaccess.FamDefUse, func(e uint32) { take(gr.Fwd.To[e]) })
		gr.Fwd.Edges(n, graphaccess.FamMerge, func(e uint32) { take(gr.Fwd.To[e]) })
		gr.Fwd.Edges(n, FamLibFlow, func(e uint32) { take(gr.Fwd.To[e]) })
		gr.Fwd.Edges(n, FamPutInto, func(e uint32) { take(gr.Fwd.To[e]) })
		gr.Fwd.Edges(n, graphaccess.FamOperand, func(e uint32) {
			u, role := gr.Fwd.To[e], model.OperandRole(gr.Fwd.Aux[e])
			if gr.Kinds[u] != KindValue {
				return
			}
			switch _, w, _ := gr.opOf(u); {
			case role == model.RoleFlow:
				take(u)
			case role == model.RoleStored && f.b.Ops.Kind[w] == model.OpFieldWrite:
				take(f.value(uint32(f.b.Ops.A[w]))) // a member of a literal that is handed on
			case role == model.RoleArg:
				gr.Fwd.Edges(u, FamStoreTouch, func(s uint32) { out.kinds[gr.persistName(gr.Fwd.To[s])] = true })
			}
		})
		gr.eachEdge(&gr.Fwd, n, FamArg, func(a *Adj, e uint32) { out.to = append(out.to, a.To[e]) })
	}
	if name := t.functionName(gr.Owner[p]); slices.ContainsFunc(lookupNames, func(w string) bool { return strings.HasPrefix(strings.ToLower(name), w) }) {
		out.kinds[functionKind+strings.TrimRight(name, "!?")] = true
	}
	t.uses[p] = out
	return out
}

// functionName is the last part of callable c's name.
func (t *twoKeyer) functionName(c uint32) string {
	_, _, name, err := t.gr.callableNames(context.Background(), c)
	if err != nil {
		return ""
	}
	name, _, _ = strings.Cut(name, "(")
	return name[strings.LastIndexAny(name, ".#:")+1:]
}

// names are l's keys, each with the part of the request it is in, as one text.
func (l *lookup) names() string {
	var of []string
	for _, k := range l.keys {
		of = append(of, k.Source+" "+k.Name)
	}
	return strings.Join(of, nameEnd)
}

// keyPair is a lookup with the others of its kind that go by other names for the same routes.
type keyPair struct {
	kind   string
	first  *lookup
	others []*lookup
	routes map[int]bool
	sharp  int // 0: one name in two parts of the request; 1: first may take one of several names and another takes one of them alone; 2: first runs in front; 3: none of these
}

// pairs are the rows, the sharpest first, and how many lookups are in one.
func (t *twoKeyer) pairs(all []*lookup) ([]keyPair, int) {
	byKind := map[string][]*lookup{}
	for _, l := range all {
		for k := range l.kinds {
			byKind[k] = append(byKind[k], l)
		}
	}
	var rows []keyPair
	in := map[*lookup]bool{}
	for _, kind := range slices.Sorted(maps.Keys(byKind)) {
		of := byKind[kind]
		// the one that may take several names, else the one that runs in front, else the one of more routes, stands first and names the row
		slices.SortStableFunc(of, func(a, b *lookup) int {
			return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(len(b.routes), len(a.routes)), cmp.Compare(a.call, b.call))
		})
		told := map[[2]string]bool{} // two sets of names are one row for lookups that each take one name
		for i, a := range of {
			p := keyPair{kind: kind, first: a, routes: map[int]bool{}, sharp: 1 + rank(a)}
			for _, b := range of[i+1:] {
				pairOf := [2]string{a.names(), b.names()}
				if !a.either && told[pairOf] || !otherObject(a, b) {
					continue
				}
				shared := false
				for r := range b.routes {
					if _, ok := a.routes[r]; ok {
						p.routes[r] = a.routes[r]
						shared = true
					}
				}
				if shared {
					p.others = append(p.others, b)
				}
			}
			if len(p.others) == 0 {
				continue
			}
			for _, b := range p.others {
				in[b] = true
				told[[2]string{a.names(), b.names()}], told[[2]string{b.names(), a.names()}] = true, true
			}
			in[a] = true
			if a.either && !slices.ContainsFunc(p.others, func(b *lookup) bool { return oneOf(b, a) }) {
				p.sharp = 3
			}
			if slices.ContainsFunc(p.others, func(b *lookup) bool { return twoParts(a, b) }) {
				p.sharp = 0
			}
			rows = append(rows, p)
		}
	}
	slices.SortStableFunc(rows, func(a, b keyPair) int {
		return cmp.Or(cmp.Compare(a.sharp, b.sharp), cmp.Compare(len(b.routes), len(a.routes)), cmp.Compare(a.kind, b.kind))
	})
	return rows, len(in)
}

// rank is 0 for a lookup by the first of several names that is given, 1 for one in front of a handler, 2 for any other.
func rank(l *lookup) int {
	if l.either {
		return 0
	}
	for _, front := range l.routes {
		if front {
			return 1
		}
	}
	return 2
}

// otherObject reports whether a and b may name two objects: each goes by a name that the other does not, or a takes the first of several
// names that is given and b one of them alone. A lookup that has all names of the other and more narrows the same one: by a time, a kind.
func otherObject(a, b *lookup) bool {
	in, all := oneOf(b, a), oneOf(a, b)
	return a.either && in && !all || !in && !all
}

// twoParts reports whether a and b go by one name that each takes out of a part of the request where the other does not look.
func twoParts(a, b *lookup) bool {
	return slices.ContainsFunc(a.keys, func(h query.RequestKey) bool {
		return slices.ContainsFunc(b.keys, func(k query.RequestKey) bool {
			return h.Name == k.Name && h.Name != unknownKey && h.Source != k.Source && knownPart(h.Source) && knownPart(k.Source)
		})
	})
}

// knownPart reports whether source is a part of a request, and not all of it or one not known.
func knownPart(source string) bool { return source != "" && source != model.InputRequest.String() }

// oneOf reports whether b goes by names that are all among those of a. One name in two parts of a request is two (?id= and the id of the body);
// where the framework keeps the parts together, or the part is not known, the name decides.
func oneOf(b, a *lookup) bool {
	return !slices.ContainsFunc(b.keys, func(k query.RequestKey) bool {
		return !slices.ContainsFunc(a.keys, func(h query.RequestKey) bool {
			return h.Name == k.Name && (h.Source == k.Source || !knownPart(h.Source) || !knownPart(k.Source))
		})
	})
}

// rowOf is p as it is answered.
func (t *twoKeyer) rowOf(p keyPair) query.TwoKeys {
	gr := t.gr
	told := func(l *lookup) query.KeyedLookup {
		return query.KeyedLookup{Call: gr.handle(l.call).String(), Owner: gr.handle(gr.Owner[l.call]).String(), Keys: l.keys, Either: l.either}
	}
	out := query.TwoKeys{Kind: p.kind, First: told(p.first)}
	for _, b := range p.others {
		out.Others = append(out.Others, told(b))
	}
	for _, r := range slices.Sorted(maps.Keys(p.routes)) {
		out.Routes = append(out.Routes, gr.handle(t.routes[r]).String())
		if p.routes[r] {
			out.Front++
		}
	}
	return out
}
