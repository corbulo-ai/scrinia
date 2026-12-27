package memgraph

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Statements built by a chain of calls (a query builder): diesel's
// `diesel::delete(folders::table.filter(folders::uuid.eq(id))).execute(conn)`. The catalogue's rules give each call
// of the chain its part (model.EffectBuild*, EffectKey*), and the types whose values stand for a collection or a
// field (StoreRules.Handle: diesel's table! types). From each call running a statement (EffectBuildRun) the run reads
// the chain back through the calls extending it to where it starts: a call starting an insert, update or delete of a
// collection's handle, or the handle itself (a read). Every field a part names is the field of its handle's
// collection: a condition's comparisons are keys (equal, in) or filters, a write's assignments or record are written
// fields, a select's handles are selected fields (every field when none is selected), a join reads its collection.
// The values compared or written are the calls' arguments (UseAt: the step passing them). A chain the run cannot
// read to its start, or a part it cannot read, is a gap at the running call.

// chainRole is one part a call of a chain has: its role and the operand slot it is at.
type chainRole struct {
	role model.EffectRole
	slot uint32
}

// readRoles are the operand roles the persisted-data run reads at a call: a statement built by a chain of calls, and
// a key-value store's store, key, value and key-space derivation.
var readRoles = map[model.EffectRole]bool{model.EffectBuildInsert: true, model.EffectBuildUpdate: true, model.EffectBuildDelete: true,
	model.EffectBuildFrom: true, model.EffectBuildCondition: true, model.EffectBuildWrite: true, model.EffectBuildSelect: true,
	model.EffectBuildJoin: true, model.EffectBuildRun: true, model.EffectKeyEqual: true, model.EffectKeyIn: true,
	model.EffectKeyCompare: true, model.EffectStore: true, model.EffectKey: true, model.EffectValue: true, model.EffectTable: true}

// chainRoles are the chain parts of f's calls, by call.
func chainRoles(f *fnInfo) map[model.OpIx][]chainRole {
	e := &f.x.Effects
	out := map[model.OpIx][]chainRole{}
	for r, c := range e.Call {
		if e.Operand[r] == model.NoIndex || e.Field[r] != model.NoStr {
			continue
		}
		if readRoles[e.Role[r]] {
			out[c] = append(out[c], chainRole{role: e.Role[r], slot: e.Operand[r]})
		}
	}
	return out
}

func roleAt(rs []chainRole, roles ...model.EffectRole) (chainRole, bool) {
	for _, r := range rs {
		for _, x := range roles {
			if r.role == x {
				return r, true
			}
		}
	}
	return chainRole{}, false
}

// chainRun is the reading of one running call's chain.
type chainRun struct {
	pr    *persistRun
	fn    uint32
	f     *fnInfo
	roles map[model.OpIx][]chainRole
	run   model.OpIx
	accs  []persistAccess // by collection, in the order met; accs[0] the statement's own
	gap   string
}

// chains adds the accesses of f's calls running a statement built by a chain.
func (pr *persistRun) chains(fn uint32, f *fnInfo) {
	roles := pr.rolesOf(f)
	var runs []model.OpIx
	for c, rs := range roles {
		if _, ok := roleAt(rs, model.EffectBuildRun); ok {
			runs = append(runs, c)
		}
	}
	sort.Slice(runs, func(i, j int) bool { return runs[i] < runs[j] })
	for _, c := range runs {
		r, _ := roleAt(roles[c], model.EffectBuildRun)
		cr := &chainRun{pr: pr, fn: fn, f: f, roles: roles, run: c}
		cr.read(r.slot)
		if cr.gap != "" || len(cr.accs) == 0 {
			if cr.gap == "" {
				cr.gap = "the statement's chain starts at no collection's handle"
			}
			pr.gaps = append(pr.gaps, persistGap{fn: fn, op: c, reason: model.ReasonStatementNotRead, detail: cr.gap})
			continue
		}
		for i := range cr.accs {
			a := &cr.accs[i]
			if a.mode == model.StoreModeRead && len(a.uses) == 0 || i == 0 && a.mode == model.StoreModeRead && !cr.selects(a) {
				a.uses = append(a.uses, persistUse{name: "*", role: model.StoreRoleSelected, keyOp: model.KeyOpNone,
					value: model.StoreValueNone, operand: model.NoIndex, at: model.NoOp, elem: model.NoIndex})
			}
			defaults(a)
			a.flags |= model.AccessTxNotKnown // the connection's transaction is the closure's a transaction call runs (not read yet)
			pr.accs = append(pr.accs, *a)
		}
	}
}

func (cr *chainRun) selects(a *persistAccess) bool {
	for _, u := range a.uses {
		if u.role == model.StoreRoleSelected {
			return true
		}
	}
	return false
}

// operand is the op call c's operand slot s is made by, through conversions, borrows and locals defined once.
func (cr *chainRun) operand(c model.OpIx, s uint32) (model.OpIx, bool) {
	b := cr.f.b
	v, ok := b.CallOperand(c, s)
	if !ok || int(v) >= len(b.Ops.Kind) {
		return model.NoOp, false
	}
	return source(b, model.OpIx(v)), true
}

// source is the op value x is made by: through value conversions, a borrow of a local and a local the body defines
// once.
func source(b *model.Body, x model.OpIx) model.OpIx {
	for seen := 0; seen < len(b.Ops.Kind); seen++ {
		if cv, ok := b.AsConvert(x); ok {
			if v := cv.Value(); v != model.NoOp && int(v) < len(b.Ops.Kind) {
				x = v
				continue
			}
			return x
		}
		var local model.LocalIx
		if u, ok := b.AsUse(x); ok {
			local = u.Local()
		} else if a, ok := b.AsAddrLocal(x); ok {
			local = a.Local()
		} else {
			return x
		}
		def, defs := model.NoOp, 0
		for i := range b.Ops.Kind {
			if d, ok := b.AsDefine(model.OpIx(i)); ok && d.Local() == local {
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

// handle is the collection and field the value op x makes is the handle of ("" field: the collection's own).
func (cr *chainRun) handle(x model.OpIx) (coll, field string, ok bool) {
	b := cr.f.b
	if int(x) >= len(b.Ops.Kind) {
		return "", "", false
	}
	_, name, ok := namedType(b, b.Ops.Type[x])
	if !ok {
		return "", "", false
	}
	return cr.pr.rules.Handle(name)
}

// access is the chain's access of collection name, made with mode when first met.
func (cr *chainRun) access(name string, mode model.StoreMode) *persistAccess {
	for i := range cr.accs {
		if cr.accs[i].name == name {
			return &cr.accs[i]
		}
	}
	cr.accs = append(cr.accs, persistAccess{fn: cr.fn, op: cr.run, coll: cr.pr.sc.undeclared(name), name: name, mode: mode,
		lock: model.RowLockNone, text: model.NoIndex})
	return &cr.accs[len(cr.accs)-1]
}

// read reads the chain the running call's operand slot s builds, from its last part to its start.
func (cr *chainRun) read(s uint32) {
	at, slot := cr.run, s
	var parts []model.OpIx
	for depth := 0; depth < len(cr.f.b.Ops.Kind); depth++ {
		x, ok := cr.operand(at, slot)
		if !ok {
			cr.gap = "the statement's chain is not made in the function"
			return
		}
		rs := cr.roles[x]
		if r, ok := roleAt(rs, model.EffectBuildInsert, model.EffectBuildUpdate, model.EffectBuildDelete); ok {
			// the target: a collection's handle, or (an update's, a delete's) a chain filtering it: delete(t.filter(…))
			coll, targetParts, ok := cr.root(x, r.slot)
			if !ok {
				cr.gap = "the statement's collection is no collection's handle"
				return
			}
			mode := map[model.EffectRole]model.StoreMode{model.EffectBuildInsert: model.StoreModeInsert,
				model.EffectBuildUpdate: model.StoreModeUpdate, model.EffectBuildDelete: model.StoreModeDelete}[r.role]
			cr.access(coll, mode)
			parts = append(parts, targetParts...)
			break
		}
		if r, ok := roleAt(rs, model.EffectBuildFrom); ok {
			parts = append(parts, x)
			at, slot = x, r.slot
			continue
		}
		coll, field, ok := cr.handle(x)
		if !ok || field != "" {
			cr.gap = "the statement's chain starts at no collection's handle"
			return
		}
		cr.access(coll, model.StoreModeRead)
		break
	}
	for i := len(parts) - 1; i >= 0 && cr.gap == ""; i-- {
		cr.part(parts[i])
	}
}

// root is the collection whose handle the chain operand slot s of call c builds on starts at, and the calls extending
// it on the way (last first).
func (cr *chainRun) root(c model.OpIx, s uint32) (coll string, parts []model.OpIx, ok bool) {
	for depth := 0; depth < len(cr.f.b.Ops.Kind); depth++ {
		x, ok := cr.operand(c, s)
		if !ok {
			return "", nil, false
		}
		if r, ok := roleAt(cr.roles[x], model.EffectBuildFrom); ok {
			parts = append(parts, x)
			c, s = x, r.slot
			continue
		}
		coll, field, ok := cr.handle(x)
		return coll, parts, ok && field == ""
	}
	return "", nil, false
}

// part reads one extending call's parts.
func (cr *chainRun) part(x model.OpIx) {
	for _, r := range cr.roles[x] {
		v, ok := cr.operand(x, r.slot)
		if !ok {
			continue
		}
		if r.role == model.EffectBuildCondition {
			cr.condition(v)
		}
		if r.role == model.EffectBuildWrite {
			cr.write(x, r.slot, v)
		}
		if r.role == model.EffectBuildSelect {
			cr.selected(x, v)
		}
		if r.role == model.EffectBuildJoin {
			cr.join(v)
		}
	}
}

// field is the use of the field handle op h names, on its collection's access (a read of a collection the
// statement names only there: a joined one, or a subquery's).
func (cr *chainRun) field(h model.OpIx, role model.StoreRole) (*persistUse, bool) {
	coll, field, ok := cr.handle(h)
	if !ok || field == "" {
		return nil, false
	}
	a := cr.access(coll, model.StoreModeRead)
	a.uses = append(a.uses, persistUse{field: a.coll.undeclaredField(field), name: field, role: role, keyOp: model.KeyOpNone,
		value: model.StoreValueNone, operand: model.NoIndex, at: model.NoOp, elem: model.NoIndex})
	return &a.uses[len(a.uses)-1], true
}

// condition reads a condition: comparisons of fields, combined.
func (cr *chainRun) condition(x model.OpIx) {
	rs := cr.roles[x]
	if r, ok := roleAt(rs, model.EffectKeyEqual, model.EffectKeyIn, model.EffectKeyCompare); ok {
		h, ok := cr.operand(x, r.slot)
		if !ok {
			cr.gap = "a condition's field is not made in the function"
			return
		}
		role := model.StoreRoleKey
		if r.role == model.EffectKeyCompare {
			role = model.StoreRoleFilter
		}
		u, ok := cr.field(h, role)
		if !ok {
			cr.gap = "a condition compares no field's handle"
			return
		}
		if r.role == model.EffectKeyCompare {
			return
		}
		u.keyOp = model.KeyOpEqual
		if r.role == model.EffectKeyIn {
			u.keyOp = model.KeyOpIn
		}
		cr.value(u, x)
		return
	}
	found := false
	for _, r := range rs {
		if r.role != model.EffectBuildCondition {
			continue
		}
		if v, ok := cr.operand(x, r.slot); ok {
			found = true
			cr.condition(v)
		}
	}
	if !found {
		cr.gap = "a condition the index does not read (no comparison of a field's handle)"
	}
}

// value sets use u's value: the first argument of comparison or assignment call x, or the literal it is.
func (cr *chainRun) value(u *persistUse, x model.OpIx) {
	b := cr.f.b
	const arg0 = 3
	v, ok := b.CallOperand(x, arg0)
	if !ok || int(v) >= len(b.Ops.Kind) {
		return
	}
	if lit, ok := b.AsLiteral(source(b, model.OpIx(v))); ok {
		if l := lit.Lit(); int(l) < len(b.Lits.Kind) {
			if b.Lits.Kind[l] == model.LitNil {
				u.value = model.StoreValueNull
				return
			}
		}
	}
	u.value, u.operand, u.at = model.StoreValueParam, arg0, x
}

// write reads what call x's operand slot s writes (v its op): assignments of fields (a field's eq, or a tuple of
// them), or a record whose fields are the collection's.
func (cr *chainRun) write(x model.OpIx, s uint32, v model.OpIx) {
	b := cr.f.b
	if r, ok := roleAt(cr.roles[v], model.EffectKeyEqual); ok {
		h, ok := cr.operand(v, r.slot)
		if !ok {
			cr.gap = "an assignment's field is not made in the function"
			return
		}
		u, ok := cr.field(h, model.StoreRoleWritten)
		if !ok {
			cr.gap = "an assignment of no field's handle"
			return
		}
		cr.value(u, v)
		return
	}
	if es, ok := listElems(b, v, x); ok { // a tuple of assignments
		for _, e := range es {
			if int(e) < len(b.Ops.Kind) {
				cr.write(x, s, source(b, model.OpIx(e)))
			}
		}
		return
	}
	// a record: its fields are written to the statement's collection's of the same names (an Insertable, an
	// AsChangeset), which ones not read here: every field the record may write, its value the record
	a := &cr.accs[0]
	a.uses = append(a.uses, persistUse{name: "*", role: model.StoreRoleWritten, keyOp: model.KeyOpNone,
		value: model.StoreValueParam, operand: s, at: x, elem: model.NoIndex})
}

// selected reads a select's fields: a handle, or a tuple of them.
func (cr *chainRun) selected(x, v model.OpIx) {
	b := cr.f.b
	hs := []model.OpIx{v}
	if es, ok := listElems(b, v, x); ok {
		hs = hs[:0]
		for _, e := range es {
			hs = append(hs, source(b, model.OpIx(e)))
		}
	} else if t := b.Ops.Type[v]; int(t) < len(b.Types.Kind) && b.Types.Kind[t] == model.TypeTuple {
		// a tuple made elsewhere (diesel's `<table>::all_columns`): its element types are the fields' handles
		sp := b.Types.Members[t]
		for i := uint32(0); i < sp.N; i++ {
			_, name, _ := namedType(b, b.TypeMembers.Type[sp.Off+i])
			coll, field, ok := cr.pr.rules.Handle(name)
			if !ok || field == "" {
				cr.gap = "a select of a tuple whose elements are no field's handles"
				return
			}
			a := cr.access(coll, model.StoreModeRead)
			a.uses = append(a.uses, persistUse{field: a.coll.undeclaredField(field), name: field, role: model.StoreRoleSelected,
				pos: i, keyOp: model.KeyOpNone, value: model.StoreValueNone, operand: model.NoIndex, at: model.NoOp,
				elem: model.NoIndex})
		}
		return
	}
	for i, h := range hs {
		u, ok := cr.field(h, model.StoreRoleSelected)
		if !ok {
			cr.gap = "a select of no field's handle (an expression the index does not read)"
			return
		}
		u.pos = uint32(i)
	}
}

// join reads a joined collection: its handle, or a call joining it on a condition.
func (cr *chainRun) join(v model.OpIx) {
	if r, ok := roleAt(cr.roles[v], model.EffectBuildJoin); ok {
		h, ok := cr.operand(v, r.slot)
		if !ok {
			cr.gap = "a joined collection is not made in the function"
			return
		}
		cr.join(h)
		for _, c := range cr.roles[v] {
			if c.role == model.EffectBuildCondition {
				if x, ok := cr.operand(v, c.slot); ok {
					cr.condition(x)
				}
			}
		}
		return
	}
	coll, field, ok := cr.handle(v)
	if !ok || field != "" {
		cr.gap = "a join of no collection's handle"
		return
	}
	cr.access(coll, model.StoreModeRead)
}
