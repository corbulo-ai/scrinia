package tlc

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/corbulo-ai/scrinia/verification/component"
)

// program prints the table that the module locks reads: Code and Case, as it says what they are. Everything in it is counted
// from 1, and 0 is the function that takes no lock.
func program(q *component.Question) string {
	var b strings.Builder
	b.WriteString("---- MODULE program ----\nEXTENDS Naturals, Sequences, TLC\nCode == <<")
	for i, f := range q.Functions {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString("\n<<")
		alone, names := aloneOf(f.Steps), namesOf(f.Steps)
		for j, s := range f.Steps {
			if j > 0 {
				b.WriteString(",")
			}
			b.WriteString("\n  " + stepOf(s, alone[j], names[j]))
		}
		b.WriteString(" >>")
	}
	b.WriteString(" >>\nCase == <<")
	for i, c := range q.Cases {
		if i > 0 {
			b.WriteString(",")
		}
		again, yields := c.AgainAt, c.YieldsAt
		if c.Again {
			again = q.Locks()
		}
		if c.Yields {
			yields = q.Locks()
		}
		fmt.Fprintf(&b, "\n  [known |-> %s, begins |-> %s, repeats |-> %s, shares |-> %s, again |-> %s, yields |-> %s, leaves |-> %s, doubts |-> %s, actors |-> %d, objects |-> %d, asks |-> %s, most |-> %d]",
			truth(c.Known), places(c.Begins), places(c.Repeats), truth(c.Shares), numbers(again), numbers(yields), truth(len(c.Places) > 0), truth(c.Doubts), c.Actors, c.Objects, asks(c), c.States)
	}
	b.WriteString(" >>\n====\n")
	return b.String()
}

func asks(c component.Case) string {
	var out []string
	for _, l := range c.Locks {
		out = append(out, fmt.Sprintf("<<0, %d>>", l))
	}
	for _, p := range c.Places {
		out = append(out, fmt.Sprintf("<<%d, %d>>", p.Function+1, p.Step+1))
	}
	return "{" + strings.Join(out, ", ") + "}"
}

// aloneOf says which steps nobody else need move beside: all but those that take a lock, and one of each round without such.
func aloneOf(steps []component.Step) []bool {
	out := make([]bool, len(steps))
	for i, s := range steps {
		out[i] = s.Do != component.Take
	}
	const open, done = 1, 2
	state := make([]int, len(steps))
	var visit func(i int)
	visit = func(i int) {
		state[i] = open
		for _, n := range slices.Concat(steps[i].To, steps[i].Fails, steps[i].Raise) {
			switch {
			case !out[n]:
			case state[n] == open:
				out[n] = false
			case state[n] == 0:
				visit(n)
			}
		}
		state[i] = done
	}
	for i := range steps {
		if state[i] == 0 && out[i] {
			visit(i)
		}
	}
	return out
}

// namesOf are the names that each step, or one that may come after it, uses.
func namesOf(steps []component.Step) [][]string {
	out := make([][]string, len(steps))
	for i, s := range steps {
		if len(s.Of) > 0 {
			out[i] = append(out[i], s.Of[0])
		}
		for _, r := range s.Runs {
			for _, g := range r.Given() {
				out[i] = append(out[i], g.Of[0])
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for i := len(steps) - 1; i >= 0; i-- {
			s := steps[i]
			for _, n := range slices.Concat(s.To, s.Fails, s.Else, s.Raise) {
				for _, name := range out[n] {
					if (s.Do != component.Compute || name != s.Name) && !slices.Contains(out[i], name) {
						out[i], changed = append(out[i], name), true
					}
				}
			}
		}
	}
	for _, names := range out {
		slices.Sort(names)
	}
	return out
}

func stepOf(s component.Step, alone bool, names []string) string {
	used := make([]string, 0, len(names))
	for _, n := range slices.Compact(names) {
		used = append(used, quoted(n))
	}
	out := fmt.Sprintf("[do |-> %s, to |-> %s, alone |-> %s, names |-> {%s}", quoted(string(s.Do)), places(slices.Concat(s.To, s.Fails)), truth(alone), strings.Join(used, ", "))
	switch s.Do {
	case component.Take:
		out += fmt.Sprintf(", lock |-> %d, of |-> %s, read |-> %s, tries |-> %s, else |-> %s", s.Lock, name(s.Of), truth(s.Read), truth(s.Tries), places(s.Else))
	case component.Give:
		out += fmt.Sprintf(", lock |-> %d, of |-> %s, sure |-> %s", s.Lock, name(s.Of), truth(s.Sure))
	case component.Call:
		out += ", runs |-> " + runs(s.Runs) + ", raise |-> " + places(s.Raise)
	case component.Start:
		out += ", runs |-> " + runs(s.Runs)
	case component.Compute:
		out += ", name |-> " + quoted(s.Name)
	case component.End:
		out += ", raises |-> " + truth(s.Raises)
	}
	return out + "]"
}

func runs(of []component.Run) string {
	out := make([]string, len(of))
	for i, r := range of {
		// Each run gives something, so that TLC compares only functions whose domains are sets of texts.
		gives := []string{`"-" :> <<"one">>`}
		for _, g := range r.Given() {
			gives = append(gives, quoted(g.Name)+" :> "+name(g.Of))
		}
		out[i] = fmt.Sprintf("[f |-> %d, gives |-> %s]", r.Function+1, strings.Join(gives, " @@ "))
	}
	return "{" + strings.Join(out, ", ") + "}"
}

func places(of []int) string {
	from1 := make([]int, len(of))
	for i, n := range of {
		from1[i] = n + 1
	}
	return numbers(from1)
}

func numbers(of []int) string {
	out := make([]string, len(of))
	for i, n := range of {
		out[i] = strconv.Itoa(n)
	}
	return "{" + strings.Join(out, ", ") + "}"
}

func name(of component.Name) string {
	out := make([]string, len(of))
	for i, s := range of {
		out[i] = quoted(s)
	}
	return "<<" + strings.Join(out, ", ") + ">>"
}

func truth(b bool) string { return strings.ToUpper(strconv.FormatBool(b)) }

// quoted is s as a text of TLA+: what it has no sign for is written by its number, so that two texts stay two.
func quoted(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		if r >= utf8.RuneSelf || !unicode.IsPrint(r) || r == '"' || r == '\\' || r == '%' {
			fmt.Fprintf(&b, "%%%x;", r)
		} else {
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
