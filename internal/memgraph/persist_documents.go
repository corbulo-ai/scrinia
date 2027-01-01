package memgraph

import (
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Document stores: a call of a store's client that reads or writes documents (a rule's role model.EffectDocuments, whose text
// is what it does) is an access of a collection of the store kind Search named by the index it is given (EffectTable), with two
// fields every document has: _id, by which the call selects one (EffectKey), and _source, the document (EffectValue). The parts
// of a request may be made by calls of their own: the options the call is given (client.Search(client.Search.WithIndex("a"))) and the
// calls before it in a chain (client.Index("a").Id(id).Do(ctx)); a rule of each states its part alone.
//
// An index is told by its constant text, wherever a caller of the function gives it: a function of the program that wraps the client
// is an access of every index its callers name. An index with a part that is no constant is told with "*" in its place, as the store
// itself writes a pattern. What does not tell is a gap at the call: an index of no constant part; a request whose indices are in its
// body (a bulk request, a multi-search).

// documentStore is the name of the store holding every index.
const documentStore = "documents"

// inBody is the text of a call whose request says in its body what is done, and to which index.
const inBody = "InBody"

// documentModes are the accesses a rule states of a call of a document store.
var documentModes = map[string]model.StoreMode{"Insert": model.StoreModeInsert, "Update": model.StoreModeUpdate,
	"Delete": model.StoreModeDelete, "Read": model.StoreModeRead}

// requestPart is one operand of a request: its role, the call it is given to and the operand slot there, or, with member, the
// member of the object that operand is.
type requestPart struct {
	role   model.EffectRole
	call   model.OpIx
	slot   uint32
	member model.StrIx
}

// documentCalls are f's calls of a document store with what each does, and the parts every call states.
func documentCalls(f *fnInfo) (does map[model.OpIx]string, parts map[model.OpIx][]requestPart) {
	e := &f.x.Effects
	for r, c := range e.Call {
		role := e.Role[r]
		if role == model.EffectDocuments && e.Field[r] != model.NoStr {
			if does == nil {
				does = map[model.OpIx]string{}
			}
			does[c] = f.x.Strings.At(e.Field[r])
		}
		if role != model.EffectTable && role != model.EffectKey && role != model.EffectValue || e.Operand[r] == model.NoIndex {
			continue
		}
		if parts == nil {
			parts = map[model.OpIx][]requestPart{}
		}
		parts[c] = append(parts[c], requestPart{role: role, call: c, slot: e.Operand[r], member: e.Field[r]})
	}
	return does, parts
}

// documents adds the accesses of f's calls of document stores.
func (pr *persistRun) documents(fn uint32, f *fnInfo) error {
	does, parts := documentCalls(f)
	calls := make([]model.OpIx, 0, len(does))
	for c := range does {
		calls = append(calls, c)
	}
	slices.Sort(calls)
	for _, c := range calls {
		gap := func(detail string) {
			pr.gaps = append(pr.gaps, persistGap{fn: fn, op: c, reason: model.ReasonStatementNotRead, detail: detail})
		}
		req := &requestRead{f: f, does: does, parts: parts, seen: map[model.OpIx]bool{}}
		req.call(c)
		var names []string
		stated, open, own := false, false, false
		for _, p := range req.out {
			if p.role != model.EffectTable {
				continue
			}
			ns, known, given, err := pr.indexNames(f, p)
			if err != nil {
				return err
			}
			stated, open, own = stated || given, open || given && !known, own || given && p.call == c
			for _, n := range ns {
				if !slices.Contains(names, n) {
					names = append(names, n)
				}
			}
		}
		slices.Sort(names)
		options := req.open && !own // an index the call itself is given is no option's to change
		mode, told := documentModes[does[c]]
		switch {
		case !told:
			gap("a request that says in its body what is done to which documents")
			if len(names) == 0 {
				continue
			}
			mode = model.StoreModeUpdate // to documents of the index the call names
		case options:
			gap("an option of the request is not made at the call: it may name the index")
		case !stated && mode == model.StoreModeRead:
			gap("the request names no index at the call: its body does, or every index is searched")
		case !stated:
			gap("the request names no index at the call")
		case open:
			gap("the name of an index the request names is not constant")
		}
		for _, n := range names {
			coll := pr.sc.index(n)
			a := persistAccess{fn: fn, op: c, coll: coll, name: n, mode: mode, lock: model.RowLockNone, text: model.NoIndex, flags: model.AccessTxNotKnown}
			for _, p := range req.out {
				if p.role != model.EffectKey || !pr.passes(f, p) {
					continue
				}
				a.uses = append(a.uses, documentUse(coll, "_id", model.StoreRoleKey, model.KeyOpEqual, p, c))
				break
			}
			switch mode {
			case model.StoreModeRead:
				a.uses = append(a.uses, persistUse{field: coll.undeclaredField("_source"), name: "_source", role: model.StoreRoleSelected,
					keyOp: model.KeyOpNone, value: model.StoreValueNone, operand: model.NoIndex, at: model.NoOp, elem: model.NoIndex})
			case model.StoreModeInsert, model.StoreModeUpdate:
				for _, p := range req.out {
					if p.role == model.EffectValue && pr.passes(f, p) {
						a.uses = append(a.uses, documentUse(coll, "_source", model.StoreRoleWritten, model.KeyOpNone, p, c))
						break
					}
				}
			case model.StoreModeInvalid, model.StoreModeDelete:
			}
			pr.accs = append(pr.accs, a)
		}
	}
	return nil
}

// documentUse is the use of field name by part p of the request of call c: its operand is that part's, where a call before c is given
// it at that call.
func documentUse(coll *schemaColl, name string, role model.StoreRole, op model.StoreKeyOp, p requestPart, c model.OpIx) persistUse {
	at := model.NoOp
	if p.call != c {
		at = p.call
	}
	return persistUse{field: coll.undeclaredField(name), name: name, role: role, keyOp: op, value: model.StoreValueParam, operand: p.slot, at: at, elem: model.NoIndex}
}

// passes reports whether the call gives part p a value: an operand it passes, or, of a member, one the object may have.
func (pr *persistRun) passes(f *fnInfo, p requestPart) bool {
	alts, err := pr.partAlts(f, p)
	if err != nil {
		return true // asked again where it matters (indexNames), and told there
	}
	return slices.ContainsFunc(alts, func(a valAlt) bool { return !a.absent })
}

// partAlts are the ways part p of a request is made (networkRun.valueAlts). The member of an object the function itself makes and
// holds in one local (req := IndexRequest{Index: …}; req.Do(…)) is read of that object: its origins would run on into every
// value written into it, the body and the id among them.
func (pr *persistRun) partAlts(f *fnInfo, p requestPart) ([]valAlt, error) {
	if p.member != model.NoStr {
		if v, ok := f.b.CallOperand(p.call, p.slot); ok && int(v) < len(f.b.Ops.Kind) {
			if x := source(f.b, model.OpIx(v)); f.b.Ops.Kind[x] == model.OpConstructObject {
				return pr.nr.objectMember(f.value(uint32(x)), f.x.Strings.At(p.member), map[uint32]bool{})
			}
		}
	}
	return pr.nr.valueAlts(f, p.call, p.slot, p.member)
}

// requestRead gathers the parts of one request.
type requestRead struct {
	f     *fnInfo
	does  map[model.OpIx]string
	parts map[model.OpIx][]requestPart
	seen  map[model.OpIx]bool
	out   []requestPart
	open  bool // an option of the call is not made where the call is
}

// call adds the parts call c states, those of the calls that make its options, and those of the calls before it in its chain.
func (q *requestRead) call(c model.OpIx) {
	if q.seen[c] {
		return
	}
	q.seen[c] = true
	q.out = append(q.out, q.parts[c]...)
	b := q.f.b
	if b.Ops.Kind[c] != model.OpCall {
		return
	}
	for _, x := range b.PackedElems(c) {
		if int(x) < len(b.Ops.Kind) {
			q.option(source(b, model.OpIx(x)))
		}
	}
	if b.Ops.Flags[c]&model.OpSpread != 0 {
		q.open = true // options handed on as a list (opts...)
	}
	for _, slot := range []uint32{0, 1} { // the function value called (client.Index), or the receiver
		if v, ok := b.CallOperand(c, slot); ok {
			x := source(b, model.OpIx(v))
			if b.Ops.Kind[x] == model.OpLoad && int(b.Ops.A[x]) < len(b.Ops.Kind) {
				x = source(b, model.OpIx(b.Ops.A[x])) // a method of the value the chain's last pointer points to
			}
			if b.Ops.Kind[x] == model.OpCall && q.does[x] == "" {
				q.call(x)
			}
		}
	}
}

// option adds the part an option of the request states: a call whose rule says so; a call of a rule that says nothing of it, or none,
// states none that is read. A value that is no call may be any option.
func (q *requestRead) option(x model.OpIx) {
	if q.f.b.Ops.Kind[x] == model.OpCall {
		q.out = append(q.out, q.parts[x]...)
		return
	}
	q.open = true
}

// indexNames are the names of the indices part p of a request may name, in order: the constant texts its value has at the call or at
// the calls of the function that give it, a list's each. known is false when some text of it is not constant in any part; given is
// false when the request states none (a member its object has not, an operand not passed).
func (pr *persistRun) indexNames(f *fnInfo, p requestPart) (names []string, known, given bool, err error) {
	alts, err := pr.partAlts(f, p)
	if err != nil {
		return nil, false, false, err
	}
	known = true
	for _, va := range alts {
		if va.absent {
			continue
		}
		given = true
		if list, isList := pr.listed(va); isList {
			known = known && len(list) > 0
			for _, x := range list {
				ns, ok, err := pr.indexTexts(x)
				if err != nil {
					return nil, false, false, err
				}
				names, known = append(names, ns...), known && ok
			}
			continue
		}
		ns, ok, err := pr.indexTexts(va)
		if err != nil {
			return nil, false, false, err
		}
		names, known = append(names, ns...), known && ok
	}
	return names, known, given, nil
}

// listed are the elements of the list alternative va is, when it is one written out; isList false for anything else.
func (pr *persistRun) listed(va valAlt) (out []valAlt, isList bool) {
	if va.hole || va.unknown || va.absent {
		return nil, false
	}
	f, i, ok := pr.gr.opOf(va.node)
	if !ok {
		return nil, false
	}
	x := source(f.b, model.OpIx(i))
	if f.b.Ops.Kind[x] != model.OpConstructCollection {
		return nil, false
	}
	add := func(v model.Operand) {
		if int(v) < len(f.b.Ops.Kind) {
			out = append(out, valAlt{node: f.value(uint32(v)), stack: va.stack})
		}
	}
	sp := f.b.Ops.Extra[x]
	for _, v := range f.b.Operands[sp.Off : sp.Off+sp.N] {
		add(v)
	}
	for i := range f.b.Ops.Kind {
		if w, ok := f.b.AsElemWrite(model.OpIx(i)); ok && source(f.b, w.Base()) == x {
			add(model.Operand(w.Value()))
		}
	}
	return out, true
}

// indexTexts are the index names alternative va's text may be, "*" for each part of it that is no constant; ok false when
// one of them is not told: no part of it is constant, or it is what no caller is known to give.
func (pr *persistRun) indexTexts(va valAlt) (names []string, ok bool, err error) {
	e, err := pr.nr.texts(va)
	if err != nil {
		return nil, false, err
	}
	return pr.givenTexts(e, map[texpr]bool{})
}

// givenTexts is indexTexts of text e: filled at every call site of the function whose parameter it holds.
func (pr *persistRun) givenTexts(e texpr, seen map[texpr]bool) (names []string, ok bool, err error) {
	if t, constant := splicedText(pr.nr.ex, e); constant {
		// the store takes a list of indices as one text too (a,b)
		for _, n := range strings.Split(strings.ReplaceAll(t, splicedMarker, "*"), ",") {
			for strings.Contains(n, "**") {
				n = strings.ReplaceAll(n, "**", "*")
			}
			if n = strings.TrimSpace(n); strings.Trim(n, "*") != "" {
				names = append(names, n)
			}
		}
		return names, len(names) > 0, nil
	}
	fn, holed := holeFn(pr.nr.ex, e)
	if !holed || seen[e] {
		return nil, false, nil
	}
	seen[e] = true
	defer delete(seen, e)
	sites := pr.gr.callSites(fn)
	ok = len(sites) > 0
	for _, site := range sites {
		filled, _, err := pr.nr.fillShape(e, site)
		if err != nil {
			return nil, false, err
		}
		ns, siteOK, err := pr.givenTexts(filled, seen)
		if err != nil {
			return nil, false, err
		}
		names, ok = append(names, ns...), ok && siteOK
	}
	return names, ok, nil
}
