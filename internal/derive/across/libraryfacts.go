package across

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// factMeasures, factOps and factLits are the catalogue's fact vocabulary as stored.
var (
	factMeasures = map[catalog.Measure]model.FactMeasure{catalog.MeasureValue: model.FactValue, catalog.MeasureLen: model.FactLen,
		catalog.MeasureCap: model.FactCap}
	factOps = map[catalog.Comparison]model.FactOp{catalog.CompareEq: model.FactEq, catalog.CompareNe: model.FactNe,
		catalog.CompareLt: model.FactLt, catalog.CompareLe: model.FactLe, catalog.CompareGt: model.FactGt, catalog.CompareGe: model.FactGe}
	factLits = map[catalog.LitKind]model.FactLit{catalog.LitNil: model.FactLitNil, catalog.LitNumber: model.FactLitNumber,
		catalog.LitString: model.FactLitString, catalog.LitBool: model.FactLitBool}
)

// factAt is a position of a call a fact names: a result slot, or the operand slots an input endpoint names.
func (a *fn) factAt(i int, e catalog.Endpoint, s *catalog.Summary) (end model.LibraryEnd, slots []uint32) {
	if e.Kind == model.PositionResult {
		return model.EndResult, []uint32{uint32(e.Index)}
	}
	return model.EndMemory, a.operandSlots(i, e, s)
}

// literal stores a fact's literal: a number or boolean in the row, a string in the facts' strings.
func literal(l catalog.Literal, in *model.Interner) (kind model.FactLit, n int64, text model.StrIx, err error) {
	text = model.NoStr
	switch l.Kind {
	case catalog.LitNumber:
		if _, err := fmt.Sscan(l.Value, &n); err != nil {
			return 0, 0, text, fmt.Errorf("%w: a library fact's number %q", store.ErrCorrupt, l.Value)
		}
	case catalog.LitBool:
		if l.Value == "true" {
			n = 1
		}
	case catalog.LitString:
		text = in.Intern(l.Value)
	case catalog.LitInvalid, catalog.LitNil:
	}
	return factLits[l.Kind], n, text, nil
}

// libraryFacts records, per live library call whose rule states facts, one row per fact (model.AcrossLibraryFacts)
// with its conditions: a fact of a result or an operand the call has, compared with a literal or with a term over
// another position of the call; a fact of a value the library passes a function it invokes is positioned at that
// operand and parameter (EndCallbackParam). A fact or condition naming an operand the call does not pass, or a
// condition naming several operands (the variadic parameter), is not stored (a fact is a guarantee: an absent row
// says nothing).
func (a *fn) libraryFacts(calls Calls, lib *Library, x *model.AcrossFacts) error {
	o := &a.b.Ops
	in := a.strs
	t, cs := &x.LibFacts, &x.FactConds
	for i, k := range o.Kind {
		a.w.Add(1)
		if k != model.OpCall || !a.live[i] {
			continue
		}
		for _, key := range calls.LibCall[model.OpIx(i)] {
			a.w.Add(1)
			rule, _ := lib.Rule(calls.Callees[key].Name)
			if rule == nil || rule.Summary == nil {
				continue
			}
			s := rule.Summary
		facts:
			for _, f := range s.Facts {
				a.w.Add(1)
				type cond struct {
					end  model.LibraryEnd
					slot uint32
					k    catalog.Cond
				}
				var when []cond
				for _, w := range f.When {
					a.w.Add(1)
					end, slots := a.factAt(i, w.Of, s)
					if len(slots) != 1 {
						continue facts
					}
					when = append(when, cond{end, slots[0], w})
				}
				end, slots := a.factAt(i, f.Of, s)
				param := uint32(0)
				if p := f.Passed; p != nil { // of a value the library passes the function invoked in an operand
					end, slots, param = model.EndCallbackParam, a.operandSlots(i, s.Callbacks[p.Callback].Function, s), uint32(p.Param)
				}
				fromEnd, fromSlots := model.LibraryEndInvalid, []uint32{model.NoIndex}
				if f.Term != nil {
					fromEnd, fromSlots = a.factAt(i, f.Term.Of, s)
				}
				field, _ := catalog.FieldKey(f.Of, catalog.Endpoint{})
				for _, slot := range slots {
					a.w.Add(1)
					for _, from := range fromSlots {
						a.w.Add(1)
						off := uint32(len(cs.End))
						for _, w := range when {
							a.w.Add(1)
							lk, n, text, err := literal(w.k.Lit, in)
							if err != nil {
								return err
							}
							cs.End, cs.Slot, cs.Measure = append(cs.End, w.end), append(cs.Slot, w.slot), append(cs.Measure, factMeasures[w.k.Measure])
							cs.Op, cs.LitKind, cs.Lit, cs.LitText = append(cs.Op, factOps[w.k.Op]), append(cs.LitKind, lk), append(cs.Lit, n), append(cs.LitText, text)
						}
						lk, n, text := model.FactLitInvalid, int64(0), model.NoStr
						var fromField model.KeyHash
						var fromMeasure model.FactMeasure
						var divide, add int32
						var before uint8
						if f.Lit != nil {
							var err error
							if lk, n, text, err = literal(*f.Lit, in); err != nil {
								return err
							}
						} else {
							tm := f.Term
							fromField, _ = catalog.FieldKey(tm.Of, catalog.Endpoint{})
							fromMeasure, divide, add = factMeasures[tm.Measure], int32(tm.Divide), int32(tm.Add)
							if tm.Before {
								before = 1
							}
						}
						t.Call, t.End, t.Slot, t.Field = append(t.Call, model.OpIx(i)), append(t.End, end), append(t.Slot, slot), append(t.Field, field)
						t.Param = append(t.Param, param)
						t.Measure, t.Op = append(t.Measure, factMeasures[f.Measure]), append(t.Op, factOps[f.Op])
						t.LitKind, t.Lit, t.LitText = append(t.LitKind, lk), append(t.Lit, n), append(t.LitText, text)
						t.FromEnd, t.FromSlot, t.FromField = append(t.FromEnd, fromEnd), append(t.FromSlot, from), append(t.FromField, fromField)
						t.FromMeasure, t.Divide, t.Add, t.Before = append(t.FromMeasure, fromMeasure), append(t.Divide, divide), append(t.Add, add), append(t.Before, before)
						t.When = append(t.When, model.Span{Off: off, N: uint32(len(when))})
						t.Framework, t.Rule = append(t.Framework, rule.Ref.Framework), append(t.Rule, rule.Ref.Rule)
					}
				}
			}
		}
	}
	return nil
}
