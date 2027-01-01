package verification

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
)

// searchHere is how the map says that it has nothing: the graph's silence is never that there is none.
const searchHere = "not found by the graph; search here"

// Text is the map as lines: the places to begin with, then of each kind what is asked, its candidates with their places,
// and where to search beside them. ReadKinds writes the same parts in the order in which they are ready.
func (m *KindMap) Text() string {
	var b strings.Builder
	if m.firstPage(&b); b.Len() > 0 {
		b.WriteString("\nEverything, by kind:\n\n")
	}
	b.WriteString(m.head())
	if m.whole {
		m.byLanguage(&b)
		m.notFinished(&b)
	}
	for _, g := range m.Groups {
		for _, k := range g.Kinds {
			b.WriteString(m.ofKind(g.Name, k))
		}
	}
	m.searched(&b)
	return b.String()
}

func (m *KindMap) languageNames() []string {
	names := make([]string, len(m.Languages))
	for i, l := range m.Languages {
		names[i] = l.Name
	}
	return names
}

// head is what stands before the first kind.
func (m *KindMap) head() string {
	var b strings.Builder
	if names := m.languageNames(); len(names) > 0 { // else it is one candidate alone
		fmt.Fprintf(&b, "Languages the graph reads here: %s. Code in any other language is not in this map: search it whole.\n", strings.Join(names, ", "))
	}
	if !m.whole {
		b.WriteString("One kind alone: the whole map says at which candidate each function is shown.\n")
	}
	if m.NobodyKnown {
		b.WriteString("The graph finds no request, message, peer or block that comes in here, so the order cannot tell what outsiders reach: look for it yourself.\n")
	}
	if len(m.OrderNotFinished) > 0 {
		fmt.Fprintf(&b, "Who reaches what was not finished in time (%s): each kind stands in its own order, and nothing says what to read first.\n"+
			"With more time: -kind-time 20m\n", strings.Join(m.OrderNotFinished, ", "))
	}
	return b.String()
}

func (m *KindMap) ofKind(group string, k *KindRead) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n%s, %s: %s\n", group, k.Name, k.Title)
	names := m.languageNames()
	if len(k.Languages) > 0 && len(names) > 0 && !slices.ContainsFunc(k.Languages, func(l string) bool { return slices.Contains(names, l) }) {
		fmt.Fprintf(&b, "  No code in %s here.\n", strings.Join(k.Languages, " or "))
		return b.String()
	}
	k.searchFirst(&b, m.Languages)
	k.text(&b)
	return b.String()
}

// atEnd says, before the first kind is ready, where the places to begin with will be.
const atEnd = "The places to read first are at the end, when every kind is read.\n"

// tail is what is known when every kind is read. The places to begin with are last: who ran it has them on the screen.
func (m *KindMap) tail() string {
	var b strings.Builder
	m.searched(&b)
	m.byLanguage(&b)
	m.notFinished(&b)
	b.WriteString("\n")
	m.firstPage(&b)
	return b.String()
}

func (m *KindMap) searched(b *strings.Builder) {
	if len(m.Searched) > 0 {
		b.WriteString("\nAsked of the whole program. The graph finds no places for these: search it.\n")
	}
	for _, s := range m.Searched {
		fmt.Fprintf(b, "  %s\n    %s\n", s.Asked, s.Search)
	}
}

// notFinished names the kinds that lack a list, and what to type for each alone.
func (m *KindMap) notFinished(b *strings.Builder) {
	begun := false
	for _, g := range m.Groups {
		for _, k := range g.Kinds {
			if len(k.NotFinished) == 0 {
				continue
			}
			if !begun {
				fmt.Fprintf(b, "\nNot finished within %s. Each alone, with more time:\n", k.limit)
				begun = true
			}
			fmt.Fprintf(b, "  %s\n", k.alone())
		}
	}
}

func (k *KindRead) alone() string { return "regulus -kind-time 20m map " + k.Name }

// byLanguage says what is to be searched in which language, since the map has nothing of it there.
func (m *KindMap) byLanguage(b *strings.Builder) {
	b.WriteString("\nWhat the map does not have, by language. Search for it there:\n")
	for _, l := range m.Languages {
		fmt.Fprintf(b, "  %s, %s functions\n", l.Name, grouped(l.Functions))
		if len(l.NotLookedFor) > 0 {
			fmt.Fprintf(b, "    the graph does not look for all of: %s\n", strings.Join(l.NotLookedFor, ", "))
		}
		if len(l.NotFound) > 0 {
			fmt.Fprintf(b, "    the graph finds nothing of: %s\n", strings.Join(l.NotFound, ", "))
		}
	}
	var unasked []string
	for _, g := range m.Groups {
		for _, k := range g.Kinds {
			if len(k.Lists) == 0 {
				unasked = append(unasked, k.Name)
			}
		}
	}
	if len(unasked) > 0 {
		fmt.Fprintf(b, "  In every language: %s\n", strings.Join(unasked, ", "))
	}
}

// searchFirst says, before the candidates, in which languages the candidates are not all, or none: who reads those of one
// language is not to take them for the program's.
func (k *KindRead) searchFirst(b *strings.Builder, languages []LanguageRead) {
	if len(k.Lists) == 0 {
		return // there is no candidate that could mislead
	}
	for _, l := range languages {
		what := strings.Join(k.notLooked(l.Name), ", ")
		switch {
		case what != "" && k.found[l.Name]:
			fmt.Fprintf(b, "  %s: the graph does not look for all of this (not for %s). Search here too.\n", l.Name, what)
		case what != "":
			fmt.Fprintf(b, "  %s: the graph does not look for this (%s). Search here.\n", l.Name, what)
		case slices.Contains(k.NotFound, l.Name):
			fmt.Fprintf(b, "  %s: %s.\n", l.Name, searchHere)
		}
	}
}

func (k *KindRead) text(b *strings.Builder) {
	b.WriteString("  Asked of each:\n")
	for _, s := range k.Asked {
		fmt.Fprintf(b, "    %s\n", s)
	}
	if len(k.NotFinished) > 0 {
		fmt.Fprintf(b, "  Not finished within %s, and nothing of it is here: %s. Alone, with more time: %s\n", k.limit, strings.Join(k.NotFinished, ", "), k.alone())
	}
	k.candidates(b)
	if len(k.Candidates) == 0 && len(k.NotFinished) == 0 {
		fmt.Fprintf(b, "  Candidates: %s.\n", searchHere)
	}
	for i, l := range k.Lists {
		if !l.Complete && !slices.ContainsFunc(k.Lists[:i], func(o List) bool { return !o.Complete }) {
			b.WriteString("  The graph says that candidates may be missing: search here too.\n")
		}
	}
	for _, c := range k.LeftOut {
		fmt.Fprintf(b, "  Left out, %s: %s\n", c.Name, grouped(c.Count))
	}
	b.WriteString("  What to look for:\n")
	for _, s := range k.Search {
		fmt.Fprintf(b, "    %s\n", s)
	}
}

// candidates writes the front of the kind, and how many are behind it for which reason. Those that were asked for by name,
// place or reason are written whole.
func (k *KindRead) candidates(b *strings.Builder) {
	here := k.Candidates
	if k.rest {
		here = slices.DeleteFunc(slices.Clone(here), func(c *Candidate) bool {
			return slices.ContainsFunc(c.Functions, func(f FunctionAt) bool { return f.ShownAt != "" })
		})
	}
	if n := len(k.Candidates) - len(here); n > 0 {
		fmt.Fprintf(b, "  The same is asked of the %s functions that are shown at a candidate above.\n", grouped(n))
	}
	front := slices.IndexFunc(here, func(c *Candidate) bool { return c.Behind != "" })
	if front < 0 || k.of != "" {
		front = len(here)
	}
	shown, behind := here[:front], here[front:]
	mostly := unknownOfMost(shown)
	for _, text := range mostly {
		fmt.Fprintf(b, "  Not known of most: %s.\n", text)
	}
	if len(shown) > 0 {
		b.WriteString("  Candidates")
		if k.byReach {
			b.WriteString(", first those that outsiders or every block come to, with little between, and with the most to fall")
			if k.Order != "" {
				b.WriteString("; of two that are equal, " + k.Order)
			}
		} else if k.Order != "" {
			b.WriteString(", " + k.Order)
		}
		b.WriteString(":\n")
	}
	for _, c := range shown {
		c.text(b, mostly)
	}
	for len(behind) > 0 {
		reason, n := behind[0].Behind, 0
		for n < len(behind) && behind[n].Behind == reason {
			n++
		}
		fmt.Fprintf(b, "  Behind these, %s: %s. To list them: map %s %q\n", reason, grouped(n), k.Name, reason)
		behind = behind[n:]
	}
}

// unknownOfMost is what the graph does not know of more than half of the candidates, where they are several: said once.
func unknownOfMost(candidates []*Candidate) []string {
	of := map[string]int{}
	for _, c := range candidates {
		for _, text := range c.Unknown {
			of[text]++
		}
	}
	var out []string
	for _, text := range slices.Sorted(maps.Keys(of)) {
		if n := of[text]; n > 1 && 2*n > len(candidates) {
			out = append(out, text)
		}
	}
	return out
}

// text writes the candidate; what is not known of it is without what is said of most.
func (c *Candidate) text(b *strings.Builder, mostly []string) {
	fmt.Fprintf(b, "    %s  %s\n", cmp.Or(c.Name, "(no name known)"), cmp.Or(c.Place, "(no place known)"))
	if c.First != nil {
		fmt.Fprintf(b, "      why here: %s\n", c.First.Why)
	}
	if len(c.At) > 0 {
		fmt.Fprintf(b, "      at %s\n", strings.Join(c.At, ", "))
	}
	if c.Behind != "" {
		fmt.Fprintf(b, "      behind the others: %s\n", c.Behind)
	}
	if unknown := without(slices.Clone(c.Unknown), mostly); len(unknown) > 0 {
		fmt.Fprintf(b, "      not known: %s\n", strings.Join(unknown, "; "))
	}
	switch c.Reached {
	case ReachedNo:
		b.WriteString("      nothing reaches it\n")
	case ReachedByTests:
		b.WriteString("      only tests reach it\n")
	case ReachedUnknown:
		b.WriteString("      not known whether anything reaches it\n")
	case ReachedYes:
	}
	for _, f := range c.Functions {
		if f.Name == c.Name && f.ShownAt == "" {
			continue // the candidate itself
		}
		fmt.Fprintf(b, "      in %s  %s", f.Name, f.Place)
		if f.ShownAt != "" {
			fmt.Fprintf(b, "  (shown at %s)", f.ShownAt)
		}
		b.WriteString("\n")
	}
	if c.Handed != nil {
		b.WriteString("      Handed over:\n")
		writeAnswer(b, 4, c.Handed)
	}
}

// writeAnswer writes an answer of the graph: the plain members of an object on one line, name and place first, what has
// members of its own below it. An empty list is left out: the graph's lists say with complete whether there may be more.
func writeAnswer(b *strings.Builder, depth int, v any) {
	object, ok := v.(map[string]any)
	if !ok {
		fmt.Fprintf(b, "%s%s\n", strings.Repeat("  ", depth), plain(v))
		return
	}
	names := slices.SortedFunc(maps.Keys(object), func(a, b string) int { return cmp.Or(early(a)-early(b), strings.Compare(a, b)) })
	var line, below []string
	for _, name := range names {
		switch v := object[name].(type) {
		case map[string]any:
			below = append(below, name)
		case []any:
			if slices.ContainsFunc(v, func(e any) bool { _, is := e.(map[string]any); return is }) {
				below = append(below, name)
			} else if len(v) > 0 {
				line = append(line, name+": "+plain(v))
			}
		default:
			line = append(line, name+": "+plain(v))
		}
	}
	if len(line) > 0 {
		fmt.Fprintf(b, "%s%s\n", strings.Repeat("  ", depth), strings.Join(line, ", "))
		depth++
	}
	for _, name := range below {
		if name != listRows {
			fmt.Fprintf(b, "%s%s:\n", strings.Repeat("  ", depth), name)
		}
		members, isList := object[name].([]any)
		if !isList {
			members = []any{object[name]}
		}
		for _, e := range members {
			writeAnswer(b, depth+1, e)
		}
	}
}

// early orders the members of an object: what it is called and where it is come before the others.
func early(name string) int {
	of := reflect.TypeFor[placed]()
	for i := range of.NumField() {
		if of.Field(i).Tag.Get("json") == name {
			return i
		}
	}
	return of.NumField()
}

// plain is a value without members: a text as it is, a list between brackets, what the graph does not know as null.
func plain(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case []any:
		out := make([]string, len(v))
		for i, e := range v {
			out[i] = plain(e)
		}
		return "[" + strings.Join(out, ", ") + "]"
	}
	text, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v) // it came out of JSON
	}
	return string(text)
}
