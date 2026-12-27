package memgraph

import (
	"slices"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Key-value stores: a call reading or writing a key-value store (model.EffectStore on the store it acts on,
// EffectKey on the key, EffectValue on the value written: cosmos's store.Get(key), Set(key, value), a collections
// Map's Get(ctx, key), Redis's GET and SET) is an access of a key space, a collection of the store kind KeyValue with
// two fields: key and value. A write of a value writes value keyed by key; a read selects value keyed by key; a write
// with no value deletes. The key space is where the store comes from, read along the store's origins (value flow,
// not the library's code): a call deriving a key space (EffectTable beside EffectStore: prefix.NewStore(parent,
// types.BlockKey), collections.NewMap(sb, prefix, "votes", …)) names it by the constant it is given (the prefix
// variable, the map's name); one given a value (a prefix of a provider's key) is a part of its parent's. A store
// that is no derived key space (a module's whole store) is keyed by its key's constant part: the variable a key is
// (types.ParamsKey), the one it is appended to, or a text's constant start ("session:" + id: session:*). A store
// whose key space is not decided is a gap at the call.

// keyValueStore is the name of the store holding every key space.
const keyValueStore = "key-value"

// keyValues adds the accesses of f's calls of key-value stores.
func (pr *persistRun) keyValues(fn uint32, f *fnInfo) error {
	roles := pr.rolesOf(f)
	dirs := map[model.OpIx]model.EffectAccess{}
	ac := &f.x.Access
	for i, c := range ac.Call {
		if ac.Label[i] == model.LabelStore {
			dirs[c] = ac.Access[i]
		}
	}
	var calls []model.OpIx
	for c, rs := range roles {
		if _, ok := roleAt(rs, model.EffectStore); !ok {
			continue
		}
		if _, derive := roleAt(rs, model.EffectTable); derive {
			continue // it derives a key space: no access
		}
		calls = append(calls, c)
	}
	sort.Slice(calls, func(i, j int) bool { return calls[i] < calls[j] })
	for _, c := range calls {
		rs := roles[c]
		st, _ := roleAt(rs, model.EffectStore)
		key, hasKey := roleAt(rs, model.EffectKey)
		val, hasVal := roleAt(rs, model.EffectValue)
		var mode model.StoreMode
		switch {
		case hasVal:
			mode = model.StoreModeUpdate // a key's value set, whether or not it was there
		case dirs[c] == model.AccessRead:
			mode = model.StoreModeRead
		case dirs[c] == model.AccessWrite:
			mode = model.StoreModeDelete
		default:
			pr.gaps = append(pr.gaps, persistGap{fn: fn, op: c, reason: model.ReasonStatementNotRead,
				detail: "a key-value call whose direction no rule states"})
			continue
		}
		keyOp := model.NoOp
		if hasKey {
			if k, ok := f.b.CallOperand(c, key.slot); ok && int(k) < len(f.b.Ops.Kind) {
				keyOp = source(f.b, model.OpIx(k))
			}
		}
		asked, searched := pr.gr.questionStart(), pr.keySearches
		if pr.searchesWhole {
			pr.keyState = map[keySearch]*keySearchState{} // every search computed for this call alone (Graph.SearchWhole)
		}
		spaces, err := pr.keySpaces(f, c, st.slot, keyOp)
		if err != nil {
			return err
		}
		pr.gr.question(asked, f.value(uint32(c)), pr.keySearches-searched) // its steps: the key-space searches it made
		if len(spaces) == 0 {
			pr.gaps = append(pr.gaps, persistGap{fn: fn, op: c, reason: model.ReasonStatementNotRead,
				detail: "the key space of the store the call reads or writes is not decided"})
			continue
		}
		for _, sp := range spaces {
			coll := pr.sc.keySpace(sp)
			a := persistAccess{fn: fn, op: c, coll: coll, name: sp, mode: mode, lock: model.RowLockNone, text: model.NoIndex,
				flags: model.AccessTxNotKnown}
			if hasKey {
				a.uses = append(a.uses, persistUse{field: coll.undeclaredField("key"), name: "key", role: model.StoreRoleKey,
					keyOp: model.KeyOpEqual, value: model.StoreValueParam, operand: key.slot, at: model.NoOp, elem: model.NoIndex})
			}
			switch mode {
			case model.StoreModeUpdate:
				a.uses = append(a.uses, persistUse{field: coll.undeclaredField("value"), name: "value", role: model.StoreRoleWritten,
					keyOp: model.KeyOpNone, value: model.StoreValueParam, operand: val.slot, at: model.NoOp, elem: model.NoIndex})
			case model.StoreModeRead:
				a.uses = append(a.uses, persistUse{field: coll.undeclaredField("value"), name: "value", role: model.StoreRoleSelected,
					keyOp: model.KeyOpNone, value: model.StoreValueNone, operand: model.NoIndex, at: model.NoOp, elem: model.NoIndex})
			case model.StoreModeInvalid, model.StoreModeInsert, model.StoreModeDelete:
			}
			pr.accs = append(pr.accs, a)
		}
	}
	return nil
}

// rolesOf are the operand roles of f's calls the persisted-data run reads (chainRoles), computed once per function.
func (pr *persistRun) rolesOf(f *fnInfo) map[model.OpIx][]chainRole {
	if r, ok := pr.fnRoles[f]; ok {
		return r
	}
	r := chainRoles(f)
	pr.fnRoles[f] = r
	return r
}

// keySearch is one key-space search (keySpaces): the call's value node, the store's operand slot and the key op it
// is asked with.
type keySearch [3]uint32

// keySearchState is a key-space search's place in the searches' component order (keySpaces): its visit index, the
// lowest index it reaches among the searches under way, and, once its component is complete, the component's answer.
type keySearchState struct {
	index, low int
	done       bool
	local      []string // its own answer, the component's other searches giving none
	out        []string // the component's answer
}

// keySpaces are the key spaces the store at operand slot s of call c of f may be: along its origins, the ones the
// calls deriving it name, else (a store no call derives: a module's whole store) the one its key op keyOp names.
//
// A search asks the searches of the stores its store is derived from; stores derived from one another in a cycle
// (each a part of the other) are one component of these searches, found as the searches run (Tarjan's strongly
// connected components). Every search of a component has one answer: the key spaces any of them reaches from outside
// the component, each search computed with the component's other searches giving none. A search's answer is shared
// with every later search of the same call, slot and key op, so each is computed once whatever path reaches it
// first: the answer does not depend on which store a search entered the cycle at, and stores derived through
// stacked diamonds, cyclic or not, are searched once each.
func (pr *persistRun) keySpaces(f *fnInfo, c model.OpIx, s uint32, keyOp model.OpIx) ([]string, error) {
	pr.keySearches++
	ks := keySearch{f.value(uint32(c)), s, uint32(keyOp)}
	var caller *keySearchState
	if n := len(pr.keyCalls); n > 0 {
		caller = pr.keyCalls[n-1]
	}
	if st, ok := pr.keyState[ks]; ok {
		if st.done {
			return slices.Clone(st.out), nil
		}
		// a search under way: the caller is in its component, whose answer it gives once complete
		caller.low = min(caller.low, st.index)
		return nil, nil
	}
	st := &keySearchState{index: len(pr.keyState), low: len(pr.keyState)}
	pr.keyState[ks] = st
	pr.keyStack = append(pr.keyStack, ks)
	pr.keyCalls = append(pr.keyCalls, st)
	out, err := pr.searchKeySpaces(f, c, s, keyOp)
	pr.keyCalls = pr.keyCalls[:len(pr.keyCalls)-1]
	if err != nil {
		return nil, err
	}
	st.local = out
	if st.low < st.index {
		// in the component of a search under way: the component's answer is made when it is complete
		caller.low = min(caller.low, st.low)
		return nil, nil
	}
	// st begins a component: the searches above it on the stack are its members
	i := len(pr.keyStack) - 1
	for pr.keyStack[i] != ks {
		i--
	}
	members := pr.keyStack[i:]
	pr.keyStack = pr.keyStack[:i]
	var all []string
	for _, m := range members {
		for _, n := range pr.keyState[m].local {
			if !slices.Contains(all, n) {
				all = append(all, n)
			}
		}
	}
	sort.Strings(all)
	for _, m := range members {
		ms := pr.keyState[m]
		ms.done, ms.out, ms.local = true, all, nil
	}
	return slices.Clone(all), nil
}

// searchKeySpaces is keySpaces' search of one store, the searches it asks answered as keySpaces answers them.
func (pr *persistRun) searchKeySpaces(f *fnInfo, c model.OpIx, s uint32, keyOp model.OpIx) ([]string, error) {
	v, ok := f.b.CallOperand(c, s)
	if !ok || int(v) >= len(f.b.Ops.Kind) {
		return nil, nil
	}
	seen := map[string]bool{}
	var out []string
	add := func(n string) {
		if n != "" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	// the nearest derivation first: the store is the result of a call deriving a key space, or a field or package
	// variable every writer of which stores one (a keeper's field its constructor sets): its key space alone. The
	// store's origins are read only when that does not decide it — they may pass through what every key space
	// shares (a schema builder each collection registers with) and reach all of them.
	if ns, ok, err := pr.nearSpaces(f, model.OpIx(v)); err != nil {
		return nil, err
	} else if ok {
		return ns, nil
	}
	derived := false
	roots, err := pr.storeRoots(f.value(uint32(v)))
	if err != nil {
		return nil, err
	}
	for _, n := range roots {
		g, i, ok := pr.gr.opOf(n)
		if !ok {
			continue
		}
		rs := pr.rolesOf(g)[model.OpIx(i)]
		tab, ok := roleAt(rs, model.EffectTable)
		if !ok {
			continue
		}
		derived = true
		if t, ok := g.b.CallOperand(model.OpIx(i), tab.slot); ok && int(t) < len(g.b.Ops.Kind) {
			if name := constName(g.b, source(g.b, model.OpIx(t))); name != "" {
				add(name)
				continue
			}
		}
		// a key space given a value (a provider's own prefix): a part of the parent's
		if parent, ok := roleAt(rs, model.EffectStore); ok {
			ns, err := pr.keySpaces(g, model.OpIx(i), parent.slot, model.NoOp)
			if err != nil {
				return nil, err
			}
			for _, n := range ns {
				add(n)
			}
		}
	}
	if len(out) > 1 {
		// several key spaces along the store's origins: they pass through what the key spaces share (a schema builder
		// every collection registers with), which says nothing of this store's — not decided
		return nil, nil
	}
	if !derived && keyOp != model.NoOp {
		if n := constName(f.b, keyOp); n != "" {
			add(n)
		} else if key, ok := roleAt(pr.rolesOf(f)[c], model.EffectKey); ok {
			// a key text built at run time (fmt.Sprintf("user:%s", id), "session:" + id): its constant start
			ts, err := pr.keyTexts(f, c, key.slot)
			if err != nil {
				return nil, err
			}
			for _, t := range ts {
				add(t)
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

// nearSpaces are the key spaces store op x of f derives from its nearest source: a call deriving one (its name, or
// its parent's when given a value), or a field or package variable whose every writer stores such a call's result;
// ok false when x is neither.
func (pr *persistRun) nearSpaces(f *fnInfo, x model.OpIx) (spaces []string, decided bool, err error) {
	x = source(f.b, x)
	if rs := pr.rolesOf(f)[x]; f.b.Ops.Kind[x] == model.OpCall {
		if _, ok := roleAt(rs, model.EffectTable); ok {
			n, err := pr.derivedSpaces(f, x)
			return n, len(n) > 0, err
		}
		return nil, false, nil
	}
	if f.b.Ops.Kind[x] != model.OpFieldRead && f.b.Ops.Kind[x] != model.OpGlobalRead {
		return nil, false, nil
	}
	var out []string
	for _, d := range pr.gr.readDecls(f.value(uint32(x))) {
		w := pr.co.declWrites(d)
		if w.open || len(w.values) == 0 {
			return nil, false, nil
		}
		for _, v := range w.values {
			g, i, ok := pr.gr.opOf(v)
			if !ok {
				return nil, false, nil
			}
			c := source(g.b, model.OpIx(i))
			if _, ok := roleAt(pr.rolesOf(g)[c], model.EffectTable); !ok || g.b.Ops.Kind[c] != model.OpCall {
				return nil, false, nil // a writer storing what is no derivation: not decided here
			}
			ns, err := pr.derivedSpaces(g, c)
			if err != nil {
				return nil, false, err
			}
			for _, n := range ns {
				if !slices.Contains(out, n) {
					out = append(out, n)
				}
			}
		}
	}
	sort.Strings(out)
	return out, len(out) > 0, nil
}

// derivedSpaces are the key spaces derivation call c of f names: the constant it is given, else (a value) its
// parent store's.
func (pr *persistRun) derivedSpaces(f *fnInfo, c model.OpIx) ([]string, error) {
	rs := pr.rolesOf(f)[c]
	tab, _ := roleAt(rs, model.EffectTable)
	if t, ok := f.b.CallOperand(c, tab.slot); ok && int(t) < len(f.b.Ops.Kind) {
		if name := constName(f.b, source(f.b, model.OpIx(t))); name != "" {
			return []string{name}, nil
		}
	}
	if parent, ok := roleAt(rs, model.EffectStore); ok {
		return pr.keySpaces(f, c, parent.slot, model.NoOp)
	}
	return nil, nil
}

// keyTexts are the key spaces the text a key operand slot s of call c of f is made of names: its constant start, with
// "*" where a value is spliced in (session:*), or the whole text when it is constant; read as a statement's text is
// (the network run's value alternatives, a format's or a concatenation's parts). None where a text is not made of
// constant parts and values, or starts with a value.
func (pr *persistRun) keyTexts(f *fnInfo, c model.OpIx, s uint32) ([]string, error) {
	alts, err := pr.nr.valueAlts(f, c, s, model.NoStr)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, va := range alts {
		e, err := pr.nr.texts(va)
		if err != nil {
			return nil, err
		}
		lits, ok, err := pr.literals(e, map[texpr]bool{}, true)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, nil
		}
		for _, l := range lits {
			name := l
			if i := strings.Index(l, splicedMarker); i >= 0 {
				name = l[:i] + "*"
			}
			if name == "*" || name == "" {
				return nil, nil // a key that starts with a value names no key space
			}
			if !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
	}
	return out, nil
}

// storeRoots are value v's origins, through the fields and package variables it is read from: a declaration's
// writers' stored values' origins in its place, each declaration once (a keeper's field a constructor sets to
// collections.NewMap(…), read by every method).
func (pr *persistRun) storeRoots(v uint32) ([]uint32, error) {
	var out []uint32
	todo, followed := []uint32{v}, map[uint32]bool{}
	for len(todo) > 0 {
		x := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		// a read of a field or package variable: what its writers store there, wherever its object comes from (a
		// keeper's field read through a receiver no caller passes)
		if f, i, ok := pr.gr.opOf(x); ok && (f.b.Ops.Kind[i] == model.OpFieldRead || f.b.Ops.Kind[i] == model.OpGlobalRead) {
			for _, d := range pr.gr.readDecls(x) {
				if !followed[d] {
					followed[d] = true
					todo = append(todo, pr.co.declWrites(d).values...)
				}
			}
		}
		rs, err := pr.rootsOf(x)
		if err != nil {
			return nil, err
		}
		for _, n := range rs {
			if pr.gr.Kinds[n] != KindDecl {
				out = append(out, n)
				continue
			}
			if followed[n] {
				continue
			}
			followed[n] = true
			todo = append(todo, pr.co.declWrites(n).values...)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return slices.Compact(out), nil
}

// constName is the constant a key or key space op x names: a package variable or constant read (by its package's last
// two path elements and name: finality/types.BlockKey), a constant text (an exact key, a map's name), the variable
// an append extends (append(types.VoteKey, height…)), or a concatenation's constant start (session:*); "" for any
// other value.
func constName(b *model.Body, x model.OpIx) string {
	if int(x) >= len(b.Ops.Kind) {
		return ""
	}
	if g, ok := b.AsGlobalRead(x); ok {
		return symName(b, g.Global())
	}
	if l, ok := b.AsLiteral(x); ok {
		if c := l.Constant(); c != model.NoSym && int(c) < len(b.Syms.Name) {
			if b.Syms.Pkg[c] == model.NoStr {
				return "" // a predeclared constant (nil, true): no key space
			}
			return symName(b, c)
		}
		if li := l.Lit(); int(li) < len(b.Lits.Kind) && b.Lits.Kind[li] == model.LitString && b.Lits.Text[li] != model.NoStr {
			return b.Strings.At(b.Lits.Text[li])
		}
		return ""
	}
	if a, ok := b.AsAppend(x); ok {
		if s := a.Slice(); s != model.NoOp && int(s) < len(b.Ops.Kind) {
			return constName(b, source(b, s))
		}
		return ""
	}
	if o, ok := b.AsOperator(x); ok && o.Sub() == model.OperatorAdd {
		if l := o.X(); l != model.NoOp && int(l) < len(b.Ops.Kind) {
			if n := constName(b, source(b, l)); n != "" {
				return n + "*"
			}
		}
	}
	return ""
}

// symName is a package-level symbol's name with its package's last two path elements: finality/types.BlockKey.
func symName(b *model.Body, s model.SymIx) string {
	if int(s) >= len(b.Syms.Name) || b.Syms.Name[s] == model.NoStr {
		return ""
	}
	name := b.Strings.At(b.Syms.Name[s])
	if b.Syms.Pkg[s] == model.NoStr {
		return name
	}
	pkg := model.PackageImportPath(b.Strings.At(b.Syms.Pkg[s]))
	parts := strings.Split(pkg, "/")
	if len(parts) > 2 {
		parts = parts[len(parts)-2:]
	}
	return strings.Join(parts, "/") + "." + name
}

// readDecls are the field and package-variable declarations read op node v reads (its VFieldRead or VGlobalRead link
// rows: the declaration → the read), not a type's declaration a whole value's read links too (every value of the
// type is written there: collections.Item's, of every keeper).
func (gr *Graph) readDecls(v uint32) []uint32 {
	var out []uint32
	gr.Rev.Edges(v, graphaccess.FamLink, func(k uint32) {
		if kd := gr.Rev.Kind[k]; kd != model.EdgeVFieldRead && kd != model.EdgeVGlobalRead {
			return
		}
		if d := gr.Rev.To[k]; gr.Kinds[d] == KindDecl && !gr.isTypeDecl(d) && !slices.Contains(out, d) {
			out = append(out, d)
		}
	})
	return out
}
