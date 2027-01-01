package typescript

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// group is one translate sub-unit of body translation: a top-level callable and the closures it holds (one body
// cache key), translated over its module's syntax and bindings.
type group struct {
	p     *plan
	u     *unit
	m     *mod
	sc    *surfaces
	ru    run.Unit
	st    *bodyStats
	decor []decorCall      // the decorator applications its bodies make
	env   *tenv            // the declarations outside the module the typing reads
	ctx   map[int][]*ptype // a closure passed as a call's argument: its parameters' types from the callee's signature
	// slots, when set, receives each translated callable's slots by binding (a library summary's reading: the
	// local a bound capture's value is read from, summary_bound.go)
	slots map[int]map[int]model.LocalIx
}

// bodyIndex is what body translation looks up in a module, built once per module: the declaration at each node,
// the callable running each function scope, and every callable's row of the file's Callables table and name.
type bodyIndex struct {
	declAt  map[nid]int // node → declaration (no parameter or result)
	scopeOf map[int]int // function-context scope → the callable declaration running it
	rows    map[int]uint32
	names   map[int]string
	order   []int              // the callables with a body, in row order
	groups  map[int][]int      // order by the top-level callable that holds each (top)
	caps    map[int][]localKey // each closure's captures (captures)
	bindsOf map[int][]int      // each scope's bindings, in source order
	refsOf  map[int][]int      // each binding's references (refsOf); nil before the first is asked for
}

// index builds (once) the module's body index.
func (m *mod) index() *bodyIndex {
	if m.bix != nil {
		return m.bix
	}
	x := &bodyIndex{declAt: map[nid]int{}, scopeOf: map[int]int{}, rows: map[int]uint32{}, names: map[int]string{},
		groups: map[int][]int{}, caps: map[int][]localKey{}, bindsOf: map[int][]int{}}
	for b := range m.b.binds {
		x.bindsOf[m.b.binds[b].scope] = append(x.bindsOf[m.b.binds[b].scope], b)
	}
	for i := range m.decls {
		d := &m.decls[i]
		if d.node != noNode && d.kind != model.DeclParam && d.kind != model.DeclResult {
			if _, seen := x.declAt[d.node]; !seen {
				x.declAt[d.node] = i
			}
		}
		if d.body == noNode {
			continue
		}
		x.rows[i] = uint32(len(x.order))
		x.order = append(x.order, i)
		if d.sub == uint8(model.CallablePackageInit) {
			x.scopeOf[0] = i
		} else if sc, ok := m.b.scopeAt[d.node]; ok && d.kind == model.DeclCallable && !d.synth {
			x.scopeOf[sc] = i
		}
	}
	m.staticBlockOwners(x)
	for _, i := range x.order {
		x.groups[m.top(i)] = append(x.groups[m.top(i)], i)
	}
	used := map[string]int{}
	for _, i := range x.order {
		name := m.bodyName(i, x.names)
		used[name]++
		if used[name] > 1 {
			name += "#" + itoa(uint32(used[name]))
		}
		x.names[i] = name
	}
	m.bix = x
	return x
}

// bodyName is callable i's name in the unit's records, fixtures and -explain: init:<path> for the module init; a
// member is owner.name (a getter or setter owner.name.get / .set); a named closure is its enclosing callable's name
// and its own (its name alone under the module init); an anonymous one the enclosing name and func<ordinal in the
// function group>.
func (m *mod) bodyName(i int, names map[int]string) string {
	d := &m.decls[i]
	if d.sub == uint8(model.CallablePackageInit) {
		return "init:" + m.path
	}
	own := joinRecv(d.recv, d.name)
	switch model.CallableKind(d.sub) {
	case model.CallableGetter:
		own += ".get"
	case model.CallableSetter:
		own += ".set"
	case model.CallableClosure:
		parent := ""
		if d.parent >= 0 && m.decls[d.parent].kind == model.DeclCallable && m.decls[d.parent].sub != uint8(model.CallablePackageInit) {
			parent = names[d.parent]
		}
		if d.name == "" {
			if parent == "" {
				parent = "init:" + m.path
			}
			return parent + ".func" + itoa(d.gord)
		}
		if parent != "" && d.recv == "" {
			return parent + "." + d.name
		}
	case model.CallableInvalid, model.CallableFunction, model.CallableMethod, model.CallableInterfaceMethod,
		model.CallableInitFunc, model.CallablePackageInit, model.CallableConstructor, model.CallableModifier, model.CallableImplicitGetter, model.CallableReceive, model.CallableFallback:
	}
	return own
}

// translateGroup translates top-level callable top and every closure it holds (a translate sub-unit's work): one
// body section per callable, keyed by its row of the file's Callables table, and the bodies' counters.
func (p *plan) translateGroup(u *unit, m *mod, sc *surfaces, env *tenv, ru run.Unit, top int) ([]byte, error) {
	g := &group{p: p, u: u, m: m, sc: sc, ru: ru, st: newBodyStats(), env: env, ctx: map[int][]*ptype{}}
	x := m.index()
	b := store.NewBuilder(store.KindFragment, p.lang.stamps())
	for _, i := range x.groups[top] {
		m.declReads.Add(1)
		body, err := g.translate(i)
		if err != nil {
			return nil, err
		}
		g.st.countBody(body)
		if err := b.Add(store.SecBody, 0, x.rows[i], body); err != nil {
			return nil, err
		}
	}
	if err := b.Add(secBodyStats, 0, 0, g.st.record()); err != nil {
		return nil, err
	}
	if err := b.Add(secDecorCalls, 0, 0, decorCallRecordOf(g.decor)); err != nil {
		return nil, err
	}
	return b.Bytes()
}

// absentGroup is the output of top-level callable top's group when its translation passed the MaxOpsPerCallable
// fuse: the callable and every closure it holds an Absent body (translate.AbsentBody, anchored on the program row,
// over the callable's source; its exit from syntax, exact), in the rows translateGroup gives them; no partial ops.
func (p *plan) absentGroup(m *mod, top int) ([]byte, error) {
	st := newBodyStats()
	st.Truncated++
	x := m.index()
	b := store.NewBuilder(store.KindFragment, p.lang.stamps())
	r, _ := rowByNo(rProgram)
	for _, i := range x.groups[top] {
		m.declReads.Add(1)
		start, end := 0, len(m.s.src)
		if d := &m.decls[i]; d.sub != uint8(model.CallablePackageInit) {
			start, end = int(m.s.start[d.node]), int(m.s.end[d.node])
		}
		body, err := translate.AbsentBody(ID, r.Row, start, end, syntaxExact)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", x.names[i], err)
		}
		st.countBody(body)
		if err := b.Add(store.SecBody, 0, x.rows[i], body); err != nil {
			return nil, err
		}
	}
	if err := b.Add(secBodyStats, 0, 0, st.record()); err != nil {
		return nil, err
	}
	if err := b.Add(secDecorCalls, 0, 0, decorCallRecordOf(nil)); err != nil {
		return nil, err
	}
	return b.Bytes()
}

// translate translates callable i's body.
func (g *group) translate(i int) (*model.Body, error) {
	m := g.m
	d := &m.decls[i]
	tb := newBodyTables(translate.NewBody(ID, int(m.bodyOrigin(i))))
	f := &fn{g: g, m: m, s: m.s, tb: tb, b: tb.b, decl: i, node: d.node, kind: model.CallableKind(d.sub),
		locals: map[localKey]model.LocalIx{}, ltype: map[model.LocalIx]model.TypeIx{}, over: map[int]model.LocalIx{},
		vt: map[model.ValIx]model.TypeIx{}, prot: -1, inTry: map[model.BlockIx]int{}, ftypes: map[fragTypeKey]model.TypeIx{},
		closures: map[model.ValIx]int{}, fuse: lang.NewFuse(maxOps)}
	f.w = &fragWriter{p: g.p, u: g.u, m: m, sc: g.sc, t: tb, evaluates: true}
	switch f.kind {
	case model.CallablePackageInit:
		f.node, f.scope = m.s.root(), 0
	case model.CallableConstructor:
		f.result = ctorReturnsObject(m.s, d.node) // its return value replaces the fresh object
	case model.CallableSetter:
	case model.CallableInvalid, model.CallableFunction, model.CallableMethod, model.CallableInterfaceMethod,
		model.CallableClosure, model.CallableInitFunc, model.CallableGetter, model.CallableModifier, model.CallableImplicitGetter, model.CallableReceive, model.CallableFallback:
		f.result = true
	}
	if f.kind != model.CallablePackageInit {
		sc, ok := m.b.scopeAt[f.node]
		if !ok && m.storageAccessor(d) {
			return g.storageBody(f, d)
		}
		if !ok {
			return g.notModeled(f, d)
		}
		f.scope = sc
	}
	f.b.Start(f.b.Block())
	async := f.asyncBegin()
	f.entry()
	if !d.synth {
		f.callableBody()
	}
	body, err := f.finish(async)
	if err != nil {
		return nil, lang.Fused(g.ru, m.path+":"+m.index().names[i], err)
	}
	if g.slots != nil {
		bs := map[int]model.LocalIx{}
		for k, l := range f.locals {
			if k.kind == keyBinding {
				bs[k.id] = l
			}
		}
		g.slots[i] = bs
	}
	return body, nil
}

// notModeled is the body of a callable whose code runs elsewhere than its own scope (an accessor field's
// synthesised getter and setter over hidden storage, a class member translated with its class's construction:
// 3b): one not-modeled record, every layer open, and no return.
func (g *group) notModeled(f *fn, d *declIR) (*model.Body, error) {
	f.b.Start(f.b.Block())
	f.opaqueStmt(rAccessorField, model.ReasonUnsupportedConstruct, d.node)
	f.b.Ops().NoReturn(f.site(d.node), syntaxOpen(model.ReasonUnsupportedConstruct))
	return f.b.Finish()
}

// finish closes the body (an open end returns undefined, or nothing for a callable without a result; anchored at
// the body it falls off, as Go anchors its implicit return), adds the async region's handler (async: -1 when not
// async), the pending protected regions and returns the body.
func (f *fn) finish(async int) (*model.Body, error) {
	if f.fuse.Tripped() {
		// A fuse trip: nothing past it is stored (translate.Body.Finish refuses the body); the group's sub-unit fails
		// alone (internal, Budget) and the unit stores Absent bodies (absentGroup).
		if f.err != nil {
			return nil, f.err
		}
		return nil, lang.FuseFailure(f.m.path+":"+f.m.index().names[f.decl], maxOps)
	}
	if f.b.Live() {
		end := f.endNode()
		switch {
		case f.result:
			f.b.Ops().Return(f.site(end), syntaxExact, f.retValue(end, f.undefined(end)))
		default:
			f.b.Ops().Return(f.site(end), syntaxExact)
		}
	}
	f.asyncEnd(async)
	if f.err != nil {
		return nil, f.err
	}
	f.addTries()
	return f.b.Finish()
}

// endNode is the node a callable's control falls off the end of: its body (a statement block, a class body), or
// the callable's own node (a module's program, an arrow with an expression body).
func (f *fn) endNode() nid {
	if f.kind == model.CallablePackageInit {
		return f.node
	}
	if b := f.s.child(f.node, "body"); b != noNode {
		return b
	}
	return f.node
}

// bodyOrigin is the file offset callable i's body sites count from (model.Callables.BodyStart): its declaration's
// start, the file's for the module init. A constructor also runs its class's instance field initialisers
// (fieldInit), which may be written above it, so its origin is the earliest of its start and theirs: every op keeps
// its own source anchor.
func (m *mod) bodyOrigin(i int) uint32 {
	d := &m.decls[i]
	if d.sub == uint8(model.CallablePackageInit) {
		return 0
	}
	origin := m.s.start[d.node]
	if d.sub != uint8(model.CallableConstructor) || d.parent < 0 {
		return origin
	}
	for j := d.parent + 1; j < len(m.decls); j++ {
		x := &m.decls[j]
		if x.parent == d.parent && x.kind == model.DeclField && x.flags&model.DeclStatic == 0 && runsCode(m.s, x) {
			origin = min(origin, m.s.start[x.node])
		}
	}
	return origin
}
