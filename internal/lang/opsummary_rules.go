package lang

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// applyRules applies a ruled callee's statement at an invocation: its flows to the call's
// results and below its arguments, its writes, its callbacks, its panics, and its labels as effects about the
// inputs its operand roles' operands carry.
func (f *sumFrame) applyRules(rules []LibraryRule, in sumInvocation) []sumValue {
	var res []sumValue
	slot := func(to uint8) *sumValue {
		for int(to) >= len(res) {
			res = append(res, sumValue{})
		}
		return &res[to]
	}
	slot(0)
	undecided := false // a rule names the last function-valued argument and which argument that is is not established
	at := func(p RulePos) []sumValue {
		switch p.Kind {
		case model.PositionReceiver:
			return []sumValue{in.recv}
		case model.PositionArg:
			if p.LastFunc {
				sumFn, decided := in.lastFunction()
				undecided = undecided || !decided
				return sumFn
			}
			if int(p.Index) < len(in.args) {
				return in.args[p.Index : p.Index+1]
			}
		case model.PositionInvalid, model.PositionWhole, model.PositionResult:
		}
		return nil
	}
	all := func(vs []sumValue, how model.FlowHow) sumValue {
		out := sumValue{}
		for _, v := range vs {
			out.grow(v, how)
		}
		return out
	}
	var roles []RuleRole
	for _, r := range rules {
		roles = append(roles, r.Roles...)
	}
	for _, r := range rules {
		for _, fl := range r.Flows {
			how := model.HowDerived
			if fl.Copy && fl.From.Whole && fl.To.Whole {
				how = model.HowCopy
			}
			from := all(at(fl.From), how)
			if fl.To.Kind == model.PositionResult {
				slot(fl.To.Index).grow(from, how)
				continue
			}
			for _, to := range at(fl.To) {
				if f.emit {
					for below := range to.below {
						f.wrote(below, from)
					}
				}
			}
		}
		if f.emit {
			for _, w := range r.Writes {
				for _, to := range at(w) {
					for below := range to.below {
						f.wrote(below, sumValue{})
					}
				}
			}
			f.sumAcc.sum.Panics = f.sumAcc.sum.Panics || r.Panics
		}
		for i := range r.Callbacks {
			cb := &r.Callbacks[i]
			params := make([]sumValue, len(cb.Params))
			for p, from := range cb.Params {
				if from != nil {
					params[p] = all(at(*from), model.HowDerived)
				}
			}
			for _, sumFn := range at(cb.Function) {
				rs, _ := f.invoke(sumFn, cb.Method, sumInvocation{args: params, later: in.later || cb.Later, needed: true})
				for r, to := range cb.Results {
					if to != nil && to.Kind == model.PositionResult && r < len(rs) {
						slot(to.Index).grow(rs[r], model.HowCopy)
					}
				}
			}
		}
	}
	if !f.emit {
		return res
	}
	if undecided {
		f.sumAcc.opened(model.ReasonOpenDispatch, "an argument of a ruled callee may be the function it invokes")
	}
	for _, r := range rules {
		for _, l := range r.Labels {
			about := false
			for _, role := range roles {
				for _, v := range at(role.At) {
					for k, how := range v.in {
						f.sumAcc.effects[SummaryEffect{Label: l, Role: wholeOperandRole(role.Role, how == model.HowCopy), Input: k}] = true
						about = true
					}
				}
			}
			if !about {
				f.sumAcc.effects[SummaryEffect{Label: l, Input: model.InputNone}] = true
			}
		}
	}
	return res
}

// wholeOperandRole is the role an input plays as a rule's operand: a role that names the whole operand (a request's URL,
// the request, its method) holds only for an input that is the operand unchanged; an input that is a part of it
// keeps the effect with no role. Any other role holds for a part too.
func wholeOperandRole(r model.EffectRole, whole bool) model.EffectRole {
	if whole {
		return r
	}
	if r == model.EffectURL || r == model.EffectRequest || r == model.EffectMethod {
		return model.EffectRoleInvalid
	}
	return r
}
