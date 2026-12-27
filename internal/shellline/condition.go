package shellline

import (
	"strconv"
	"strings"
)

// Truth is what is known of a condition.
type Truth uint8

// What a condition is.
const (
	Undecided Truth = iota // something in it is not known
	False
	True
)

// Known is a value of a condition. Text is it, or, with Named, only a name for it: two values of one name are equal, of two names
// different, none is the empty text, and one against another text is not decided. Of Bool, Text is true or false.
type Known struct {
	Text        string
	Named, Bool bool
}

// Decide is whether the condition expr of a workflow holds, by the values of gives for the names it reads, written with dots
// (github.event_name). A term of which nothing is known leaves undecided only what depends on it.
func Decide(expr string, of func(name string) (Known, bool)) Truth {
	if e, _, closed := NextExpression(expr); closed && strings.TrimSpace(expr[:e.From]+expr[e.To:]) == "" {
		expr = e.Text
	}
	d := &decider{rest: expr, of: of}
	v := d.or()
	d.skip()
	if d.rest != "" || d.failed {
		return Undecided
	}
	return v.truth
}

// decided is the value of a part of a condition: the value where it is known, and whether it counts as true.
type decided struct {
	Known
	known bool
	truth Truth
}

type decider struct {
	rest   string
	of     func(string) (Known, bool)
	failed bool
}

func (d *decider) skip() { d.rest = strings.TrimLeft(d.rest, " \t\r\n") }

func (d *decider) takes(op string) bool {
	d.skip()
	rest, is := strings.CutPrefix(d.rest, op)
	if is {
		d.rest = rest
	}
	return is
}

func truthOf(t Truth) decided { return decided{truth: t} }

func (d *decider) or() decided {
	v := d.and()
	for d.takes("||") {
		w := d.and()
		switch {
		case v.truth == True:
		case v.truth == False:
			v = w
		case w.truth == True:
			v = truthOf(True)
		default:
			v = truthOf(Undecided)
		}
	}
	return v
}

func (d *decider) and() decided {
	v := d.compared()
	for d.takes("&&") {
		w := d.compared()
		switch {
		case v.truth == False:
		case v.truth == True:
			v = w
		case w.truth == False:
			v = truthOf(False)
		default:
			v = truthOf(Undecided)
		}
	}
	return v
}

func (d *decider) compared() decided {
	v := d.one()
	for {
		equal := d.takes("==")
		if !equal && !d.takes("!=") {
			for _, op := range []string{"<=", ">=", "<", ">"} {
				if d.takes(op) {
					d.one()
					return truthOf(Undecided)
				}
			}
			return v
		}
		w := d.one()
		empty := v.known && w.known && !v.Bool && !w.Bool && v.Named != w.Named && (v.Text == "" || w.Text == "")
		if !empty && (!v.known || !w.known || v.Named != w.Named || v.Bool != w.Bool) {
			v = truthOf(Undecided)
			continue
		}
		if !v.Named && !strings.EqualFold(v.Text, w.Text) && sameNumber(v.Text, w.Text) {
			v = truthOf(Undecided) // equal if one of them is a number and not a text: 3.1 is '3.10'
			continue
		}
		t := False
		if strings.EqualFold(v.Text, w.Text) == equal {
			t = True
		}
		v = truthOf(t)
	}
}

// sameNumber reports that a and b are two ways to write one number.
func sameNumber(a, b string) bool {
	n, err := strconv.ParseFloat(a, 64)
	m, other := strconv.ParseFloat(b, 64)
	return err == nil && other == nil && n == m
}

// one is a value: a negated or a bracketed one, a text, or what a name or a call gives.
func (d *decider) one() decided {
	d.skip()
	switch {
	case d.rest == "":
		d.failed = true
		return decided{}
	case d.takes("!"):
		switch d.one().truth {
		case True:
			return truthOf(False)
		case False:
			return truthOf(True)
		case Undecided:
		}
		return decided{}
	case d.takes("("):
		v := d.or()
		if !d.takes(")") {
			d.failed = true
		}
		return v
	case d.takes("'"):
		var text strings.Builder
		for {
			part, after, closed := strings.Cut(d.rest, "'")
			if !closed {
				d.failed = true
				return decided{}
			}
			text.WriteString(part)
			d.rest = after
			if !strings.HasPrefix(after, "'") {
				return stated(Known{Text: text.String()})
			}
			text.WriteByte('\'')
			d.rest = after[1:]
		}
	}
	n := len(d.rest) - len(strings.TrimLeft(d.rest, nameFirst+digits+".-*"))
	if n == 0 {
		d.failed = true
		return decided{}
	}
	name := d.rest[:n]
	d.rest = d.rest[n:]
	switch {
	case strings.HasPrefix(d.rest, "("), strings.HasPrefix(d.rest, "["):
		d.brackets()
		return decided{}
	case name == "true" || name == "false":
		return stated(Known{Text: name, Bool: true})
	}
	if v, is := d.of(name); is {
		return stated(v)
	}
	return decided{}
}

// brackets passes over what stands in the brackets that open here, and the names after them.
func (d *decider) brackets() {
	depth, quoted := 0, false
	for i := range len(d.rest) {
		switch c := d.rest[i]; {
		case c == '\'':
			quoted = !quoted
		case quoted:
		case c == '(' || c == '[':
			depth++
		case c == ')' || c == ']':
			depth--
			if depth == 0 && (i+1 == len(d.rest) || !strings.ContainsRune("[.", rune(d.rest[i+1]))) {
				d.rest = d.rest[i+1:]
				return
			}
		}
	}
	d.failed = true
}

// stated is a value that is known: it counts as true unless it is the empty text.
func stated(v Known) decided {
	t := True
	if !v.Named && v.Text == "" || v.Bool && v.Text == "false" {
		t = False
	}
	return decided{v, true, t}
}

// AsksStatus reports that the condition expr of a job or a step asks how what went before it ended, by one of the functions names: it is
// then not held back because that was skipped or failed.
func AsksStatus(expr string, names []string) bool {
	found, _ := ExpressionNames(expr)
	for _, n := range found {
		for _, f := range names {
			if n.Name == "" && strings.EqualFold(n.Context, f) && strings.HasPrefix(strings.TrimSpace(expr[n.To:]), "(") {
				return true
			}
		}
	}
	return false
}
