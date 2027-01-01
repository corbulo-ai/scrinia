package across

import (
	"cmp"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// recordEffects writes the roles of the operands of the function's effect calls (spec 7 S-6), per live library
// call in op order and per library callee link's rows give it: per label of the callee's rules (one row set with
// no label when the rules label nothing) one row per role operand the call passes — a variadic role: one per
// argument — and, when the rules label the call and none says the roles are complete, one EffectUnstated row per
// label. A call through a library interface's dispatch node (no library row) has the rows of its method's Contract
// rules only: a contract states what every implementation does; any other rule of an interface method is its own
// library implementations' (catalog.Entry.Contract). So has a call whose row is Open and names no rule above: a method of
// an interface outside code implements, or of a library held at another version. A role the rule states with no operand (EffectMethod of
// http.Get) is one row with no operand and the rule's method; a method role whose operand the call does not pass is
// that row too (fetch(url): GET).
func (a *fn) recordEffects(x *model.AcrossFacts, calls Calls, lib *Library) {
	t := &x.Effects
	add := func(i int, label model.LabelKind, role model.EffectRole, slot uint32, field string, method model.RequestMethod, ref model.RuleRef) {
		t.Call, t.Label, t.Role, t.Operand = append(t.Call, model.OpIx(i)), append(t.Label, label), append(t.Role, role), append(t.Operand, slot)
		t.Framework, t.Rule = append(t.Framework, ref.Framework), append(t.Rule, ref.Rule)
		f := model.NoStr
		if field != "" {
			f = a.strs.Intern(field)
		}
		t.Field, t.Method = append(t.Field, f), append(t.Method, method)
	}
	dirs := accessAt{x: &x.Access, w: a.w} // the directions of an op's directional labels, every callee's rules applied
	defer dirs.flush()
	// member is the name of the member the call calls: the text of a role a rule for every member of a type names by
	// it (catalog.OperandRole.Member)
	apply := func(i int, member string, labels []LabelRule, roles []RoleRule, complete bool, access []AccessRule, texts []TextLabelRule) {
		a.textLabels(i, texts, calls, lib, add)
		for _, lb := range labels {
			a.w.Add(1)
			for _, ac := range access {
				a.w.Add(1)
				if ac.Access.Label == lb.Label {
					dir, by := a.accessOf(i, ac.Access, calls, lib)
					dirs.add(model.OpIx(i), lb.Label, dir, by)
				}
			}
		}
		if len(labels) == 0 && len(roles) == 0 {
			return
		}
		if len(labels) == 0 {
			labels = []LabelRule{{}}
		}
		for _, lb := range labels {
			a.w.Add(1)
			for _, r := range a.rolesAt(i, roles) {
				a.w.Add(1)
				s := &catalog.Summary{Params: r.Role.At.Index + 1, Variadic: r.Variadic}
				if r.Role.At.Kind == model.PositionInvalid {
					// a role the rule states with no operand: the request method of http.Get, the event type of an
					// element's click() (its constant text), the name of the member a proxy's call calls
					text := r.Role.Text
					if r.Role.Member {
						text = member
					}
					add(i, lb.Label, r.Role.Role, model.NoIndex, text, r.Role.Method, r.Ref)
					continue
				}
				slots := a.operandSlots(i, r.Role.At, s)
				if r.Variadic {
					slots = append(slots, a.pastSpread(i, slots)...)
				}
				if len(slots) == 0 && r.Role.Method != model.MethodInvalid {
					// the operand holding the method is not passed: the method is the rule's (fetch(url): GET)
					add(i, lb.Label, r.Role.Role, model.NoIndex, "", r.Role.Method, r.Ref)
				}
				for _, slot := range slots {
					a.w.Add(1)
					add(i, lb.Label, r.Role.Role, slot, r.Role.At.Field, r.Role.Method, r.Ref)
				}
			}
			if lb.Label != model.LabelInvalid && !complete {
				add(i, lb.Label, model.EffectUnstated, model.NoIndex, "", model.MethodInvalid, lb.Ref)
			}
		}
	}
	for i, k := range a.b.Ops.Kind {
		a.w.Add(1)
		if k != model.OpCall || !a.live[i] {
			continue
		}
		for _, key := range calls.ruledCallees(model.OpIx(i)) {
			a.w.Add(1)
			c := calls.Callees[key].Name
			if rule, _ := lib.Rule(c); rule != nil {
				apply(i, c.Name, a.labelsAt(i, rule), rule.Roles, rule.RolesComplete, rule.Access, rule.TextLabels)
			}
		}
		// a call whose one callee rests on a declared type the run time does not check (link's Open UncheckedType
		// row: axios.get through the default export's declared type), or whose method the lookup names with bounds
		// it cannot prove (Open MissingDependency: diesel's chain calls): the declared callee's rule states the roles
		// of the operands it is given, as the call's labels already are (the aggregate counts the site open); its
		// value hops are the declared callee's candidates (uncheckedRows)
		named := false
		for _, r := range calls.Open[model.OpIx(i)] {
			a.w.Add(1)
			if r.Reason != model.ReasonUncheckedType && r.Reason != model.ReasonMissingDependency || r.Gap.Kind != GapCallee {
				continue
			}
			if c, ok := calls.Callees[r.Gap.Ref]; ok {
				if rule, _ := lib.Rule(c.Name); rule != nil {
					apply(i, c.Name.Name, a.labelsAt(i, rule), rule.Roles, rule.RolesComplete, rule.Access, rule.TextLabels)
					named = true
				}
			}
		}
		if ref, ok := a.waitingCandidate(model.OpIx(i), calls, lib); ok {
			add(i, model.LabelInvalid, model.EffectWaitCandidate, model.NoIndex, "", model.MethodInvalid, ref)
		}
		_, ofType := typeCallee(a.b, i)
		if _, dispatched := calls.Dispatch[model.OpIx(i)]; !dispatched && !ofType && len(calls.Open[model.OpIx(i)]) == 0 || named ||
			len(calls.LibCall[model.OpIx(i)]) > 0 {
			continue
		}
		callee, ok := methodCallee(a.b, i)
		if !ok {
			// a value of a library's named function type: its contract rule states what a call of any such value does
			if callee, ok = typeCallee(a.b, i); !ok {
				continue
			}
		}
		rule := lib.Method(callee)
		if rule == nil {
			continue
		}
		var labels []LabelRule
		var roles []RoleRule
		for _, lb := range rule.Labels {
			a.w.Add(1)
			if lb.Contract {
				labels = append(labels, lb)
			}
		}
		for _, r := range rule.Roles {
			a.w.Add(1)
			if r.Contract {
				roles = append(roles, r)
			}
		}
		var access []AccessRule
		for _, ac := range rule.Access {
			a.w.Add(1)
			if ac.Contract {
				access = append(access, ac)
			}
		}
		var texts []TextLabelRule
		for _, tl := range rule.TextLabels {
			a.w.Add(1)
			if tl.Contract {
				texts = append(texts, tl)
			}
		}
		apply(i, callee.Name, labels, roles, rule.ContractRolesComplete, access, texts)
	}
}

// pastSpread are the operand slots of the positional arguments of call op i that follow its first spread (f(...names, body)), where slots, those
// of a role that holds for every argument from one on, end at it. A value's flow takes the spread for all that follows it, whose positions are not
// known; a role that is every argument's is theirs wherever they come to stand.
func (a *fn) pastSpread(i int, slots []uint32) []uint32 {
	k := a.b.FirstSpread(model.OpIx(i))
	if k < 0 || len(slots) == 0 || slots[len(slots)-1] != 3+uint32(k) {
		return nil
	}
	end := len(a.extra(i))
	if kw := a.b.FirstKeyword(model.OpIx(i)); kw >= 0 {
		end = min(end, kw)
	}
	var out []uint32
	for j := k + 1; j < end; j++ {
		a.w.Add(1)
		out = append(out, 3+uint32(j))
	}
	return out
}

// labelsAt are the labels of call op i by its callee's rule: the rule's, or those it states for some of its calls (catalog.LabelsWhere).
func (a *fn) labelsAt(i int, rule *Rule) []LabelRule {
	if rule.Where == nil {
		return rule.Labels
	}
	var out []LabelRule
	for _, l := range rule.Where.LabelsAt(func(at catalog.Endpoint) (string, bool, bool) {
		slots := a.operandSlots(i, at, &catalog.Summary{Params: at.Index + 1})
		return a.variableAt(i, at), len(slots) > 0, len(slots) == 1 && a.b.WrittenText(a.operand(i, slots[0]))
	}) {
		a.w.Add(1)
		out = append(out, LabelRule{Label: l, Ref: rule.Where.RuleRef()})
	}
	return out
}

// waitingCandidate is the rule of the first library declaration among those call op may run through an interface of the
// program (Calls.Candidates) that is known to wait or to leave the process.
func (a *fn) waitingCandidate(op model.OpIx, calls Calls, lib *Library) (model.RuleRef, bool) {
	for _, c := range calls.Candidates[op] {
		a.w.Add(1)
		rule, _ := lib.Rule(c)
		if rule == nil || slices.ContainsFunc(rule.Roles, func(r RoleRule) bool { return r.Role.Role == model.EffectWaitNothing }) {
			continue
		}
		for _, lb := range rule.Labels {
			a.w.Add(1)
			if model.LeavesProcess(lb.Label) {
				return lb.Ref, true
			}
		}
		for _, r := range rule.Roles {
			a.w.Add(1)
			if r.Role.Role.Waits() {
				return r.Ref, true
			}
		}
	}
	return model.RuleRef{}, false
}

// textLabels writes call i's rows of the text labels its rules state (catalog.TextLabel): where the operand is
// written with the label's literal text at every definition reaching it, a row of the label with the operand as its
// topic (the event name it registers under); where some definition is no literal, or the definitions disagree, a
// row of the label with role EffectLabelOpen (not decided at the call); where every definition is another literal,
// or the call does not pass the operand, none.
func (a *fn) textLabels(i int, texts []TextLabelRule, calls Calls, lib *Library,
	add func(int, model.LabelKind, model.EffectRole, uint32, string, model.RequestMethod, model.RuleRef)) {
	for _, tl := range texts {
		a.w.Add(1)
		at := tl.TextLabel.At
		slots := a.operandSlots(i, at, &catalog.Summary{Params: at.Index + 1})
		if len(slots) != 1 {
			continue
		}
		v, ok := a.b.CallOperand(model.OpIx(i), slots[0])
		if !ok {
			continue
		}
		t := &textOrigin{a: a, calls: calls, lib: lib, seen: map[uint32]bool{}}
		holds, decided := t.literalIs(uint32(v), tl.TextLabel.Text)
		switch {
		case !decided:
			add(i, tl.TextLabel.Label, model.EffectLabelOpen, slots[0], "", model.MethodInvalid, tl.Ref)
		case holds:
			add(i, tl.TextLabel.Label, model.EffectTopic, slots[0], "", model.MethodInvalid, tl.Ref)
		}
	}
}

// accessAt collects one call's directions per directional label over every callee rule set applied to it, and
// writes them as rows of x when the next call starts (flush): rules that disagree, or any operand that does not
// decide, leave the label AccessUnknown.
type accessAt struct {
	x    *model.EffectAccesses
	w    *work
	op   model.OpIx
	have bool
	dir  map[model.LabelKind]model.EffectAccess
	by   map[model.LabelKind]model.AccessBasis
}

func (d *accessAt) add(op model.OpIx, label model.LabelKind, dir model.EffectAccess, by model.AccessBasis) {
	if !d.have || d.op != op {
		d.flush()
		d.op, d.have = op, true
		d.dir, d.by = map[model.LabelKind]model.EffectAccess{}, map[model.LabelKind]model.AccessBasis{}
	}
	switch prev, ok := d.dir[label]; {
	case !ok:
		d.dir[label], d.by[label] = dir, by
	case prev != dir:
		d.dir[label] = model.AccessUnknown
		if by != model.AccessByRule {
			d.by[label] = by // an operand form's basis says what a reader could not decide
		}
	}
}

// flush writes the collected call's rows, in label order.
func (d *accessAt) flush() {
	if !d.have {
		return
	}
	labels := make([]model.LabelKind, 0, len(d.dir))
	for k := range d.dir {
		d.w.Add(1)
		labels = append(labels, k)
	}
	slices.Sort(labels)
	for _, k := range labels {
		d.w.Add(1)
		d.x.Call, d.x.Label = append(d.x.Call, d.op), append(d.x.Label, k)
		d.x.Access, d.x.By = append(d.x.Access, d.dir[k]), append(d.x.By, d.by[k])
	}
	d.have = false
}

// accessOf is the direction access form ac gives call i, and its basis: the rule's stated direction, or the one the
// operand ac names decides by the literal it is written with at the call (statementAccess, openModeAccess);
// AccessUnknown when it does not decide one. A form whose operand the call does not pass gives the rule's default.
func (a *fn) accessOf(i int, ac catalog.Access, calls Calls, lib *Library) (model.EffectAccess, model.AccessBasis) {
	if ac.Form == catalog.AccessStated {
		return ac.Dir, model.AccessByRule
	}
	by := model.AccessByStatement
	if ac.Form == catalog.AccessByOpenMode {
		by = model.AccessByOpenMode
	}
	slots := a.operandSlots(i, ac.At, &catalog.Summary{Params: ac.At.Index + 1})
	if len(slots) == 0 {
		if ac.Dir == model.AccessInvalid {
			return model.AccessUnknown, by
		}
		return ac.Dir, by
	}
	if len(slots) > 1 {
		return model.AccessUnknown, by
	}
	v, ok := a.b.CallOperand(model.OpIx(i), slots[0])
	if !ok {
		return model.AccessUnknown, by
	}
	t := &textOrigin{a: a, calls: calls, lib: lib, seen: map[uint32]bool{}}
	var dir model.EffectAccess
	if ac.Form == catalog.AccessByStatement {
		dir, ok = t.statement(uint32(v))
	} else {
		dir, ok = t.openMode(uint32(v))
	}
	if !ok {
		return model.AccessUnknown, by
	}
	return dir, by
}

// recordCalleePanics writes the live library calls whose callee's rule states it may panic (a summary's Panics), in
// op order, one row per call naming the first such callee's rule (link's rows' order).
func (a *fn) recordCalleePanics(x *model.AcrossFacts, calls Calls, lib *Library) {
	t := &x.CalleePanics
	for i, k := range a.b.Ops.Kind {
		a.w.Add(1)
		if k != model.OpCall || !a.live[i] {
			continue
		}
		for _, key := range calls.ruledCallees(model.OpIx(i)) {
			a.w.Add(1)
			if rule, _ := lib.Rule(calls.Callees[key].Name); rule != nil && rule.Summary != nil && rule.Summary.Panics {
				t.Call, t.Framework, t.Rule = append(t.Call, model.OpIx(i)), append(t.Framework, rule.Ref.Framework), append(t.Rule, rule.Ref.Rule)
				break
			}
		}
	}
}

// recordNoUnwind writes the operands whose code, when it runs, raises nothing into the function (model.AcrossNoUnwind),
// from the library rows recorded (x.Library) and the body's operand uses, in (Op, Slot) order.
func (a *fn) recordNoUnwind(x *model.AcrossFacts) {
	l := &x.Library
	invoked, unwinds := map[[2]uint32]bool{}, map[[2]uint32]bool{} // per (library call op, operand slot)
	for n := range l.Call {
		a.w.Add(1)
		if l.InvokesMember(n) {
			continue // a member's function is not the operand's value
		}
		switch {
		case l.End[n] == model.EndCallback || l.End[n] == model.EndMethod:
			invoked[[2]uint32{uint32(l.Call[n]), l.To[n]}] = true
		case l.End[n] == model.EndCallbackResult && l.Flags[n]&model.LibRaised != 0 && l.To[n] == model.NoIndex:
			unwinds[[2]uint32{uint32(l.Call[n]), l.From[n]}] = true
		}
	}
	if len(invoked) == 0 {
		return
	}
	stays := func(u [2]uint32) bool { return invoked[u] && !unwinds[u] }
	var rows [][2]uint32
	for u := range invoked {
		a.w.Add(1)
		if stays(u) {
			rows = append(rows, u)
		}
	}
	uses := map[uint32][][2]uint32{} // per op, the (op, operand slot) pairs using its value
	for i := range a.b.Ops.Kind {
		a.w.Add(1)
		model.ValueOperands(a.b, i, func(o model.OpIx, slot uint32) {
			uses[uint32(o)] = append(uses[uint32(o)], [2]uint32{uint32(i), slot})
		})
	}
	for v, us := range uses {
		a.w.Add(1)
		all := true
		for _, u := range us {
			a.w.Add(1)
			all = all && stays(u)
		}
		if all {
			rows = append(rows, [2]uint32{v, model.NoIndex})
		}
	}
	slices.SortFunc(rows, func(p, q [2]uint32) int {
		if c := cmp.Compare(p[0], q[0]); c != 0 {
			return c
		}
		return cmp.Compare(p[1], q[1])
	})
	t := &x.NoUnwind
	for _, r := range rows {
		a.w.Add(1)
		t.Op, t.Slot = append(t.Op, model.OpIx(r[0])), append(t.Slot, r[1])
	}
}

// rolesAt are the roles of a rule that hold at call op i: at a receiver read from the package variable some of them are
// stated of (catalog.OperandRole.Of), those and the ones not of the receiver; at any other, the ones of no variable. Of a
// role under conditions on the call's form (OperandRole.If), those whose conditions hold; where one is not known, the
// role of an operand itself, never of a cell below it.
func (a *fn) rolesAt(i int, roles []RoleRule) []RoleRule {
	if slices.ContainsFunc(roles, func(r RoleRule) bool { return len(r.Role.If) > 0 }) {
		roles = slices.DeleteFunc(slices.Clone(roles), func(r RoleRule) bool {
			a.w.Add(1)
			for n := range r.Role.If {
				a.w.Add(1)
				if holds, known := a.formHolds(i, &r.Role.If[n]); known && !holds || !known && r.Role.At.Below {
					return true
				}
			}
			return false
		})
	}
	if !slices.ContainsFunc(roles, func(r RoleRule) bool { return r.Role.Of != "" }) {
		return roles
	}
	of := a.receiverVariable(i)
	its := slices.ContainsFunc(roles, func(r RoleRule) bool { return r.Role.Of != "" && r.Role.Of == of })
	var out []RoleRule
	for _, r := range roles {
		a.w.Add(1)
		if r.Role.Of != "" && r.Role.Of != of || its && r.Role.Of == "" && r.Role.At.Kind == model.PositionReceiver {
			continue
		}
		out = append(out, r)
	}
	return out
}

// receiverVariable is the package variable the receiver of call op i is read from ("net/http.DefaultClient"), "" when it is
// no such read.
func (a *fn) receiverVariable(i int) string { return a.variableAt(i, catalog.Recv()) }

// variableAt is the same of the operand of call op i at an endpoint.
func (a *fn) variableAt(i int, at catalog.Endpoint) string {
	slots := a.operandSlots(i, at, &catalog.Summary{Params: at.Index + 1})
	if len(slots) != 1 {
		return ""
	}
	return a.b.VariableRead(a.operand(i, slots[0]))
}
