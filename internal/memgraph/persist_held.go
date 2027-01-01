package memgraph

import (
	"context"
	"fmt"
	"math/bits"
	"sort"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// The held persisted-data run (PersistRun, stored at publication as model.PersistRecord): a KindCollection
// node per collection and a KindStoreField node per field of the record (placed after the structure nodes), and the
// families, numbered in this file's fixed range 130–139:
//   - FamCollField: a collection → each of its fields, in declaration order (Slot: the field's position among the
//     live fields; NoIndex for a dropped one);
//   - FamStoreTouch: a store call → each collection it touches (Aux: the mode as bit 1<<mode, the row lock in bits
//     8–11, the access flags in bits 12–19; Slot: the statement's place among the call's statements);
//   - FamStoreUse: a store call → each field it uses (Aux: the role as bit 1<<role, the key comparison in bits 8–11,
//     the value's kind in bits 12–19, and in bits 20–31 one more than the element of the list literal the operand is
//     that holds the value (0: the operand itself); Slot: the call's operand holding the value written or compared, a
//     parameter's; NoIndex for none). The mode and role bits are what an edge predicate tests (auxAll: ["Written"]).
//   - FamStoreRef: a referencing field → the field it references (Aux: the action on delete in the low nibble, on
//     update in the next);
//   - FamStoreFlow, the store hop: the value a store call writes into a field (the call's operand bound to the
//     parameter written) → the field, each a candidate (which written value a read returns depends on the row); and
//     the field → each store call returning it, and the value taking the call's rows where the call has several results
//     (Slot: its output position; NoIndex: not stated, a SELECT *'s, whose order is the running store's).
//     Origins and reach take the hop in either direction: data saved by one function and read by another is one path. A field no call of the repository writes
//     ends origins as an external source (the store): other programs, a default, a migration write it;
//   - FamStoreTx: a store call → each call beginning a transaction it may run in (the transaction object it makes),
//     a candidate where the call may run in more than one or outside them too (StoreTouch's outsideTransaction). A
//     call on a library-made connection a statement begins a transaction on has none: its transaction is not known
//     (transactionKnown false), never every such transaction as a candidate.
//
// So "neighbours <field> store-use backward" names the calls writing or reading a field, "neighbours <call>
// store-use forward" the fields a call uses, and a function's calls reach its collections through store-touch.
const (
	FamCollField graphaccess.Family = 130 + iota
	FamStoreTouch
	FamStoreUse
	FamStoreRef
	FamStoreFlow
	FamStoreTx
)

func init() {
	Families = append(Families, FamCollField, FamStoreTouch, FamStoreUse, FamStoreRef, FamStoreFlow, FamStoreTx)
	familyNames[FamStoreTx] = "store-tx"
	familyDecls[FamStoreTx] = famDecl{Fanout: PerSite, Pairs: []pair{{KindValue, KindValue}}, Compl: true}
	familyNames[FamStoreFlow] = "store-flow"
	familyDecls[FamStoreFlow] = famDecl{Fanout: HubOnce, Pairs: []pair{{KindValue, KindStoreField}, {KindStoreField, KindValue}}, Slot: true, SlotInAnswer: true,
		Compl: true, SlotMeans: "on a field → read row: the field's position in the call's output; NoIndex on a written value's row"}
	familyNames[FamCollField] = "collection-field"
	familyNames[FamStoreTouch] = "store-touch"
	familyNames[FamStoreUse] = "store-use"
	familyNames[FamStoreRef] = "store-ref"
	familyDecls[FamCollField] = famDecl{Fanout: PerSite, Pairs: []pair{{KindCollection, KindStoreField}}, Slot: true, Compl: true,
		SlotMeans: "the field's position among the collection's live fields; NoIndex for a dropped field"}
	familyDecls[FamStoreTouch] = famDecl{Fanout: PerSite, Pairs: []pair{{KindValue, KindCollection}}, Slot: true, Compl: true,
		SlotMeans:   "the statement's place among the statements the call may run",
		AuxData:     "the mode (model.StoreMode) as bit 1<<mode, the row lock (model.RowLock) in bits 8-11, the access flags (model.AccessFlags) in bits 12-27",
		AuxBits:     oneHot(model.StoreModeValues()),
		AuxInAnswer: touchForm}
	familyDecls[FamStoreUse] = famDecl{Fanout: PerSite, Pairs: []pair{{KindValue, KindStoreField}}, Slot: true, SlotInAnswer: true, Compl: true,
		SlotMeans:   "the call's operand holding the value written or compared (a parameter's); NoIndex for none",
		AuxData:     "the role (model.StoreRole) as bit 1<<role, the key comparison (model.StoreKeyOp) in bits 8-11, the value's kind (model.StoreValueKind) in bits 12-19, one more than the list element holding the value in bits 20-31 (0: the operand itself)",
		AuxBits:     oneHot(model.StoreRoleValues()),
		AuxInAnswer: useForm}
	familyDecls[FamStoreRef] = famDecl{Fanout: PerNode, Pairs: []pair{{KindStoreField, KindStoreField}}, Compl: true,
		AuxData:     "the action on delete (model.RefAction) in the low nibble, on update in the next",
		AuxInAnswer: refForm}
	registerAttrs(
		&heldAttr{Name: "collectionFlags", Carriers: kinds(KindCollection), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if r, ok := gr.persistColl(n); ok {
				for _, f := range collectionFlagNames(gr.persist.rec.CollFlags[r]) {
					visit(f)
				}
			}
		}},
		&heldAttr{Name: "fieldType", Carriers: kinds(KindStoreField), Keys: persistFieldString(func(r *model.PersistRecord) []model.StrIx { return r.FieldType })},
		&heldAttr{Name: "fieldDefault", Carriers: kinds(KindStoreField), EmptyKey: true,
			Keys: persistFieldString(func(r *model.PersistRecord) []model.StrIx { return r.FieldDefault })},
		&heldAttr{Name: "fieldFlags", Carriers: kinds(KindStoreField), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if r, ok := gr.persistField(n); ok {
				for _, f := range fieldFlagNames(gr.persist.rec.FieldFlags[r]) {
					visit(f)
				}
			}
		}},
		// allowed: the values a constraint (a check, an enum type) allows the field
		&heldAttr{Name: "allowed", Carriers: kinds(KindStoreField), EmptyKey: true, Keys: func(gr *Graph, n uint32, visit func(string)) {
			r, ok := gr.persistField(n)
			if !ok {
				return
			}
			p := gr.persist.rec
			for c, k := range p.ConsKind {
				if k != model.ConstraintKindAllowed || !spanHas(p.ConsField, p.ConsFields[c], r) {
					continue
				}
				sp := p.ConsValues[c]
				for _, v := range p.ConsValue[sp.Off : sp.Off+sp.N] {
					visit(p.Strings.At(v))
				}
			}
		}},
		// constraints: the field's constraints, by kind ("Key", "Unique", "Reference", "Allowed", "Check", "Index")
		&heldAttr{Name: "constraints", Carriers: kinds(KindStoreField), Keys: func(gr *Graph, n uint32, visit func(string)) {
			r, ok := gr.persistField(n)
			if !ok {
				return
			}
			p := gr.persist.rec
			seen := map[model.SchemaConstraintKind]bool{}
			for c, k := range p.ConsKind {
				if !seen[k] && spanHas(p.ConsField, p.ConsFields[c], r) {
					seen[k] = true
					visit(k.String())
				}
			}
		}},
		// checks: what each check, unique constraint and partial index of a collection says, a row each: kind, fields, values allowed, condition as
		// written, name, place, flags, parted by query.CheckPart. "-": the generation was made before they were recorded.
		&heldAttr{Name: "checks", Carriers: kinds(KindCollection), Keys: func(gr *Graph, n uint32, visit func(string)) {
			r, ok := gr.persistColl(n)
			if !ok {
				return
			}
			p := gr.persist.rec
			if len(p.ConsLine) != len(p.ConsKind) {
				visit("-")
				return
			}
			text := func(s model.StrIx) string {
				if s == model.NoStr {
					return ""
				}
				return p.Strings.At(s)
			}
			for c, k := range p.ConsKind {
				if p.ConsColl[c] != r || !checkKinds[k] || k == model.ConstraintKindIndex && p.ConsFlags[c]&model.ConstraintPartial == 0 {
					continue
				}
				var fields, values []string
				whole := true
				for _, f := range p.ConsField[p.ConsFields[c].Off : p.ConsFields[c].Off+p.ConsFields[c].N] {
					if f == model.NoIndex {
						whole = false // an expression, or a field that is gone
						continue
					}
					fields = append(fields, text(p.FieldName[f]))
				}
				for _, v := range p.ConsValue[p.ConsValues[c].Off : p.ConsValues[c].Off+p.ConsValues[c].N] {
					values = append(values, text(v))
				}
				place := ""
				if p.ConsPath[c] != model.NoStr {
					place = text(p.ConsPath[c]) + ":" + strconv.Itoa(int(p.ConsLine[c]))
				}
				var flags []string
				if p.ConsFlags[c]&model.ConstraintNotValid != 0 {
					flags = append(flags, "NotValid")
				}
				if !whole {
					flags = append(flags, "MoreFields")
				}
				visit(strings.Join([]string{k.String(), strings.Join(fields, query.CheckItem), strings.Join(values, query.CheckItem), text(p.ConsCondition[c]),
					text(p.ConsName[c]), place, strings.Join(flags, query.CheckItem)}, query.CheckPart))
			}
		}},
		// schemaSteps: the steps that made and changed a collection or field, "<kind> <path>:<line>"
		&heldAttr{Name: "schemaSteps", Carriers: kinds(KindCollection, KindStoreField), Keys: func(gr *Graph, n uint32, visit func(string)) {
			p := gr.persist.rec
			if p == nil {
				return
			}
			c, cok := gr.persistColl(n)
			f, fok := gr.persistField(n)
			for i := range p.StepColl {
				if cok && p.StepColl[i] == c && p.StepField[i] == model.NoIndex || fok && p.StepField[i] == f {
					visit(p.StepKind[i].String() + " " + p.Strings.At(p.StepPath[i]) + ":" + strconv.Itoa(int(p.StepLine[i])))
				}
			}
		}},
		// persistName: a collection's name, a field's "<collection>.<field>"
		&heldAttr{Name: "persistName", Carriers: kinds(KindCollection, KindStoreField), Keys: func(gr *Graph, n uint32, visit func(string)) {
			_, c := gr.persistColl(n)
			_, f := gr.persistField(n)
			if c || f {
				visit(gr.persistName(n))
			}
		}},
		// eventMade: yes on a call an event of whose acts on the object it makes (a Begin's transaction), and on the
		// value extracting that object: the object's origin, as an allocation is (chan-origins, origins)
		&heldAttr{Name: "eventMade", Carriers: kinds(KindValue), Vocab: yesNo, Valid: yesNoValid, Each: func(gr *Graph, n uint32, visit func(uint32)) {
			if gr.madeByEvent(n) != model.NoIndex {
				visit(yesNoOf(true))
			}
		}},
		// storeUnread: yes on a store call whose accesses are not known (storeOpen says why)
		&heldAttr{Name: "storeUnread", Carriers: kinds(KindValue), Vocab: yesNo, Valid: yesNoValid, Joined: true, Each: func(gr *Graph, n uint32, visit func(uint32)) {
			if untold, _ := gr.untoldStoreCall(n); untold || len(gr.persist.open[n]) > 0 {
				visit(yesNoOf(true))
			}
		}},
		// storeImplied: the accesses the store makes at a call, "<mode> <collection> by <cause>" (a reference's
		// action, a trigger's routine)
		&heldAttr{Name: "storeImplied", Carriers: kinds(KindValue), Keys: func(gr *Graph, n uint32, visit func(string)) {
			for _, x := range gr.persist.implied[n] {
				visit(x)
			}
		}},
		// storeText: the constants and store functions a call's statements state for a field, one per use: the use's
		// form (useForm), the field's id and the text, a tab between them. A field use is an edge, and holds no text.
		&heldAttr{Name: "storeText", Carriers: kinds(KindValue), Keys: func(gr *Graph, n uint32, visit func(string)) {
			for _, x := range gr.persist.stated[n] {
				visit(x)
			}
		}},
		// storeOpen: a store call whose accesses are not known, "<reason>: <detail>"
		&heldAttr{Name: "storeOpen", Carriers: kinds(KindValue), Joined: true, Keys: func(gr *Graph, n uint32, visit func(string)) {
			for _, x := range gr.persist.open[n] {
				visit(x)
			}
			if untold, _ := gr.untoldStoreCall(n); untold {
				visit(untoldStore)
			}
		}},
		// persistOpen: yes on every value, callable and file of a generation that stores no persisted-data run
		// (published before it, or its run failed): its collections and accesses are not computed
		&heldAttr{Name: "persistOpen", Carriers: kinds(KindValue, KindCallable, KindFile), Vocab: yesNo, Valid: yesNoValid,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if k := gr.Kinds[n]; gr.persist.rec == nil && (k == KindValue || k == KindCallable || k == KindFile) {
					visit(yesNoOf(true))
				}
			}},
	)
}

// persistHeld is the generation's persisted-data run as the load holds it.
type persistHeld struct {
	rec *model.PersistRecord // nil when the generation has none (or the run failed: absent)
	// absent is why the run failed at publication (detail: what failed); ReasonInvalid when it did not
	absent model.Reason
	// lacks is, on a record the run made without an input record, that input's Absent reason (model.PersistHead.Lacks): an answer reading what the record builds carries it (runAbsences); ReasonInvalid when it lacks none
	lacks  model.Reason
	detail string
	// collBase and fieldBase are the first KindCollection and KindStoreField node: collBase+i is collection row i,
	// fieldBase+j field row j
	collBase, fieldBase uint32
	// open are the store calls whose accesses are not known, with "<reason>: <detail>"; implied the accesses the store
	// makes at a call, "<mode> <collection> by <cause>"
	open, implied map[uint32][]string
	// stated are the texts the calls' statements state for a field (the attribute storeText)
	stated map[uint32][]string
}

// loadPersist holds the generation's persisted-data run, if it has one (none until publication stores it). A run
// that failed at publication is held as no run, its reason and detail kept.
func (gr *Graph) loadPersist(ctx context.Context) error {
	rec, _, err := gr.g.Persist(ctx, PersistCode())
	if err != nil {
		return err
	}
	if rec != nil && rec.Head.Absent != model.ReasonInvalid {
		gr.persist.absent, gr.persist.detail, rec = rec.Head.Absent, rec.Strings.At(0), nil
	}
	if rec != nil {
		gr.persist.lacks = rec.Head.Lacks
	}
	gr.persist.rec = rec
	return nil
}

// persistBases places the collection and field nodes after the first n nodes and returns the node count with them.
func (gr *Graph) persistBases(n uint32) int {
	gr.persist.collBase = n
	gr.persist.fieldBase = n
	if r := gr.persist.rec; r != nil {
		gr.persist.fieldBase = n + r.Head.Collections
		return int(gr.persist.fieldBase + r.Head.Fields)
	}
	return int(n)
}

// persistColumns fills the collection and field nodes' columns: no owner.
func (gr *Graph) persistColumns() {
	r := gr.persist.rec
	if r == nil {
		return
	}
	for i := uint32(0); i < r.Head.Collections; i++ {
		gr.Kinds[gr.persist.collBase+i], gr.Owner[gr.persist.collBase+i] = KindCollection, model.NoIndex
	}
	for i := uint32(0); i < r.Head.Fields; i++ {
		gr.Kinds[gr.persist.fieldBase+i], gr.Owner[gr.persist.fieldBase+i] = KindStoreField, model.NoIndex
	}
}

// persistColl is collection node n's record row.
func (gr *Graph) persistColl(n uint32) (uint32, bool) {
	if gr.persist.rec == nil || int(n) >= len(gr.Kinds) || gr.Kinds[n] != KindCollection {
		return 0, false
	}
	return n - gr.persist.collBase, true
}

// persistField is field node n's record row.
func (gr *Graph) persistField(n uint32) (uint32, bool) {
	if gr.persist.rec == nil || int(n) >= len(gr.Kinds) || gr.Kinds[n] != KindStoreField {
		return 0, false
	}
	return n - gr.persist.fieldBase, true
}

// persistID is a collection's or field's id: "col:<row>", "cf:<row>".
func (gr *Graph) persistID(n uint32) string {
	if r, ok := gr.persistColl(n); ok {
		return fmt.Sprintf("col:%d", r)
	}
	r, _ := gr.persistField(n)
	return fmt.Sprintf("cf:%d", r)
}

// persistOf is the node an id's prefix and row name.
func (gr *Graph) persistOf(prefix string, i uint32) (uint32, bool) {
	r := gr.persist.rec
	if r == nil {
		return 0, false
	}
	switch prefix {
	case "col":
		return gr.persist.collBase + i, i < r.Head.Collections
	case "cf":
		return gr.persist.fieldBase + i, i < r.Head.Fields
	}
	return 0, false
}

// persistName is a collection's name, or a field's as "<collection>.<field>".
func (gr *Graph) persistName(n uint32) string {
	p := gr.persist.rec
	if r, ok := gr.persistColl(n); ok {
		return p.Strings.At(p.CollName[r])
	}
	r, _ := gr.persistField(n)
	return p.Strings.At(p.CollName[p.FieldColl[r]]) + "." + p.Strings.At(p.FieldName[r])
}

// persistRows appends the held record's rows. A row naming a call the load does not hold (a per-scope load) is not
// held; one naming an op its callable does not have as a call fails the load (it was computed from other facts).
func (gr *Graph) persistRows(rows []row) ([]row, error) {
	gr.persist.open, gr.persist.implied, gr.persist.stated = map[uint32][]string{}, map[uint32][]string{}, map[uint32][]string{}
	p := gr.persist.rec
	if p == nil {
		return rows, nil
	}
	call := func(c uint32, op model.OpIx) (uint32, bool, error) {
		if int(c) >= len(gr.fns) {
			return 0, false, fmt.Errorf("%w: the persist record names call-layer node %d of %d", store.ErrCorrupt, c, len(gr.fns))
		}
		f := gr.fns[c]
		if f == nil {
			return 0, false, nil
		}
		if int(op) >= len(f.b.Ops.Kind) || f.b.Ops.Kind[op] != model.OpCall && f.b.Ops.Kind[op] != model.OpOpaqueCall {
			return 0, false, fmt.Errorf("%w: the persist record names op %d of %s, which is no call", store.ErrCorrupt, op, gr.NodeID(c))
		}
		return f.value(uint32(op)), true, nil
	}
	// the values holding the rows a call returns: the call's own, and each value taking its first result where it has
	// several (rows, err := db.Query(…): the rows are the first)
	taken := map[uint32]map[uint32][]uint32{}
	returned := func(c uint32, op model.OpIx) []uint32 {
		f := gr.fns[c]
		if taken[c] == nil {
			taken[c] = extractsOf(f.b)
		}
		out := []uint32{f.value(uint32(op))}
		for _, x := range taken[c][uint32(op)] {
			if f.b.Ops.B[x] == 0 {
				out = append(out, f.value(x))
			}
		}
		return out
	}
	liveOf := map[uint32][]uint32{} // a collection's live fields, in their order
	for f := range p.FieldColl {
		rows = append(rows, row{from: gr.persist.collBase + p.FieldColl[f], to: gr.persist.fieldBase + uint32(f), fam: FamCollField,
			slot: p.FieldOrdinal[f], compl: model.CompletenessExact})
		if p.FieldFlags[f]&(model.FieldDropped|model.FieldUndeclared) == 0 {
			liveOf[p.FieldColl[f]] = append(liveOf[p.FieldColl[f]], uint32(f))
		}
	}
	for _, fs := range liveOf {
		sort.Slice(fs, func(i, j int) bool { return p.FieldOrdinal[fs[i]] < p.FieldOrdinal[fs[j]] })
	}
	for a := range p.AccFn {
		v, ok, err := call(p.AccFn[a], p.AccOp[a])
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if p.AccFlags[a]&model.AccessImplied != 0 {
			cause := ""
			switch {
			case p.AccCause[a] != model.NoIndex:
				c := p.AccCause[a]
				cause = "reference " + p.Strings.At(p.CollName[p.ConsColl[c]]) + "(" + persistFields(p, p.ConsFields[c]) + ") → " +
					p.Strings.At(p.CollName[p.ConsRefColl[c]]) + "(" + persistFields(p, p.ConsRefs[c]) + ")"
			case p.AccTrigger[a] != model.NoStr:
				cause = "trigger " + p.Strings.At(p.AccTrigger[a])
			}
			gr.persist.implied[v] = append(gr.persist.implied[v], p.AccMode[a].String()+" "+p.Strings.At(p.CollName[p.AccColl[a]])+" by "+cause)
		}
		rows = append(rows, row{from: v, to: gr.persist.collBase + p.AccColl[a], fam: FamStoreTouch, slot: p.AccStmt[a],
			aux: 1<<uint32(p.AccMode[a]) | uint32(p.AccLock[a])<<8 | uint32(p.AccFlags[a])<<12, compl: model.CompletenessExact})
		for t := p.AccTxs[a].Off; t < p.AccTxs[a].Off+p.AccTxs[a].N; t++ {
			begin, ok, err := call(p.TxFn[t], p.TxOp[t])
			if err != nil {
				return nil, err
			}
			if ok {
				compl := model.CompletenessExact
				if p.AccTxs[a].N > 1 || p.AccFlags[a]&model.AccessOutsideTx != 0 {
					compl = model.CompletenessClosedSet
				}
				rows = append(rows, row{from: v, to: begin, fam: FamStoreTx, compl: compl})
			}
		}
		sp := p.AccUses[a]
		for u := sp.Off; u < sp.Off+sp.N; u++ {
			if p.UseField[u] == model.NoIndex {
				// "*": every field, by the touch row; a read of every field returns each live one (SELECT *, a
				// builder's whole-row read): the value flows out of each, as a named selected field's does
				if p.UseRole[u] == model.StoreRoleSelected {
					for _, f := range liveOf[p.AccColl[a]] {
						// a use of each field (its readers list the call) and the flow out of it
						rows = append(rows, row{from: v, to: gr.persist.fieldBase + f, fam: FamStoreUse, slot: model.NoIndex,
							aux: 1<<uint32(model.StoreRoleSelected) | uint32(model.StoreValueNone)<<12, compl: model.CompletenessExact})
						for _, to := range returned(p.AccFn[a], p.AccOp[a]) {
							rows = append(rows, row{from: gr.persist.fieldBase + f, to: to, fam: FamStoreFlow, slot: model.NoIndex, compl: model.CompletenessExact})
						}
					}
				}
				// a record written whole (a builder's insert of a model): its value may flow into each live field (which
				// ones it holds is not read here: a candidate set)
				if p.UseRole[u] == model.StoreRoleWritten && p.UseValue[u] == model.StoreValueParam && p.UseOperand[u] != model.NoIndex {
					f := gr.fns[p.AccFn[a]]
					at := p.AccOp[a]
					if p.UseAt[u] != model.NoOp {
						at = p.UseAt[u]
					}
					w, ok := f.b.CallOperand(at, p.UseOperand[u])
					if !ok || int(w) >= len(f.b.Ops.Kind) {
						return nil, fmt.Errorf("%w: the persist record names operand %d of op %d of %s, which it does not have", store.ErrCorrupt,
							p.UseOperand[u], at, gr.NodeID(p.AccFn[a]))
					}
					for _, fld := range liveOf[p.AccColl[a]] {
						// a use of each field (its writers list the call, a candidate) and the flow into it
						rows = append(rows, row{from: v, to: gr.persist.fieldBase + fld, fam: FamStoreUse, slot: useSlot(p, u),
							aux: 1<<uint32(model.StoreRoleWritten) | uint32(model.StoreValueParam)<<12, compl: model.CompletenessClosedSet},
							row{from: f.value(uint32(w)), to: gr.persist.fieldBase + fld, fam: FamStoreFlow, slot: model.NoIndex,
								compl: model.CompletenessClosedSet})
					}
				}
				continue
			}
			field := gr.persist.fieldBase + p.UseField[u]
			slot, elem := useSlot(p, u), uint32(0)
			if e := p.UseElem[u]; e != model.NoIndex && slot != model.NoIndex {
				if e >= 1<<12-1 {
					return nil, fmt.Errorf("%w: the persist record names list element %d, past the %d a store-use row holds", store.ErrCorrupt, e, 1<<12-1)
				}
				elem = e + 1
			}
			aux := 1<<uint32(p.UseRole[u]) | uint32(p.UseKeyOp[u])<<8 | uint32(p.UseValue[u])<<12 | elem<<20
			rows = append(rows, row{from: v, to: field, fam: FamStoreUse, slot: slot, aux: aux, compl: model.CompletenessExact})
			if k := p.UseValue[u]; (k == model.StoreValueLiteral || k == model.StoreValueFunc) && p.UseText[u] != model.NoStr {
				gr.persist.stated[v] = append(gr.persist.stated[v], useForm(0, aux)+"\t"+gr.NodeID(field)+"\t"+p.Strings.At(p.UseText[u]))
			}
			switch p.UseRole[u] {
			case model.StoreRoleWritten, model.StoreRoleUpsert:
				// the value written: the call's operand bound to the parameter; a value the statement states itself (a
				// constant, the default, a function of the store) comes from the statement's text
				slot := p.AccText[a]
				if p.UseValue[u] == model.StoreValueParam {
					// a parameter: the operand bound to it; one not bound at the call (a list a macro not expanded
					// makes) has no value here — never the statement's text
					slot = p.UseOperand[u]
				}
				if slot == model.NoIndex {
					continue // an implied access's value is the store's: its cause states it
				}
				f := gr.fns[p.AccFn[a]]
				at := p.AccOp[a]
				if slot == p.UseOperand[u] && p.UseAt[u] != model.NoOp {
					at = p.UseAt[u] // a chain's step passes the value
				}
				w, ok := f.b.CallOperand(at, slot)
				if !ok || int(w) >= len(f.b.Ops.Kind) {
					return nil, fmt.Errorf("%w: the persist record names operand %d of op %d of %s, which it does not have", store.ErrCorrupt,
						slot, at, gr.NodeID(p.AccFn[a]))
				}
				if e := p.UseElem[u]; e != model.NoIndex && slot == p.UseOperand[u] {
					elems, ok := listElems(f.b, model.OpIx(w), at)
					if !ok || int(e) >= len(elems) {
						return nil, fmt.Errorf("%w: the persist record names element %d of operand %d of op %d of %s, which is no list literal of as many",
							store.ErrCorrupt, e, slot, p.AccOp[a], gr.NodeID(p.AccFn[a]))
					}
					w = elems[e]
				}
				rows = append(rows, row{from: f.value(uint32(w)), to: field, fam: FamStoreFlow, slot: model.NoIndex, compl: model.CompletenessClosedSet})
			case model.StoreRoleSelected:
				for _, to := range returned(p.AccFn[a], p.AccOp[a]) {
					rows = append(rows, row{from: field, to: to, fam: FamStoreFlow, slot: p.UsePos[u], compl: model.CompletenessExact})
				}
			case model.StoreRoleInvalid, model.StoreRoleKey, model.StoreRoleFilter, model.StoreRoleOrder, model.StoreRoleReadFor:
				// read to select or order rows: no value moves out of the store to the program through it
			}
		}
	}
	for c, k := range p.ConsKind {
		if k != model.ConstraintKindReference || p.ConsRefColl[c] == model.NoIndex {
			continue
		}
		from, to := p.ConsFields[c], p.ConsRefs[c]
		for i := uint32(0); i < from.N && i < to.N; i++ {
			a, b := p.ConsField[from.Off+i], p.ConsField[to.Off+i]
			if a == model.NoIndex || b == model.NoIndex {
				continue
			}
			rows = append(rows, row{from: gr.persist.fieldBase + a, to: gr.persist.fieldBase + b, fam: FamStoreRef,
				aux: uint32(p.ConsDelete[c]) | uint32(p.ConsUpdate[c])<<4, compl: model.CompletenessExact})
		}
	}
	for g := range p.GapFn {
		v, ok, err := call(p.GapFn[g], p.GapOp[g])
		if err != nil {
			return nil, err
		}
		if ok {
			gr.persist.open[v] = append(gr.persist.open[v], p.GapReason[g].String()+": "+p.Strings.At(p.GapDetail[g]))
		}
	}
	return rows, nil
}

// persistFields names a span of constraint fields, comma-separated.
func persistFields(p *model.PersistRecord, sp model.Span) string {
	var out []string
	for _, f := range p.ConsField[sp.Off : sp.Off+sp.N] {
		if f == model.NoIndex {
			out = append(out, "?")
			continue
		}
		out = append(out, p.Strings.At(p.FieldName[f]))
	}
	return strings.Join(out, ",")
}

func spanHas(col []uint32, sp model.Span, x uint32) bool {
	for _, v := range col[sp.Off : sp.Off+sp.N] {
		if v == x {
			return true
		}
	}
	return false
}

// persistFieldString is a key attribute of a field's string column.
func persistFieldString(col func(r *model.PersistRecord) []model.StrIx) func(gr *Graph, n uint32, visit func(string)) {
	return func(gr *Graph, n uint32, visit func(string)) {
		if r, ok := gr.persistField(n); ok {
			if s := col(gr.persist.rec)[r]; s != model.NoStr {
				visit(gr.persist.rec.Strings.At(s))
			}
		}
	}
}

func collectionFlagNames(f model.CollectionFlags) []string {
	var out []string
	for _, x := range []struct {
		bit  model.CollectionFlags
		name string
	}{{model.CollectionView, "View"}, {model.CollectionTemporary, "Temporary"}, {model.CollectionDropped, "Dropped"},
		{model.CollectionUndeclared, "Undeclared"}} {
		if f&x.bit != 0 {
			out = append(out, x.name)
		}
	}
	return out
}

func fieldFlagNames(f model.FieldFlags) []string {
	var out []string
	for _, x := range []struct {
		bit  model.FieldFlags
		name string
	}{{model.FieldRequired, "Required"}, {model.FieldGenerated, "Generated"}, {model.FieldDefaultLiteral, "DefaultLiteral"},
		{model.FieldDropped, "Dropped"}, {model.FieldUndeclared, "Undeclared"}} {
		if f&x.bit != 0 {
			out = append(out, x.name)
		}
	}
	return out
}

// oneHot names the bit 1<<v of each value of an enum, by its name: an edge predicate's auxAll over a bit set.
func oneHot[E interface {
	~uint8
	String() string
}](vals []E) map[string]uint32 {
	m := map[string]uint32{}
	for _, v := range vals {
		m[v.String()] = 1 << uint32(v)
	}
	return m
}

// bitOf is the one value whose bit is set in the low byte of aux.
func bitOf(aux uint32) uint32 { return uint32(bits.TrailingZeros8(uint8(aux))) }

// touchForm names a store-touch row's Aux: "<mode> <row lock> <access flags as a number>" ("Update None 0").
func touchForm(_ model.EdgeKind, aux uint32) string {
	return model.StoreMode(bitOf(aux)).String() + " " + model.RowLock(aux>>8&0xf).String() + " " + strconv.Itoa(int(aux>>12&0xffff))
}

// useSlot is the operand slot of a use's own store call that holds its value. A value an earlier call of a chain
// passes (.eq(id) before .execute(conn)) has none: its slot there names another argument here. The value itself is
// found by the store hop (FamStoreFlow).
func useSlot(p *model.PersistRecord, u uint32) uint32 {
	if p.UseAt[u] != model.NoOp {
		return model.NoIndex
	}
	return p.UseOperand[u]
}

// useForm names a store-use row's Aux: "<role> <key comparison> <value kind> <list element + 1>" ("Key Equal Param 0").
func useForm(_ model.EdgeKind, aux uint32) string {
	return model.StoreRole(bitOf(aux)).String() + " " + model.StoreKeyOp(aux>>8&0xf).String() + " " +
		model.StoreValueKind(aux>>12&0xff).String() + " " + strconv.Itoa(int(aux>>20))
}

// refForm names a store-ref row's Aux: "<on delete> <on update>".
func refForm(_ model.EdgeKind, aux uint32) string {
	return model.RefAction(aux&0xf).String() + " " + model.RefAction(aux>>4&0xf).String()
}

// checkKinds are the constraints told as what a collection's rows must meet (checks). A reference is told of its field, as is a key.
var checkKinds = map[model.SchemaConstraintKind]bool{model.ConstraintKindUnique: true, model.ConstraintKindAllowed: true, model.ConstraintKindCheck: true,
	model.ConstraintKindIndex: true, model.ConstraintKindFilled: true, model.ConstraintKindExactlyOne: true, model.ConstraintKindAtLeastOne: true,
	model.ConstraintKindAtMostOne: true, model.ConstraintKindAllOrNone: true}

// SchemaUnread are the statements of the schema's sources that were not read.
func (r *reader) SchemaUnread(context.Context) ([]query.SchemaUnread, error) {
	p := r.gr.persist.rec
	if p == nil {
		return nil, nil
	}
	var out []query.SchemaUnread
	for i, at := range p.OpenPath {
		out = append(out, query.SchemaUnread{Place: p.Strings.At(at) + ":" + strconv.Itoa(int(p.OpenLine[i])), Why: p.Strings.At(p.OpenWhy[i])})
	}
	return out, nil
}
