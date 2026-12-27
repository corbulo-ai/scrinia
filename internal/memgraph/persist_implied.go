package memgraph

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The accesses the store makes at a statement: the writes no statement in code names, made by the schema.
//   - A reference's action: deleting a referenced row deletes the referencing rows (ON DELETE CASCADE) or empties or
//     defaults their referencing fields (SET NULL, SET DEFAULT); changing a referenced key updates them (ON UPDATE
//     CASCADE …). The referencing rows are those whose referencing fields equal the referenced row's key (a key use
//     whose value is the referenced field).
//   - A trigger: a write of an event a trigger fires on runs its routine, whose body's accesses are the store's.
//
// Each is an access of the same call, flagged AccessImplied, with what causes it; the writes they make may cause
// more (a cascade of cascades, a trigger's write firing another), each collection and cause followed once per
// statement access. A trigger whose routine no schema source declares, or whose body is not wholly read, is a gap
// at the call: the store's writes there are not all known.

// implied appends the implied accesses of every statement access made so far.
func (pr *persistRun) implied() {
	n := len(pr.accs)
	for i := 0; i < n; i++ {
		seen := map[string]bool{}
		pr.impliedOf(pr.accs[i], seen)
	}
}

// impliedOf appends the accesses the store makes at access a, and theirs.
func (pr *persistRun) impliedOf(a persistAccess, seen map[string]bool) {
	if a.mode != model.StoreModeDelete && a.mode != model.StoreModeUpdate && a.mode != model.StoreModeInsert {
		return
	}
	sc := pr.sc
	var made []persistAccess
	// references to a's collection
	if a.mode == model.StoreModeDelete || a.mode == model.StoreModeUpdate {
		for _, x := range sc.colls {
			if x.dropped {
				continue
			}
			for _, cs := range x.cons {
				if cs.kind != model.ConstraintKindReference || sc.coll(cs.refColl) != a.coll {
					continue
				}
				refs := cs.refs
				if len(refs) == 0 {
					refs = keyOf(a.coll)
				}
				action := cs.onDelete
				if a.mode == model.StoreModeUpdate {
					if !writes(a, refs) {
						continue // the update leaves the referenced key as it is
					}
					action = cs.onUpdate
				}
				key := "ref " + x.name + " " + cs.name + " " + strings.Join(cs.fields, ",") + " " + a.mode.String()
				if seen[key] {
					continue
				}
				seen[key] = true
				if m, ok := pr.refAccess(a, x, cs, refs, action); ok {
					made = append(made, m)
				}
			}
		}
	}
	// triggers on a's collection firing at its mode
	for _, tr := range sc.triggers[strings.ToLower(a.coll.name)] {
		if !hasMode(tr.events, a.mode) || a.mode == model.StoreModeUpdate && len(tr.columns) > 0 && !writes(a, tr.columns) {
			continue
		}
		key := "trigger " + a.coll.name + " " + tr.name
		if seen[key] {
			continue
		}
		seen[key] = true
		ras, defined := sc.routines[tr.routine]
		if why, open := sc.open2[tr.routine]; open {
			pr.gaps = append(pr.gaps, persistGap{fn: a.fn, op: a.op, reason: model.ReasonStatementNotRead,
				detail: "trigger " + tr.name + " on " + a.coll.name + " runs " + tr.routine + ", whose body is not wholly read: " + why})
		}
		if !defined {
			if _, open := sc.open2[tr.routine]; !open {
				pr.gaps = append(pr.gaps, persistGap{fn: a.fn, op: a.op, reason: model.ReasonStatementNotRead,
					detail: "trigger " + tr.name + " on " + a.coll.name + " runs " + tr.routine + ", which no schema source defines with a body read"})
			}
			continue
		}
		made = append(made, pr.routineAccesses(a, tr, ras)...)
	}
	for _, m := range made {
		defaults(&m)
		m.txs, m.flags = a.txs, m.flags|a.flags&(model.AccessOutsideTx|model.AccessTxNotKnown) // the store's writes run where the statement runs
		pr.accs = append(pr.accs, m)
		pr.impliedOf(m, seen)
	}
}

// refAccess is the access a reference's action makes at access a of the referenced collection: on referencing
// collection x, keyed by its referencing fields equal to the referenced fields; false for an action that writes
// nothing (no action, restrict: the statement fails while referencing rows remain).
func (pr *persistRun) refAccess(a persistAccess, x *schemaColl, cs *schemaCons, refs []string, action model.RefAction) (persistAccess, bool) {
	m := persistAccess{fn: a.fn, op: a.op, coll: x, name: x.name, lock: model.RowLockNone, flags: model.AccessImplied, cause: cs, stmt: a.stmt,
		text: model.NoIndex}
	switch action {
	case model.RefActionCascade:
		m.mode = a.mode // a cascade deletes the rows (a delete), or updates their referencing fields (an update)
	case model.RefActionSetNull, model.RefActionSetDefault:
		m.mode = model.StoreModeUpdate
	case model.RefActionInvalid, model.RefActionNoAction, model.RefActionRestrict:
		return m, false // the statement fails while referencing rows remain
	}
	for i, f := range cs.fields {
		var from *schemaField
		if i < len(refs) {
			from = a.coll.undeclaredField(refs[i])
		}
		m.uses = append(m.uses, persistUse{field: x.undeclaredField(f), name: f, role: model.StoreRoleKey, keyOp: model.KeyOpEqual,
			value: model.StoreValueField, operand: model.NoIndex, at: model.NoOp, elem: model.NoIndex, from: from})
		if m.mode != model.StoreModeUpdate {
			continue
		}
		w := persistUse{field: x.undeclaredField(f), name: f, role: model.StoreRoleWritten, keyOp: model.KeyOpNone, operand: model.NoIndex, at: model.NoOp,
			elem: model.NoIndex}
		switch action {
		case model.RefActionSetNull:
			w.value = model.StoreValueNull
		case model.RefActionSetDefault:
			w.value = model.StoreValueDefault
		case model.RefActionCascade, model.RefActionInvalid, model.RefActionNoAction, model.RefActionRestrict:
			w.value, w.from = model.StoreValueField, from // an update's cascade: the new key (the others write nothing)
		}
		m.uses = append(m.uses, w)
	}
	return m, true
}

// routineAccesses are the accesses trigger tr's routine makes when access a fires it: one per access of its body
// (a collection row), with the fields that access uses (the field rows after it: written by a write, else read).
func (pr *persistRun) routineAccesses(a persistAccess, tr schemaTrigger, ras []routineAccess) []persistAccess {
	var out []persistAccess
	last := map[string]int{} // a collection's latest access of the body
	for _, ra := range ras {
		k := strings.ToLower(ra.coll)
		if ra.field == "" {
			last[k] = len(out)
			c := pr.sc.undeclared(ra.coll)
			out = append(out, persistAccess{fn: a.fn, op: a.op, coll: c, name: ra.coll, mode: ra.mode, lock: model.RowLockNone,
				flags: model.AccessImplied, trigger: tr.name, stmt: a.stmt, text: model.NoIndex})
			continue
		}
		i, ok := last[k]
		if !ok {
			continue // a field row follows its collection's row (the format writes them so)
		}
		role := model.StoreRoleReadFor
		if ra.mode != model.StoreModeRead {
			role = model.StoreRoleWritten
		}
		out[i].uses = append(out[i].uses, persistUse{field: out[i].coll.undeclaredField(ra.field), name: ra.field, role: role,
			keyOp: model.KeyOpNone, value: model.StoreValueNone, operand: model.NoIndex, at: model.NoOp, elem: model.NoIndex})
	}
	return out
}

// writes reports whether access a writes one of fields fs.
func writes(a persistAccess, fs []string) bool {
	for _, u := range a.uses {
		if u.role != model.StoreRoleWritten && u.role != model.StoreRoleUpsert {
			continue
		}
		for _, f := range fs {
			if strings.EqualFold(u.name, f) {
				return true
			}
		}
	}
	return false
}

func hasMode(ms []model.StoreMode, m model.StoreMode) bool {
	for _, x := range ms {
		if x == m {
			return true
		}
	}
	return false
}
