package verification

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// FirstPlace is one of the places to begin with: a candidate of a kind, and the rules that are asked of it.
type FirstPlace struct {
	Kind  string      `json:"kind"`
	Title string      `json:"title"`
	Name  string      `json:"name"`
	Place string      `json:"place"`
	Why   string      `json:"why"`
	Rules []RuleAsked `json:"rules"`
	Next  string      `json:"next"` // the command that shows the place with what the graph knows of it
}

// RuleAsked is a rule by its number, as "regulus rule" takes it.
type RuleAsked struct {
	Number int    `json:"number"`
	Text   string `json:"text"`
}

const (
	firstPlaces = 10 // that the map begins with
	mostOfAKind = 3  // of these: ten of one kind would hide the others
	rulesShown  = 3  // of each, in the text
)

// standsOut is whether a place belongs among the first: somebody comes in from outside, or it is not known who, and then
// something falls that lasts. A list of fewer than ten is better than one filled up.
func (f *First) standsOut() bool { return f.way >= outside || (f.way > 1 && f.fall > 1) }

// firstPlaces are the candidates of all kinds with the most points. Of two that are equal the one that stands higher in
// its own kind comes first. A function is shown once, though several kinds have it, and what is left of the code last.
func (s *kindSet) firstPlaces(read []*KindRead) []*FirstPlace {
	if s.reach == nil {
		return nil
	}
	type at struct {
		of     *KindRead
		c      *Candidate
		number int
	}
	var all []at
	for _, r := range read {
		if len(r.Candidates) == 0 || r.Candidates[0].First == nil {
			continue
		}
		for i, c := range r.mostFirst() {
			if c.Behind == "" && c.First.standsOut() && c.Place != "" {
				all = append(all, at{r, c, i})
			}
		}
	}
	last := func(r *KindRead) int {
		if r.rest {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(all, func(a, b at) int {
		return cmp.Or(b.c.First.Points-a.c.First.Points, last(a.of)-last(b.of), a.number-b.number)
	})
	var out []*FirstPlace
	shown, ofKind := map[string]bool{}, map[string]int{}
	for _, a := range all {
		function := shortName(cmp.Or(a.c.First.At, a.c.Place)) // of two copies of one file the first
		if len(out) == firstPlaces || shown[function] || ofKind[a.of.Name] == mostOfAKind {
			continue
		}
		shown[function] = true
		ofKind[a.of.Name]++
		p := &FirstPlace{Kind: a.of.Name, Title: a.of.Title, Name: a.c.Name, Place: a.c.Place, Why: a.c.First.Why,
			Next: fmt.Sprintf("regulus map %s %s", a.of.Name, a.c.Place)}
		for _, asked := range a.of.Asked {
			p.Rules = append(p.Rules, RuleAsked{Number: slices.Index(s.sentences, asked) + 1, Text: asked})
		}
		out = append(out, p)
	}
	return out
}

// firstPage writes the places to begin with, of the whole map.
func (m *KindMap) firstPage(b *strings.Builder) {
	if len(m.First) == 0 {
		return
	}
	b.WriteString("Read these first. They stand here for who can reach them, what falls with them and how little stands between, not because\n" +
		"something is known to be wrong. Each kind has an order of its own.\n")
	for i, p := range m.First {
		fmt.Fprintf(b, "\n%d. %s  %s\n   %s\n   why: %s\n", i+1, cmp.Or(p.Name, "(no name known)"), p.Place, p.Title, p.Why)
		for _, r := range p.Rules[:min(rulesShown, len(p.Rules))] {
			fmt.Fprintf(b, "   ask: %s (rule %d)\n", r.Text, r.Number)
		}
		if more := len(p.Rules) - rulesShown; more > 0 {
			var numbers []string
			for _, r := range p.Rules[rulesShown:] {
				numbers = append(numbers, fmt.Sprint(r.Number))
			}
			fmt.Fprintf(b, "   and: %s\n", strings.Replace("rules "+strings.Join(numbers, ", "), "rules", map[bool]string{true: "rule", false: "rules"}[more == 1], 1))
		}
		fmt.Fprintf(b, "   next: %s\n", p.Next)
	}
}
