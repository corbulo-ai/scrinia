package memgraph

import (
	"context"
	"fmt"
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The keyed payloads (catalogue W6 provide and W7 inject: derive across's ItemProvide and ItemInject items), linked
// once at publication beside the publish-subscribe rows (PubSubPayloads), as the same payload rows (NetworkPayloads,
// FamPayload). Where a publication's topic is a text, a provision's key is an identity, matched as the language
// matches it:
//   - an item's key is a class's declaration (the item's Type: a class named as a value, or a parameter's declared
//     type for an injection by type), or the value of its key operand (KeyOp, KeySlot), read by its origins: each end
//     a constant text, a function's or class's declaration, or the object itself (the node it is made at: a context
//     createContext made). A key operand whose origins break, or end anywhere else, is open: it keeps the
//     identities it did find, and its openness matches no key by itself;
//   - a provision's value is its handler operand; an injection receives it in the call's result, or in a parameter
//     of the callable the item names (a decorated parameter, a consumer's function), or, by type, in each parameter of
//     the class's constructor no other injection decorates;
//   - an injection whose key is open gets one Open row from its key operand (Reason DynamicName where the key's value
//     is no constant, else OpenDispatch) and no provider's row: which provider it names is not known, and an open key
//     is never a closed set of every provider;
//   - every provision whose key shares an identity with the injection's gives a row from its value into the
//     injection's receiver. The receiver's answer is open (a row of Reason OpenDispatch from the value not followed,
//     as a call-site state's, AuxSourcesOpen) where a provider of its key is not all known: a provision whose value is
//     not followed; a provision of the protocol whose key is open (no row of its own: one open row at each injection,
//     from the injection's key operand); a library object that provides when invoked (KeyedObject: a context's Provider read) whose
//     value reaches an invocation no item states (an element rendered by a type the program reads from elsewhere),
//     or an invocation whose function value is not known at all (its origins break: a dynamic element type), which
//     may invoke such an object; and, for an injection whose rule gives no value of its own (no KeyedFallback), no
//     provision of its key at all: a provider the program does not state.
//
// Keys and openness are per protocol (Catalog.Protocol of the item's rule's package): a React provider is no NestJS
// provider of the same class.

// keyID is one identity a key may be: a constant text, a declaration, or a node.
type keyID struct {
	form uint8 // keyText, keyDecl or keyNode
	text string
	decl model.KeyHash
	node uint32
}

const (
	keyText uint8 = iota + 1
	keyDecl
	keyNode
)

// keySet are the identities a key may be; open: any other one too, and dynamic when that is because the key's
// value is not one constant (its origins break or end at a value that names none: keyOf).
type keySet struct {
	ids     []keyID
	open    bool
	dynamic bool
}

// meets reports whether two keys may be one identity they both state: their ids intersect. An open key meets no
// other by its openness: which identity it is is not known, so it is no provider's and no injection's closed match
// (an open key's injection is one Open row; an open key's provision opens the injections of its protocol).
func (k keySet) meets(o keySet) bool {
	for _, a := range k.ids {
		if slices.Contains(o.ids, a) {
			return true
		}
	}
	return false
}

// keyIndex finds the items whose keys a key meets (meets: an identity both state), of the key's protocol, by a hash
// join: each item is found under each of its key's identities, and an item that meets every key of its
// protocol (an unstated invocation whose key is open) under the protocol. Each item is added under its id.
type keyIndex struct {
	byID  map[protoKey][]int
	every map[string][]int // per protocol, the items meeting every key of it
	steps int64            // the work of the lookups: entries visited
}

// protoKey is an identity of a protocol.
type protoKey struct {
	proto string
	id    keyID
}

// add adds item id: of protocol proto, under key; every: it meets every key of its protocol.
func (x *keyIndex) add(id int, proto string, key keySet, every bool) {
	if every {
		if x.every == nil {
			x.every = map[string][]int{}
		}
		x.every[proto] = append(x.every[proto], id)
	}
	if x.byID == nil {
		x.byID = map[protoKey][]int{}
	}
	for _, k := range key.ids {
		pk := protoKey{proto, k}
		if ids := x.byID[pk]; len(ids) == 0 || ids[len(ids)-1] != id {
			x.byID[pk] = append(ids, id)
		}
	}
}

// meeting returns out with the ids of the items of protocol proto whose keys meet key, or that meet every key, appended,
// ascending, each once (out is given empty: a buffer reused).
func (x *keyIndex) meeting(proto string, key keySet, out []int) []int {
	for _, k := range key.ids {
		for _, id := range x.byID[protoKey{proto, k}] {
			x.steps++
			out = append(out, id)
		}
	}
	for _, id := range x.every[proto] {
		x.steps++
		out = append(out, id)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// keyedItem is one ItemProvide or ItemInject row of a callable's wiring, with its key read.
type keyedItem struct {
	fn    uint32
	row   uint32
	op    model.OpIx
	proto string
	key   keySet
	// a provision's value (slot 0: none followed); an injection's key operand (slot NoIndex: none)
	at operandSite
	// the key operand's site, the value an open row of the item comes from
	keyAt operandSite
	form  model.KeyedForm
	compl model.Completeness
}

// keyedRun reads the keyed items of the held generation.
type keyedRun struct {
	ctx     context.Context
	gr      *Graph
	origins *Desc
	protoOf func(model.FrameworkID) string
	share   *SubShare // the origins questions' sub-query tabulations, shared (each question answers as alone)
	// decor are the parameters an injection of the generation names itself (decorated), read at the first ask;
	// decorRows the wiring rows read for them
	decor     map[decoratedParam]bool
	decorRows int64
	// answers are the origins of the key and invoked operands, asked ahead as one relation for their answers
	// (askOrigins); waves counts the relations asked, late the operands read that none held
	answers     map[uint32]*Result
	waves, late int64
}

// decoratedParam is parameter pos of the callables of key k.
type decoratedParam struct {
	k   model.KeyHash
	pos uint32
}

// askOrigins asks the origins of the values starts not yet held as one relation for their answers and holds them.
func (kr *keyedRun) askOrigins(starts []uint32) error {
	var todo []uint32
	for _, s := range starts {
		if _, ok := kr.answers[s]; !ok {
			todo = append(todo, s)
		}
	}
	slices.Sort(todo)
	todo = slices.Compact(todo)
	if len(todo) == 0 {
		return nil
	}
	kr.waves++
	got, err := kr.gr.answerRelation(kr.ctx, kr.origins, todo, kr.share)
	if err != nil {
		return fmt.Errorf("memgraph: the origins of %d keyed operands: %w", len(todo), err)
	}
	for _, s := range todo {
		kr.answers[s] = got[s]
	}
	return nil
}

// originsOf is value n's origins answer: held when the relation asked ahead holds it, else asked now (late).
func (kr *keyedRun) originsOf(n uint32) (*Result, error) {
	if res, ok := kr.answers[n]; ok {
		return res, nil
	}
	kr.late++
	if err := kr.askOrigins([]uint32{n}); err != nil {
		return nil, err
	}
	return kr.answers[n], nil
}

// keyStart is the value whose origins item r of f's wiring reads for its key (item: its key operand); false for an
// item whose key is no operand's (a type, a constant path, an invoked value: unstatedInvocations reads its own).
func keyStart(f *fnInfo, r uint32) (uint32, bool) {
	w := &f.x.Wiring
	if w.Keyed[r]&model.KeyedInvoked != 0 || w.Type[r] != (model.KeyHash{}) || w.Path[r] != model.NoStr || w.KeySlot[r] == model.NoIndex {
		return 0, false
	}
	v, ok := f.b.CallOperand(w.KeyOp[r], w.KeySlot[r])
	if !ok || int(v) >= len(f.b.Ops.Kind) {
		return 0, false
	}
	return f.value(uint32(v)), true
}

// keyedPayloads appends the keyed payload rows of the held generation to p (above).
func (gr *Graph) keyedPayloads(ctx context.Context, p *model.NetworkPayloads, protocol func(model.FrameworkID) string) (err error) {
	origins, err := Query("origins")
	if err != nil {
		return err
	}
	kr := &keyedRun{ctx: ctx, gr: gr, origins: origins, protoOf: protocol, share: unitShare(gr.charge), answers: map[uint32]*Result{}}
	defer func() { err = cmpErr(err, gr.dropShare(kr.share)) }()
	defer func() {
		gr.prof.Count("keyed origin relations", kr.waves)
		gr.prof.Count("keyed origins asked late", kr.late)
	}()
	var provides, objects, invoked, injects []keyedItem
	own, err := gr.networkOwnOf(ctx)
	if err != nil {
		return err
	}
	// the origins of every key operand, asked as one relation ahead of the reading
	var starts []uint32
	for c, f := range gr.fns {
		if f == nil || f.absent || f.x == nil || !own.keyedCols[uint32(c)] {
			continue
		}
		for _, r := range own.keyed[uint32(c)] {
			if n, ok := keyStart(f, r); ok {
				starts = append(starts, n)
			}
		}
	}
	if err := kr.askOrigins(starts); err != nil {
		return err
	}
	for c, f := range gr.fns {
		if f == nil || f.absent || f.x == nil {
			continue
		}
		w := &f.x.Wiring
		if !own.keyedCols[uint32(c)] {
			continue // a generation stored before the keyed columns: no keyed item
		}
		for _, r := range own.keyed[uint32(c)] { // its provisions and injections (network_portions.go)
			if err := ctx.Err(); err != nil {
				return err
			}
			it, err := kr.item(uint32(c), f, r)
			if err != nil {
				return err
			}
			switch {
			case w.Kind[r] == model.ItemInject:
				injects = append(injects, it)
			case it.form&model.KeyedObject != 0:
				objects = append(objects, it)
			case it.form&model.KeyedInvoked != 0:
				invoked = append(invoked, it)
			default:
				provides = append(provides, it)
			}
		}
	}
	if len(injects) == 0 {
		return nil
	}
	unstated, err := kr.unstatedInvocations(objects, invoked)
	if err != nil {
		return err
	}
	// a provision whose key is not known may provide any key of its protocol: it is no row of its own, and every
	// injection of the protocol is open (a provider the rows do not follow)
	openProvider := map[string]bool{}
	for _, pv := range provides {
		if pv.key.open {
			openProvider[pv.proto] = true
		}
	}
	// the provisions and unstated invocations an injection's key meets, found by its identities (a hash join), never by
	// asking each provision
	provIdx, unstatedIdx := &keyIndex{}, &keyIndex{}
	for i, pv := range provides {
		provIdx.add(i, pv.proto, pv.key, false)
	}
	for i, u := range unstated {
		// an invocation that may render any provider object of the protocol (u.key open) opens every injection
		unstatedIdx.add(i, u.proto, u.key, u.key.open)
	}
	defer func() {
		gr.prof.Count("keyed match steps", provIdx.steps+unstatedIdx.steps)
	}()
	var matched []int
	for _, in := range injects {
		for _, rv := range kr.receivers(in) {
			if rv.key.open {
				// which provider the key names is not known: one Open row, and no provider's row
				why := model.ReasonOpenDispatch
				if rv.key.dynamic {
					why = model.ReasonDynamicName
				}
				addPayload(p, model.NoIndex, in.keyAt, rv.fn, rv.param, rv.op, WholeMember, why)
				continue
			}
			provided := false
			matched = provIdx.meeting(in.proto, rv.key, matched[:0])
			for _, i := range matched {
				pv := provides[i]
				provided = true
				if pv.at.slot == 0 || pv.compl == model.CompletenessOpen || pv.key.open {
					// a provider whose value, or whose key, is not followed
					addPayload(p, model.NoIndex, pv.keyAt, rv.fn, rv.param, rv.op, WholeMember, model.ReasonOpenDispatch)
				}
				if pv.at.slot != 0 {
					addPayload(p, model.NoIndex, pv.at, rv.fn, rv.param, rv.op, WholeMember, model.ReasonInvalid)
				}
			}
			matched = unstatedIdx.meeting(in.proto, rv.key, matched[:0])
			for _, i := range matched {
				addPayload(p, model.NoIndex, unstated[i].at, rv.fn, rv.param, rv.op, WholeMember, model.ReasonOpenDispatch)
			}
			if openProvider[in.proto] || !provided && in.form&model.KeyedFallback == 0 {
				// a provision of the protocol whose key is not known, or nothing the program states provides the key:
				// a provider the rows do not follow
				addPayload(p, model.NoIndex, in.keyAt, rv.fn, rv.param, rv.op, WholeMember, model.ReasonOpenDispatch)
			}
		}
	}
	return nil
}

// item reads row r of callable c's (f) wiring: a keyed item.
func (kr *keyedRun) item(c uint32, f *fnInfo, r uint32) (keyedItem, error) {
	w := &f.x.Wiring
	it := keyedItem{fn: c, row: r, op: w.Op[r], proto: kr.protoOf(w.Framework[r]), form: w.Keyed[r], compl: w.Compl[r]}
	it.at = operandSite{fn: c, op: w.HandlerOp[r], slot: w.HandlerSlot[r]}
	it.keyAt = operandSite{fn: c, op: w.Op[r], slot: model.NoIndex}
	switch {
	case w.Keyed[r]&model.KeyedInvoked != 0:
		// the value invoked: what it may be is read by unstatedInvocations
		it.keyAt = operandSite{fn: c, op: w.KeyOp[r], slot: w.KeySlot[r]}
	case w.Type[r] != (model.KeyHash{}):
		it.key = keySet{ids: []keyID{{form: keyDecl, decl: w.Type[r]}}}
	case w.Path[r] != model.NoStr:
		it.key = keySet{ids: []keyID{{form: keyText, text: f.x.Strings.At(w.Path[r])}}}
	case w.KeySlot[r] != model.NoIndex:
		it.keyAt = operandSite{fn: c, op: w.KeyOp[r], slot: w.KeySlot[r]}
		k, err := kr.keyOf(f, w.KeyOp[r], w.KeySlot[r])
		if err != nil {
			return it, err
		}
		it.key = k
	case w.Keyed[r]&model.KeyedByType != 0:
		// keyed per parameter (receivers)
	default:
		it.key = keySet{open: true}
	}
	return it, nil
}

// keyOf is the key operand slot of op of f is: its origins' ends, each an identity (keyID); open when they break or
// end at a value that names none.
func (kr *keyedRun) keyOf(f *fnInfo, op model.OpIx, slot uint32) (keySet, error) {
	gr := kr.gr
	v, ok := f.b.CallOperand(op, slot)
	if !ok || int(v) >= len(f.b.Ops.Kind) {
		return keySet{open: true, dynamic: true}, nil
	}
	n := f.value(uint32(v))
	res, err := kr.originsOf(n)
	if err != nil {
		return keySet{}, fmt.Errorf("memgraph: the origins of the key at %s: %w", gr.NodeID(n), err)
	}
	// the constant ids found are kept beside an open part: a key that may be "a" or what a parameter holds meets "a"
	out := keySet{open: len(res.Breaks) > 0}
	ends := make([]uint32, 0, len(res.Ends))
	for e := range res.Ends {
		ends = append(ends, e)
	}
	sort.Slice(ends, func(i, j int) bool { return ends[i] < ends[j] })
	for _, e := range ends {
		id, ok := kr.identity(e, res.Ends[e])
		if !ok {
			out.open = true
			continue
		}
		if !slices.Contains(out.ids, id) {
			out.ids = append(out.ids, id)
		}
	}
	if len(out.ids) == 0 {
		out.open = true
	}
	out.dynamic = out.open
	return out, nil
}

// identityEnds are the origins' ends that name one identity.
var identityEnds = map[string]bool{"literal": true, "function": true, "allocation": true, "library_result": true}

// identity is the identity origins end node n (its ends names) names: a string literal's text, a function's or a
// class's declaration, else the node; ok false for an end that names no one value.
func (kr *keyedRun) identity(n uint32, names []string) (keyID, bool) {
	gr := kr.gr
	named := false
	for _, s := range names {
		named = named || identityEnds[endName(s)]
	}
	if !named {
		return keyID{}, false
	}
	f, i, ok := gr.opOf(n)
	if !ok {
		return keyID{form: keyNode, node: n}, true
	}
	b, o := f.b, &f.b.Ops
	switch o.Kind[i] {
	case model.OpLiteral:
		r := uint32(o.A[i])
		if r < uint32(len(b.Lits.Kind)) && b.Lits.Kind[r] == model.LitString && b.Lits.Text[r] != model.NoStr {
			return keyID{form: keyText, text: b.Strings.At(b.Lits.Text[r])}, true
		}
	case model.OpFuncRef:
		if k := symDecl(b, model.SymIx(o.A[i])); k != (model.KeyHash{}) {
			return keyID{form: keyDecl, decl: k}, true
		}
	case model.OpInvalid, model.OpAddrElem, model.OpAddrField, model.OpAddrGlobal, model.OpAddrLocal, model.OpAppend, model.OpAssign,
		model.OpAwait, model.OpCall, model.OpCaptureIn, model.OpCatch, model.OpChanClose, model.OpChanMake, model.OpChanRecv,
		model.OpChanSend, model.OpCleanup, model.OpClosure, model.OpConstructCollection, model.OpConstructObject, model.OpConvert,
		model.OpCopyElems, model.OpCopyMembers, model.OpDefine, model.OpElemRead, model.OpElemWrite, model.OpExtract,
		model.OpFieldRead, model.OpFieldWrite, model.OpGlobalRead, model.OpGlobalWrite, model.OpInvalidate, model.OpIterDerived,
		model.OpIterElem, model.OpIterKey, model.OpIterNext, model.OpLoad, model.OpMerge, model.OpOpaqueCall, model.OpOpaqueStmt,
		model.OpOpaqueValue, model.OpOperator, model.OpParam, model.OpRecover, model.OpSlice, model.OpStore, model.OpTypeAssert,
		model.OpUse, model.OpYield, model.OpZero:
	}
	return keyID{form: keyNode, node: n}, true // any other value: the node itself is its identity
}

// symDecl is the declaration key of symbol s of body b, its package, receiver and name (derive across's symKey):
// zero for none.
func symDecl(b *model.Body, s model.SymIx) model.KeyHash {
	sy := &b.Syms
	if s == model.NoSym || int(s) >= len(sy.Kind) {
		return model.KeyHash{}
	}
	str := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return b.Strings.At(x)
	}
	return model.StableKey{Package: str(sy.Pkg[s]), Receiver: str(sy.Recv[s]), Name: str(sy.Name[s])}.Hash()
}

// keyedRecv is one value an injection lands in, with the key it is under.
type keyedRecv struct {
	fn, param uint32
	op        model.OpIx
	key       keySet
}

// receivers are the values injection in lands in: the call's result; a parameter of the callable it names; by type,
// each parameter of the class's constructor no other injection of the generation decorates, under its declared
// type. An injection whose callable the load does not hold has none.
func (kr *keyedRun) receivers(in keyedItem) []keyedRecv {
	gr := kr.gr
	f := gr.fns[in.fn]
	w := &f.x.Wiring
	r := in.row
	if w.Callable[r] == (model.KeyHash{}) && (w.SubParam[r] != model.NoIndex || in.form&model.KeyedByType != 0) {
		return nil // a parameter, or a class, that is not known
	}
	if w.Callable[r] == (model.KeyHash{}) {
		return []keyedRecv{{fn: in.fn, param: model.NoIndex, op: in.op, key: in.key}}
	}
	var out []keyedRecv
	for _, g := range gr.byKey[w.Callable[r]] {
		if !gr.Fn(g) || gr.fns[g].absent {
			continue
		}
		gf := gr.fns[g]
		if w.SubParam[r] != model.NoIndex {
			// one decorated parameter: under the item's key, or by its declared type
			if p, ok := gf.params[w.SubParam[r]]; ok {
				key := in.key
				if in.form&model.KeyedByType != 0 {
					key = declaredKey(gf, p)
				}
				out = append(out, keyedRecv{fn: g, param: w.SubParam[r], op: noOp, key: key})
			}
			continue
		}
		positions := make([]uint32, 0, len(gf.params))
		for pos := range gf.params {
			positions = append(positions, pos)
		}
		slices.Sort(positions)
		for _, pos := range positions {
			if kr.decorated(w.Callable[r], pos) {
				continue
			}
			out = append(out, keyedRecv{fn: g, param: pos, op: noOp, key: declaredKey(gf, gf.params[pos])})
		}
	}
	return out
}

// decorated reports whether an injection of the generation names parameter pos of callable k itself (a decorated
// parameter). The generation's injections are read once per run, at the first ask (never once per
// parameter).
func (kr *keyedRun) decorated(k model.KeyHash, pos uint32) bool {
	if kr.decor == nil {
		kr.decor = map[decoratedParam]bool{}
		for _, f := range kr.gr.fns {
			if f == nil || f.absent || f.x == nil {
				continue
			}
			w := &f.x.Wiring
			if len(w.Keyed) != len(w.Op) {
				continue
			}
			for r := range w.Op {
				kr.decorRows++
				if w.Kind[r] == model.ItemInject {
					kr.decor[decoratedParam{w.Callable[r], w.SubParam[r]}] = true
				}
			}
		}
	}
	return kr.decor[decoratedParam{k, pos}]
}

// declaredKey is the key parameter op p of g is injected under by its declared type: the named type's declaration;
// open for a parameter of no named type.
func declaredKey(g *fnInfo, p uint32) keySet {
	b := g.b
	t := b.Ops.Type[p]
	if t == model.NoType || int(t) >= len(b.Types.Kind) || b.Types.Kind[t] != model.TypeNamed {
		return keySet{open: true}
	}
	if k := symDecl(b, b.Types.Sym[t]); k != (model.KeyHash{}) {
		return keySet{ids: []keyID{{form: keyDecl, decl: k}}}
	}
	return keySet{open: true}
}

// unstatedInvocations are the provisions no item states: per library call invoking a value no item of the call
// names (invoked: KeyedInvoked), the value's origins — a provider object (objects) among their nodes provides there
// under its key; an invocation whose origins break may invoke one of any key, of every protocol a provider object
// is of. An invocation in a language no provider object is in invokes none. None when the generation reads no
// provider object.
func (kr *keyedRun) unstatedInvocations(objects, invoked []keyedItem) ([]keyedItem, error) {
	if len(objects) == 0 {
		return nil, nil
	}
	gr := kr.gr
	byNode := map[uint32][]keyedItem{}
	var protos []string
	langs := map[model.LanguageID]bool{}
	for _, ob := range objects {
		n := gr.fns[ob.fn].value(uint32(ob.op))
		byNode[n] = append(byNode[n], ob)
		if !slices.Contains(protos, ob.proto) {
			protos = append(protos, ob.proto)
		}
		if l, ok := gr.languageOf(ob.fn); ok {
			langs[l] = true
		}
	}
	slices.Sort(protos)
	// the origins of the values invoked in a provider object's language, asked as one relation ahead of the reading
	var starts []uint32
	for _, iv := range invoked {
		if l, ok := gr.languageOf(iv.fn); ok && !langs[l] {
			continue
		}
		f := gr.fns[iv.fn]
		if v, ok := f.b.CallOperand(iv.keyAt.op, iv.keyAt.slot); ok && int(v) < len(f.b.Ops.Kind) {
			starts = append(starts, f.value(uint32(v)))
		}
	}
	if err := kr.askOrigins(starts); err != nil {
		return nil, err
	}
	var out []keyedItem
	prog := gr.progress(kr.ctx, "unstated invocations", len(invoked))
	for _, iv := range invoked {
		if err := prog.Item(gr.callableItem(kr.ctx, iv.fn)); err != nil {
			return nil, err
		}
		// a value of another language than every provider object's is none of them: a Go call invoking the
		// function it is handed renders no React context's provider, whatever its callers hand it
		if l, ok := gr.languageOf(iv.fn); ok && !langs[l] {
			continue
		}
		f := gr.fns[iv.fn]
		v, ok := f.b.CallOperand(iv.keyAt.op, iv.keyAt.slot)
		if !ok || int(v) >= len(f.b.Ops.Kind) {
			return nil, fmt.Errorf("memgraph: %s: keyed row %d invokes operand %d of op %d, which it does not have", gr.NodeID(iv.fn), iv.row, iv.keyAt.slot, iv.keyAt.op)
		}
		node := f.value(uint32(v))
		res, err := kr.originsOf(node)
		if err != nil {
			return nil, fmt.Errorf("memgraph: the origins of the value invoked at %s: %w", gr.NodeID(node), err)
		}
		open := len(res.Breaks) > 0
		for e, names := range res.Ends {
			open = open || len(byNode[e]) == 0 && !closedEnd(names) // a value from callers outside, or no one value
		}
		if open {
			for _, p := range protos {
				out = append(out, keyedItem{fn: iv.fn, op: iv.op, proto: p, key: keySet{open: true}, at: iv.keyAt})
			}
			continue
		}
		for _, e := range res.Nodes {
			for _, ob := range byNode[e] {
				out = append(out, keyedItem{fn: iv.fn, op: iv.op, proto: ob.proto, key: ob.key, at: iv.keyAt})
			}
		}
	}
	return out, nil
}

// closedEnd reports whether an origins end (its names) is one known value: an identity (identityEnds), the zero
// value, or code no path reaches.
func closedEnd(names []string) bool {
	for _, s := range names {
		if n := endName(s); !identityEnds[n] && n != "zero_value" && n != "unreached" {
			return false
		}
	}
	return len(names) > 0
}
