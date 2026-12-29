package model

import (
	"fmt"
	"slices"
	"strings"
)

// Text is the model as a person reads it: what is asked, the functions of the chain with the steps that a check rests on, and
// what is not known. The other steps of a function are counted, not listed: they are in the model as well.
func (m *Model) Text() string {
	t := &text{Model: m, needed: map[[2]int]bool{}, touched: map[int]bool{}, opened: map[int]bool{}, steps: map[Position]bool{}}
	for _, c := range m.Checks {
		t.check(c)
	}
	for grew := true; grew; {
		grew = t.follow()
	}
	for _, f := range m.From {
		row := f.Row[0]
		t.line("row: %s %s %s (%s)", row.Type, row.Name, row.Place, f.Query)
	}
	for _, c := range m.Checks {
		t.checkLine(c)
	}
	for _, o := range m.Lacks {
		t.opened[o] = true
		t.line("of the row and not in the model: ?%d", o)
	}
	for i, s := range m.State {
		if t.touched[i] {
			t.line("state s%d: %s %s, a %s, at first %s%s%s%s", i, s.Of.Name, s.Of.Place, s.Is.words(), orElse(s.First, "not known"), when(s.One, ", one in the application", when(s.Run, ", one for each run of the function that declares it", ", one for each object")), when(s.Once, ", never changed once its object is made", when(s.Mark != nil, ", remembered by the rule until its function is left", "")),
				when(s.Others != None, fmt.Sprintf(", and others than these functions may change it ?%d", s.Others), ""))
			if s.Others != None {
				t.opened[s.Others] = true
			}
		}
	}
	for i, p := range m.Procedures {
		t.procedure(i, p)
	}
	rest := map[bool]int{} // by whether they are our own
	for i, o := range m.Open {
		if !t.opened[i] {
			rest[o.Reason.Own()]++
			continue
		}
		var of []string
		for _, a := range o.Offers {
			of = append(of, a.Name)
		}
		if o.About[0].Type == "Function" && o.Read != "" {
			o.Why += " (" + o.Read + ")"
		}
		what := strings.TrimSpace(orElse(o.Said, o.About[0].Name) + " " + o.About[0].Place)
		t.line("%s ?%d, %s: %s%s%s", when(o.Reason.Own(), "not used yet", "not known"), i, what, o.Why, when(len(of) > 0, " ["+strings.Join(of, ", ")+"]", ""), when(o.Reason.Own(), "", "; to be said: "+when(o.Form == AValue && strings.HasPrefix(o.Why, "whether "), "yes, no or when", answers[o.Form])))
	}
	if rest[false]+rest[true] > 0 {
		t.line("no check rests on %d other open parts and %d that are not used yet", rest[false], rest[true])
	}
	return strings.Join(t.lines, "")
}

// answers are what somebody who fills in an open part says.
var answers = map[OpenForm]string{AValue: "what it is, or between which bounds, or when it is so", Callees: "which functions, and whether these are all", ACall: "what it gives and changes, and whether it can fail",
	Together: "yes or no, and how many at once", SameObject: "yes or no", ALock: "yes or no to each", ATable: "which belongs to which", Places: "which places in the code"}

func when(is bool, then, otherwise string) string {
	if is {
		return then
	}
	return otherwise
}

func orElse(s, otherwise string) string { return when(s != "", s, otherwise) }

func (d Domain) words() string {
	out := string(d.Kind)
	if len(d.Bits) > 0 {
		out += fmt.Sprintf(" of %v bits", d.Bits)
	}
	return out + when(d.Named != "", " "+d.Named, "")
}

type text struct {
	*Model
	lines   []string
	needed  map[[2]int]bool // of a procedure, the values that a check rests on
	touched map[int]bool    // the states
	opened  map[int]bool
	steps   map[Position]bool
}

func (t *text) line(format string, args ...any) {
	t.lines = append(t.lines, fmt.Sprintf(format, args...)+"\n")
}

func (t *text) check(c Check) {
	for _, at := range c.At {
		t.steps[at] = true
	}
	if c.If != None {
		t.need(c.At[0].Procedure, c.If)
	}
	if c.On != None {
		t.touched[c.On] = true
	}
	for _, o := range c.Open {
		t.opened[o] = true
	}
	if c.Form == CheckNotFrom {
		sink := c.At[len(c.At)-1]
		for _, r := range t.step(sink).Runs {
			for _, v := range r.Passes {
				t.need(sink.Procedure, v)
			}
		}
	}
}

func (t *text) step(at Position) Step {
	return t.Procedures[at.Procedure].Blocks[at.Block].Steps[at.Step]
}

func (t *text) need(p, v int) {
	if v == None || t.needed[[2]int{p, v}] {
		return
	}
	t.needed[[2]int{p, v}] = true
	is := t.Procedures[p].Values[v]
	for _, a := range is.Args {
		t.need(p, a)
	}
	if is.Open != None {
		t.opened[is.Open] = true
	}
	if is.By != nil {
		t.steps[*is.By] = true
	}
}

// follow goes on from what is needed so far, and says whether that made it more.
func (t *text) follow() bool {
	before := len(t.needed) + len(t.touched) + len(t.steps)
	for i, p := range t.Procedures {
		for b, is := range p.Blocks {
			for n, st := range is.Steps {
				at := Position{i, b, n}
				if st.On != None && t.touched[st.On] {
					t.steps[at] = true
				}
				for _, r := range st.Runs {
					if r.Procedure != None {
						t.steps[at] = true
						t.crosses(i, r)
					}
				}
				if t.steps[at] {
					if st.On != None {
						t.touched[st.On] = true
					}
					if st.Open != None {
						t.opened[st.Open] = true
					}
					t.need(i, st.Value)
					for _, r := range st.Runs {
						for _, o := range []int{r.Open, r.Fails} {
							if o != None {
								t.opened[o] = true
							}
						}
					}
				}
			}
			for _, w := range is.Ways {
				t.need(i, w.When)
			}
		}
		if p.Callers != None {
			t.opened[p.Callers] = true
		}
		for _, b := range p.Begins {
			if b.Open != None {
				t.opened[b.Open] = true
			}
		}
	}
	return len(t.needed)+len(t.touched)+len(t.steps) > before
}

// crosses is what is needed on the other side of a call: of a result what gives it, of a parameter what is passed.
func (t *text) crosses(from int, r Run) {
	to := t.Procedures[r.Procedure]
	for n, v := range to.Takes {
		if v != None && t.needed[[2]int{r.Procedure, v}] {
			t.need(from, r.Passes[n])
		}
	}
	for n, v := range r.Gives {
		if v == None || !t.needed[[2]int{from, v}] {
			continue
		}
		for _, b := range to.Blocks {
			for _, w := range b.Ways {
				if w.Kind == Leave && n < len(w.Gives) {
					t.need(r.Procedure, w.Gives[n])
				}
			}
		}
	}
}

func (t *text) checkLine(c Check) {
	last := c.At[len(c.At)-1]
	st, p := t.step(last), t.Procedures[last.Procedure]
	what := map[CheckForm]string{CheckNever: "control never comes here with", CheckEnded: "ended on every way out", CheckApart: "ended before control comes to what refuses it", CheckWaits: "the wait here ends",
		CheckNotFrom: "comes from none of", CheckSame: "the same at all", CheckAsked: "what should hold here is asked"}[c.Form]
	switch {
	case !p.reached()[last.Block]:
		what = "no run comes here"
	case c.If != None && p.Values[c.If].never():
		what = "it holds by itself, for what would break it is never so"
	case c.If != None:
		what += " " + t.expression(last.Procedure, c.If)
	}
	var from []string
	for _, at := range c.At[:len(c.At)-1] {
		from = append(from, t.step(at).Of.Name+" "+t.step(at).Of.Place)
	}
	if c.Form == CheckNotFrom && len(from) == 0 {
		from = []string{"what is outside: no such place is in the chain"}
	}
	var open []string
	for _, o := range c.Open {
		open = append(open, fmt.Sprintf("?%d", o))
	}
	t.line("check %s%s: %s %s, in %s: %s%s%s%s", c.Form, when(c.By != "", " ("+c.By+")", ""), st.Of.Name, st.Of.Place, p.Of.Name, what,
		when(len(from) > 0, " "+strings.Join(from, ", "), ""), when(c.On != None, fmt.Sprintf(", on s%d", c.On), ""), when(len(open) > 0, ", and rests on "+strings.Join(open, " "), ""))
}

// handedOver says where the procedure is given to who runs it, and with what.
func (t *text) handedOver(b Begin) string {
	if b.At == nil {
		return ""
	}
	var passes []string
	for _, v := range b.Passes {
		passes = append(passes, t.expression(b.At.Procedure, v))
	}
	return fmt.Sprintf(" from f%d (%s)", b.At.Procedure, strings.Join(passes, ", "))
}

func (t *text) procedure(i int, p *Procedure) {
	begins := ""
	for _, b := range p.Begins {
		if b.Of == p.Of {
			begins += fmt.Sprintf(", begun by its callers ?%d", b.Open)
			continue
		}
		begins += fmt.Sprintf(", begun by %s %s%s%s", b.Of.Name, b.Of.Place, when(b.Again, " any number at a time", "")+t.handedOver(b), when(b.Open != None, fmt.Sprintf(" ?%d", b.Open), ""))
	}
	var takes []string
	for _, v := range p.Takes {
		takes = append(takes, t.expression(i, v))
	}
	t.line("function f%d %s(%s) %s%s%s", i, p.Of.Name, strings.Join(takes, ", "), p.Of.Place, begins, when(p.Callers != None, fmt.Sprintf(", and may be called by others ?%d%s", p.Callers, when(p.Message, " as a message", "")), ""))
	reached := p.reached()
	for n, b := range p.Blocks {
		if !reached[n] {
			continue
		}
		t.line("  block %d", n)
		more, fails := 0, 0
		for s, st := range b.Steps {
			if !t.steps[Position{i, n, s}] {
				more++
				continue
			}
			t.stepLine(i, st)
		}
		for _, w := range b.Ways {
			if w.At != None && !t.steps[Position{i, n, w.At}] {
				fails++
				continue
			}
			t.wayLine(i, b, w)
		}
		if b.Ends != "" {
			t.line("    %s", b.Ends)
		}
		if more > 0 {
			t.line("    and %d other steps%s", more, when(fails > 0, fmt.Sprintf(", with %d ways of their failures", fails), ""))
		}
	}
}

// reached are the blocks that control can come to.
func (p *Procedure) reached() map[int]bool {
	if len(p.Blocks) == 0 {
		return nil
	}
	out := map[int]bool{0: true}
	for next := []int{0}; len(next) > 0; {
		b := next[0]
		next = next[1:]
		for _, w := range p.Blocks[b].Ways {
			if w.To >= 0 && w.To < len(p.Blocks) && !out[w.To] {
				out[w.To] = true
				next = append(next, w.To)
			}
		}
	}
	return out
}

func (t *text) stepLine(i int, st Step) {
	out := fmt.Sprintf("    %s: %s %s", st.Of.Place, st.Does, st.Of.Name)
	if st.On != None {
		out += fmt.Sprintf(" on s%d", st.On)
	} else if st.Open != None {
		out += fmt.Sprintf(" on ?%d", st.Open)
	}
	if st.Object != None {
		out += " of " + t.expression(i, st.Object)
	}
	if st.Value != None {
		out += when(st.Does == Read || st.Does == Use || st.Does == Make, " gives ", " with ") + t.expression(i, st.Value)
	}
	for _, r := range st.Runs {
		var passes []string
		for _, v := range r.Passes {
			passes = append(passes, t.expression(i, v))
		}
		out += when(r.Procedure != None, fmt.Sprintf(", %sruns f%d", when(r.Message, "as a message ", ""), r.Procedure), fmt.Sprintf(", not followed ?%d", r.Open)) + " (" + strings.Join(passes, ", ") + ")" + when(r.Fails != None, fmt.Sprintf(", and its failure does ?%d", r.Fails), "")
		for n, state := range r.Changes {
			out += fmt.Sprintf("%s s%d", when(n == 0, ", may change", " and"), state)
		}
	}
	t.line("%s", out)
}

func (t *text) wayLine(i int, b Block, w Way) {
	p := t.Procedures[i]
	out := "    " + string(w.Kind)
	if w.To != None {
		out += fmt.Sprintf(" to %d", w.To)
	} else if w.Kind != Leave {
		out += " out"
	}
	if w.At != None {
		out += " from " + b.Steps[w.At].Of.Name
	}
	switch {
	case w.When != None && w.Is && p.Values[w.When].never():
		out += ", never"
	case w.When != None:
		out += when(w.Is, " if ", " unless ") + t.expression(i, w.When)
	case !w.Sure:
		out += ", perhaps"
	}
	var gives []string
	for _, v := range w.Gives {
		gives = append(gives, t.expression(i, v))
	}
	t.line("%s", out+when(len(gives) > 0, " with "+strings.Join(gives, ", "), ""))
}

// never says that the value is false whatever happens.
func (v Value) never() bool { return v.Does == Constant && v.Is.Kind == Truth && v.Constant == "false" }

var signs = map[Operation]string{Add: "+", Sub: "-", Mul: "*", Quo: "÷", Rem: "%", Eq: "=", Ne: "!=", Lt: "<", Le: "<=", Gt: ">", Ge: ">=", Both: "and", Either: "or"}

// expression is the value by what it is computed from. One that stands in it more than once is printed the first time, with a
// name, and is that name from then on; so is one that comes round a loop.
func (t *text) expression(p, v int) string {
	if v == None {
		return "_"
	}
	e := &expression{text: t, of: p, met: map[int]int{}, said: map[int]bool{}}
	e.count(v)
	return e.print(v)
}

type expression struct {
	*text
	of   int
	met  map[int]int // how often a value stands in it
	said map[int]bool
}

func (e *expression) count(v int) {
	e.met[v]++
	if e.met[v] > 1 {
		return
	}
	for _, a := range e.Procedures[e.of].Values[v].Args {
		e.count(a)
	}
}

func (e *expression) print(v int) string {
	is := e.Procedures[e.of].Values[v]
	_, name, _ := strings.Cut(is.Of.Name, " ")
	switch is.Does {
	case Constant:
		return when(is.Is.Kind == NoNumber, fmt.Sprintf("%q", is.Constant), is.Constant)
	case Parameter:
		return name
	case OfStep:
		by := e.step(*is.By)
		for _, r := range by.Runs {
			if n := slices.Index(r.Gives, v); n >= 0 {
				_, name, _ = strings.Cut(by.Of.Name, " ")
				name = when(len(r.Gives) > 1, fmt.Sprintf("result %d of ", n+1), "") + name
			}
		}
		return fmt.Sprintf("[%s %s]", orElse(name, is.Of.Name), by.Of.Place)
	case Default:
		return "no value given"
	case Unknown:
		return fmt.Sprintf("?%d", is.Open)
	case Cast:
		return e.print(is.Args[0]) + when(is.Open != None, fmt.Sprintf(" as another type ?%d", is.Open), "")
	case Refer:
		if len(is.Args) == 0 {
			return "&" + name
		}
	}
	own := fmt.Sprintf("v%d", v)
	if e.said[v] {
		return own
	}
	e.said[v] = true
	var args []string
	for _, a := range is.Args {
		args = append(args, e.print(a))
	}
	out := string(is.Does) + "(" + strings.Join(args, ", ") + ")"
	switch sign := signs[is.Does]; {
	case is.Does == Refer:
		out = "&" + strings.Join(append([]string{name}, args...), " of ")
	case is.Does == Meet:
		out = "(" + strings.Join(args, " | ") + ")"
	case is.Does == Neither:
		out = "not " + args[0]
	case sign != "" && len(args) == 2:
		out = "(" + args[0] + " " + sign + " " + args[1] + ")"
	}
	return when(e.met[v] > 1, own+":", "") + out
}
