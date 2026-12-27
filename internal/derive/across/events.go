package across

import (
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// ownEvents are the language's own events of channel ops: each acts on the channel, its operand A.
var ownEvents = map[model.OpKind]model.EventKind{model.OpChanSend: model.EventSend, model.OpChanRecv: model.EventReceive,
	model.OpChanClose: model.EventClose}

// recordEvents writes the function's event rows (model.AcrossEvents), in op order: at a live library call, each event
// its callees' rules state, at the operand slot the event's endpoint names (an endpoint the call does not pass is a
// row with no operand); the language's own channel send, receive and close (the channel, operand A), a range over a
// channel (its IterNext), and a spawn statement (no object).
func (a *fn) recordEvents(x *model.AcrossFacts, calls Calls, lib *Library) error {
	t := &x.Events
	add := func(i int, k model.EventKind, slot uint32, field string, ref model.RuleRef) {
		f := model.NoStr
		if field != "" {
			f = a.strs.Intern(field)
		}
		t.Op, t.Kind, t.Operand, t.Field = append(t.Op, model.OpIx(i)), append(t.Kind, k), append(t.Operand, slot), append(t.Field, f)
		t.Framework, t.Rule = append(t.Framework, ref.Framework), append(t.Rule, ref.Rule)
		t.Below = append(t.Below, model.SetID(model.NoIndex))
	}
	own := model.RuleRef{Rule: model.NoIndex}
	o := &a.b.Ops
	for i, k := range o.Kind {
		a.w.Add(1)
		if !a.live[i] {
			continue
		}
		if ev, ok := ownEvents[k]; ok {
			add(i, ev, 0, "", own)
		}
		if k == model.OpIterNext && model.IterSource(o.Sub[i]) == model.IterChannel {
			add(i, model.EventRangeReceive, 0, "", own)
		}
		if k == model.OpCall || calls.narrowedOpaque(a.b, i) {
			if model.CallMode(o.Sub[i]) == model.CallSpawn {
				add(i, model.EventSpawnStmt, model.NoIndex, "", own)
			}
			for _, key := range calls.ruledCallees(model.OpIx(i)) {
				a.w.Add(1)
				rule, _ := lib.Rule(calls.Callees[key].Name)
				if rule == nil {
					continue
				}
				for _, ev := range rule.Events {
					a.w.Add(1)
					kind, ok := ev.Kind.Stored()
					if !ok {
						return fmt.Errorf("the rule %v of %s states event kind %d, which no stored kind names", ev.Ref, calls.Callees[key].Name, ev.Kind)
					}
					if ev.Object.Kind == model.PositionResult && ev.Object.Index == 0 && ev.Object.Field == "" {
						add(i, kind, model.EventResult, "", ev.Ref) // the object the call makes: its own value
						continue
					}
					slots := a.operandSlots(i, ev.Object, &catalog.Summary{Params: ev.Object.Index + 1})
					if len(slots) == 0 {
						add(i, kind, model.NoIndex, ev.Object.Field, ev.Ref)
					}
					for _, s := range slots {
						a.w.Add(1)
						add(i, kind, s, ev.Object.Field, ev.Ref)
						if belowEvent(ev.Object) {
							set, ok := a.belowSets[[2]uint32{uint32(i), s}]
							if !ok {
								return fmt.Errorf("the event of rule %v at op %d below operand %d has no stored objects", ev.Ref, i, s)
							}
							t.Below[len(t.Below)-1] = set
						}
					}
				}
			}
		}
	}
	return nil
}

// belowEvent reports whether an event's endpoint is what an input points at (catalog.Endpoint.Below with no field: a
// guard's drop gives back the lock the guard points at), not the input itself.
func belowEvent(e catalog.Endpoint) bool {
	return e.Below && e.Field == "" && e.Kind != model.PositionResult && e.Part == catalog.PartWhole
}

// eventReads gives each live library call whose rule states an event on what an operand points at (belowEvent) the
// read of the operand's pointee, as a row reading below it has (libraryReads): the read's value is the event's
// objects (eventBelowSets). An operand whose type is no pointer has no read: its event's objects are not known.
func (a *fn) eventReads(calls Calls, lib *Library) {
	a.belowEvents = map[[2]uint32]bool{}
	for i, k := range a.b.Ops.Kind {
		a.w.Add(1)
		if k != model.OpCall && !calls.narrowedOpaque(a.b, i) || !a.live[i] {
			continue
		}
		for _, key := range calls.ruledCallees(model.OpIx(i)) {
			a.w.Add(1)
			rule, _ := lib.Rule(calls.Callees[key].Name)
			if rule == nil {
				continue
			}
			for _, ev := range rule.Events {
				a.w.Add(1)
				if !belowEvent(ev.Object) {
					continue
				}
				for _, slot := range a.operandSlots(i, ev.Object, &catalog.Summary{Params: ev.Object.Index + 1}) {
					a.w.Add(1)
					a.belowEvents[[2]uint32{uint32(i), slot}] = true
					a.pointeeRead(i, slot)
				}
			}
		}
	}
}

// pointeeRead gives library call i the read of what its operand slot points at, once (a row's read of it may have
// made it already).
func (a *fn) pointeeRead(i int, slot uint32) {
	for _, x := range a.libAcc[i] {
		a.w.Add(1)
		if !x.write && x.form == formDeref && x.slot == slot && x.under == 0 {
			return
		}
	}
	base := a.operand(i, slot)
	t := a.seenThrough(base)
	if a.kind(t) != model.TypePointer {
		return
	}
	a.libAcc[i] = append(a.libAcc[i], access{op: uint32(i), form: formDeref, key: a.typed(model.PartitionDeref, a.pointee(t)), base: base,
		at: uint32(i), slot: slot, cell: a.pointee(t)})
}

// eventBelowSets are the objects of each event on what an operand points at (eventReads), in (call, slot) order: the
// value the call's read of the pointee gives; an open set when the call has no such read (the operand's type is no
// pointer).
func (a *fn) eventBelowSets() (keys [][2]uint32, sets []setID) {
	for k := range a.belowEvents {
		a.w.Add(1)
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		return keys[i][0] < keys[j][0] || keys[i][0] == keys[j][0] && keys[i][1] < keys[j][1]
	})
	for _, k := range keys {
		a.w.Add(1)
		v, ok := a.loadBelow(int(k[0]), aliasEnd{slot: k[1]})
		if !ok {
			v = a.org.ss.open(model.ReasonMissingType)
		}
		sets = append(sets, v)
	}
	return keys, sets
}
