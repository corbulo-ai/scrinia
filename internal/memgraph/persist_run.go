package memgraph

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/sqlread"
)

// PersistCode is the version of the code the persisted-data record is computed by (store.GenPersistName).
func PersistCode() [32]byte { return reachCode }

// StoreRule is what a library method's catalogue rules say of a call of it that runs a statement: the operand slot
// of the statement's text (1 the receiver, 3+i argument i) and of its parameters (NoIndex: none) — with Variadic,
// the first of a variadic parameter's arguments, binding $1, $2, … in order (pgx's arguments); otherwise one argument
// holding the list of them (node-postgres's values, a DB-API's parameters).
type StoreRule struct {
	Query    uint32
	Params   uint32
	Variadic bool
	// Tx is the operand slot of the transaction the statement runs in (EffectTransaction); NoIndex none
	Tx uint32
	// Table, Fields, Rows: a bulk write's operand slots (pgx's CopyFrom: the table, its fields' names, the rows), Query
	// NoIndex; NoIndex for a statement's rule
	Table, Fields, Rows uint32
}

// call is store call c of body b under the rule.
func (r StoreRule) call(b *model.Body, c model.OpIx) storeCall {
	return storeCall{op: c, query: r.Query, params: ruleParams(b, c, r), txOperand: r.Tx, table: r.Table, fields: r.Fields, rows: r.Rows}
}

// StoreRules are the catalogue's store rules, as the persisted-data run reads them for a call through an interface
// whose implementations are library types (sqlc's DBTX), or on an object of no type the front end states (a Python
// connection): the rule of method m of library type pkg.typ, whether any store rule is of a method named m, and the
// library types a library callee's result is (its rules' ResultTypes: sqlite3.connect makes a Connection).
type StoreRules interface {
	Method(pkg, typ, m string) (StoreRule, bool)
	Named(m string) bool
	// Methods are the library methods named m that have a rule, by package and type.
	Methods(m string) []StoreMethod
	Returns(pkg, recv, name string) [][2]string
	// Made reports whether a rule makes an object (Returns) of a library type that has a method named m with a rule (Method, or Rows):
	// only then can the origins of a receiver tell a rule for a call of m on it.
	Made(m string) bool
	// Rows reports whether method m of library type pkg.typ returns the rows of the statement its receiver last ran
	// (EffectStatementRows: a cursor's fetchone)
	Rows(pkg, typ, m string) bool
	// Handle is the collection, and field ("" for the collection's own), a repository type of path typ stands for in
	// the statements a query builder makes (diesel's `folders::table`, `folders::columns::uuid`)
	Handle(typ string) (coll, field string, ok bool)
}

// StoreMethod is a library method with its store rule: the method of type Typ of package Pkg.
type StoreMethod struct {
	Pkg, Typ string
	Rule     StoreRule
}

// PersistRun is the generation's persisted-data run (model.PersistRecord), made once when the generation is published,
// over the held generation:
//   - the schema: the steps of every file of a format in schemaLangs (a SQL migration) applied in migration order
//     (persist_schema.go);
//   - the store calls: every call whose effect rows give a statement operand (EffectQuery) under a Store label, and
//     every call through an interface method whose rule runs a statement: the interface's own (a library contract,
//     pgx.Tx), or else the rule of the library types the program converts to the interface (sqlc's DBTX over a pgx
//     pool or transaction);
//   - each call's statement: the constant text its statement operand is made of, read as the network run reads a URL
//     (every way it is made a constant; text built at run time is a gap row, ReasonDynamicCode), by the one SQL reader
//     (sqlread): its collections, fields, keys, values (a parameter bound to the call's operand), row locks;
//   - a collection or field a statement names that no schema source declares is held all the same, flagged
//     undeclared: an access is never dropped for the schema's lack.
func (gr *Graph) PersistRun(ctx context.Context, schemaLangs map[model.LanguageID]bool, rules StoreRules, ddl StatementSteps) (_ *model.PersistRecord, err error) {
	sc := newSchema()
	endSchema := gr.phase("schema sources")
	srcs, err := gr.schemaSources(ctx, schemaLangs)
	if err != nil {
		return nil, err
	}
	for _, src := range srcs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := sc.apply(src); err != nil {
			return nil, err
		}
	}
	endSchema()
	parts, err := Query("endpoint-parts")
	if err != nil {
		return nil, err
	}
	endpointOrigins, err := Query("endpoint-origins")
	if err != nil {
		return nil, err
	}
	chanOrigins, err := Query("chan-origins")
	if err != nil {
		return nil, err
	}
	// the calls of a function value a store function is made into are the value-flow record's (callSitesOf), the one
	// the load joined with its reach record holds (holdFlow)
	vc, err := gr.callsOfValues(gr.flow.rec)
	if err != nil {
		return nil, err
	}
	defer func() { err = cmpErr(err, vc.drop(gr)) }()
	pr := &persistRun{gr: gr, vc: vc, sc: sc, nr: newNetworkRun(ctx, gr, parts, endpointOrigins), rules: rules,
		typed: map[uint32][][2]string{}, roots: map[uint32][]uint32{}, ends: map[uint32][]uint32{}, stmtTx: map[uint32][]uint32{}, boundary: map[uint32][]uint32{},
		fnRoles:  map[*fnInfo]map[model.OpIx][]chainRole{},
		keyState: map[keySearch]*keySearchState{}, searchesWhole: gr.searchesWhole,
		co: &closerOrigins{gr: gr, ctx: ctx, q: chanOrigins, values: map[uint32]*valueOrigin{}, writes: map[uint32]*declWrites{},
			share: unitShare(gr.charge)}} // one question at a time: the narrowings' callee queries are tabulated once
	// both shares' tabulations are the unit's while the run holds them (UseCharge), their charge returned when it ends
	defer func() { err = cmpErr(err, errors.Join(pr.nr.drop(), gr.dropShare(pr.co.share))) }()
	// the store calls and their statements, then the schema the code's own statements make, then the accesses
	type pending struct {
		fn    uint32
		f     *fnInfo
		call  storeCall
		stmts []sqlread.Statement
		built bool
	}
	var calls []pending
	var work []pending
	read := map[[2]uint32]bool{}
	// what the run holds of its own (run_charge.go: its portions, its store calls with their statements, its accesses,
	// its follows' values, its schema and its record), charged to the unit at each phase's end and returned when it
	// returns
	held := gr.newRunCharge()
	defer func() { err = cmpErr(err, held.release()) }()
	var own *persistOwn
	charge := func() error {
		return held.set(heapBytes(own) + heapBytes(calls) + heapBytes(work) + heapBytes(read) + heapBytes(pr.accs) + heapBytes(pr.gaps) +
			heapBytes(pr.co.values) + heapBytes(pr.co.writes) + heapBytes(pr.typed) + heapBytes(pr.roots) + heapBytes(pr.ends) +
			heapBytes(pr.stmtTx) + heapBytes(pr.boundary) + heapBytes(sc) + pr.nr.ownBytes())
	}
	endPortions := gr.phase("portions")
	own, err = gr.persistPortions(ctx, held)
	endPortions()
	if err == nil {
		err = charge()
	}
	if err != nil {
		return nil, err
	}
	endCalls := gr.phase("store calls")
	for c := range gr.fns {
		f := gr.fns[c]
		if f == nil || f.absent {
			continue
		}
		for _, call := range pr.storeCalls(uint32(c), f, own.calls[uint32(c)], own.others[uint32(c)]) {
			work = append(work, pending{fn: uint32(c), f: f, call: call})
		}
	}
	// a store function's call is read at its call sites (persist_wrap.go), each a store call in turn
	facts := map[uint32]*siteFacts{} // the calling functions' facts the store functions' call sites read (callSitesOf)
	// the statement texts of the store calls queued, asked as one relation whenever the queue's head was queued after
	// the last ask (a wave: the calls listed, then the sites of the store functions they read)
	queued := map[*fnInfo]map[model.OpIx]bool{}
	for len(work) > 0 {
		if !queued[work[0].f][work[0].call.op] {
			var texts []uint32
			for _, p := range work {
				if queued[p.f] == nil {
					queued[p.f] = map[model.OpIx]bool{}
				}
				queued[p.f][p.call.op] = true
				if p.call.query == model.NoIndex {
					continue
				}
				if v, ok := pr.nr.operand(p.f, p.call.op, p.call.query); ok {
					texts = append(texts, v)
				}
			}
			if err := pr.nr.askParts(texts); err != nil {
				return nil, err
			}
		}
		p := work[0]
		work = work[1:]
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if read[[2]uint32{p.fn, uint32(p.call.op)}] {
			continue // a recursion of store functions: read once
		}
		read[[2]uint32{p.fn, uint32(p.call.op)}] = true
		if p.call.query == model.NoIndex {
			calls = append(calls, p)
			continue // a bulk write: no statement text
		}
		if at, ok := storeParam(p.f, p.call); ok {
			var sites []pending
			seen := map[uint32]bool{}
			for _, cs := range gr.callSitesOf(p.fn, facts, pr.vc) {
				site := gr.fns[cs.caller].value(uint32(cs.op))
				if seen[site] {
					continue
				}
				seen[site] = true
				if sf, sc, bound := pr.siteCall(p.fn, p.f, p.call, at, site); bound {
					sites = append(sites, pending{fn: cs.caller, f: sf, call: sc})
				}
			}
			if len(sites) > 0 {
				work = append(work, sites...)
				continue
			}
		}
		sts, built, err := pr.texts(p.fn, p.f, p.call)
		if err != nil {
			return nil, err
		}
		p.stmts, p.built = sts, built
		calls = append(calls, p)
	}
	endCalls()
	if err := charge(); err != nil {
		return nil, err
	}
	sort.SliceStable(calls, func(i, j int) bool {
		return calls[i].fn < calls[j].fn || calls[i].fn == calls[j].fn && calls[i].call.op < calls[j].call.op
	})
	endCodeSchema := gr.phase("code schema")
	for _, p := range calls {
		if p.call.query == model.NoIndex {
			continue
		}
		if err := pr.codeSchema(ctx, p.f, p.call, p.stmts, ddl); err != nil {
			return nil, err
		}
		if err := pr.statementTx(p.f, p.call, p.stmts); err != nil {
			return nil, err
		}
	}
	endCodeSchema()
	endAccesses := gr.phase("accesses")
	for i := 0; i < len(calls); {
		fn, f, first := calls[i].fn, calls[i].f, len(pr.accs)
		for ; i < len(calls) && calls[i].fn == fn; i++ {
			if calls[i].call.query == model.NoIndex {
				if err := pr.copyCall(fn, f, calls[i].call); err != nil {
					return nil, err
				}
				continue
			}
			if err := pr.call(fn, f, calls[i].call, calls[i].stmts, calls[i].built); err != nil {
				return nil, err
			}
		}
		if rules != nil && len(pr.accs) > first {
			pr.fetches(fn, f, first)
		}
	}
	endAccesses()
	if err := charge(); err != nil {
		return nil, err
	}
	endChains := gr.phase("chains and key values")
	if rules != nil {
		prog := gr.progress(ctx, "chains and key values", len(gr.fns))
		for c := range gr.fns {
			if err := prog.Item(gr.callableItem(ctx, uint32(c))); err != nil {
				return nil, err
			}
			// a callable whose portion has no chain-built statement's call or key-value store's call adds nothing here
			if f := gr.fns[c]; f != nil && !f.absent {
				if own.chains[uint32(c)] {
					pr.chains(uint32(c), f)
				}
				if own.kv[uint32(c)] {
					if err := pr.keyValues(uint32(c), f); err != nil {
						return nil, err
					}
				}
				if own.docs[uint32(c)] {
					if err := pr.documents(uint32(c), f); err != nil {
						return nil, err
					}
				}
			}
		}
	}
	endChains()
	defer gr.phase("implied accesses")()
	pr.implied()
	if pr.err != nil {
		return nil, pr.err
	}
	// the run's steps (the growth matrix's persist row, the IN-1 work check): the portions made and the questions
	_, _, asked := gr.prof.Slowest()
	gr.prof.Count("steps", own.work+asked)
	gr.prof.Count("parts relations", pr.nr.partsWaves)
	gr.prof.Count("parts asked late", pr.nr.partsLate)
	gr.prof.Count("values whose origins were asked", int64(len(pr.ends)))
	if err := charge(); err != nil {
		return nil, err
	}
	rec := pr.record()
	// the record, charged with what the run holds until it returns (its unit stores it at once)
	if err := held.set(held.charged + heapBytes(rec)); err != nil {
		return nil, err
	}
	return rec, nil
}

// StatementSteps are the schema steps a statement makes (the sql format's reading of a migration's statements), for
// a statement the code runs: CREATE TABLE IF NOT EXISTS at a program's start.
type StatementSteps func(sqlread.Statement) []model.SchemaStepSpec

// persistRun is one persisted-data run in the making.
type persistRun struct {
	gr    *Graph
	vc    *valueCalls // who calls each function value (callsOfValues); nil: no value-flow record
	sc    *schema
	nr    *networkRun
	rules StoreRules
	// ifaceImpls: per repository interface, the library types converted to it (impls)
	ifaceResults map[[2]string][]string // resultsOf
	ifaceImpls   map[[2]string]map[[2]string]bool
	// typed: per value node, the library types it may be (typesOf), being computed when nil; roots its origins'
	// ends (rootsOf)
	typed map[uint32][][2]string
	roots map[uint32][]uint32
	ends  map[uint32][]uint32 // per value, its own object-follow question's ends and breaks (originEnds)
	err   error               // the run's first failure a step with no error result met (fail)
	// co follows a receiver to the objects it may be (the sync run's follow: field writers included)
	co   *closerOrigins
	accs []persistAccess
	gaps []persistGap
	// stmtTx: per object, the store calls beginning a transaction on it by statement text (statementTx)
	stmtTx map[uint32][]uint32
	// unkeyedBegin: a statement begins a transaction on a connection the follow does not identify, so an access
	// on a connection not identified either may run in it (txOf: not known)
	unkeyedBegin bool
	// boundary: per value, the repository nodes its origins enter library code from (libraryBoundary)
	boundary map[uint32][]uint32
	// fnRoles: per function, the operand roles of its calls the run reads (rolesOf)
	fnRoles map[*fnInfo]map[model.OpIx][]chainRole
	// keySearches counts the key-space searches (keySpaces) the run made: a key-value call's question's steps.
	// keyState is each search's place in the component order and its answer once known, keyStack the searches whose
	// component is not complete, keyCalls the searches under way, innermost last; searchesWhole computes each
	// key-value call's searches anew (Graph.SearchWhole)
	keySearches   int64
	keyState      map[keySearch]*keySearchState
	keyStack      []keySearch
	keyCalls      []*keySearchState
	searchesWhole bool
}

// codeSchema applies the schema steps of the statements store call c of f runs, after every schema file's: the
// steps are sited at the call (its file and line). A statement run in code makes the schema as a migration does.
func (pr *persistRun) codeSchema(ctx context.Context, f *fnInfo, c storeCall, sts []sqlread.Statement, ddl StatementSteps) error {
	if ddl == nil {
		return nil
	}
	var b *model.FileBuilder
	for i, st := range sts {
		for _, step := range ddl(st) {
			if b == nil {
				b = model.NewFileBuilder(model.FileHeader{}, nil)
			}
			step.Statement = uint32(i)
			b.AddSchemaStep(step)
		}
	}
	if b == nil {
		return nil
	}
	nd, err := pr.gr.placed(ctx, f.value(uint32(c.op)))
	if err != nil {
		return err
	}
	return pr.sc.apply(schemaSource{path: nd.File, line: nd.Line, frag: b.Fragment()})
}

// statementTx records a transaction begun by statement text (BEGIN, START TRANSACTION) at store call c of f: on the
// objects its receiver may be, every access whose receiver is one of them may run in it (txOf).
func (pr *persistRun) statementTx(f *fnInfo, c storeCall, sts []sqlread.Statement) error {
	begins := false
	for _, st := range sts {
		begins = begins || st.Kind == sqlread.KindBegin
	}
	if !begins {
		return nil
	}
	objs, err := pr.receiverConns(f, c.op)
	if errors.Is(err, errNoReceiver) {
		pr.unkeyedBegin = true // the executor is a later call's: the transaction's connection is not known
		return nil
	}
	if err != nil {
		return err
	}
	if len(objs) == 0 {
		pr.unkeyedBegin = true
	}
	v := f.value(uint32(c.op))
	for _, o := range objs {
		if !slices.Contains(pr.stmtTx[o], v) {
			pr.stmtTx[o] = append(pr.stmtTx[o], v)
		}
	}
	return nil
}

// storeCall is one call that runs a statement: its op, the operand slot of its text, and where its parameters are
// ($1 the first; a parameter past them, a spread slice's element, is not bound at the call).
type storeCall struct {
	op     model.OpIx
	query  uint32
	params []paramRef
	// txOperand: the operand that is the transaction the statement runs in, where a rule states one (EffectTransaction:
	// a transaction object's own exec); NoIndex none
	txOperand uint32
	// table, fields, rows: a bulk write's operands (EffectTable, EffectFields, EffectData: pgx's CopyFrom), query
	// NoIndex; NoIndex otherwise
	table, fields, rows uint32
}

// paramRef is where a statement parameter is at a call: an operand of the call, or an element of the list literal
// an operand is (the parameters passed as one list: node-postgres's values, a DB-API's tuple).
type paramRef struct {
	slot uint32
	elem uint32 // NoIndex: the operand itself
}

// persistAccess is one access of a store call to a collection, its uses resolved.
type persistAccess struct {
	fn      uint32
	op      model.OpIx
	coll    *schemaColl
	name    string
	mode    model.StoreMode
	lock    model.RowLock
	flags   model.AccessFlags
	uses    []persistUse
	stmt    uint32
	text    uint32      // the call's operand holding the statement's text; NoIndex for an implied access
	txs     []uint32    // the calls beginning the transactions it may run in (their value nodes)
	cause   *schemaCons // an implied access's reference constraint
	trigger string      // an implied access's trigger
}

// persistUse is one field use of an access.
type persistUse struct {
	field   *schemaField // nil for "*"
	name    string
	role    model.StoreRole
	pos     uint32
	keyOp   model.StoreKeyOp
	value   model.StoreValueKind
	operand uint32
	at      model.OpIx // the call operand is of: NoOp for the access's own (a chain's step otherwise)
	elem    uint32
	text    string
	from    *schemaField
}

// persistGap is a store call whose accesses are not known.
type persistGap struct {
	fn     uint32
	op     model.OpIx
	reason model.Reason
	detail string
}

// effectStoreCalls are f's calls its effect rows make store calls, in op order (each with a statement operand, or a
// bulk write's table and fields), and its other calls (OpCall, OpOpaqueCall) in op order: the candidates the store
// rules may make store calls of by their callee (storeCalls). It reads f alone.
func effectStoreCalls(f *fnInfo) (out []storeCall, others []model.OpIx) {
	e := &f.x.Effects
	at := map[model.OpIx]*storeCall{}
	slots := map[model.OpIx][]uint32{}
	var order []model.OpIx
	get := func(c model.OpIx) *storeCall {
		sc, ok := at[c]
		if !ok {
			sc = &storeCall{op: c, query: model.NoIndex, txOperand: model.NoIndex, table: model.NoIndex, fields: model.NoIndex, rows: model.NoIndex}
			at[c] = sc
			order = append(order, c)
		}
		return sc
	}
	bulk := map[model.OpIx][][2]uint32{}
	for r, c := range e.Call {
		if e.Label[r] != model.LabelStore || e.Operand[r] == model.NoIndex || e.Field[r] != model.NoStr {
			continue
		}
		role := e.Role[r]
		if role == model.EffectQuery {
			get(c).query = e.Operand[r]
		}
		if role == model.EffectFields || role == model.EffectTable || role == model.EffectData {
			// a bulk write's parts, kept for the calls that list fields (a key-value derivation's table is no store call)
			bulk[c] = append(bulk[c], [2]uint32{uint32(role), e.Operand[r]})
		}
		if role == model.EffectTransaction {
			get(c).txOperand = e.Operand[r]
		}
		if role == model.EffectQueryParam {
			get(c)
			slots[c] = append(slots[c], e.Operand[r])
		}
	}
	for c, parts := range bulk {
		hasFields := false
		for _, p := range parts {
			hasFields = hasFields || model.EffectRole(p[0]) == model.EffectFields
		}
		if !hasFields {
			continue
		}
		sc := get(c)
		for _, p := range parts {
			role := model.EffectRole(p[0])
			if role == model.EffectTable {
				sc.table = p[1]
			}
			if role == model.EffectFields {
				sc.fields = p[1]
			}
			if role == model.EffectData {
				sc.rows = p[1]
			}
		}
	}
	for _, c := range order {
		at[c].params = bindParams(f.b, c, statementSlots(f.b, c, slots[c]))
	}
	// a call with effect rows of a store is read by them alone, whether or not they make a store call
	for i, k := range f.b.Ops.Kind {
		if _, ok := at[model.OpIx(i)]; !ok && (k == model.OpCall || k == model.OpOpaqueCall) {
			others = append(others, model.OpIx(i))
		}
	}
	sort.Slice(order, func(i, j int) bool { return order[i] < order[j] })
	for _, c := range order {
		if at[c].makesStatement() {
			out = append(out, *at[c])
		}
	}
	return out, others
}

// makesStatement reports whether the call runs a statement: it has a statement operand, or a bulk write's table and
// fields.
func (sc *storeCall) makesStatement() bool {
	return sc.query != model.NoIndex || sc.table != model.NoIndex && sc.fields != model.NoIndex
}

// storeCalls are f's calls that run a statement, in op order: the ones its effect rows make (calls, effectStoreCalls)
// and those of its other calls (others) the store rules make by their callee.
func (pr *persistRun) storeCalls(fn uint32, f *fnInfo, calls []storeCall, others []model.OpIx) []storeCall {
	out := slices.Clone(calls)
	if pr.rules == nil {
		return out
	}
	for _, c := range others {
		sc, ok := storeCall{}, false
		if f.b.Ops.Kind[c] == model.OpCall {
			sc, ok = pr.byCallee(f, c)
		} else {
			var err error
			if sc, ok, err = pr.onUntyped(f, c); err != nil {
				pr.unreadCall(fn, c, err)
			}
		}
		if ok && sc.makesStatement() {
			out = append(out, sc)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].op < out[j].op })
	return out
}

// byCallee is call c of f when it calls a library method no effect rows of the call state (named by the source in a
// dependency the index does not hold: its rule is read by the method's name), or an interface method through a
// dispatch node whose library types (the interface's own contract, or those the program converts to it, ifaceImpls)
// have a store rule for the method that runs a statement: the call with that rule's slots. The types are the
// interface's, not the call's: any value converted to the interface may arrive (a pool here, a transaction there),
// and their rules must agree on where the statement is.
func (pr *persistRun) byCallee(f *fnInfo, c model.OpIx) (storeCall, bool) {
	method, iface, dispatch := pr.namedCallee(f, c)
	if method == "" || !pr.rules.Named(method) {
		return storeCall{}, false
	}
	if !dispatch {
		r, ok := pr.rules.Method(iface[0], iface[1], method)
		if !ok {
			return storeCall{}, false
		}
		return r.call(f.b, c), true
	}
	// a library interface's own rule (a contract: pgx.Tx), else the rules of the library types converted to it
	if r, ok := pr.rules.Method(iface[0], iface[1], method); ok {
		return r.call(f.b, c), true
	}
	impls := pr.impls()[iface]
	types := make([][2]string, 0, len(impls))
	for t := range impls {
		types = append(types, t)
	}
	sort.Slice(types, func(i, j int) bool { return types[i][0]+"."+types[i][1] < types[j][0]+"."+types[j][1] })
	var rule StoreRule
	found := false
	for _, t := range types {
		r, ok := pr.rules.Method(t[0], t[1], method)
		if !ok {
			continue
		}
		if found && r != rule {
			return storeCall{}, false // implementations whose statements sit at other operands: no one reading
		}
		rule, found = r, true
	}
	if !found {
		if rule, found = pr.byResults(f.b, c, method, iface); !found {
			return storeCall{}, false
		}
	}
	return rule.call(f.b, c), true
}

// namedCallee is what call c of f calls by the name alone of the graph's own code, as the call's link states it: a method of an interface, whose
// name iface then is, through its dispatch node; a method of a library type; or a library's function. "" where it is none.
func (pr *persistRun) namedCallee(f *fnInfo, c model.OpIx) (method string, iface [2]string, dispatch bool) {
	gr := pr.gr
	v := f.value(uint32(c))
	gr.Fwd.Edges(v, graphaccess.FamLink, func(k uint32) {
		x := gr.Fwd.To[k]
		if !callKinds[gr.Fwd.Kind[k]] || gr.Kinds[x] != KindCallable || gr.Fn(x) || int(x) >= len(gr.cl.Nodes.Kind) {
			return
		}
		nd := &gr.cl.Nodes
		if nd.Name[x] == model.NoStr || nd.Pkg[x] == model.NoStr || method != "" && !dispatch {
			return
		}
		// a dispatch node is named by its interface; a library method no rows of the call state (one named by the
		// source in a dependency the index does not hold) by its receiver type, a library function by its package
		method = gr.cl.Strings.At(nd.Name[x])
		iface = [2]string{model.PackageImportPath(gr.cl.Strings.At(nd.Pkg[x])), ""}
		if nd.Recv[x] != model.NoStr {
			iface[1] = gr.cl.Strings.At(nd.Recv[x])
		}
		dispatch = nd.Kind[x] == model.LinkUnitDispatch
	})
	return method, iface, dispatch
}

// byResults is the store rule that call c of method m on an interface has by what it returns, where the program gives the interface no
// library type (the caller is in another repository): the methods of that name of the library whose own types the results are (pgx's Rows,
// database/sql's Result), which nothing else makes; of a bulk write, whose result may be a number, the library that the results of the
// interface's other methods are of. Their rules must agree, and the text of a statement must be a string.
func (pr *persistRun) byResults(b *model.Body, c model.OpIx, m string, iface [2]string) (rule StoreRule, found bool) {
	results := resultPackages(b, c)
	for _, r := range pr.rules.Methods(m) {
		from := results
		if r.Rule.Query == model.NoIndex {
			from = pr.resultsOf()[iface]
		}
		if !slices.ContainsFunc(from, func(pkg string) bool { return pkg == r.Pkg || strings.HasPrefix(pkg, r.Pkg+"/") }) {
			continue
		}
		if found && r.Rule != rule {
			return StoreRule{}, false
		}
		rule, found = r.Rule, true
	}
	return rule, found && (rule.Query == model.NoIndex || isText(b, c, rule.Query))
}

// resultPackages are the packages of the named types that call c returns.
func resultPackages(b *model.Body, c model.OpIx) []string {
	var out []string
	add := func(t model.TypeIx) {
		if pkg, _, ok := namedType(b, t); ok {
			out = append(out, pkg)
		}
	}
	t := b.Ops.Type[c]
	if int(t) >= len(b.Types.Kind) || b.Types.Kind[t] != model.TypeTuple {
		add(t)
		return out
	}
	for _, x := range typeMembers(b, t) {
		add(b.TypeMembers.Type[x])
	}
	return out
}

// resultsOf are, per interface, the packages of what the calls of its methods that have the name of a store rule return, computed once.
func (pr *persistRun) resultsOf() map[[2]string][]string {
	if pr.ifaceResults != nil {
		return pr.ifaceResults
	}
	pr.ifaceResults = map[[2]string][]string{}
	for _, f := range pr.gr.fns {
		if f == nil || f.absent {
			continue
		}
		for i, k := range f.b.Ops.Kind {
			if k != model.OpCall {
				continue
			}
			pkgs := resultPackages(f.b, model.OpIx(i))
			if len(pkgs) == 0 {
				continue
			}
			if m, iface, dispatch := pr.namedCallee(f, model.OpIx(i)); dispatch && pr.rules.Named(m) {
				pr.ifaceResults[iface] = append(pr.ifaceResults[iface], pkgs...)
			}
		}
	}
	return pr.ifaceResults
}

// isText reports whether operand slot of call c is a string.
func isText(b *model.Body, c model.OpIx, slot uint32) bool {
	v, ok := b.CallOperand(c, slot)
	if !ok || int(v) >= len(b.Ops.Type) {
		return false
	}
	t := b.Ops.Type[v]
	return int(t) < len(b.Types.Kind) && b.Types.Basic[t] == model.BasicString
}

// typeMembers are the rows of type t's members in b.
func typeMembers(b *model.Body, t model.TypeIx) []uint32 {
	span := b.Types.Members[t]
	out := make([]uint32, 0, span.N)
	for x := span.Off; x < span.Off+span.N; x++ {
		out = append(out, x)
	}
	return out
}

// ruleParams are the parameters call c binds by rule r (none when it states no parameters, or the call does not
// pass the list of them).
func ruleParams(b *model.Body, c model.OpIx, r StoreRule) []paramRef {
	if r.Params == model.NoIndex {
		return nil
	}
	if r.Variadic {
		return bindParams(b, c, paramSlots(b, c, r.Params))
	}
	if _, ok := b.CallOperand(c, r.Params); !ok {
		return nil
	}
	return bindParams(b, c, []uint32{r.Params})
}

// statementSlots are the slots the effect rows of call c name as its statement's parameters, in order and each once:
// a slot has a row per rule and per label that names it (a held library's own rule beside the ported one).
func statementSlots(b *model.Body, c model.OpIx, named []uint32) []uint32 {
	ss := slices.Compact(slices.Sorted(slices.Values(named)))
	if b.Ops.Flags[c]&model.OpSpread != 0 {
		// the spread slice is no parameter: its elements are not bound at the call
		spread := 3 + argCount(b, c) - 1
		ss = slices.DeleteFunc(ss, func(s uint32) bool { return s == spread })
	}
	return ss
}

// bindParams are the parameters of operand slots ss in order. Several slots are one parameter each (a variadic
// list's elements, model.PackedSlot). One slot that is an argument of the call is the list of the parameters
// (node-postgres's values, a DB-API's parameters, rusqlite's params): its elements when it is a list literal (a slice
// or array literal: [a, b], (a, b)); none when it is not (a list made elsewhere, a macro not expanded): its
// parameters are not bound at the call.
func bindParams(b *model.Body, c model.OpIx, ss []uint32) []paramRef {
	if len(ss) == 1 && ss[0] < 3+argCount(b, c) {
		v, ok := b.CallOperand(c, ss[0])
		if !ok || uint32(v) >= uint32(len(b.Ops.Kind)) {
			return nil
		}
		elems, ok := listElems(b, model.OpIx(v), c)
		if !ok {
			return nil
		}
		out := make([]paramRef, len(elems))
		for e := range elems {
			out[e] = paramRef{slot: ss[0], elem: uint32(e)}
		}
		return out
	}
	out := make([]paramRef, len(ss))
	for i, s := range ss {
		out[i] = paramRef{slot: s, elem: model.NoIndex}
	}
	return out
}

// paramSlots are the operand slots of call c's statement parameters, from argument slot first on, as the effect rows
// name them (model.PackedSlot): the elements of the slice a variadic call packs, or the arguments themselves; a
// spread slice's elements are no slot.
func paramSlots(b *model.Body, c model.OpIx, first uint32) []uint32 {
	p, packed := b.Packed(c)
	n := argCount(b, c)
	var out []uint32
	for s := first; s < 3+n; s++ {
		if v, _ := b.CallOperand(c, s); packed && model.OpIx(v) == p {
			for e := range b.PackedElems(c) {
				out = append(out, model.PackedSlot(n, uint32(e)))
			}
			break
		}
		if b.Ops.Flags[c]&model.OpSpread != 0 && s == 3+n-1 {
			break // the spread slice: its elements are not bound at the call
		}
		out = append(out, s)
	}
	return out
}

// onUntyped is opaque call c of f — a method call on a receiver of no type the front end states (a Python
// connection, a JavaScript client no declaration types) — when the library types its receiver may be (typesOf) have
// a store rule for the method: the call with that rule's slots, the rules agreeing on where the statement is.
func (pr *persistRun) onUntyped(f *fnInfo, c model.OpIx) (storeCall, bool, error) {
	b := f.b
	r := uint32(b.Ops.A[c])
	if r >= uint32(len(b.Opaques.Sym)) {
		return storeCall{}, false, nil
	}
	sym := b.Opaques.Sym[r]
	if sym == model.NoSym || int(sym) >= len(b.Syms.Name) || b.Syms.Name[sym] == model.NoStr {
		return storeCall{}, false, nil
	}
	method := b.Strings.At(b.Syms.Name[sym])
	if !pr.rules.Named(method) {
		return storeCall{}, false, nil
	}
	recv, ok := b.CallOperand(c, 1)
	if !ok || int(recv) >= len(b.Ops.Kind) {
		return storeCall{}, false, nil
	}
	var rule StoreRule
	found := false
	ts, err := pr.receiverTypes(f, recv, method)
	if err != nil {
		return storeCall{}, false, err
	}
	for _, t := range ts {
		ru, ok := pr.rules.Method(t[0], t[1], method)
		if !ok {
			continue
		}
		if found && ru != rule {
			return storeCall{}, false, nil
		}
		rule, found = ru, true
	}
	if !found {
		return storeCall{}, false, nil
	}
	return rule.call(b, c), true, nil
}

// fetches adds, for each call of f returning the rows of the statement its receiver last ran (a cursor's fetchone:
// EffectStatementRows), a fetched read of what each read of f on the same object returns — the read's call is what
// the fetch's receiver comes from, or both receivers come from the same calls (a cursor made once and used for
// both). accs[first:] are f's accesses.
func (pr *persistRun) fetches(fn uint32, f *fnInfo, first int) {
	b := f.b
	var calls []model.OpIx
	e := &f.x.Effects
	for r, c := range e.Call {
		if e.Role[r] == model.EffectStatementRows && e.Operand[r] == 1 {
			calls = append(calls, c)
		}
	}
	for i, k := range b.Ops.Kind {
		if k != model.OpOpaqueCall {
			continue
		}
		rec := uint32(b.Ops.A[i])
		if rec >= uint32(len(b.Opaques.Sym)) {
			continue
		}
		sym := b.Opaques.Sym[rec]
		if sym == model.NoSym || int(sym) >= len(b.Syms.Name) || b.Syms.Name[sym] == model.NoStr {
			continue
		}
		m := b.Strings.At(b.Syms.Name[sym])
		recv, ok := b.CallOperand(model.OpIx(i), 1)
		if !ok || int(recv) >= len(b.Ops.Kind) {
			continue
		}
		ts, err := pr.receiverTypes(f, recv, m)
		if err != nil {
			pr.unreadCall(fn, model.OpIx(i), err)
			continue
		}
		for _, t := range ts {
			if pr.rules.Rows(t[0], t[1], m) {
				calls = append(calls, model.OpIx(i))
				break
			}
		}
	}
	n := len(pr.accs)
	for _, c := range calls {
		recv, ok := b.CallOperand(c, 1)
		if !ok || int(recv) >= len(b.Ops.Kind) {
			continue
		}
		fetched, err := pr.rootsOf(f.value(uint32(recv)))
		if err != nil {
			pr.unreadCall(fn, c, err)
			continue
		}
		for _, a := range pr.accs[first:n] {
			if a.mode != model.StoreModeRead || a.flags&model.AccessImplied != 0 || a.op == c {
				continue
			}
			same := slices.Contains(fetched, f.value(uint32(a.op)))
			if !same {
				if ar, ok := b.CallOperand(a.op, 1); ok && int(ar) < len(b.Ops.Kind) {
					rs, err := pr.rootsOf(f.value(uint32(ar)))
					if err != nil {
						pr.unreadCall(fn, c, err) // whether the fetch reads what this read ran is not known
						break
					}
					for _, x := range rs {
						same = same || slices.Contains(fetched, x)
					}
				}
			}
			if !same {
				continue
			}
			m := persistAccess{fn: fn, op: c, coll: a.coll, name: a.name, mode: model.StoreModeRead, lock: model.RowLockNone,
				flags: model.AccessFetched, stmt: a.stmt, text: model.NoIndex}
			for _, u := range a.uses {
				if u.role == model.StoreRoleSelected {
					m.uses = append(m.uses, u)
				}
			}
			pr.accs = append(pr.accs, m)
		}
	}
}

// rootsOf are the nodes value node v's origins end or break at (the calls that made it, the parameters it comes
// from), as the sync run follows objects (chan-origins, its sub-query tabulations shared with every other value
// persist asks: closerOrigins.share). Where they end at a declaration (a field, a package variable), its roots are
// those of the values its writers store (closerOrigins.declWrites), followed once per declaration, or the declaration
// itself when its writers are not all known. The general origins question followed every value through the program's
// state at every call before it, anew for each value (grafana: one receiver's origins reached 30,674 nodes in 2,671
// functions, 22 s each, for every store call). Each value's own question is asked once (originEnds); a value's roots
// are stored once its whole walk is done, so a cycle of writes leaves no value with part of its set. A question that
// fails is the error: the store call asking is not read (unreadCall), never a call with no roots.
func (pr *persistRun) rootsOf(v uint32) ([]uint32, error) {
	if r, ok := pr.roots[v]; ok {
		return r, nil
	}
	gr := pr.gr
	var out []uint32
	todo, seen, followed := []uint32{v}, map[uint32]bool{v: true}, map[uint32]bool{}
	for len(todo) > 0 {
		x := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if r, ok := pr.roots[x]; ok {
			out = append(out, r...) // a whole set, stored when its walk ended
			continue
		}
		ends, err := pr.originEnds(x)
		if err != nil {
			return nil, err
		}
		for _, n := range ends {
			if gr.Kinds[n] != KindDecl {
				out = append(out, n)
				continue
			}
			w := pr.co.declWrites(n)
			if w.open || len(w.values) == 0 {
				out = append(out, n)
			}
			if followed[n] {
				continue
			}
			followed[n] = true
			for _, y := range w.values {
				if !seen[y] {
					seen[y] = true
					todo = append(todo, y)
				}
			}
		}
	}
	slices.Sort(out)
	out = slices.Compact(out)
	pr.roots[v] = out
	return out, nil
}

// originEnds are the nodes value node v's own object-follow question ends or breaks at, asked once per value.
func (pr *persistRun) originEnds(v uint32) ([]uint32, error) {
	if e, ok := pr.ends[v]; ok {
		return e, nil
	}
	res, err := pr.gr.runRec(pr.nr.ctx, pr.co.q, []uint32{v}, ProductionCode, nil, 0, pr.co.share)
	if err != nil {
		return nil, fmt.Errorf("memgraph: the persisted-data run's roots of %s: %w", pr.gr.NodeID(v), err)
	}
	out := make([]uint32, 0, len(res.Ends)+len(res.Breaks))
	for n := range res.Ends {
		out = append(out, n)
	}
	for _, b := range res.Breaks {
		out = append(out, b.At)
	}
	slices.Sort(out)
	pr.ends[v] = out
	return out, nil
}

// unreadCall records store call c of callable fn as not read because a question about it failed: a gap of its own
// (InternalFailure, the error), the run going on; a cancelled run's error is the run's (PersistRun returns it).
func (pr *persistRun) unreadCall(fn uint32, c model.OpIx, err error) {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		if pr.err == nil {
			pr.err = err
		}
		return
	}
	pr.gaps = append(pr.gaps, persistGap{fn: fn, op: c, reason: model.ReasonInternalFailure, detail: err.Error()})
}

// receiverTypes are the library types receiver recv of a call of method m in f may be (typesOf), those that matter to m's rules: the
// origins of a value of no stated type are a question of their own, asked only where a type they can come to has such a rule
// (StoreRules.Made). A method name as common as each or find has rules on types that no rule makes; asked for all the same, each call
// of that name in the program was a question whose answer was known before to be of no use.
func (pr *persistRun) receiverTypes(f *fnInfo, recv model.Operand, m string) ([][2]string, error) {
	if _, _, stated := namedType(f.b, f.b.Ops.Type[recv]); !stated && !pr.rules.Made(m) {
		return nil, nil
	}
	return pr.typesOf(f.value(uint32(recv)))
}

// typesOf are the library types value node v may be: its op's own named type where the front end states one, else
// those of the calls its origins end at — a library callee's result types (its rules' ResultTypes), or an opaque
// method call's on the types of its own receiver. Computed once per value; a cycle of values types nothing.
func (pr *persistRun) typesOf(v uint32) ([][2]string, error) {
	if t, ok := pr.typed[v]; ok {
		return t, nil
	}
	pr.typed[v] = nil // being computed: a cycle through v adds nothing
	gr := pr.gr
	var out [][2]string
	add := func(ts [][2]string) {
		for _, t := range ts {
			if !slices.Contains(out, t) {
				out = append(out, t)
			}
		}
	}
	if f, i, ok := gr.opOf(v); ok {
		if pkg, name, ok := namedType(f.b, f.b.Ops.Type[i]); ok {
			pr.typed[v] = [][2]string{{pkg, name}}
			return pr.typed[v], nil
		}
	}
	ends, err := pr.rootsOf(v)
	if err != nil {
		delete(pr.typed, v) // not computed: asked again, it fails again
		return nil, err
	}
	for _, n := range ends {
		f, i, ok := gr.opOf(n)
		if !ok {
			continue
		}
		if f.b.Ops.Kind[i] == model.OpCall {
			gr.Fwd.Edges(n, graphaccess.FamLink, func(k uint32) {
				x := gr.Fwd.To[k]
				if !callKinds[gr.Fwd.Kind[k]] || gr.Kinds[x] != KindCallable || gr.Fn(x) || int(x) >= len(gr.cl.Nodes.Kind) {
					return
				}
				nd := &gr.cl.Nodes
				str := func(s model.StrIx) string {
					if s == model.NoStr {
						return ""
					}
					return gr.cl.Strings.At(s)
				}
				add(pr.rules.Returns(model.PackageImportPath(str(nd.Pkg[x])), str(nd.Recv[x]), str(nd.Name[x])))
			})
		}
		if f.b.Ops.Kind[i] == model.OpOpaqueCall {
			r := uint32(f.b.Ops.A[i])
			if r >= uint32(len(f.b.Opaques.Sym)) {
				continue
			}
			sym := f.b.Opaques.Sym[r]
			if sym == model.NoSym || int(sym) >= len(f.b.Syms.Name) || f.b.Syms.Name[sym] == model.NoStr {
				continue
			}
			m := f.b.Strings.At(f.b.Syms.Name[sym])
			if recv, ok := f.b.CallOperand(model.OpIx(i), 1); ok && int(recv) < len(f.b.Ops.Kind) {
				ts, err := pr.typesOf(f.value(uint32(recv)))
				if err != nil {
					delete(pr.typed, v)
					return nil, err
				}
				for _, t := range ts {
					add(pr.rules.Returns(t[0], t[1], m))
				}
			}
		}
	}
	pr.typed[v] = out
	return out, nil
}

// impls are, per interface type, the named types the program converts to it (an implicit conversion at an
// assignment, an argument, a return: Convert ToInterface), computed once per run. Which of them are library store
// types is the rules' to say: a store rule names a library method. A type converted to an interface without a name counts for each interface
// embedded in it, whose methods are then called on it (a field `dbtx interface { DBTX; Begin() }`).
func (pr *persistRun) impls() map[[2]string]map[[2]string]bool {
	if pr.ifaceImpls != nil {
		return pr.ifaceImpls
	}
	gr := pr.gr
	out := map[[2]string]map[[2]string]bool{}
	for _, f := range gr.fns {
		if f == nil || f.absent {
			continue
		}
		o := &f.b.Ops
		for i, k := range o.Kind {
			if k != model.OpConvert || model.ConvertKind(o.Sub[i]) != model.ConvertToInterface {
				continue
			}
			ifaces := interfacesOf(f.b, o.Type[i])
			if len(ifaces) == 0 {
				continue
			}
			a := uint32(o.A[i])
			if a >= uint32(len(o.Kind)) {
				continue
			}
			cpkg, cname, ok := namedType(f.b, o.Type[a])
			if !ok {
				continue
			}
			for _, key := range ifaces {
				if out[key] == nil {
					out[key] = map[[2]string]bool{}
				}
				out[key][[2]string{cpkg, cname}] = true
			}
		}
	}
	pr.ifaceImpls = out
	return out
}

// interfacesOf are the named interfaces whose methods a value of interface type t has by name: t itself, or of one without a name those
// embedded in it.
func interfacesOf(b *model.Body, t model.TypeIx) [][2]string {
	if pkg, name, ok := namedType(b, t); ok {
		return [][2]string{{pkg, name}}
	}
	if int(t) >= len(b.Types.Kind) || b.Types.Kind[t] != model.TypeInterface {
		return nil
	}
	var out [][2]string
	for _, x := range typeMembers(b, t) {
		if b.TypeMembers.Kind[x] == model.MemberEmbedded {
			out = append(out, interfacesOf(b, b.TypeMembers.Type[x])...)
		}
	}
	return out
}

// namedType is the import path of the package and the name of type t of body b, through pointers, when it is a named type, or one of a
// library that is not held which the source names.
func namedType(b *model.Body, t model.TypeIx) (pkg, name string, ok bool) {
	for int(t) < len(b.Types.Kind) && b.Types.Kind[t] == model.TypePointer {
		t = b.Types.Elem[t]
	}
	if int(t) >= len(b.Types.Kind) || b.Types.Kind[t] != model.TypeNamed && b.Types.Kind[t] != model.TypeUnresolved || int(b.Types.Sym[t]) >= len(b.Syms.Name) {
		return "", "", false
	}
	s := b.Types.Sym[t]
	if b.Syms.Pkg[s] == model.NoStr || b.Syms.Name[s] == model.NoStr {
		return "", "", false
	}
	// a package's identity may carry the directory of a held copy (model.PackageID): the rules name its import path
	return model.PackageImportPath(b.Strings.At(b.Syms.Pkg[s])), b.Strings.At(b.Syms.Name[s]), true
}

// listElems are the elements of list literal x (a slice or array literal), in order, as call c is passed it: its
// own element operands, or — a language that writes a literal's elements one by one after making it (TypeScript's
// array) — the values the element writes into x at constant indices before c store. ok false for anything else
// (another collection, an element written at a computed index, a hole).
func listElems(b *model.Body, x, c model.OpIx) ([]model.Operand, bool) {
	x = listLiteral(b, x)
	cc, ok := b.AsConstructCollection(x)
	if !ok || cc.Sub() != model.CollectionSliceLiteral && cc.Sub() != model.CollectionArrayLiteral {
		return nil, false
	}
	if es := cc.Elems(); len(es) > 0 {
		out := make([]model.Operand, len(es))
		for i, e := range es {
			out[i] = model.Operand(e)
		}
		return out, true
	}
	at := map[uint64]model.Operand{}
	for i := x + 1; i < c && int(i) < len(b.Ops.Kind); i++ {
		w, ok := b.AsElemWrite(i)
		if !ok || w.Base() != x {
			continue
		}
		lit, ok := b.AsLiteral(w.Index())
		if !ok {
			return nil, false // an element written at a computed index
		}
		n, ok := literalIndex(b, lit)
		if !ok {
			return nil, false
		}
		at[n] = model.Operand(w.Value())
	}
	out := make([]model.Operand, len(at))
	for n, v := range at {
		if n >= uint64(len(out)) {
			return nil, false // a hole
		}
		out[n] = v
	}
	return out, true
}

// listLiteral is the op the list operand x is made by: through value conversions (C's array decaying to a pointer to
// its first element) and a local the body defines once (C's `const char *values[2] = {…}` passed as values); x
// itself otherwise.
func listLiteral(b *model.Body, x model.OpIx) model.OpIx {
	for seen := 0; seen < len(b.Ops.Kind); seen++ {
		if cv, ok := b.AsConvert(x); ok {
			if v := cv.Value(); v != model.NoOp && int(v) < len(b.Ops.Kind) {
				x = v
				continue
			}
			return x
		}
		u, ok := b.AsUse(x)
		if !ok {
			return x
		}
		def, defs := model.OpIx(0), 0
		for i := range b.Ops.Kind {
			if d, ok := b.AsDefine(model.OpIx(i)); ok && d.Local() == u.Local() {
				def, defs = d.Value(), defs+1
			}
		}
		if defs != 1 || def == model.NoOp || int(def) >= len(b.Ops.Kind) {
			return x
		}
		x = def
	}
	return x
}

// literalIndex is the non-negative integer index a literal states (an integer, or a number with no fraction: a
// TypeScript index).
func literalIndex(b *model.Body, lit model.LiteralView) (uint64, bool) {
	l := lit.Lit()
	if int(l) >= len(b.Lits.Kind) {
		return 0, false
	}
	bits := b.Lits.Bits[l]
	switch b.Lits.Kind[l] {
	case model.LitInt:
		return bits, int64(bits) >= 0
	case model.LitFloat:
		f := math.Float64frombits(bits)
		return uint64(f), f >= 0 && f == math.Trunc(f) && f < math.MaxUint32
	case model.LitInvalid, model.LitBool, model.LitImaginary, model.LitNil, model.LitRegex, model.LitRune, model.LitString, model.LitUndefined:
	}
	return 0, false // no number states an index
}

// argCount is the number of call c's own arguments: up to the slice it packs, past which a slot names the slice's
// elements (model.PackedSlot).
func argCount(b *model.Body, c model.OpIx) uint32 {
	p, packed := b.Packed(c)
	n := uint32(0)
	for {
		v, ok := b.CallOperand(c, 3+n)
		if !ok {
			return n
		}
		n++
		if packed && model.OpIx(v) == p {
			return n
		}
	}
}

// errTxNotKnown: which transaction a store call runs in is not known (a statement begins one on a connection the
// follow does not identify, and the call's connection is not identified either).
var errTxNotKnown = errors.New("store call's transaction is not known")

// errNoReceiver: a store call without a receiver (a function: the statement runs on an executor another call gives).
var errNoReceiver = errors.New("store call has no receiver")

// txOf are the transactions the receiver of store call c of f may be — the calls beginning them (an object an event
// of its call makes: model.EventResult), through locals, parameters, fields and package variables as the sync run
// follows objects — and whether it may be anything else (a pool, a connection running each statement on its own, an
// object the follow does not know): outside every transaction.
func (pr *persistRun) txOf(f *fnInfo, sc storeCall) (txs []uint32, outside bool, err error) {
	objs, libObjs, open, err := pr.receiverObjectsOpen(f, sc.op)
	if err != nil {
		return nil, false, err
	}
	return pr.txOfObjects(sc, objs, libObjs, open)
}

// txOfObjects is txOf of a store call whose receiver may be objs (made in the program), libObjs (a library made them)
// or, open, an object the follow does not know.
func (pr *persistRun) txOfObjects(sc storeCall, objs, libObjs []uint32, open bool) (txs []uint32, outside bool, err error) {
	if sc.txOperand != model.NoIndex {
		// the receiver is the transaction (a rule says so): the Begin calls that made it; one made otherwise (a C++
		// transaction object constructed, no call of the library's: pqxx::work) is a transaction not identified
		for _, x := range objs {
			t := pr.gr.madeByEvent(x)
			if t == model.NoIndex {
				return nil, false, errTxNotKnown
			}
			if !slices.Contains(txs, t) {
				txs = append(txs, t)
			}
		}
		if open || len(libObjs) > 0 || len(txs) == 0 {
			return nil, false, errTxNotKnown
		}
		slices.Sort(txs)
		return txs, false, nil
	}
	if pr.unkeyedBegin && (open || len(libObjs) == 0) {
		return nil, false, errTxNotKnown
	}
	outside = open
	for _, x := range objs {
		if t := pr.gr.madeByEvent(x); t != model.NoIndex {
			if !slices.Contains(txs, t) {
				txs = append(txs, t)
			}
			continue
		}
		outside = true // an object made otherwise: no transaction object
	}
	for _, x := range libObjs {
		// a connection a library made: outside every transaction, unless a statement on it begins one (BEGIN …
		// COMMIT on the connection), whose transaction this call runs in when it runs between them. Which is not
		// read: the call's transaction is not known, and no begin is named a candidate (every call on a pooled
		// connection × every transaction a statement begins on it).
		if len(pr.stmtTx[x]) > 0 {
			return nil, false, errTxNotKnown
		}
		outside = true
	}
	slices.Sort(txs)
	return txs, outside, nil
}

// receiverConns are the objects a library made that the receiver of store call c of f may be: the connections a
// statement on them can begin a transaction on (receiverObjectsOpen's libObjs).
func (pr *persistRun) receiverConns(f *fnInfo, c model.OpIx) ([]uint32, error) {
	_, libObjs, _, err := pr.receiverObjectsOpen(f, c)
	return libObjs, err
}

// receiverObjectsOpen are the objects the receiver of store call c of f may be — the nodes its origins end at,
// through locals, parameters, fields and package variables as the sync run follows objects: objs those made in the
// program (an event's object, a struct holding the connection: the follow is coarse, reaching the objects a field is
// read from), libObjs the repository calls a library made one through (libraryBoundary: a connection, a pool) — and
// whether it may be one the follow does not know; errNoReceiver for a call without one.
func (pr *persistRun) receiverObjectsOpen(f *fnInfo, c model.OpIx) (objs, libObjs []uint32, open bool, err error) {
	recv, ok := f.b.CallOperand(c, 1)
	if !ok || int(recv) >= len(f.b.Ops.Kind) {
		return nil, nil, false, errNoReceiver
	}
	gr := pr.gr
	todo, followed := []uint32{f.value(uint32(recv))}, map[uint32]bool{}
	for len(todo) > 0 {
		v := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		vo, verr := pr.co.value(v)
		if verr != nil {
			return nil, nil, false, verr
		}
		open = open || vo.open
		inLib := false
		for _, x := range vo.roots {
			if gr.Kinds[x] != KindDecl {
				if gr.libraryNode(x) {
					inLib = true // identified below, at the repository's call it is returned through
					continue
				}
				if k := gr.Op[x]; gr.Kinds[x] == KindValue && (k == model.OpCall || k == model.OpOpaqueCall) && gr.madeByEvent(x) == model.NoIndex {
					// a call's result the follow ends at: a library made it (its body not held)
					if !slices.Contains(libObjs, x) {
						libObjs = append(libObjs, x)
					}
					continue
				}
				if !slices.Contains(objs, x) {
					objs = append(objs, x)
				}
				continue
			}
			if followed[x] {
				continue
			}
			followed[x] = true
			w := pr.co.declWrites(x)
			open = open || w.open
			todo = append(todo, w.values...)
		}
		if inLib {
			bs, err := pr.libraryBoundary(v)
			if err != nil {
				return nil, nil, false, err
			}
			for _, b := range bs {
				if !slices.Contains(libObjs, b) {
					libObjs = append(libObjs, b)
				}
			}
		}
	}
	slices.Sort(objs)
	slices.Sort(libObjs)
	return objs, libObjs, open, nil
}

// libraryBoundary are the repository nodes the origins of value v cross into library code from (the repository's
// call whose result a library makes): an object made inside a library slice is identified by where the program
// received it, never by the library's own construction, which every caller of the library shares.
func (pr *persistRun) libraryBoundary(v uint32) ([]uint32, error) {
	if b, ok := pr.boundary[v]; ok {
		return b, nil
	}
	gr := pr.gr
	res, err := gr.RunCode(pr.co.ctx, pr.co.q, []uint32{v}, WithTestCode)
	if err != nil {
		return nil, fmt.Errorf("memgraph: the origins of %s: %w", gr.NodeID(v), err)
	}
	var out []uint32
	for _, e := range res.Edges {
		if !gr.libraryNode(e.From) && gr.libraryNode(e.To) && !slices.Contains(out, e.From) {
			out = append(out, e.From)
		}
	}
	slices.Sort(out)
	pr.boundary[v] = out
	return out, nil
}

// literals are the constant texts text e may be: itself when constant; a template with a parameter's hole (the
// statement a caller passes: get_version(query, …)) filled at every call site of the callable, each read the same
// way. false when any way is not constant text (a value, a site passing one, no call site, a template filled from
// itself).
func (pr *persistRun) literals(e texpr, seen map[texpr]bool, spliced bool) (lits []string, ok bool, err error) {
	ex := pr.nr.ex
	n := ex.node(e)
	if n.kind == exprLit {
		return []string{n.text}, true, nil
	}
	if spliced {
		if t, ok := splicedText(ex, e); ok {
			return []string{t}, true, nil
		}
	}
	fn, holed := holeFn(ex, e)
	if !holed || seen[e] {
		return nil, false, nil
	}
	seen[e] = true
	defer delete(seen, e)
	sites := pr.gr.callSites(fn)
	if len(sites) == 0 {
		return nil, false, nil
	}
	for _, site := range sites {
		filled, _, ferr := pr.nr.fillShape(e, site)
		if ferr != nil {
			return nil, false, ferr
		}
		more, filledOK, lerr := pr.literals(filled, seen, spliced)
		if lerr != nil || !filledOK {
			return nil, false, lerr
		}
		lits = append(lits, more...)
	}
	return lits, true, nil
}

// splicedMarker stands in a statement's text for a value the program writes into it: a named parameter to the
// reader outside quotes, the content of a literal inside them (value: StoreValueSpliced either way).
const splicedMarker = ":okspliced"

// splicedText is text e written with each value part as splicedMarker, when e is constant text and values only.
func splicedText(ex *exprArena, e texpr) (string, bool) {
	n := ex.node(e)
	switch n.kind {
	case exprLit:
		return n.text, true
	case exprVal:
		return splicedMarker, true
	case exprCat:
		var b strings.Builder
		for _, k := range n.kids {
			switch kn := ex.node(k); kn.kind {
			case exprLit:
				b.WriteString(kn.text)
			case exprVal:
				b.WriteString(splicedMarker)
			case exprHole, exprCat:
				return "", false
			}
		}
		return b.String(), true
	case exprHole:
	}
	return "", false
}

// holeFn is the callable whose parameters text e's holes are (a template's holes are all its own callable's), and
// whether e has a hole and nothing but constant text and holes.
func holeFn(ex *exprArena, e texpr) (uint32, bool) {
	n := ex.node(e)
	switch n.kind {
	case exprHole:
		return n.fn, true
	case exprCat:
		fn, found := uint32(0), false
		for _, k := range n.kids {
			switch kn := ex.node(k); kn.kind {
			case exprLit, exprVal:
			case exprHole:
				if found && kn.fn != fn {
					return 0, false
				}
				fn, found = kn.fn, true
			case exprCat:
				return 0, false
			}
		}
		return fn, found
	case exprLit, exprVal:
	}
	return 0, false
}

// texts are the statements store call sc runs, read: one per constant text its statement operand may be; none with a
// gap where the text is built at run time.
func (pr *persistRun) texts(fn uint32, f *fnInfo, sc storeCall) (sts []sqlread.Statement, built bool, err error) {
	alts, err := pr.nr.valueAlts(f, sc.op, sc.query, model.NoStr)
	if err != nil {
		return nil, false, err
	}
	var texts []string
	for _, va := range alts {
		e, err := pr.nr.texts(va)
		if err != nil {
			return nil, false, err
		}
		lits, ok, err := pr.literals(e, map[texpr]bool{}, false)
		if err != nil {
			return nil, false, err
		}
		if !ok {
			// built at run time: read with its value parts spliced in, when its parts are constant text and values
			if lits, ok, err = pr.literals(e, map[texpr]bool{}, true); err != nil {
				return nil, false, err
			}
			built = built || ok
		}
		if !ok {
			pr.gaps = append(pr.gaps, persistGap{fn: fn, op: sc.op, reason: model.ReasonDynamicCode,
				detail: "the statement is built at run time: which collections it touches is not known"})
			return nil, false, nil
		}
		for _, l := range lits {
			if !slices.Contains(texts, l) {
				texts = append(texts, l)
			}
		}
	}
	if len(texts) == 0 {
		pr.gaps = append(pr.gaps, persistGap{fn: fn, op: sc.op, reason: model.ReasonDynamicCode,
			detail: "the statement operand's text is not known"})
		return nil, false, nil
	}
	sts = make([]sqlread.Statement, len(texts))
	for i, text := range texts {
		sts[i] = sqlread.ReadOne(text)
	}
	return sts, built, nil
}

// call reads the statements one store call runs (texts) into its accesses, or gaps, with the transactions they run
// in.
func (pr *persistRun) call(fn uint32, f *fnInfo, sc storeCall, sts []sqlread.Statement, built bool) error {
	txs, outside, err := pr.txOf(f, sc)
	known := true
	if errors.Is(err, errNoReceiver) || errors.Is(err, errTxNotKnown) {
		known, err = false, nil
	}
	if err != nil {
		return err
	}
	for i, st := range sts {
		if st.Kind == sqlread.KindGap && built {
			// a part the program writes into the text stands where no value can (a table or column name)
			pr.gaps = append(pr.gaps, persistGap{fn: fn, op: sc.op, reason: model.ReasonDynamicCode,
				detail: "the statement is built at run time: which collections it touches is not known"})
			continue
		}
		if st.Kind == sqlread.KindGap {
			pr.gaps = append(pr.gaps, persistGap{fn: fn, op: sc.op, reason: model.ReasonStatementNotRead, detail: st.Gap})
			continue
		}
		first := len(pr.accs)
		pr.statement(fn, sc, uint32(i), st)
		for j := first; j < len(pr.accs); j++ {
			if built {
				pr.accs[j].flags |= model.AccessBuiltText
			}
			if st.ByName {
				pr.accs[j].flags |= model.AccessByName
			}
			pr.accs[j].txs = txs
			switch {
			case !known:
				pr.accs[j].flags |= model.AccessTxNotKnown
			case outside || len(txs) == 0:
				pr.accs[j].flags |= model.AccessOutsideTx
			}
		}
	}
	return nil
}

// statement adds the accesses of one statement a call runs.
func (pr *persistRun) statement(fn uint32, sc storeCall, stmt uint32, st sqlread.Statement) {
	first := len(pr.accs)
	for _, a := range st.Accesses {
		pr.accs = append(pr.accs, persistAccess{fn: fn, op: sc.op, coll: pr.sc.undeclared(a.Table.String()), name: a.Table.String(),
			mode: storeMode(a.Mode), lock: rowLock(a.Lock), flags: accessFlags(a), stmt: stmt, text: sc.query})
	}
	accs := pr.accs[first:]
	for i, a := range st.Accesses {
		pa := &accs[i]
		for _, u := range a.Columns {
			for _, v := range listed(u.Role, u.Op, u.Value) {
				pa.uses = append(pa.uses, pr.use(pa.coll, u.Column, u.Role, u.Pos, v, u.Op, sc, accs))
			}
		}
		for _, u := range a.Upsert {
			pu := pr.use(pa.coll, u.Column, sqlread.RoleWritten, 0, u.Value, "", sc, accs)
			pu.role = model.StoreRoleUpsert
			pa.uses = append(pa.uses, pu)
		}
	}
	for i := range accs {
		defaults(&accs[i])
	}
	for _, u := range st.Unattributed {
		// the access whose collection has the field; none or several: not decided, the field is no access's
		owner := -1
		for _, ci := range u.Candidates {
			if f := accs[ci].coll.field(u.Column); f != nil && f.flags&model.FieldUndeclared == 0 {
				if owner >= 0 {
					owner = -2
					break
				}
				owner = ci
			}
		}
		if owner < 0 {
			continue
		}
		for _, v := range listed(u.Role, u.Op, u.Value) {
			accs[owner].uses = append(accs[owner].uses, pr.use(accs[owner].coll, u.Column, u.Role, u.Pos, v, u.Op, sc, accs))
		}
	}
}

// defaults adds to an insert the fields it leaves to the store: each live field with a default (or one the store
// generates) the insert writes no value of is written its default.
func defaults(a *persistAccess) {
	if a.mode != model.StoreModeInsert {
		return
	}
	written := map[*schemaField]bool{}
	for _, u := range a.uses {
		if u.role == model.StoreRoleWritten && u.field == nil {
			return // every field a record holds is written (a chain's insert of a model): which ones keep their default is not read
		}
		if u.role == model.StoreRoleWritten && u.field != nil {
			written[u.field] = true
		}
	}
	for _, f := range a.coll.liveFields() {
		if written[f] || !f.hasDefault() && f.flags&model.FieldGenerated == 0 {
			continue
		}
		a.uses = append(a.uses, persistUse{field: f, name: f.name, role: model.StoreRoleWritten, keyOp: model.KeyOpNone,
			value: model.StoreValueDefault, operand: model.NoIndex, at: model.NoOp, elem: model.NoIndex})
	}
}

// listed are the values a use compares its column with or writes: each listed value of status IN ('a', $1), else the
// one the use states.
func listed(role sqlread.Role, op string, v sqlread.Expr) []sqlread.Expr {
	if role == sqlread.RoleKey && op == "IN" && len(v.Values) > 0 {
		return v.Values
	}
	return []sqlread.Expr{v}
}

// use is one field use resolved: the field (made undeclared when the schema lacks it), the role, the value.
func (pr *persistRun) use(c *schemaColl, col string, role sqlread.Role, pos int, v sqlread.Expr, op string, sc storeCall, accs []persistAccess) persistUse {
	u := persistUse{name: col, role: storeRole(role), pos: uint32(pos), keyOp: model.KeyOpNone, value: model.StoreValueNone,
		operand: model.NoIndex, at: model.NoOp, elem: model.NoIndex}
	switch {
	case col == "*":
	case col == "" && role == sqlread.RoleWritten:
		// written by position: the collection's field at that position
		if live := c.liveFields(); pos < len(live) {
			u.field, u.name = live[pos], live[pos].name
		}
	default:
		u.field = c.undeclaredField(col)
	}
	if role == sqlread.RoleKey {
		switch op {
		case "IN":
			u.keyOp = model.KeyOpIn
		case "conflict":
			u.keyOp = model.KeyOpConflict
		default:
			u.keyOp = model.KeyOpEqual
		}
	}
	if role == sqlread.RoleKey || role == sqlread.RoleWritten {
		pr.value(&u, v, sc, accs)
	}
	return u
}

// value sets a use's value.
func (pr *persistRun) value(u *persistUse, v sqlread.Expr, sc storeCall, accs []persistAccess) {
	switch v.Kind {
	case sqlread.ExprParam:
		if ":"+v.Name == splicedMarker {
			u.value = model.StoreValueSpliced
			return
		}
		u.value, u.text = model.StoreValueParam, v.Name
		if n := v.Param; n >= 1 && n <= len(sc.params) {
			u.operand, u.elem = sc.params[n-1].slot, sc.params[n-1].elem
		}
	case sqlread.ExprLiteral:
		if strings.Contains(v.Text, splicedMarker) {
			u.value = model.StoreValueSpliced // a value written inside a quoted literal ('%q')
			return
		}
		u.value, u.text = model.StoreValueLiteral, v.Text
	case sqlread.ExprNull:
		u.value = model.StoreValueNull
	case sqlread.ExprDefault:
		u.value = model.StoreValueDefault
	case sqlread.ExprColumn:
		u.value = model.StoreValueField
		if v.Table >= 0 && v.Table < len(accs) && v.Name != "*" {
			u.from = accs[v.Table].coll.undeclaredField(v.Name)
		}
	case sqlread.ExprFunc:
		u.value, u.text = model.StoreValueFunc, v.Text
	case sqlread.ExprComputed:
		u.value = model.StoreValueComputed
	}
}

func storeMode(m sqlread.Mode) model.StoreMode {
	switch m {
	case sqlread.ModeInsert:
		return model.StoreModeInsert
	case sqlread.ModeUpdate:
		return model.StoreModeUpdate
	case sqlread.ModeDelete:
		return model.StoreModeDelete
	}
	return model.StoreModeRead
}

func rowLock(l sqlread.Lock) model.RowLock {
	switch l {
	case sqlread.LockUpdate:
		return model.RowLockUpdate
	case sqlread.LockNoKeyUpdate:
		return model.RowLockNoKeyUpdate
	case sqlread.LockShare:
		return model.RowLockShare
	case sqlread.LockKeyShare:
		return model.RowLockKeyShare
	}
	return model.RowLockNone
}

func accessFlags(a sqlread.Access) model.AccessFlags {
	var f model.AccessFlags
	if a.Every {
		f |= model.AccessEvery
	}
	if a.DoNothing {
		f |= model.AccessDoNothing
	}
	if len(a.Upsert) > 0 {
		f |= model.AccessUpsert
	}
	return f
}

func storeRole(r sqlread.Role) model.StoreRole {
	switch r {
	case sqlread.RoleSelected:
		return model.StoreRoleSelected
	case sqlread.RoleKey:
		return model.StoreRoleKey
	case sqlread.RoleFilter:
		return model.StoreRoleFilter
	case sqlread.RoleOrder:
		return model.StoreRoleOrder
	case sqlread.RoleWritten:
		return model.StoreRoleWritten
	}
	return model.StoreRoleReadFor
}

// record is the run's record: the schema's collections (by name), their fields in declaration order, constraints and
// steps; the accesses in call order; the gaps.
func (pr *persistRun) record() *model.PersistRecord {
	r := &model.PersistRecord{}
	in := model.NewInterner(&r.Strings)
	str := func(s string) model.StrIx {
		if s == "" {
			return model.NoStr
		}
		return in.Intern(s)
	}
	sc := pr.sc
	r.StoreKind, r.StoreName = append(r.StoreKind, model.StoreKindRelational), append(r.StoreName, str("default"))
	colls := append([]*schemaColl(nil), sc.colls...)
	sort.Slice(colls, func(i, j int) bool { return colls[i].name < colls[j].name })
	kvStore, docStore := uint32(0), uint32(0)
	for _, c := range colls {
		if c.keyValue && kvStore == 0 {
			kvStore = uint32(len(r.StoreKind))
			r.StoreKind, r.StoreName = append(r.StoreKind, model.StoreKindKeyValue), append(r.StoreName, str(keyValueStore))
		}
		if c.document && docStore == 0 {
			docStore = uint32(len(r.StoreKind))
			r.StoreKind, r.StoreName = append(r.StoreKind, model.StoreKindSearch), append(r.StoreName, str(documentStore))
		}
	}
	for i, c := range colls {
		c.row = uint32(i)
		store := uint32(0)
		if c.keyValue {
			store = kvStore
		}
		if c.document {
			store = docStore
		}
		r.CollStore = append(r.CollStore, store)
		r.CollName = append(r.CollName, str(c.name))
		r.CollFlags = append(r.CollFlags, c.flags)
	}
	for _, c := range colls {
		ord := uint32(0)
		for _, f := range c.fields {
			f.row = uint32(len(r.FieldColl))
			r.FieldColl = append(r.FieldColl, c.row)
			r.FieldName = append(r.FieldName, str(f.name))
			r.FieldType = append(r.FieldType, str(f.typ))
			def := model.NoStr
			if f.hasDefault() {
				def = in.Intern(f.def) // an empty constant ('') is a default: the empty text
			}
			r.FieldDefault = append(r.FieldDefault, def)
			r.FieldFlags = append(r.FieldFlags, f.flags)
			if f.dropped {
				r.FieldOrdinal = append(r.FieldOrdinal, model.NoIndex)
			} else {
				r.FieldOrdinal = append(r.FieldOrdinal, ord)
				ord++
			}
		}
	}
	fieldRows := func(c *schemaColl, names []string) model.Span {
		sp := model.Span{Off: uint32(len(r.ConsField)), N: uint32(len(names))}
		for _, n := range names {
			row := model.NoIndex
			if c != nil {
				if f := c.field(n); f != nil && !f.dropped {
					row = f.row
				}
			}
			r.ConsField = append(r.ConsField, row)
		}
		return sp
	}
	consRow := map[*schemaCons]uint32{}
	addCons := func(c *schemaColl, cs *schemaCons) {
		consRow[cs] = uint32(len(r.ConsColl))
		r.ConsColl = append(r.ConsColl, c.row)
		r.ConsKind = append(r.ConsKind, cs.kind)
		r.ConsName = append(r.ConsName, str(cs.name))
		r.ConsFields = append(r.ConsFields, fieldRows(c, cs.fields))
		ref := model.NoIndex
		var rc *schemaColl
		if cs.kind == model.ConstraintKindReference {
			if rc = sc.coll(cs.refColl); rc != nil {
				ref = rc.row
			}
		}
		refs := cs.refs
		if cs.kind == model.ConstraintKindReference && len(refs) == 0 && rc != nil {
			refs = keyOf(rc) // no fields written: the referenced collection's key
		}
		r.ConsRefColl = append(r.ConsRefColl, ref)
		r.ConsRefs = append(r.ConsRefs, fieldRows(rc, refs))
		r.ConsDelete = append(r.ConsDelete, cs.onDelete)
		r.ConsUpdate = append(r.ConsUpdate, cs.onUpdate)
		vs := model.Span{Off: uint32(len(r.ConsValue)), N: uint32(len(cs.values))}
		for _, v := range cs.values {
			r.ConsValue = append(r.ConsValue, in.Intern(v))
		}
		r.ConsValues = append(r.ConsValues, vs)
		r.ConsFlags = append(r.ConsFlags, cs.flags)
		r.ConsCondition = append(r.ConsCondition, str(cs.condition))
		r.ConsPath = append(r.ConsPath, str(cs.path))
		r.ConsLine = append(r.ConsLine, cs.line)
	}
	for _, c := range colls {
		for _, cs := range c.cons {
			addCons(c, cs)
		}
		// a field of an enum type holds the type's values
		for _, f := range c.liveFields() {
			if vals, ok := sc.enums[strings.ToLower(f.typ)]; ok {
				addCons(c, &schemaCons{kind: model.ConstraintKindAllowed, name: f.typ, fields: []string{f.name}, values: vals})
			}
		}
	}
	step := func(c *schemaColl, f *schemaField, s schemaStepRef) {
		fr := model.NoIndex
		if f != nil {
			fr = f.row
		}
		r.StepColl = append(r.StepColl, c.row)
		r.StepField = append(r.StepField, fr)
		r.StepKind = append(r.StepKind, s.kind)
		r.StepPath = append(r.StepPath, str(s.path))
		r.StepLine = append(r.StepLine, s.line)
		r.StepFlags = append(r.StepFlags, s.flags)
	}
	for _, c := range colls {
		for _, s := range c.steps {
			step(c, nil, s)
		}
		for _, f := range c.fields {
			for _, s := range f.steps {
				step(c, f, s)
			}
		}
	}
	for _, o := range sc.open {
		r.OpenPath = append(r.OpenPath, str(o.path))
		r.OpenLine = append(r.OpenLine, o.line)
		r.OpenWhy = append(r.OpenWhy, str(o.why))
	}
	for _, a := range pr.accs {
		r.AccFn = append(r.AccFn, a.fn)
		r.AccOp = append(r.AccOp, a.op)
		r.AccColl = append(r.AccColl, a.coll.row)
		r.AccName = append(r.AccName, str(a.name))
		r.AccMode = append(r.AccMode, a.mode)
		r.AccLock = append(r.AccLock, a.lock)
		r.AccFlags = append(r.AccFlags, a.flags)
		cause := model.NoIndex
		if a.cause != nil {
			cause = consRow[a.cause]
		}
		r.AccCause = append(r.AccCause, cause)
		r.AccTrigger = append(r.AccTrigger, str(a.trigger))
		r.AccStmt = append(r.AccStmt, a.stmt)
		r.AccText = append(r.AccText, a.text)
		// the transactions it may run in: a run of rows of its own (the beginning calls)
		sp := model.Span{Off: uint32(len(r.TxFn))}
		for _, t := range a.txs {
			_, i, ok := pr.gr.opOf(t)
			if !ok {
				continue
			}
			r.TxFn, r.TxOp = append(r.TxFn, pr.gr.Owner[t]), append(r.TxOp, model.OpIx(i))
			sp.N++
		}
		r.AccTxs = append(r.AccTxs, sp)
		r.AccUses = append(r.AccUses, model.Span{Off: uint32(len(r.UseField)), N: uint32(len(a.uses))})
		for _, u := range a.uses {
			fr, from := model.NoIndex, model.NoIndex
			if u.field != nil {
				fr = u.field.row
			}
			if u.from != nil {
				from = u.from.row
			}
			r.UseField = append(r.UseField, fr)
			r.UseName = append(r.UseName, str(u.name))
			r.UseRole = append(r.UseRole, u.role)
			r.UsePos = append(r.UsePos, u.pos)
			r.UseKeyOp = append(r.UseKeyOp, u.keyOp)
			r.UseValue = append(r.UseValue, u.value)
			r.UseOperand = append(r.UseOperand, u.operand)
			r.UseAt = append(r.UseAt, u.at)
			r.UseElem = append(r.UseElem, u.elem)
			r.UseText = append(r.UseText, str(u.text))
			r.UseFrom = append(r.UseFrom, from)
		}
	}
	for _, g := range pr.gaps {
		r.GapFn = append(r.GapFn, g.fn)
		r.GapOp = append(r.GapOp, g.op)
		r.GapReason = append(r.GapReason, g.reason)
		r.GapDetail = append(r.GapDetail, str(g.detail))
	}
	r.Head = model.PersistHead{Stores: uint32(len(r.StoreKind)), Collections: uint32(len(r.CollName)), Fields: uint32(len(r.FieldColl)),
		Constraints: uint32(len(r.ConsColl)), Steps: uint32(len(r.StepColl)), Accesses: uint32(len(r.AccFn)),
		Uses: uint32(len(r.UseField)), Gaps: uint32(len(r.GapFn)), Open: uint32(len(r.OpenPath)), Txs: uint32(len(r.TxFn))}
	return r
}

// keyOf are the fields of c's key constraint (none when it has none).
func keyOf(c *schemaColl) []string {
	for _, cs := range c.cons {
		if cs.kind == model.ConstraintKindKey {
			return cs.fields
		}
	}
	return nil
}

// copyCall adds the access of bulk write sc of f (pgx's CopyFrom): an insert into the table its table operand names
// (a list of constant names: schema, table), of the fields its fields operand lists (constant names), each written
// from the rows operand (a candidate: which row's which value is not read). A table or a field list that is not
// constant is a gap at the call.
func (pr *persistRun) copyCall(fn uint32, f *fnInfo, sc storeCall) error {
	b := f.b
	names := func(slot uint32) ([]string, bool) {
		v, ok := b.CallOperand(sc.op, slot)
		if !ok || int(v) >= len(b.Ops.Kind) {
			return nil, false
		}
		elems, ok := listElems(b, model.OpIx(v), sc.op)
		if !ok || len(elems) == 0 {
			return nil, false
		}
		var out []string
		for _, e := range elems {
			if int(e) >= len(b.Ops.Kind) {
				return nil, false
			}
			lit, ok := b.AsLiteral(source(b, model.OpIx(e)))
			if !ok {
				return nil, false
			}
			l := lit.Lit()
			if int(l) >= len(b.Lits.Kind) || b.Lits.Kind[l] != model.LitString || b.Lits.Text[l] == model.NoStr {
				return nil, false
			}
			out = append(out, b.Strings.At(b.Lits.Text[l]))
		}
		return out, true
	}
	table, ok := names(sc.table)
	if !ok {
		pr.gaps = append(pr.gaps, persistGap{fn: fn, op: sc.op, reason: model.ReasonDynamicCode, detail: "the table a bulk write copies into is not a constant"})
		return nil
	}
	fields, ok := names(sc.fields)
	if !ok {
		pr.gaps = append(pr.gaps, persistGap{fn: fn, op: sc.op, reason: model.ReasonDynamicCode, detail: "the fields a bulk write copies are not constant"})
		return nil
	}
	name := strings.Join(table, ".")
	txs, outside, err := pr.txOf(f, sc)
	known := true
	if errors.Is(err, errNoReceiver) || errors.Is(err, errTxNotKnown) {
		known, err = false, nil
	}
	if err != nil {
		return err
	}
	a := persistAccess{fn: fn, op: sc.op, coll: pr.sc.undeclared(name), name: name, mode: model.StoreModeInsert, lock: model.RowLockNone,
		text: model.NoIndex, txs: txs}
	switch {
	case !known:
		a.flags |= model.AccessTxNotKnown
	case outside || len(txs) == 0:
		a.flags |= model.AccessOutsideTx
	}
	for _, fl := range fields {
		u := persistUse{field: a.coll.undeclaredField(fl), name: fl, role: model.StoreRoleWritten, keyOp: model.KeyOpNone,
			value: model.StoreValueComputed, operand: model.NoIndex, at: model.NoOp, elem: model.NoIndex}
		if sc.rows != model.NoIndex {
			u.value, u.operand = model.StoreValueParam, sc.rows
		}
		a.uses = append(a.uses, u)
	}
	defaults(&a)
	pr.accs = append(pr.accs, a)
	return nil
}
