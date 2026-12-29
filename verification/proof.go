package verification

import (
	"fmt"
	"slices"
	"strings"
)

// Proof is what the verification of a row's places comes to: a result for each place that the map lists to verify.
type Proof struct {
	Number    string   `json:"number"`
	Statement string   `json:"statement"`
	Lists     []List   `json:"lists"` // the graph's own, whose places these are
	Counts    Results  `json:"counts"`
	Places    []Proved `json:"places"`
}

// Proved is one place with its result.
type Proved struct {
	Place     string   `json:"place"`
	Functions []string `json:"functions"`
	Questions int      `json:"questions"` // how many the engine was asked
	Work
	Result
}

// Work is what was looked at of the callers of a place's function, and of theirs; nothing where that did not matter.
type Work struct {
	Calls     int `json:"calls,omitempty"`     // the calls
	TestCalls int `json:"testCalls,omitempty"` // those from tests, which are no callers here
	Together  int `json:"together,omitempty"`  // the most functions in one model
}

// With is the work for two operations of one place.
func (w Work) With(o Work) Work {
	return Work{Calls: w.Calls + o.Calls, TestCalls: w.TestCalls + o.TestCalls, Together: max(w.Together, o.Together)}
}

// Results are the places by result. Safe, Broken and Gap together are all of them.
type Results struct {
	Places int `json:"places"`
	Safe   int `json:"safe"`
	// SafeBecause, of Safe, by a reason that is not that the engine finds no way to fail: a place that nothing comes to is
	// safe, and may be the sign of a mistake in the model.
	SafeBecause []Count `json:"safeBecause"`
	Broken      int     `json:"broken"`
	Gap         int     `json:"gap"`
	Lacks       []Lacks `json:"lacks"` // of Gap, but for what is only on the way there
	// OnWay are the places by what the way there lacks, and OnWayAlone those that lack nothing else.
	OnWay      []Count `json:"onWay"`
	OnWayAlone int     `json:"onWayAlone"`
	// WithSure, of Gap: what they would be if it were known which assignment gives a variable its value.
	WithSure []Count `json:"withSure"`
	// WithNoOutsideCaller, of Gap: those that would be Safe if no code outside the repository called their function, or one
	// that calls it.
	WithNoOutsideCaller int `json:"withNoOutsideCaller"`
	// NoCaller, of Safe: those that rest on nobody calling a function that leads to them. That too may be a sign of a mistake.
	NoCaller  int `json:"noCaller"`
	TestCalls int `json:"testCalls"` // the calls from tests that were left out, over all places
}

// Lacks is how many places lack something of a kind, and how many of them nothing else, whatever their way there lacks. A
// place may lack several.
type Lacks struct {
	Kind  Lack `json:"kind"`
	Count int  `json:"count"`
	Alone int  `json:"alone"`
}

// PlaceToVerify is a place with the graph's ids of the rows it is made of.
type PlaceToVerify struct {
	Place
	IDs []string
}

// ToVerify are the places of the row that have to be verified, in the map's order.
func (m *RowMap) ToVerify() []PlaceToVerify {
	var out []PlaceToVerify
	for i, p := range m.Places {
		if p.Status == ToVerify {
			out = append(out, PlaceToVerify{Place: p, IDs: m.ids[i]})
		}
	}
	return out
}

// Proof puts the results of the row's places to verify together, given in the order of ToVerify. A place without a
// result, or one too many, is an error. A Safe rests on the lists of its place being whole too, where the graph does not
// say that they are: it says so of every place the list has, and of none that it lacks.
func (m *RowMap) Proof(places []Proved) (*Proof, error) {
	of := m.ToVerify()
	if len(places) != len(of) || len(of) != m.Counts.ToVerify {
		return nil, fmt.Errorf("row %s: %d results for %d places to verify, of which the map counts %d", m.Number, len(places), len(of), m.Counts.ToVerify)
	}
	out := &Proof{Number: m.Number, Statement: m.Statement, Lists: m.Lists, Places: slices.Clone(places), Counts: Results{Places: len(places)}}
	c := &out.Counts
	for i := range out.Places {
		p := &out.Places[i]
		if p.Place != of[i].Place.Place {
			return nil, fmt.Errorf("row %s: a result for the place %s, where the map has %s", m.Number, p.Place, of[i].Place.Place)
		}
		c.TestCalls += p.TestCalls
		switch p.Status {
		case Safe:
			c.Safe++
			if p.NoCaller {
				c.NoCaller++
			}
			if p.Reason != "" {
				c.SafeBecause = counted(c.SafeBecause, p.Reason)
			}
			p.RestsOn = append(slices.Clone(p.RestsOn), m.notWhole(of[i].Place)...)
		case Broken:
			c.Broken++
		case Gap:
			c.Gap++
			c.lack(p.Missing)
			if p.WithSure != "" {
				c.WithSure = counted(c.WithSure, string(p.WithSure))
			}
			if p.WithNoOutsideCaller != "" {
				c.WithNoOutsideCaller++
			}
		default:
			return nil, fmt.Errorf("row %s: the place %s has the status %q, which is no result", m.Number, p.Place, p.Status)
		}
	}
	order := func(kind Lack) int { return slices.Index(lacks[:], kind) }
	slices.SortFunc(c.Lacks, func(a, b Lacks) int { return order(a.Kind) - order(b.Kind) })
	slices.SortFunc(c.OnWay, func(a, b Count) int { return order(Lack(a.Name)) - order(Lack(b.Name)) })
	return out, nil
}

// notWhole are the lists of the place that the graph does not call complete.
func (m *RowMap) notWhole(p Place) []Assumption {
	var out []Assumption
	for _, l := range m.Lists {
		if !l.Complete && slices.Contains(p.Lists, l.Name) {
			out = append(out, Assumption{Text: "the graph's list " + l.Name + " lacks nothing that matters here: it is " + completeness(l)})
		}
	}
	return out
}

func (c *Results) lack(missing []Missing) {
	var kinds, onWay []Lack
	for _, m := range missing {
		of := &kinds
		if m.OnWay {
			of = &onWay
		}
		if !slices.Contains(*of, m.Kind) {
			*of = append(*of, m.Kind)
		}
	}
	for _, kind := range onWay {
		c.OnWay = counted(c.OnWay, string(kind))
	}
	if len(kinds) == 0 {
		c.OnWayAlone++
	}
	for _, kind := range kinds {
		i := slices.IndexFunc(c.Lacks, func(l Lacks) bool { return l.Kind == kind })
		if i < 0 {
			i, c.Lacks = len(c.Lacks), append(c.Lacks, Lacks{Kind: kind})
		}
		c.Lacks[i].Count++
		if len(kinds) == 1 {
			c.Lacks[i].Alone++
		}
	}
}

// counted counts one more of the name.
func counted(counts []Count, name string) []Count {
	i := slices.IndexFunc(counts, func(c Count) bool { return c.Name == name })
	if i < 0 {
		i, counts = len(counts), append(counts, Count{Name: name})
	}
	counts[i].Count++
	return counts
}

// Text is the proof as a table of its results and a line for each place, with what a Gap lacks and why a Broken fails.
func (p *Proof) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s  %s\n", p.Number, p.Statement)
	c := p.Counts
	fmt.Fprintf(&b, "  Places to verify: %s\n", grouped(c.Places))
	if c.Places > 0 {
		fmt.Fprintf(&b, "  Safe: %s\n", grouped(c.Safe))
		for _, r := range c.SafeBecause {
			fmt.Fprintf(&b, "    because %s: %s\n", r.Name, grouped(r.Count))
		}
		if c.NoCaller > 0 {
			fmt.Fprintf(&b, "    resting on nobody calling a function that leads there: %s\n", grouped(c.NoCaller))
		}
		fmt.Fprintf(&b, "  Broken: %s\n  Gap: %s\n", grouped(c.Broken), grouped(c.Gap))
		for _, l := range c.Lacks {
			fmt.Fprintf(&b, "    lacks %s: %s, nothing else: %s\n", l.Kind, grouped(l.Count), grouped(l.Alone))
		}
		for _, w := range c.OnWay {
			fmt.Fprintf(&b, "    beside these, the way there lacks %s: %s\n", w.Name, grouped(w.Count))
		}
		if c.OnWayAlone > 0 {
			fmt.Fprintf(&b, "    only the way there lacks something: %s\n", grouped(c.OnWayAlone))
		}
		for _, s := range c.WithSure {
			fmt.Fprintf(&b, "    would be %s if it were published which assignment gives a variable its value: %s\n", s.Name, grouped(s.Count))
		}
		if c.WithNoOutsideCaller > 0 {
			fmt.Fprintf(&b, "    would be Safe if no code outside the repository calls it: %s\n", grouped(c.WithNoOutsideCaller))
		}
		if c.TestCalls > 0 {
			fmt.Fprintf(&b, "  Calls from tests, which are no callers here: %s\n", grouped(c.TestCalls))
		}
	}
	for _, l := range p.Lists {
		fmt.Fprintf(&b, "  List %s: %s rows, %s\n", l.Name, grouped(l.Total), completeness(l))
	}
	for _, at := range p.Places {
		at.text(&b)
	}
	return b.String()
}

// Text is the place as a line, and what its result rests on or lacks below it.
func (p Proved) Text() string {
	var b strings.Builder
	p.text(&b)
	return b.String()
}

func (p Proved) text(b *strings.Builder) {
	fmt.Fprintf(b, "%s  %s  %s", p.Place, p.Status, strings.Join(p.Functions, ", "))
	if p.Reason != "" {
		fmt.Fprintf(b, ": %s", p.Reason)
	}
	if len(p.Bits) > 0 {
		fmt.Fprintf(b, ", on a platform of %v bits", p.Bits)
	}
	if p.WithSure != "" {
		fmt.Fprintf(b, ", else %s", p.WithSure)
	}
	if p.WithNoOutsideCaller != "" {
		fmt.Fprintf(b, ", with no caller outside the repository %s", p.WithNoOutsideCaller)
	}
	b.WriteString("\n")
	for _, v := range p.Input {
		fmt.Fprintf(b, "    with %s = %s%s\n", v.Name, v.Is, in(v.Places))
	}
	for i, is := range p.If {
		if i > 0 {
			b.WriteString("    or\n")
		}
		for _, m := range is.All {
			fmt.Fprintf(b, "    if %s\n", m.says())
		}
		for _, v := range is.Input {
			fmt.Fprintf(b, "    with %s = %s%s\n", v.Name, v.Is, in(v.Places))
		}
		if len(is.Way) > 0 {
			fmt.Fprintf(b, "    way: %s\n", strings.Join(is.Way, " "))
		}
		through(b, is.Through)
	}
	switch {
	case p.Otherwise != "":
		fmt.Fprintf(b, "    otherwise %s\n", p.Otherwise)
	case p.Status == BrokenIf:
		b.WriteString("    otherwise: not looked at\n")
	}
	for _, is := range p.Granted {
		b.WriteString("    taken for granted, the code does not say it")
		if len(is.All) > 1 {
			b.WriteString(", one of these")
		}
		b.WriteString(":\n")
		for _, m := range is.All {
			fmt.Fprintf(b, "        %s\n", m.grants())
		}
	}
	for _, m := range p.Missing {
		with := ""
		if m.With != nil {
			with = fmt.Sprintf(", %s = %s", m.With.Name, m.With.Is)
		}
		lacks := "lacks"
		if m.OnWay {
			lacks = "the way there lacks"
		}
		if p.Status == NotFinished && m.ours() {
			lacks += ", for us to finish:"
		}
		fmt.Fprintf(b, "    %s %s%s%s\n", lacks, m.What, with, in(m.Places))
	}
	for _, a := range p.RestsOn {
		fmt.Fprintf(b, "    rests on: %s%s\n", a.Text, in(a.Places))
	}
	if len(p.Way) > 0 {
		fmt.Fprintf(b, "    way: %s\n", strings.Join(p.Way, " "))
	}
	through(b, p.Through)
}

func through(b *strings.Builder, steps []Step) {
	for _, s := range steps {
		who, does := "", ""
		if s.Actor > 0 {
			who = fmt.Sprintf("%d: ", s.Actor)
		}
		if s.Does != "" {
			does = ", " + s.Does
		}
		fmt.Fprintf(b, "    through %s%s at %s%s\n", who, s.Function, s.Place, does)
	}
}

// says is what is missing as the statement that is so where the place fails.
func (m Missing) says() string {
	is, question := strings.CutPrefix(m.What, "whether ")
	switch {
	case m.With == nil && m.Kind == LacksFailure:
		is = short(m.What) + " fails"
	case m.With == nil && question:
	case m.With == nil:
		is = "it is known: " + m.What
	case question && m.With.Is == "true" && !m.Held:
	case question && m.With.Is == "false" && !m.Held:
		is = "it is not so that " + is
	default:
		is = short(m.With.Name) + " gives " + m.With.Is
		if m.Held {
			is = short(m.With.Name) + " is " + m.With.Is
		}
	}
	if len(m.Among) > 1 {
		is += ", one of " + strings.Join(m.Among, ", ")
	}
	return is + in(m.Places)
}

// grants is what is missing as the statement that is taken for so where the place does not fail: the contrary of says.
func (m Missing) grants() string {
	is, question := strings.CutPrefix(m.What, "whether ")
	by := ""
	if m.With != nil {
		by = ": " + short(m.With.Name)
	}
	switch {
	case m.With == nil && m.Kind == LacksFailure:
		is = short(m.What) + " does not fail"
	case !question && m.With == nil:
		is = "it is not so: " + m.What
	case !question:
		is, by = short(m.With.Name)+" does not give "+m.With.Is, ""
		if m.Held {
			is = short(m.With.Name) + " is not " + m.With.Is
		}
	case m.With == nil || m.With.Is != "false" || m.Held:
		is = "it is not so that " + is
	}
	return is + by + in(m.Places)
}

// short is the name without what kind of operation it is of and without the folders of its package.
func short(name string) string {
	return name[strings.LastIndexFunc(name, func(r rune) bool { return r == ' ' || r == '/' })+1:]
}

// in are the places in brackets, nothing for none.
func in(places []string) string {
	if len(places) == 0 {
		return ""
	}
	return " (" + strings.Join(places, " ") + ")"
}
