package fixture

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Assertion is one answer line of a fixture: <subject> <relation> <object>, written from reading the source.
//
//	<subject> <relation> <object>          the fact holds (subset semantics: facts not mentioned are not checked)
//	no <subject> <relation> <object>       the fact does not hold
//	only <subject> <relation>: <o1>, <o2>  the subject's objects of the relation are exactly these
//	defect <assertion>                     a known wrong answer: fails while the index answers it right
//	defect [<owner>] <assertion>           the same, naming the piece of work that owns its fix
//
// A subject is an anchor (Anchors), a two-word subject whose first word the caller declares (param x, node n),
// or nothing for a fact of the whole body (cyclomatic 3).
type Assertion struct {
	Text     string   // the line as written
	Defect   bool     // a known defect
	Owner    string   // the piece of work owning a defect's fix, when named
	Neg      bool     // no …
	Only     bool     // only …: the exact set
	Subject  string   // anchor or two-word subject; empty for a body fact
	Relation string   // the relation
	Object   string   // the object, white space normalised; empty for Only
	Objects  []string // Only: the exact set
}

var leadingAnchor = regexp.MustCompile("^L\\d+ `[^`]*`(#\\d+)?")

// Parse reads one assertion line. subjects are the words that start a two-word subject.
func Parse(line string, subjects map[string]bool) (Assertion, error) {
	a := Assertion{Text: line}
	rest := strings.TrimSpace(line)
	for {
		switch {
		case strings.HasPrefix(rest, "defect "):
			a.Defect, rest = true, strings.TrimSpace(rest[len("defect "):])
			if owner, after, ok := strings.Cut(rest, "] "); ok && strings.HasPrefix(owner, "[") {
				a.Owner, rest = owner[1:], strings.TrimSpace(after)
			}
			continue
		case strings.HasPrefix(rest, "no "):
			a.Neg, rest = true, strings.TrimSpace(rest[len("no "):])
			continue
		case strings.HasPrefix(rest, "only "):
			a.Only, rest = true, strings.TrimSpace(rest[len("only "):])
			continue
		}
		break
	}
	if m := leadingAnchor.FindString(rest); m != "" {
		a.Subject, rest = m, strings.TrimSpace(rest[len(m):])
	} else if w := strings.Fields(rest); len(w) >= 3 && subjects[w[0]] {
		a.Subject = w[0] + " " + w[1]
		rest = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(strings.TrimPrefix(rest, w[0])), w[1]))
	}
	rel, obj, _ := strings.Cut(rest, " ")
	if rel == "" {
		return a, fmt.Errorf("assertion %q has no relation", line)
	}
	a.Relation = rel
	if a.Only {
		r, ok := strings.CutSuffix(rel, ":")
		if !ok {
			return a, fmt.Errorf("assertion %q: only <subject> <relation>: <objects>", line)
		}
		a.Relation = r
		for _, o := range splitTop(obj) {
			a.Objects = append(a.Objects, normal(o))
		}
		if a.Neg {
			return a, fmt.Errorf("assertion %q: \"no only\" is not a form", line)
		}
		return a, nil
	}
	a.Object = normal(obj)
	return a, nil
}

func normal(s string) string { return strings.Join(strings.Fields(s), " ") }

// splitTop splits at commas outside parentheses and anchors' backticks.
func splitTop(s string) []string {
	var out []string
	depth, tick, from := 0, false, 0
	for i, c := range s {
		switch {
		case c == '`':
			tick = !tick
		case tick:
		case c == '(' || c == '[':
			depth++
		case c == ')' || c == ']':
			depth--
		case c == ',' && depth == 0:
			out = append(out, s[from:i])
			from = i + 1
		}
	}
	if strings.TrimSpace(s[from:]) != "" || len(out) > 0 {
		out = append(out, s[from:])
	}
	return out
}

// Facts are the facts a stored answer holds, in assertion form: (subject, relation, object). Each fact names
// the item that gives it (who): when two items with one subject give facts of one relation, an assertion on that
// subject and relation is ambiguous and fails, so the author refines the anchor.
type Facts struct {
	set  map[[3]string]bool
	objs map[[2]string]map[string]bool
	who  map[[2]string]map[any]bool
}

// NewFacts returns an empty fact set.
func NewFacts() *Facts {
	return &Facts{set: map[[3]string]bool{}, objs: map[[2]string]map[string]bool{}, who: map[[2]string]map[any]bool{}}
}

// Add records one fact given by item who (any comparable identity: an op, a block).
func (f *Facts) Add(subject, relation, object string, who any) {
	object = normal(object)
	k := [2]string{subject, relation}
	f.set[[3]string{subject, relation, object}] = true
	if f.objs[k] == nil {
		f.objs[k], f.who[k] = map[string]bool{}, map[any]bool{}
	}
	f.objs[k][object] = true
	f.who[k][who] = true
}

// Objects are the recorded objects of (subject, relation), sorted.
func (f *Facts) Objects(subject, relation string) []string {
	var out []string
	for o := range f.objs[[2]string{subject, relation}] {
		out = append(out, o)
	}
	sort.Strings(out)
	return out
}

func (f *Facts) holds(a Assertion) bool {
	if !a.Only {
		return f.set[[3]string{a.Subject, a.Relation, a.Object}]
	}
	got := f.Objects(a.Subject, a.Relation)
	want := append([]string(nil), a.Objects...)
	sort.Strings(want)
	return strings.Join(got, "\x00") == strings.Join(want, "\x00")
}

// Check checks every assertion line of one body against its facts and returns one message per failure: an
// anchor that names no item, an ambiguous anchor, an assertion that does not hold, or a defect line that now
// holds. Empty lines are skipped. An anchor is known when one of anchors names it (a closure's answer may name
// its parent's values).
func Check(lines []string, subjects map[string]bool, f *Facts, anchors ...*Anchors) []string {
	var out []string
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		a, err := Parse(l, subjects)
		if err != nil {
			out = append(out, err.Error())
			continue
		}
		if bad := unknown(l, anchors); len(bad) > 0 {
			out = append(out, fmt.Sprintf("%q: anchor %s names nothing", l, strings.Join(bad, ", ")))
			continue
		}
		if n := len(f.who[[2]string{a.Subject, a.Relation}]); n > 1 {
			out = append(out, fmt.Sprintf("%q: ambiguous anchor: %d items give %s facts", l, n, a.Relation))
			continue
		}
		holds := f.holds(a)
		if a.Neg {
			holds = !holds
		}
		switch {
		case a.Defect && holds:
			out = append(out, fmt.Sprintf("stale defect: %q: answered right now; delete its \"defect\"", l))
		case !a.Defect && !holds:
			out = append(out, fmt.Sprintf("%q does not hold; the index has %s %s: [%s]", l, a.Subject, a.Relation,
				strings.Join(f.Objects(a.Subject, a.Relation), "; ")))
		}
	}
	return out
}

func unknown(line string, anchors []*Anchors) []string {
	var out []string
	for _, m := range anchorPattern.FindAllString(line, -1) {
		known := false
		for _, a := range anchors {
			known = known || len(a.byKey[m]) > 0
		}
		if !known {
			out = append(out, m)
		}
	}
	return out
}

// Block is the assertion lines of one body inside an answer section: the lines after "== <name>".
type Block struct {
	Name  string
	Lines []string
}

// Blocks splits an answer section into its bodies' blocks. Lines before the first "== " header belong to a block
// with an empty name.
func Blocks(section string) []Block {
	var out []Block
	for _, l := range strings.Split(section, "\n") {
		if name, ok := strings.CutPrefix(l, "== "); ok {
			out = append(out, Block{Name: strings.TrimSpace(name)})
			continue
		}
		if strings.TrimSpace(l) == "" {
			continue
		}
		if len(out) == 0 {
			out = append(out, Block{})
		}
		out[len(out)-1].Lines = append(out[len(out)-1].Lines, l)
	}
	return out
}
