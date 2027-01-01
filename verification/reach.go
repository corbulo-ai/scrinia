package verification

import (
	"cmp"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/corbulo-ai/scrinia/internal/capacity"
)

// First is why a candidate stands where it does: who reaches it, how little stands between, and what falls with it. It
// says what to read first and nothing of whether the code is right.
type First struct {
	Points int     `json:"points"`          // the sum that the order is made of
	Who    string  `json:"who,omitempty"`   // who reaches it, "" where nothing known does
	From   string  `json:"from,omitempty"`  // the function they come in by, or its place where it has no name
	At     string  `json:"at,omitempty"`    // which of the candidate's functions this is said of
	Calls  int     `json:"calls"`           // between From and At
	Tests  int     `json:"tests"`           // that stand above these calls in their functions
	Falls  []Falls `json:"falls,omitempty"` // the strongest first
	Ways   int     `json:"ways,omitempty"`  // through At, where they gave a point
	Why    string  `json:"why"`             // all of it in words

	way, fall int // the points of who comes in, and of the strongest that falls
	ways      int // through At
}

// Falls is one thing that falls with a place.
type Falls struct {
	What  string `json:"what"`
	By    string `json:"by,omitempty"` // the call or the field that it is known by
	Calls int    `json:"calls"`        // how many further it is
}

// The points of what stands between, and how far what falls is looked for. Further away than near everything reaches
// everything, and it says nothing of the place.
const (
	pointsNext   = 2 // the entry is the place itself, or calls it
	pointsNear   = 1 // it is at most near calls away
	pointsWays   = 1 // the function is of the tenth with the most ways through it, where that is asked for
	pointsUntest = 1 // at most fewTests tests stand between
	fewTests     = 1
	near         = 3
	outside      = 3 // of a way in, or more: it is one from outside, or one that every block takes
	mostBeside   = 2 // points at most for what falls beside the strongest
)

// reachFile says who may come in and what may fall, with their points: the code names neither.
const reachFile = "reach.json"

//go:embed reach.graphql
var reachDocument string

// reachRules are what reachFile holds.
type reachRules struct {
	Ways  []wayIn    `json:"ways"`
	Falls []fallRule `json:"falls"`
	// Beside are the folders of what stands beside the program (tests, examples): nobody from outside comes in there.
	Beside []string `json:"beside"`
	// Alone are the languages in which a panic of what is started beside the rest ends the program, whoever catches one
	// where it was started.
	Alone []string `json:"alone"`
	Reads []string `json:"reads"` // the first word of a name that changes nothing, where it begins none of two words
}

// wayIn is somebody who comes into the program: at the functions that are Entries of the graph, or that call one of Calls.
type wayIn struct {
	Who       string   `json:"who"`
	Points    int      `json:"points"`
	Entries   []string `json:"entries"`
	Languages []string `json:"languages"` // of the function; none: any
	Calls     []string `json:"calls"`
	Uncaught  bool     `json:"uncaught"` // no library catches a panic on this way
}

// fallRule is one thing that may fall, and what it is known by.
type fallRule struct {
	What      string   `json:"what"`
	Points    int      `json:"points"`
	Words     []string `json:"words"`     // one of them is in the name of what is called or written, and it does not only read
	Of        []string `json:"of"`        // and one of these in the name of its type
	Beside    []string `json:"beside"`    // and the function itself has one of these effects
	Effects   []string `json:"effects"`   // a call has one of them
	Writes    []string `json:"writes"`    // a call changes something there
	Weak      []string `json:"weak"`      // as Words, with a second meaning: one point less where no other word is there
	Reads     []string `json:"reads"`     // a call reads there
	WayPoints int      `json:"wayPoints"` // it counts for ways in with these points or more
	Panics    bool     `json:"panics"`    // a panic is written in one of Languages, and nobody on the way catches it
	Languages []string `json:"languages"` // of Panics
	Exits     bool     `json:"exits"`     // the program ends
	Unknown   bool     `json:"unknown"`   // the place is an entry, and the function it runs is not in the graph
	Changes   bool     `json:"changes"`   // a write into what the function has not made itself
}

func (r *reachRules) check() error {
	if len(r.Ways) == 0 || len(r.Falls) == 0 {
		return errors.New("it says who comes in and what falls")
	}
	for _, w := range r.Ways {
		if w.Who == "" || w.Points < 1 || len(w.Entries)+len(w.Calls) == 0 {
			return fmt.Errorf("the way in %q: it has a text, points and entries or calls", w.Who)
		}
	}
	for _, f := range r.Falls {
		known := f.Panics || f.Exits || f.Unknown || f.Changes || len(f.Words)+len(f.Effects)+len(f.Writes)+len(f.Reads) > 0
		if f.What == "" || f.Points < 1 || !known || (len(f.Of)+len(f.Beside) > 0 && len(f.Words) == 0) {
			return fmt.Errorf("what falls %q: it has a text, points and what it is known by", f.What)
		}
	}
	return nil
}

// reached is the program as far as the order needs it.
type reached struct {
	rules  *reachRules
	at     map[FunctionAt]int
	nodes  []*reachNode
	many   int                   // the ways through a function from which on it has a point for them; 0: none has
	files  map[string][]int      // the functions of a file, by their first line
	lines  map[string][]int      // the lines of a file with a test, sorted, each once
	makers map[string]FunctionAt // by place, the function that makes what the entry there runs
	opened map[string]int        // by place, the way in of an entry whose function is not known
	ways   [][]arrival           // of each way in, how it comes to each function
}

type reachNode struct {
	FunctionAt
	kind, language string
	first, last    int
	ways           int // through it
	entries        []string
	accepts        bool // it takes what a connection brings
	calls          []reachCall
	falls          map[int]knownBy // by rule
	panics, exits  bool
	catches        bool
	beside         string // the folder that makes it no part of the program as it runs
}

// knownBy is the call or the field that something is known by.
type knownBy struct {
	name string
	weak bool // by a word with a second meaning alone
}

type reachCall struct {
	to, line int
	made     bool // it is only made there, by a Closure
	deferred bool
	started  bool // it runs beside the caller, and nobody who catches there catches its panic
}

// arrival is the shortest way from somebody's entry to a function, and of these the one with the fewest tests.
type arrival struct {
	is           bool
	calls, tests int
	from         int
	caught       bool // a library before the way, or a function on it, catches a panic
}

// readReached reads the program. The questions are asked beside each other. late are those that took too long; without them
// who reaches what is not known, and there is no order by it.
func readReached(ctx context.Context, lim *capacity.Limits, how Reading, rules *reachRules, folder string, asker func(string) (Ask, error)) (r *reached, late []string, err error) {
	r = &reached{rules: rules, at: map[FunctionAt]int{}, files: map[string][]int{}, lines: map[string][]int{}, opened: map[string]int{}}
	var accepts, effects []string
	for _, w := range rules.Ways {
		accepts = append(accepts, w.Calls...)
	}
	for _, f := range rules.Falls {
		effects = slices.Concat(effects, f.Effects, f.Writes, f.Reads, f.Beside)
	}
	slices.Sort(effects)
	effects = slices.Compact(effects)
	lists := []struct {
		name string
		skip bool
		add  func(p map[string]any) error
	}{
		{"calls", false, r.addCalls}, {"entries", false, r.addEntry},
		{"connections", len(accepts) == 0, r.ofOwner(func(n *reachNode, _ map[string]any) { n.accepts = true })},
		{"tests", false, r.addTest},
		{"stops", false, r.ofOwner(func(n *reachNode, _ map[string]any) { n.exits = true })},
		{"catches", false, r.ofOwner(func(n *reachNode, _ map[string]any) { n.catches = true })},
		{"effects", len(effects) == 0, r.ofOwner(r.addEffect)}, {"changes", false, r.ofOwner(r.addChange)},
	}
	names := []string{"functions"}
	for _, l := range lists {
		if !l.skip {
			names = append(names, l.name)
		}
	}
	type answered struct {
		rows []map[string]any
		late bool
	}
	read, err := atOnce(ctx, lim, "who reaches what:", names, asker, func(ctx context.Context, i int, ask Ask) (answered, error) {
		row := &Row{Document: reachDocument, given: given{In: folder}}
		switch names[i] { // the others ask by neither
		case "connections":
			row.given.Calls = accepts
		case "effects":
			row.given.Effects = effects
		}
		var out answered
		var err error
		out.late, err = how.inTime(ctx, func(ctx context.Context) error {
			_, err := row.readList(ctx, ask, names[i], func(p map[string]any) error { out.rows = append(out.rows, p); return nil })
			return err
		})
		return out, err
	})
	if err != nil {
		return nil, nil, err
	}
	rows := make([][]map[string]any, len(read))
	for i, of := range read {
		if rows[i] = of.rows; of.late {
			late = append(late, names[i])
		}
	}
	if len(late) > 0 {
		return nil, late, nil
	}
	for _, p := range rows[0] {
		r.addFunction(p)
	}
	for _, of := range r.files {
		sort.SliceStable(of, func(i, j int) bool { return r.nodes[of[i]].first < r.nodes[of[j]].first })
	}
	if r.makers, err = makersOf(ctx, rows[slices.Index(names, "entries")], asker); err != nil {
		return nil, nil, err
	}
	for _, l := range lists {
		i := slices.Index(names, l.name)
		if i < 0 {
			continue
		}
		for _, p := range rows[i] {
			if err := l.add(p); err != nil {
				return nil, nil, fmt.Errorf("who reaches what: %s: %w", l.name, err)
			}
		}
		rows[i] = nil
	}
	r.finish()
	if how.Order == ByReachAndWays {
		r.many = r.waysOfTenth()
	}
	return r, nil, nil
}

// makersOf asks who makes what the entries run of which no function is known.
func makersOf(ctx context.Context, entries []map[string]any, asker func(string) (Ask, error)) (map[string]FunctionAt, error) {
	out := map[string]FunctionAt{}
	var ask Ask
	for _, p := range entries {
		place := text(p, "place")
		if _, have := out[place]; have || place == "" || objectAt(p, "handler") != nil {
			continue
		}
		var err error
		if ask == nil {
			if ask, err = asker("entries"); err != nil {
				return nil, err
			}
		}
		if _, out[place], err = standsAt(ctx, ask, place); err != nil {
			return nil, fmt.Errorf("who reaches what: %w", err)
		}
	}
	return out, nil
}

func text(p map[string]any, name string) string {
	s, _ := p[name].(string)
	return s
}

func texts(p map[string]any, name string) []string {
	var out []string
	list, _ := p[name].([]any)
	for _, v := range list {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func objects(p map[string]any, name string) []map[string]any {
	var out []map[string]any
	list, _ := p[name].([]any)
	for _, v := range list {
		if o, ok := v.(map[string]any); ok {
			out = append(out, o)
		}
	}
	return out
}

func objectAt(p map[string]any, name string) map[string]any {
	o, _ := p[name].(map[string]any)
	return o
}

func functionAt(p map[string]any) FunctionAt {
	return FunctionAt{Name: text(p, "name"), Place: text(p, "place")}
}

func (r *reached) addFunction(p map[string]any) {
	n := &reachNode{FunctionAt: functionAt(p), kind: text(p, "kind"), language: text(p, "language"), entries: texts(p, "entry"), falls: map[int]knownBy{}}
	if _, have := r.at[n.FunctionAt]; have || n.Place == "" {
		return
	}
	file, line := pathAndLine(n.Place)
	n.first, n.last = line, line
	if end, ok := p["endLine"].(float64); ok {
		n.last = int(end)
	}
	if ways, ok := p["complexity"].(float64); ok {
		n.ways = int(ways)
	}
	if total, ok := objectAt(p, "exits")["total"].(float64); ok {
		n.panics = total > 0
	}
	n.beside = r.rules.besideOf(file)
	r.named(n, n.Name)
	r.at[n.FunctionAt] = len(r.nodes)
	r.files[file] = append(r.files[file], len(r.nodes))
	r.nodes = append(r.nodes, n)
}

// besideOf is the folder of the path that Beside names, "" where there is none.
func (r *reachRules) besideOf(path string) string {
	folders := strings.Split(path, "/")
	for _, folder := range folders[:len(folders)-1] {
		if slices.Contains(r.Beside, folder) {
			return folder
		}
	}
	return ""
}

// ofOwner gives add the function that a row is in. A row in code that is no function of the application is nobody's.
func (r *reached) ofOwner(add func(n *reachNode, p map[string]any)) func(p map[string]any) error {
	return func(p map[string]any) error {
		if i, ok := r.at[functionAt(objectAt(p, "owner"))]; ok {
			add(r.nodes[i], p)
		}
		return nil
	}
}

func (r *reached) addCalls(p map[string]any) error {
	return r.ofOwner(func(n *reachNode, p map[string]any) {
		_, line := pathAndLine(text(p, "place"))
		alone := slices.Contains(r.rules.Alone, n.language)
		call := reachCall{line: line, made: text(p, "op") == "Closure", deferred: text(p, "mode") == "Defer", started: alone && text(p, "mode") == "Spawn"}
		r.addCallees(n, call, objects(p, "callee"))
		var handed []map[string]any
		for _, c := range objects(p, "callbacks") {
			handed = append(handed, objectAt(c, "function"))
		}
		r.addCallees(n, reachCall{line: line, started: alone && slices.Contains(texts(p, "effect"), "Spawn")}, handed)
	})(p)
}

func (r *reached) addCallees(n *reachNode, call reachCall, to []map[string]any) {
	// A call that may run a stand-in of the tests, or the real one, runs the real one.
	standIn := func(c map[string]any) bool { return r.rules.besideOf(text(c, "place")) != "" }
	if real := slices.DeleteFunc(slices.Clone(to), standIn); len(real) > 0 && n.beside == "" {
		to = real
	}
	for _, c := range to {
		if i, ok := r.at[functionAt(c)]; ok {
			call.to = i
			n.calls = append(n.calls, call)
			continue
		}
		name := text(c, "name")
		if standIn(c) {
			name = lastPart(name) // the stand-in's own name would mislead
		}
		r.named(n, name)
	}
}

// addEntry gives a function the kind of its entry: of one that a library is handed, the function itself says no more than that.
func (r *reached) addEntry(p map[string]any) error {
	if at, ok := r.at[functionAt(objectAt(p, "handler"))]; ok {
		r.nodes[at].entries = append(r.nodes[at].entries, text(p, "kind"))
	}
	if objectAt(p, "handler") != nil {
		return nil
	}
	if made, ok := r.at[r.makers[text(p, "place")]]; ok {
		r.nodes[made].entries = append(r.nodes[made].entries, text(p, "kind")) // what it runs is made in there
		return nil
	}
	for i, w := range r.rules.Ways {
		if slices.Contains(w.Entries, text(p, "kind")) {
			if have, is := r.opened[text(p, "place")]; !is || i < have {
				r.opened[text(p, "place")] = i
			}
		}
	}
	return nil
}

func (r *reached) addTest(p map[string]any) error {
	file, line := pathAndLine(text(p, "place"))
	r.lines[file] = append(r.lines[file], line)
	return nil
}

func (r *reached) addEffect(n *reachNode, p map[string]any) {
	by := ""
	if c := objects(p, "callee"); len(c) > 0 {
		by = text(c[0], "name")
	}
	has := func(asked, are []string) bool {
		return slices.ContainsFunc(asked, func(e string) bool { return slices.Contains(are, e) })
	}
	effects := texts(p, "effect")
	for i, f := range r.rules.Falls {
		if has(f.Effects, effects) || has(f.Writes, texts(p, "writes")) || has(f.Reads, texts(p, "reads")) {
			n.fall(i, by)
		}
		if has(f.Beside, effects) {
			n.fall(-1-i, by) // only a half of it, which finish joins
		}
	}
}

// addChange is a write: of a field or a variable, or into what one holds. What the function has just made is its own.
func (r *reached) addChange(n *reachNode, p map[string]any) {
	root := text(objectAt(objectAt(p, "access"), "root"), "op")
	if strings.HasPrefix(root, "Construct") || slices.Contains(atStart, n.kind) {
		return
	}
	name := text(objectAt(p, "field"), "name")
	if name == "" && text(p, "op") != "GlobalWrite" {
		return // an element of something that may be a local's
	}
	for i, f := range r.rules.Falls {
		if f.Changes {
			n.fall(i, name)
		}
	}
	r.named(n, name)
}

// named adds what the name of something that n calls, writes or is called says.
func (r *reached) named(n *reachNode, name string) {
	before, last, _ := cutLast(name)
	words := wordsOf(last)
	if len(words) == 0 {
		return
	}
	reads := slices.Contains(r.rules.Reads, words[0])
	of := wordsOf(lastPart(before))
	for i, f := range r.rules.Falls {
		known := hasWord(words, f.Words)
		weak := !known && hasWord(words, f.Weak)
		if reads { // "logIn" begins as a log line does
			known, weak = len(words) > 1 && hasWord([]string{words[0] + " " + words[1]}, f.Words), false
		}
		if !(known || weak) || (len(f.Of) > 0 && !hasWord(of, f.Of)) {
			continue
		}
		rule := i
		if len(f.Beside) > 0 {
			rule = -1 - len(r.rules.Falls) - i
		}
		n.fallBy(rule, knownBy{name: name, weak: weak})
	}
}

func (n *reachNode) fall(rule int, by string) { n.fallBy(rule, knownBy{name: by}) }

func (n *reachNode) fallBy(rule int, by knownBy) {
	if have, is := n.falls[rule]; !is || (have.weak && !by.weak) || (have.name == "" && by.name != "" && have.weak == by.weak) {
		n.falls[rule] = by
	}
}

// wordsOf are the words of a name as it is written in code, in small letters: "SendCoins", "send_coins".
func wordsOf(name string) []string {
	var out []string
	runes := []rune(name)
	begin := 0
	cut := func(end int) {
		if end > begin {
			out = append(out, strings.ToLower(string(runes[begin:end])))
		}
		begin = end
	}
	for i, c := range runes {
		switch {
		case !unicode.IsLetter(c):
			cut(i)
			begin = i + 1
		case i > begin && unicode.IsUpper(c) && (unicode.IsLower(runes[i-1]) || (i+1 < len(runes) && unicode.IsLower(runes[i+1]))):
			cut(i)
		}
	}
	cut(len(runes))
	return out
}

// hasWord is whether one of the asked stands in words, in the singular or the plural. One of two words is two that follow
// one another.
func hasWord(words, asked []string) bool {
	is := func(have, want string) bool { return have == want || have == want+"s" }
	return slices.ContainsFunc(asked, func(want string) bool {
		if slices.Contains(words, want) {
			return true
		}
		parts := strings.Fields(want)
		for i := 0; i+len(parts) <= len(words); i++ {
			if slices.EqualFunc(words[i:i+len(parts)], parts, is) {
				return true
			}
		}
		return false
	})
}

// finish joins what several questions say, and follows every way in.
func (r *reached) finish() {
	for file, lines := range r.lines {
		slices.Sort(lines)
		r.lines[file] = slices.Compact(lines)
	}
	all := len(r.rules.Falls)
	for _, n := range r.nodes {
		for i, f := range r.rules.Falls {
			if len(f.Beside) == 0 {
				continue
			}
			by, named := n.falls[-1-all-i]
			if _, beside := n.falls[-1-i]; named && beside {
				n.fallBy(i, by)
			}
			delete(n.falls, -1-all-i)
			delete(n.falls, -1-i)
		}
		// What is made and started in one function is started: that it is made there is no call beside it.
		started := map[int]bool{}
		for _, c := range n.calls {
			started[c.to] = started[c.to] || c.started
		}
		n.calls = slices.DeleteFunc(n.calls, func(c reachCall) bool { return c.made && started[c.to] })
		slices.SortStableFunc(n.calls, func(a, b reachCall) int { return cmp.Or(a.line-b.line, a.to-b.to) })
	}
	r.ways = make([][]arrival, len(r.rules.Ways))
	for i := range r.rules.Ways {
		r.ways[i] = r.follow(i)
	}
}

// atStart are the kinds of functions that run once, when what they are of is made or loaded: whoever comes later cannot
// call them.
var atStart = []string{"Constructor", "PackageInit", "InitFunc"}

// comesIn is whether somebody comes in by n on the way w.
func (w wayIn) comesIn(n *reachNode) bool {
	if n.beside != "" || (slices.Contains(atStart, n.kind) && !slices.Contains(w.Entries, "Init")) {
		return false
	}
	if len(w.Languages) > 0 && !slices.Contains(w.Languages, n.language) {
		return false
	}
	return (n.accepts && len(w.Calls) > 0) || slices.ContainsFunc(w.Entries, func(e string) bool { return slices.Contains(n.entries, e) })
}

// follow goes from every entry of the way along the calls, all of one length before those that are longer.
func (r *reached) follow(way int) []arrival {
	out := make([]arrival, len(r.nodes))
	var here []int
	for i, n := range r.nodes {
		if r.rules.Ways[way].comesIn(n) {
			out[i] = arrival{is: true, from: i, caught: !r.rules.Ways[way].Uncaught || r.catches(i)}
			here = append(here, i)
		}
	}
	for calls := 1; len(here) > 0; calls++ {
		var next []int
		for _, i := range here {
			for _, c := range r.nodes[i].calls {
				to := arrival{is: true, calls: calls, tests: out[i].tests + r.testsAbove(i, c.line), from: out[i].from, caught: (out[i].caught && !c.started) || r.catches(c.to)}
				have := out[c.to]
				if !have.is {
					next = append(next, c.to)
				}
				if !have.is || (have.calls == calls && (to.tests < have.tests || (to.tests == have.tests && have.caught && !to.caught))) {
					out[c.to] = to
				}
			}
		}
		here = next
	}
	return out
}

// catches is whether the function catches a panic: itself, by a function that it makes for that, or by one that it defers.
func (r *reached) catches(i int) bool {
	n := r.nodes[i]
	return n.catches || slices.ContainsFunc(n.calls, func(c reachCall) bool {
		to := r.nodes[c.to]
		return to.catches && (c.deferred || strings.HasPrefix(to.Name, n.Name+"."))
	})
}

// testsAbove is how many lines of the function above the line test something. Those of a function inside it are not its own.
func (r *reached) testsAbove(i, line int) int {
	n := r.nodes[i]
	file := pathOf(n.Place)
	lines := r.lines[file]
	begin, _ := slices.BinarySearch(lines, n.first)
	end, _ := slices.BinarySearch(lines, line)
	count := max(0, end-begin)
	of := r.files[file]
	for at := sort.Search(len(of), func(j int) bool { return r.nodes[of[j]].first > n.first }); at < len(of); at++ {
		in := r.nodes[of[at]]
		if in.first >= line {
			break
		}
		if in.last > n.last || in.last >= line {
			continue
		}
		b, _ := slices.BinarySearch(lines, in.first)
		e, _ := slices.BinarySearch(lines, in.last+1)
		count -= max(0, e-b)
		for at+1 < len(of) && r.nodes[of[at+1]].first <= in.last {
			at++ // inside the one that was just taken off
		}
	}
	return max(0, count)
}

// first is what is said of a candidate: of the one of its functions that has the most points.
func (r *reached) first(c *Candidate) First {
	var best First
	has := false
	take := func(f First) {
		if !has || f.Points > best.Points || (f.Points == best.Points && (f.Calls < best.Calls || (f.Calls == best.Calls && f.Tests < best.Tests))) {
			best, has = f, true
		}
	}
	for _, at := range c.Functions {
		if i, ok := r.at[at]; ok {
			f := r.ofFunction(i)
			f.ways = r.nodes[i].ways
			take(f)
		}
	}
	for _, place := range append([]string{c.Place}, c.At...) {
		if way, ok := r.opened[place]; ok && len(c.Functions) == 0 {
			take(r.ofUnknown(way, place))
		}
	}
	if beside := r.besideAll(c); beside != "" {
		return First{Why: "it stands beside the program, in a folder " + beside}
	}
	if r.many > 0 && best.At != "" && best.ways >= r.many {
		best.Points, best.Ways = best.Points+pointsWays, best.ways
	}
	best.Why = best.words(c.Name)
	return best
}

// waysOfTenth is the number of ways that a function of the program has at least, to be of the tenth that has the most. All
// with that number are of it.
func (r *reached) waysOfTenth() int {
	var ways []int
	for _, n := range r.nodes {
		if n.beside == "" {
			ways = append(ways, n.ways)
		}
	}
	if len(ways) == 0 {
		return 0
	}
	slices.Sort(ways)
	return ways[len(ways)-(len(ways)+9)/10]
}

// outsiders is whether anybody is known to come in from outside.
func (r *reached) outsiders() bool {
	for i, w := range r.rules.Ways {
		if w.Points >= outside && (slices.Contains(slices.Collect(maps.Values(r.opened)), i) || slices.ContainsFunc(r.nodes, w.comesIn)) {
			return true
		}
	}
	return false
}

// besideAll is the folder that makes the candidate no part of the program, "" where it or one of its functions is.
func (r *reached) besideAll(c *Candidate) string {
	out := ""
	if c.Place != "" {
		if out = r.rules.besideOf(pathOf(c.Place)); out == "" {
			return ""
		}
	}
	for _, f := range c.Functions {
		if out = r.rules.besideOf(pathOf(f.Place)); out == "" {
			return ""
		}
	}
	return out
}

func (r *reached) ofUnknown(way int, place string) First {
	w := r.rules.Ways[way]
	out := First{Who: w.Who, From: place, way: w.Points, Points: w.Points + pointsNext + pointsUntest}
	for _, f := range r.rules.Falls {
		if f.Unknown {
			out.Falls, out.Points = append(out.Falls, Falls{What: f.What}), out.Points+f.Points
			out.fall = f.Points
		}
	}
	return out
}

func (r *reached) ofFunction(i int) First {
	falls := r.fallsNear(i)
	name := r.nodes[i].Name
	out, has := First{At: name}, false
	out.fallWith(r.rules, slices.DeleteFunc(slices.Clone(falls), func(f fallAt) bool { return r.rules.Falls[f.rule].byWay() }))
	for w, way := range r.rules.Ways {
		a := r.ways[w][i]
		if !a.is {
			continue
		}
		f := First{Who: way.Who, From: cmp.Or(r.nodes[a.from].Name, r.nodes[a.from].Place), At: name, Calls: a.calls, Tests: a.tests, Points: way.Points, way: way.Points}
		switch {
		case a.calls <= 1:
			f.Points += pointsNext
		case a.calls <= near:
			f.Points += pointsNear
		}
		if a.tests <= fewTests {
			f.Points += pointsUntest
		}
		said := map[int]bool{}
		f.fallWith(r.rules, slices.DeleteFunc(slices.Clone(falls), func(f fallAt) bool {
			rule := r.rules.Falls[f.rule]
			if said[f.rule] {
				return true // the nearer of two panics is there
			}
			out := (rule.Panics && a.caught && !f.alone) || (rule.Exits && way.Points <= 1) || way.Points < rule.WayPoints
			said[f.rule] = !out
			return out
		}))
		if !has || f.Points > out.Points {
			out, has = f, true
		}
	}
	return out
}

// byWay is whether it falls on some ways in and not on others. A program that its operator runs may end.
func (f fallRule) byWay() bool { return f.Panics || f.Exits || f.WayPoints > 0 }

type fallAt struct {
	rule  int
	by    knownBy
	calls int
	alone bool // a panic in what was started beside the rest behind the place: nobody before it catches that
}

// fallsNear is what falls near the function, the nearest of each; of the panics the nearest that somebody before the
// function may catch, and the nearest that nobody there can. A panic is not looked for behind a function that catches
// it.
func (r *reached) fallsNear(start int) []fallAt {
	type panicking struct{ caught, alone bool }
	var falls []fallAt
	seen := map[int]panicking{start: {caught: r.catches(start)}}
	type one struct {
		rule  int
		alone bool
	}
	have := map[one]bool{}
	here := []int{start}
	add := func(f fallAt) {
		if is := (one{f.rule, f.alone}); !have[is] {
			have[is] = true
			falls = append(falls, f)
		}
	}
	for calls := 0; calls <= near && len(here) > 0; calls++ {
		var next []int
		for _, i := range here {
			n := r.nodes[i]
			for _, rule := range slices.Sorted(maps.Keys(n.falls)) {
				add(fallAt{rule: rule, by: n.falls[rule], calls: calls})
			}
			for rule, f := range r.rules.Falls {
				is := f.Exits && n.exits
				if f.Panics {
					is = n.panics && !seen[i].caught && slices.Contains(f.Languages, n.language)
				}
				if is {
					add(fallAt{rule: rule, by: knownBy{name: n.Name}, calls: calls, alone: f.Panics && seen[i].alone})
				}
			}
			for _, c := range n.calls {
				if _, met := seen[c.to]; !met {
					seen[c.to] = panicking{caught: (seen[i].caught && !c.started) || r.catches(c.to), alone: seen[i].alone || c.started}
					next = append(next, c.to)
				}
			}
		}
		here = next
	}
	return falls
}

// fallWith adds what falls and its points: the strongest whole, one for each other, and one less where it is not next.
func (f *First) fallWith(rules *reachRules, falls []fallAt) {
	points := func(a fallAt) int {
		out := rules.Falls[a.rule].Points
		if a.calls > 1 {
			out--
		}
		if a.by.weak {
			out--
		}
		return out
	}
	slices.SortStableFunc(falls, func(a, b fallAt) int { return cmp.Or(points(b)-points(a), a.rule-b.rule) })
	for i, a := range falls {
		if i == 0 {
			f.Points += points(a)
			f.fall = rules.Falls[a.rule].Points
		}
		f.Falls = append(f.Falls, Falls{What: rules.Falls[a.rule].What, By: a.by.name, Calls: a.calls})
	}
	f.Points += min(mostBeside, max(0, len(falls)-1))
}

// mostSaid is how many of what falls the words name; the others are in Falls.
const mostSaid = 3

// words is why, in a line. of is what the candidate is called, which needs no second naming.
func (f First) words(of string) string {
	var b strings.Builder
	switch short := shortName(f.From); {
	case f.Who == "":
		b.WriteString("nothing known reaches it")
	case f.Calls == 0 && f.From == f.At && f.From != of && f.From != "":
		fmt.Fprintf(&b, "%s comes in here, by %s", f.Who, short)
	case f.Calls == 0:
		fmt.Fprintf(&b, "%s comes in here", f.Who)
	default:
		fmt.Fprintf(&b, "%s reaches it in %s, from %s", f.Who, several(f.Calls, "call"), short)
	}
	if f.Who != "" && f.Calls > 0 {
		fmt.Fprintf(&b, ", %s above them", strings.Replace(several(f.Tests, "test"), "0 ", "no ", 1))
	}
	for i, fall := range f.Falls[:min(mostSaid, len(f.Falls))] {
		b.WriteString([]string{"; it ", ", "}[min(i, 1)] + fall.What)
		by := shortName(fall.By)
		switch {
		case by != "" && fall.Calls > 0 && fall.By != f.At:
			fmt.Fprintf(&b, " (%s, %s further)", by, several(fall.Calls, "call"))
		case by != "" && fall.By != f.At:
			fmt.Fprintf(&b, " (%s)", by)
		}
	}
	if f.Ways > 0 {
		fmt.Fprintf(&b, "; %d ways lead through its function", f.Ways)
	}
	return b.String()
}

func several(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// shortName is a name without the folders of its package.
func shortName(name string) string { return name[strings.LastIndexByte(name, '/')+1:] }
