package bindings

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/verification/model"
)

//go:embed from.graphql
var fromDocument string

type (
	// passed is an operation on the way of a value.
	passed struct {
		operation
		Owner named `json:"owner"`
	}
	library struct {
		Hops []string `json:"hops"`
		Gaps []string `json:"gaps"`
	}
	originRow struct {
		Kind   string        `json:"kind"`
		Inputs []string      `json:"inputs"`
		Entry  []string      `json:"entry"`
		At     *passed       `json:"at"`
		Path   list[pathRow] `json:"path"`
	}
	// pathRow is one step of a way: from the value to what it comes from.
	pathRow struct {
		Evidence string  `json:"evidence"`
		DefUse   string  `json:"defUse"`
		Op       *passed `json:"op"` // nil: it is no operation, but what a field or a variable holds
	}
)

func (p *passed) placed() *placed        { return &placed{operation: &p.operation} }
func (p *passed) subject() model.Subject { return p.placed().subject() }

// kind is what the values of the operation are by its declared type, which not every language keeps to; "" where that does not say it.
func (o *placed) kind() model.Kind {
	line, _ := Of(BasicTypes, o.Type)
	return line.Is
}

// leavesNoText says whether the operation calls a function of which nothing that it gives is a text any more.
func (o *placed) leavesNoText() bool {
	for _, r := range o.CallRoles {
		if line, _ := Of(Roles, r.Kind); line.NoText {
			return true
		}
	}
	return false
}

// noText says whether what is of the kind is no text, nor anything that can hold one.
func noText(k model.Kind) bool { return k == model.Whole || k == model.Number || k == model.Truth }

// coming is a search for what a value comes from.
type coming struct {
	code *Code
	ask  Ask
}

// Origins are what the value may come from that a call passes at the position, which is from 0 and without the object that it works on.
//
// The graph gives one way for each origin, so one that goes through a number does not say that none goes past it. Within the
// function that has the call its values tell all ways: there what is a number is no text any more, and only what is left is asked for.
func (c *Code) Origins(ctx context.Context, ask Ask, step, in model.Subject, argument int) (*model.Origins, error) {
	q := &coming{c, ask}
	f, err := c.function(ctx, ask, functionOf(in))
	if err != nil {
		return nil, err
	}
	call := f.calls[f.steps[step.ID]]
	if call == nil || call.of.ID != step.ID {
		return nil, fmt.Errorf("%s at %s is no call of %s", step.Name, step.Place, in.Name)
	}
	out := &model.Origins{}
	if argument >= 0 && argument < len(call.of.Arguments) && call.of.Arguments[argument].Op != nil {
		left, numbers, err := q.texts(ctx, f, f.at(call.of.Arguments[argument].Op.ID))
		if err != nil {
			return nil, err
		}
		if len(numbers) > 0 {
			for _, v := range numbers {
				out.Of = append(out.Of, model.Origin{Of: f.is.Values[v].Of, Is: "What goes in here is a number or a truth, and no text."})
			}
			for _, o := range left {
				if err := q.origins(ctx, out, f, call, o, nil); err != nil {
					return nil, err
				}
			}
			return out, nil
		}
	}
	return out, q.origins(ctx, out, f, call, call.of, &argument)
}

// Failure says whether the value of the operation tells of a failure.
func (c *Code) Failure(ctx context.Context, ask Ask, of, in model.Subject) (bool, error) {
	f, err := c.function(ctx, ask, functionOf(in))
	if err != nil {
		return false, err
	}
	o := f.operations()[of.ID]
	if o == nil || !factsOf(c.facts, f.is.Language).all(FailuresTravel, FailureGiven) {
		return false, nil
	}
	failed, err := c.failures(ctx, ask, f.row.named)
	return failed[o.ValueIdentity], err
}

// Sent says whether the value of the operation is one that is sent to the program from outside, and what it is of: the sender may then
// choose it. One that may also be what somebody else has stored is none.
func (c *Code) Sent(ctx context.Context, ask Ask, of, in model.Subject) (is string, err error) {
	f, err := c.function(ctx, ask, functionOf(in))
	if err != nil {
		return "", err
	}
	o := f.operations()[of.ID]
	if o == nil {
		return "", fmt.Errorf("%s at %s is no operation of %s", of.Name, of.Place, in.Name)
	}
	var out model.Origins
	if err := (&coming{c, ask}).origins(ctx, &out, f, &call{of: o}, o, nil); err != nil {
		return "", err
	}
	for _, from := range out.Of {
		if from.Elsewhere {
			return "", nil
		}
		if from.Outside {
			is = cmp.Or(is, from.Is)
		}
	}
	return is, nil
}

// texts are the operations whose values make the value v in the function itself and may be a text, and the numbers and truths that
// do. What is not known to be made of its operands alone is left as it is. Where one of the values is of no operation, there is nothing of
// either: the graph is to be asked for all of it.
func (q *coming) texts(ctx context.Context, f *function, v int) (left []*placed, numbers []int, err error) {
	ops := f.operations()
	seen := map[int]bool{}
	for next := []int{v}; len(next) > 0; next = next[1:] {
		if next[0] == model.None {
			return nil, nil, nil // something goes in of which the function has no value
		}
		if seen[next[0]] {
			continue
		}
		seen[next[0]] = true
		is := f.is.Values[next[0]]
		o := ops[is.Of.ID]
		switch {
		case is.Does == model.Constant:
		case noText(is.Is.Kind) || o != nil && o.leavesNoText():
			numbers = append(numbers, next[0])
		case is.Does == model.Meet || is.Does == model.Cast:
			next = append(next, is.Args...)
		case is.Does == model.Choice:
			next = append(next, is.Args[1:]...)
		case o == nil:
			return nil, nil, nil
		default:
			line, _ := Of(Operations, o.Op)
			if line.Alone && len(is.Args) > 0 {
				next = append(next, is.Args...)
				continue
			}
			if is.Does == model.OfStep || is.Does == model.Unknown {
				if call := f.calls[f.steps[o.ID]]; call != nil && call.of.ID == o.ID && !slices.Contains(call.inside, true) && !call.outside() {
					alone, err := q.alone(ctx, f.row.asked(), o)
					if err != nil {
						return nil, nil, err
					}
					if given, all := f.all(call); alone && all && len(given) > 0 {
						next = append(next, given...)
						continue
					}
				}
			}
			left = append(left, o)
		}
	}
	return left, numbers, nil
}

// all are the values that the call is given, and whether the function has one of each.
func (f *function) all(call *call) (given []int, all bool) {
	given = f.given(call)
	want := len(call.of.Arguments)
	if call.receiver != nil {
		want++
	}
	return given, len(given) == want
}

// alone says whether all that the library function gives is known to come from what it is given.
func (q *coming) alone(ctx context.Context, asked any, o *placed) (bool, error) {
	var data struct {
		Ops list[struct {
			ID      string   `json:"id"`
			Library *library `json:"library"`
		}] `json:"ops"`
	}
	if err := q.read(ctx, "library", asked, &data); err != nil {
		return false, err
	}
	for _, r := range data.Ops.Rows {
		if r.ID == o.ID && r.Library != nil {
			return r.Library.onlyGiven(), nil
		}
	}
	return false, nil
}

// onlyGiven says whether all that the library function gives comes from what it is given. A line of it is "result 0 ← argument 1
// (Copy, Value)"; one of another form is not known to say so.
func (l *library) onlyGiven() bool {
	some := false
	for _, line := range l.Hops {
		to, from, _ := strings.Cut(line, " ← ")
		if !strings.Contains(to, "result") {
			continue
		}
		if !strings.HasPrefix(from, "argument ") && !strings.HasPrefix(from, "the receiver ") {
			return false
		}
		some = true
	}
	return some && len(l.Gaps) == 0
}

func (q *coming) read(ctx context.Context, operation string, variables, data any) error {
	given, err := json.Marshal(variables)
	if err != nil {
		return fmt.Errorf("asking %s: %w", operation, err)
	}
	return answer(ctx, q.ask, fromDocument, operation, given, data)
}

// origins adds those of the value of the operation, or of the argument of it, which goes into the call of f.
func (q *coming) origins(ctx context.Context, out *model.Origins, f *function, into *call, o *placed, argument *int) error {
	var data struct {
		Ops list[struct {
			ID      string           `json:"id"`
			Origins *list[originRow] `json:"origins"`
		}] `json:"ops"`
	}
	file, _, _ := strings.Cut(f.row.Place, ":")
	asked := map[string]any{"name": f.row.Name, "file": file, "op": []string{o.Op}, "argument": argument}
	if len(o.Callee) > 0 {
		asked["callee"] = []string{o.Callee[0].Name}
	}
	if err := q.read(ctx, "from", asked, &data); err != nil {
		return err
	}
	for _, r := range data.Ops.Rows {
		if r.ID != o.ID || r.Origins == nil {
			continue
		}
		for _, g := range r.Origins.Gaps {
			why, read := whyOf(g)
			line, _ := Of(Gaps, g.Kind)
			open := why.open(cmp.Or(line.Form, model.AValue), model.Subject{Type: "Gap", Name: g.At, Place: cmp.Or(g.Place, o.Place)})
			open.Read = read
			out.Open = append(out.Open, open)
		}
		if !r.Origins.Complete && len(r.Origins.Gaps) == 0 {
			out.Open = append(out.Open, because{model.WhichValue, "what else the value comes from"}.open(model.AValue, o.subject()))
		}
		for _, row := range r.Origins.Rows {
			var start *passed // the value whose way is told: an argument is the first on it
			if argument == nil {
				start = &passed{operation: *o.operation, Owner: f.row.named}
			}
			from, err := q.origin(ctx, f, into, start, row)
			if err != nil {
				return err
			}
			out.Of = append(out.Of, from)
		}
		return nil
	}
	return fmt.Errorf("the graph does not say where %s at %s comes from", o.subject().Name, o.Place)
}

func (q *coming) origin(ctx context.Context, f *function, into *call, start *passed, row originRow) (model.Origin, error) {
	out := model.Origin{Of: model.Subject{Type: "Op", Name: strings.Join(append([]string{row.Kind}, row.Inputs...), " "), Place: into.of.Place}}
	if row.At != nil {
		out.Of = row.At.subject()
	}
	lines, err := row.lines()
	if err != nil {
		return out, fmt.Errorf("%w (%s)", err, out.Of.Place)
	}
	for _, line := range lines {
		if line.Chosen == Outsider && !out.Outside {
			out.Outside, out.Is, out.Open = true, line.Means, nil
			if line.Unsaid != "" && (row.At == nil || row.At.placed().kind() != model.NoNumber) {
				out.Open = append(out.Open, line.unsaid().open(line.Form, out.Of))
			}
		} else if !out.Outside {
			out.Is = cmp.Or(out.Is, line.Means)
			if line.Open != "" {
				out.Open = append(out.Open, line.unsaid().open(line.Form, out.Of))
			}
		}
	}
	if !out.Outside {
		out.Elsewhere = len(row.Inputs) > 0 || slices.ContainsFunc(lines, func(b Binding) bool { return b.Elsewhere })
		return out, nil
	}
	err = q.way(ctx, &out, f, into, start, row)
	return out, err
}

// lines are those that say who chooses the value: of the sources that the graph names, else of the entries that the function has whose
// parameter it is, else of what the origin is.
func (r originRow) lines() ([]Binding, error) {
	list, entries := InputSources, r.Inputs
	if len(entries) == 0 {
		list, entries = EntryKinds, r.Entry
	}
	if len(entries) == 0 {
		list, entries = OriginKinds, []string{r.Kind}
	}
	var out []Binding
	for _, e := range entries {
		line, ok := Of(list, e)
		if !ok {
			return nil, fmt.Errorf("the graph gives %q of %s, and the table has no line for it", e, list)
		}
		out = append(out, line)
	}
	return out, nil
}

// way goes back from the value to the origin, and notes where it is not known that the text comes on as it was, or that it comes on at all.
func (q *coming) way(ctx context.Context, out *model.Origin, f *function, into *call, start *passed, row originRow) error {
	open := func(why because, form model.OpenForm, about model.Subject) {
		out.Open = append(out.Open, why.open(form, about))
	}
	var on []*passed // the operations, from the value on
	if start != nil {
		on = append(on, start)
	}
	before := start // the operation that the step leads from; nil from what a field or a variable holds
	for i, step := range row.Path.Rows {
		if before != nil {
			if before.placed().outside() {
				break // what it gives is chosen outside, whatever it is made of
			}
			if why, form := before.keeps(step.Op); why.text != "" {
				open(why, form, before.subject())
			}
		}
		if step.DefUse != "" {
			line, ok := Of(Definitions, step.DefUse)
			if !ok {
				return unknownWord(Definitions, step.DefUse, into.of.Place)
			}
			if !line.Keeps && before != nil {
				open(line.unsaid(), line.Form, before.subject())
			}
		}
		if last := i == len(row.Path.Rows)-1; step.Evidence != "exact" && !last && (before == nil || before.Op != "Param") {
			about := out.Of
			if step.Op != nil {
				about = step.Op.subject()
			}
			open(because{model.WhichObject, "whether what is read later is what is put in here"}, model.SameObject, about)
		}
		if before = step.Op; before == nil {
			continue
		}
		on = append(on, before)
		if p := before.placed(); noText(p.kind()) || p.leavesNoText() {
			open(because{model.WhichValue, "whether the text comes there by another way than as this number"}, model.AValue, before.subject())
			break
		}
	}
	if len(on) == 0 && row.At != nil {
		on = append(on, row.At)
	}
	for _, p := range slices.Backward(on) {
		out.Way = append(out.Way, model.Passed{Of: p.subject(), In: p.Owner.subject()})
	}
	if len(on) == 0 {
		open(because{model.WhichWay, "by which way the text comes there"}, model.Places, out.Of)
	}
	if len(out.Open) > 0 {
		return nil // the text is not known to come there, so no test has to keep it away
	}
	return q.tests(ctx, out, f, into, on)
}

// keeps is why it is not known that a text that goes into the operation is there in what it gives; from is what goes in, nil for
// what a field or a variable holds.
func (p *passed) keeps(from *passed) (because, model.OpenForm) {
	line := p.placed().line()
	switch {
	case line.Acts == model.Read && line.Of == OfElements && from != nil && from.placed().kind() == model.NoNumber:
		return because{model.WhichValue, "whether a part of the text can still do harm"}, model.AValue
	case !line.Text:
		return because{model.OfEntry, textAfter}, model.ACall
	case from == nil || p.Op != "Call" && p.Op != "OpaqueCall" || from.Owner.key() != p.Owner.key():
		return because{}, ""
	default: // a call that gives a text back as it was is no step of a way
		return because{model.OtherCode, textAfter}, model.ACall
	}
}

// tests notes the tests of the text that decide in the functions on its way whether control comes on, and what is not known of how it does.
func (q *coming) tests(ctx context.Context, out *model.Origin, f *function, into *call, on []*passed) error {
	to, inside := []at{f.steps[into.of.ID]}, f
	var last *passed
	for len(on) > 0 {
		n := 1
		for n < len(on) && on[n].Owner.key() == on[0].Owner.key() {
			n++
		}
		run := on[:n]
		on = on[n:]
		if last != nil || run[0].Owner.key() != f.row.key() {
			callee := inside
			var err error
			if inside, err = q.code.function(ctx, q.ask, run[0].Owner); errors.Is(err, errNoFlow) {
				out.Open = append(out.Open, because{model.NotAllSteps, errNoFlow.Error()}.open(model.ACall, run[0].Owner.subject()))
				return nil
			} else if err != nil {
				return err
			}
			var sure bool
			if to, sure = inside.comesOn(callee, last, run); len(to) == 0 || !sure {
				out.Open = append(out.Open, because{model.WhatRuns, "whether the call runs the function that has the next step"}.open(model.Callees, run[0].subject()))
				return nil
			}
		}
		out.ReachNotKnown = out.ReachNotKnown || inside.row.Reached == nil || !*inside.row.Reached
		values := map[int]bool{}
		for _, p := range run {
			// An object that holds the text, such as a request, is tested for much else.
			if _, basic := Of(BasicTypes, p.Type); basic || p.Type == "" {
				if v := inside.at(p.ID); v != model.None {
					values[v] = true
				}
			}
		}
		if err := q.tested(ctx, out, inside, to, values); err != nil {
			return err
		}
		last = run[n-1]
	}
	return nil
}

// comesOn are the steps of f from which the text comes to the function after it, in which last is the operation nearest to f: the
// calls of that function that pass it, the ends that give it back, or where it is put; last is nil where there is none. Sure is false
// where another function may run there.
func (f *function) comesOn(callee *function, last *passed, run []*passed) (to []at, sure bool) {
	if last == nil { // the way leaves the function that has the value before it comes to an operation of it
		return nil, false
	}
	switch last.Op {
	case "Param":
		v := f.at(run[0].ID)
		sure = true
		for at, call := range f.calls {
			if slices.Contains(f.given(call), v) && slices.ContainsFunc(call.callees, func(n named) bool { return n.key() == callee.row.key() }) {
				to = append(to, at)
				sure = sure && len(call.callees) == 1 && call.whole
			}
		}
	case "Call", "OpaqueCall":
		v := f.at(run[0].ID)
		for i, b := range f.is.Blocks {
			if slices.ContainsFunc(b.Ways, func(w model.Way) bool { return w.Kind == model.Leave && slices.Contains(w.Gives, v) }) {
				to = append(to, at{i, len(b.Steps)})
			}
		}
		sure = slices.ContainsFunc(callee.callsOf(last.ID), func(c *call) bool { return len(c.callees) == 1 && c.whole })
	default:
		if at, stands := f.steps[run[0].ID]; stands {
			to, sure = append(to, at), true
		}
	}
	slices.SortFunc(to, compareSteps)
	return to, sure
}

// callsOf is the call that the operation is.
func (f *function) callsOf(id string) []*call {
	if c := f.calls[f.steps[id]]; c != nil && c.of.ID == id {
		return []*call{c}
	}
	return nil
}

// tested notes each test in f that rests on one of the values and decides whether control comes to one of the steps, and each
// function that is given one on the way there and leaves for what it is given.
func (q *coming) tested(ctx context.Context, out *model.Origin, f *function, to []at, values map[int]bool) error {
	ends := map[int]bool{}
	for _, t := range to {
		ends[t.block] = true
	}
	for i, b := range f.is.Blocks {
		if ends[i] || !f.leads(i, model.None, ends) {
			continue
		}
		on := make([]bool, len(b.Ways))
		decides := [2]bool{}
		for n, w := range b.Ways {
			on[n] = w.To != model.None && f.leads(w.To, i, ends)
			if w.Kind == model.Raise || w.Kind == model.Quit {
				continue
			}
			if on[n] {
				decides[1] = true
			} else {
				decides[0] = true
			}
		}
		if !decides[0] || !decides[1] {
			continue
		}
		for n, w := range b.Ways {
			if w.When == model.None || w.Kind == model.Raise || w.Kind == model.Quit || f.keepsOneOut(w.When, w.Is == on[n]) || !f.restsOn(w.When, values) {
				continue
			}
			test := because{model.WhichWay, "whether the text that this test lets through can still do harm"}.open(model.AValue, f.is.Values[w.When].Of)
			if !slices.ContainsFunc(out.Open, func(o model.Open) bool { return o.Why == test.Why && o.About[0] == test.About[0] }) {
				out.Open = append(out.Open, test)
			}
		}
	}
	for _, stands := range slices.SortedFunc(maps.Keys(f.calls), compareSteps) {
		before := slices.ContainsFunc(to, func(t at) bool { return t.block == stands.block && stands.step < t.step }) ||
			!ends[stands.block] && f.leads(stands.block, model.None, ends)
		if !before || slices.Contains(to, stands) {
			continue
		}
		leaves, err := q.anyLeaves(ctx, f, f.calls[stands], values, map[string]bool{})
		if err != nil {
			return err
		}
		if leaves {
			out.Open = append(out.Open, because{model.WhichWay, "whether the text for which the function that is called here comes back can still do harm"}.open(model.AValue, f.calls[stands].of.subject()))
		}
	}
	return nil
}

// anyLeaves says whether one of the functions that the call may run and that gets one of the values has a test of it, and a way out
// without coming back.
func (q *coming) anyLeaves(ctx context.Context, f *function, call *call, values map[int]bool, seen map[string]bool) (bool, error) {
	if !slices.ContainsFunc(f.given(call), func(v int) bool { return values[v] }) {
		return false, nil
	}
	for i, to := range call.callees {
		if !call.inside[i] || seen[to.key()] {
			continue
		}
		seen[to.key()] = true
		if way, err := q.code.leavingOf(ctx, q.ask, to); err != nil || !way.may { // nothing below it does
			if err != nil {
				return false, err
			}
			continue
		}
		callee, err := q.code.function(ctx, q.ask, to)
		if errors.Is(err, errNoFlow) {
			continue
		} else if err != nil {
			return false, err
		}
		gets := map[int]bool{}
		for n, v := range callee.is.Takes {
			if values[callee.passed(call, n)] {
				gets[v] = true
			}
		}
		row, err := q.code.calling(ctx, q.ask, to)
		if err != nil {
			return false, err
		}
		if row.stops() && slices.ContainsFunc(callee.guards, func(v int) bool { return callee.restsOn(v, gets) }) {
			return true, nil
		}
		for _, at := range slices.SortedFunc(maps.Keys(callee.calls), compareSteps) {
			if leaves, err := q.anyLeaves(ctx, callee, callee.calls[at], gets, seen); err != nil || leaves {
				return leaves, err
			}
		}
	}
	return false, nil
}

// leads says whether control comes from the block to one of the ends without going through the block past.
func (f *function) leads(from, past int, ends map[int]bool) bool {
	seen := map[int]bool{past: true, model.None: true}
	for next := []int{from}; len(next) > 0; next = next[1:] {
		if seen[next[0]] {
			continue
		}
		seen[next[0]] = true
		if ends[next[0]] {
			return true
		}
		for _, w := range f.is.Blocks[next[0]].Ways {
			next = append(next, w.To)
		}
	}
	return false
}

// keepsOneOut says whether the truth, where it is so, keeps out no more than a constant: a text that is not that one may still be any.
func (f *function) keepsOneOut(truth int, is bool) bool {
	v := f.is.Values[truth]
	switch v.Does {
	case model.Neither:
		return f.keepsOneOut(v.Args[0], !is)
	case model.Eq, model.Ne, model.Same:
		constant := len(v.Args) == 1 || slices.ContainsFunc(v.Args, func(a int) bool { return f.is.Values[a].Does == model.Constant })
		return constant && is == (v.Does == model.Ne)
	}
	return false
}

// restsOn says whether the value is made of one of the values, by a call too: what that makes of what it is given is not asked.
func (f *function) restsOn(v int, values map[int]bool) bool {
	ops := f.operations()
	seen := map[int]bool{model.None: true}
	for next := []int{v}; len(next) > 0; next = next[1:] {
		if seen[next[0]] {
			continue
		}
		seen[next[0]] = true
		if values[next[0]] {
			return true
		}
		is := f.is.Values[next[0]]
		next = append(next, is.Args...)
		if is.Does == model.OfStep {
			if call := f.calls[at{is.By.Block, is.By.Step}]; call != nil {
				next = append(next, f.given(call)...)
			}
		}
		if o := ops[is.Of.ID]; o != nil {
			for _, by := range o.Operands {
				next = append(next, f.at(by.Op.ID))
			}
		}
	}
	return false
}

// operations are those of the function by their identity.
func (f *function) operations() map[string]*placed {
	f.reading.Do(func() {
		f.byID = map[string]*placed{}
		for i := range f.row.Flow.Blocks.Rows {
			for n := range f.row.Flow.Blocks.Rows[i].Ops {
				o := &f.row.Flow.Blocks.Rows[i].Ops[n]
				f.byID[o.ID] = &placed{operation: o, block: i, at: n}
			}
		}
	})
	return f.byID
}
