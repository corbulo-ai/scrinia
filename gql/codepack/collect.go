package codepack

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// section is where a package shows a place, in the order a reader of the question needs it.
type section int

const (
	secAsked   section = iota + 1
	secState           // the declarations the asked function reads, writes or is declared with
	secCallers         // the asked function's callers: each call with the statements defining what it passes
	secCallees
	secDeep  // what the asked line's callees' calls run, and theirs
	secNamed // the functions a lead names (lead<N> aliases of function(name:))
	secOwner // what the asked function's other calls run (its own and its closures')
	secOrigins
	secGuards
	secReach
	secAfter
	secPeers
	secTypes
	secTests
	secOther
)

var sectionTitles = map[section]string{
	secAsked:   "The asked site",
	secState:   "The state it reads and the types it is declared with",
	secCallers: "Who calls it, and what each caller passes",
	secCallees: "What its calls run",
	secDeep:    "What their calls run",
	secNamed:   "Named by the lead",
	secOwner:   "What the function's other calls run",
	secOrigins: "Where the values come from",
	secGuards:  "Conditions on the way to it",
	secReach:   "What reaches it",
	secAfter:   "What happens after",
	secPeers:   "Peers: other call sites and similar functions",
	secTypes:   "Types and fields",
	secTests:   "Tests",
	secOther:   "Other places",
}

// sectionFields are the fields whose answers each section shows, nearest first: the first a node sits under decides
// its section (owner and rows are neutral: an operation's owner is shown where the operation is).
var sectionFields = map[string]section{
	"callee": secCallees, "callees": secCallees, "transitiveCallees": secCallees, "couldArrive": secCallees, "invokes": secCallees,
	"callbacks": secCallees,
	"origins":   secOrigins, "captures": secOrigins, "config": secOrigins,
	"guards": secGuards, "heldAtEntry": secGuards,
	"reachable": secReach, "callers": secReach, "transitiveCallers": secReach, "routes": secReach,
	"reach": secAfter, "exits": secAfter, "then": secAfter, "happensBefore": secAfter, "recovered": secAfter,
	"similar": secPeers, "cohorts": secPeers, "groups": secPeers,
	"types": secTypes, "fields": secTypes, "field": secTypes, "dispatchTypes": secTypes, "usedByFunctions": secTypes,
	"readers": secTypes, "writers": secTypes, "inherits": secTypes, "implements": secTypes,
	"testedBy": secTests, "covers": secTests,
}

// askedRoots are the root fields whose rows are the asked site.
var askedRoots = map[string]bool{"at": true, "function": true, "functions": true, "ops": true, "uses": true, "conditions": true}

func sectionOf(n *node) section {
	root := rootField(n)
	switch {
	case root != nil && isLeadRoot(root):
		return secNamed
	case root != nil && root.field == "function" && under(n, "callers") && !under(n, "callee"):
		return secCallers
	case peerCall(n), askedRow(n) && (under(n, "writers") || under(n, "readers")):
		return secPeers // the other call sites of what the line calls; the other accesses of a field it uses
	case root != nil && root.field == "function" && under(n, "ops") && (n.field == "callee" || under(n, "callee")):
		return secOwner
	case depth(n) >= 2:
		return secDeep
	}
	for x := n; x != nil && x.parent != nil; x = x.parent {
		if x.parent.parent == nil {
			if askedRoots[x.field] {
				return secAsked
			}
			if s, ok := sectionFields[x.field]; ok {
				return s
			}
			return secOther
		}
		if x.field == "guards" && under(x, "callers") {
			continue // a caller's call site's guards are shown with the call site
		}
		if s, ok := sectionFields[x.field]; ok {
			return s
		}
	}
	return secOther
}

// rootField is the root field's node n sits under (nil for the root itself).
func rootField(n *node) *node {
	for x := n; x != nil && x.parent != nil; x = x.parent {
		if x.parent.parent == nil {
			return x
		}
	}
	return nil
}

// leadPrefix is the alias prefix of the functions a lead names (NamedDocument): lead0, lead1, …
const leadPrefix = "lead"

func isLeadRoot(r *node) bool { return r.field == "function" && strings.HasPrefix(r.key, leadPrefix) }

// peerCall reports whether n is read of another call site of a function the site calls (a callee's callers): a peer.
func peerCall(n *node) bool {
	for x := n; x != nil; x = x.parent {
		if x.field == "callers" && under(x, "callee") {
			return true
		}
	}
	return false
}

// askedRow reports whether n is read of a row of an asked root list (the asked line's operations), at any depth.
func askedRow(n *node) bool {
	for x := n; x != nil && x.parent != nil; x = x.parent {
		if x.parent.parent != nil && x.parent.parent.parent == nil && x.field == "rows" && askedRoots[x.parent.field] {
			return true
		}
	}
	return false
}

// under reports whether a field named field holds n, at any depth.
func under(n *node, field string) bool {
	for x := n.parent; x != nil; x = x.parent {
		if x.field == field {
			return true
		}
	}
	return false
}

// depth is how many callee fields hold n: 1 for a function a call of the asked line runs, 2 for one its calls run.
func depth(n *node) int {
	d := 0
	for x := n; x != nil; x = x.parent {
		if x.field == "callee" {
			d++
		}
	}
	return d
}

// span is a function the answer gives with its place: its lines, when it gives endLine.
type span struct {
	name    string
	file    string // graph path
	start   int
	end     int // 0: the answer gives no end line
	sec     section
	named   bool // the answer names it in a role of its own (asked, a callee, a test, a peer), not only as an owner
	order   int  // where its section first names it
	doc     string
	params  []string
	results []string
	facts   []string // its own selected facts, in words (complexity, classes, …)
	marks   []*mark
	folded  bool    // shown inside the span holding it
	kind    string  // its FunctionKind, where the answer selects it
	anon    bool    // a function written with no name of its own (Function.anonymous, or a Closure)
	nested  []*span // the spans folded into it (functions declared inside it), shown whole within it
}

func (s *span) key() string { return s.file + ":" + strconv.Itoa(s.start) }

func (s *span) holds(file string, line int) bool {
	return s.file == file && s.end > 0 && line >= s.start && line <= s.end
}

// mark is one place of the answer with what the answer says of it there.
type mark struct {
	file  string
	line  int
	sec   section
	notes []string
	owner string // the span key the answer names as its function ("" none)
	order int
	field string // the schema field it was read from
	asked bool   // the asked line
	// to is the last line a declaration's mark shows (a type's last field); 0: the line alone
	to int
	// fields are the lines of a type's declared fields
	fields []int
	// uses are the places reading and writing a declaration of storage, own a declaration that is the asked function's
	// by itself (a type it is declared with, a field its asked line uses)
	uses []string
	own  bool
	// host is the function that shows this declaration's line for another fact (nil: none)
	host *span
	// initialised: a variable or constant asked by its name, shown with its whole initialiser
	initialised bool
}

// verdict is one Verdict of the answer.
type verdict struct {
	label   string
	result  string
	witness []string
	gaps    []string
	assumed []string
	// undecided: the answer holds null for it, so it has no result, witness or gap
	undecided bool
}

// list is one list of the answer: its total and what was shown.
type list struct {
	sec      section
	path     string
	total    int
	shown    int
	hasRows  bool
	complete bool
	gaps     []string
}

// facts is what a package is made of: the answer's places, spans, verdicts and lists.
type facts struct {
	spans    map[string]*span
	marks    []*mark
	verdicts []verdict
	lists    []list
	asked    []string // the asked root fields with their arguments
	notes    []string // stated lines (candidates, nearest names)
	// types are the type declarations the answer places (the receiver type of the asked method among them)
	types []typeDecl
	// shared are the names of the lead's that several functions have (names.go)
	shared []*sharedName
	// functions are the functions the answer names, by place, without those only the lead names
	functions map[string]bool
	// site is the asked place: glance.place, or the place a package of one function is asked by
	site string
	// unnamed are the names a lead names that no function of the graph has
	unnamed []string
	// outside are the callees the answer names that the graph holds no body of (code outside the repository)
	outside []string
	// glance is the asked line's facts for the package's first block: its calls and its guards
	glance glance
	n      int
	// disp is a graph place as the package writes it in a note (the checkout's path)
	disp func(string) string
}

// glance is what the first block of a package states of the asked line: what it calls and what it runs under.
type glance struct {
	place  string
	calls  []string
	guards []guardRow
	// nearby are the asked function's calls on the lines around the asked one (its own ops rows), by line: a
	// statement continued from a line above holds its call there (a chained call is placed where the chain begins)
	nearby map[int]nearbyCall
	// stmt are the nearby calls taken as the asked line's statement's (statementCalls)
	stmt []string
}

// nearbyCall is one of the asked function's calls: what its note says and the spans of its repository callees.
type nearbyCall struct {
	text    string
	callees []string
}

// typeDecl is a type the answer gives with its declaration's place.
type typeDecl struct {
	name, file string
	line       int
}

type guardRow struct {
	place string
	when  string
	kind  string
	dist  int
	// decides is what a caller's condition decides (decidesText); "" for one in the line's own function
	decides string
}

func splitPlace(p string) (file string, line int, ok bool) {
	i := strings.LastIndex(p, ":")
	if i <= 0 {
		return "", 0, false
	}
	l, err := strconv.Atoi(p[i+1:])
	if err != nil || l < 1 {
		return "", 0, false
	}
	return p[:i], l, true
}

// shortName is a graph name as a reader writes it: a Go import path cut to its last element
// ("github.com/x/kubedock/internal/backend.instance.GetLogs" is backend.instance.GetLogs), a name under its file's
// path without it.
func shortName(name string) string {
	if i := strings.LastIndex(name, "/"); i >= 0 {
		rest := name[i+1:]
		// a name under a file ("src/cache.ts.CacheRepository.status"): the file's base and extension go too
		for _, ext := range []string{".ts.", ".tsx.", ".js.", ".jsx.", ".mjs.", ".py.", ".rs.", ".java.", ".sol."} {
			if j := strings.Index(rest, ext); j >= 0 {
				return rest[j+len(ext):]
			}
		}
		return rest
	}
	return name
}

func (fc *facts) next() int { fc.n++; return fc.n }

// spanOf registers a Function node that has a place. A function selected with endLine is a body the package may
// show (the document's convention: the index stores no text, a span asks for it); one selected without it is a name.
// role: the answer names it in a role of its own; an owner only gives the span its marks fall in.
func (fc *facts) spanOf(n *node, role bool) *span {
	file, line, ok := splitPlace(n.str("place"))
	if !ok || !n.has("endLine") {
		return nil
	}
	k := file + ":" + strconv.Itoa(line)
	s := fc.spans[k]
	if s == nil {
		s = &span{name: n.str("name"), file: file, start: line, sec: noSection, order: fc.next()}
		fc.spans[k] = s
	}
	if end, ok := n.num("endLine"); ok && end >= line {
		s.end = end
	}
	if role {
		s.named = true
		if sec := sectionOf(n); sec < s.sec {
			s.sec, s.order = sec, fc.next() // ordered where its section first names it
		}
	}
	if s.name == "" {
		s.name = n.str("name")
	}
	if k := n.str("kind"); k != "" {
		s.kind = k
		s.anon = s.anon || k == "Closure"
	}
	if a, ok := n.boolean("anonymous"); ok && a {
		s.anon = true
	}
	if d := n.str("doc"); d != "" {
		s.doc = d
	}
	if p := n.child("parameters"); p != nil && s.params == nil {
		s.params = []string{}
		for _, r := range p.children("rows") {
			s.params = append(s.params, paramText(r))
		}
	}
	if p := n.child("results"); p != nil && s.results == nil {
		s.results = []string{}
		for _, r := range p.children("rows") {
			s.results = append(s.results, paramText(r))
		}
	}
	if len(s.facts) == 0 {
		s.facts = append(scalarFacts(n, functionShown), fc.entryFacts(n)...)
		if sim := n.child("similar"); sim != nil {
			var classes []string
			for _, c := range sim.children("rows") {
				cl := c.str("basis") + " " + c.str("key")
				if cnt, ok := c.num("count"); ok {
					cl += fmt.Sprintf(" (%d members)", cnt)
				}
				classes = append(classes, cl)
			}
			if len(classes) > 0 {
				s.facts = append(s.facts, "similarity classes: "+strings.Join(classes, "; "))
			}
		}
	}
	return s
}

// entryFacts states the entries among a function's transitive callers, where the answer selects each caller's entry
// kinds: how many, of how many callers read, and each by name and place (at most entriesNamed); and the callers' counts
// by entry kind, where the answer groups them (a kind's count that is not exact is at least that many).
func (fc *facts) entryFacts(n *node) []string {
	var out []string
	for _, l := range n.children("transitiveCallers") {
		var entries, kinds []string
		rows := l.children("rows")
		selected := false
		for _, r := range rows {
			selected = selected || r.has("entry")
			if e := r.strs("entry"); len(e) > 0 {
				entries = append(entries, fmt.Sprintf("%s [%s] %s", shortName(r.str("name")), strings.Join(e, ", "), fc.disp(r.str("place"))))
			}
		}
		total, _ := l.num("total")
		if selected || (slices.Contains(l.selected, "rows") && len(rows) == 0) {
			head := fmt.Sprintf("entries whose calls reach it: %d among %d transitive callers", len(entries), total)
			if len(rows) < total {
				head = fmt.Sprintf("entries whose calls reach it: %d among the first %d of %d transitive callers", len(entries), len(rows), total)
			}
			if c, ok := l.boolean("complete"); ok && !c {
				head += ", the list is incomplete"
			}
			if more := len(entries) - entriesNamed; more > 0 {
				entries = append(entries[:entriesNamed:entriesNamed], fmt.Sprintf("and %d more", more))
			}
			if len(entries) > 0 {
				head += ": " + strings.Join(entries, "; ")
			}
			out = append(out, head)
		}
		for _, g := range l.children("groups") {
			if g.str("key") == "" {
				continue
			}
			c, _ := g.num("count")
			k := fmt.Sprintf("%s %d", g.str("key"), c)
			if exact, ok := g.boolean("exact"); ok && !exact {
				k += " or more"
			}
			kinds = append(kinds, k)
		}
		if len(kinds) > 0 {
			out = append(out, "transitive callers by entry kind: "+strings.Join(kinds, ", "))
		}
	}
	return out
}

// entriesNamed is the most entries a function's facts name: the rest are counted, and the kinds' counts say what they
// are.
const entriesNamed = 40

func paramText(r *node) string {
	parts := []string{}
	if v := r.str("name"); v != "" {
		parts = append(parts, v)
	}
	if v := r.str("type"); v != "" {
		parts = append(parts, v)
	}
	if v := r.str("kind"); v != "" && v != "Positional" {
		parts = append(parts, "("+v+")")
	}
	if v := r.str("default"); v != "" {
		parts = append(parts, "= "+v)
	} else if has, _ := r.boolean("hasDefault"); has {
		parts = append(parts, "= (a default)")
	}
	return strings.Join(parts, " ")
}

// The scalar fields a type's own rendering shows, or that say nothing on the line: any other selected scalar is
// written "field: value" unless its value is the field's uninformative one (uninformative).
var (
	functionShown  = set("name", "place", "endLine", "doc", "source", "stableKey", "id", "unit", "language", "kind", "anonymous", "synthetic")
	opShown        = set("place", "op", "source", "id", "calleeComplete", "dispatch", "local", "type", "width", "sub", "literal")
	conditionShown = set("place", "when", "distance", "kind", "source", "id", "operator", "literal")
)

// uninformative are the values a selected scalar is not noted with, per field: the default a reader assumes (a call
// runs Plain, its result is used). A literal is never noted: the code line shows it.
var uninformative = map[string]func(any) bool{
	"mode":       func(v any) bool { return v == "Plain" },
	"resultUsed": func(v any) bool { return v == true },
	"async":      func(v any) bool { return v == false },
	"anonymous":  func(v any) bool { return v == false },
	"synthetic":  func(v any) bool { return v == false },
}

// undecided is how a null of these scalars is stated: each is a fact a reader would otherwise take for its usual value
// (a function no test is known to reach reads as tested), and null says the graph does not decide it. The booleans
// among them are stated whatever their value, so yes, no and not decided each look like what they are.
var undecided = map[string]string{
	"reached": "not decided", "tested": "not decided", "testOnly": "not decided", "exported": "not decided",
	"complexity": "not measured", "fanOut": "not measured", "visibility": "none stated",
}

// verdictFields are the object fields answering a Verdict of a function or operation: one the answer holds null for is
// stated as not decided.
var verdictFields = map[string]bool{"reachable": true, "recovered": true}

func set(names ...string) map[string]bool {
	m := map[string]bool{}
	for _, n := range names {
		m[n] = true
	}
	return m
}

// scalarFacts are a node's selected scalars, other than those shown and those of an uninformative value, in words:
// "complexity: 12". A null value is stated for the fields of undecided and for no other: the schema says what null means
// for each field.
func scalarFacts(n *node, shown map[string]bool) []string {
	var keys []string
	for k := range n.scalars {
		if !shown[k] {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	var out []string
	for _, k := range keys {
		v := n.scalars[k]
		if u, ok := uninformative[k]; ok && u(v) {
			continue
		}
		switch t := v.(type) {
		case nil:
			if u, ok := undecided[k]; ok {
				out = append(out, k+": "+u)
			}
		case []any:
			if len(t) == 0 {
				continue
			}
			s := make([]string, len(t))
			for i, e := range t {
				s[i] = fmt.Sprint(e)
			}
			out = append(out, k+": "+strings.Join(s, ", "))
		default:
			out = append(out, fmt.Sprintf("%s: %v", k, t))
		}
	}
	return out
}

// collect reads every place of the answer.
func collect(root *node, disp func(string) string) *facts {
	fc := &facts{spans: map[string]*span{}, functions: map[string]bool{}, disp: disp}
	for _, k := range root.kids {
		fc.asked = append(fc.asked, fc.rootText(k))
		if p, ok := k.args["place"].(string); ok && askedRoots[k.field] && fc.glance.place == "" {
			fc.glance.place = p
		}
		if name, ok := k.args["name"].(string); ok && fc.site == "" && k.field == "function" && !isLeadRoot(k) {
			if _, _, ok := splitPlace(name); ok {
				fc.site = name
			}
		}
	}
	if fc.glance.place != "" {
		fc.site = fc.glance.place
	}
	var visit func(n *node)
	visit = func(n *node) {
		fc.node(n)
		for _, k := range n.kids {
			visit(k)
		}
	}
	for _, k := range root.kids {
		visit(k)
	}
	// an asked place the answer holds no row of is still the asked line
	hasRows := map[string]bool{}
	for _, k := range root.kids {
		if p, ok := k.args["place"].(string); ok && len(k.children("rows")) > 0 {
			hasRows[p] = true
		}
	}
	for _, k := range root.kids {
		p, ok := k.args["place"].(string)
		if !ok || !askedRoots[k.field] {
			continue
		}
		file, line, ok := splitPlace(p)
		if !ok {
			continue
		}
		m := &mark{file: file, line: line, sec: secAsked, asked: true, field: k.field}
		if !hasRows[p] && k.has("total") {
			m.notes = []string{"the asked line: the graph holds no operation on it"}
		}
		fc.add(m)
	}
	return fc
}

func (fc *facts) rootText(k *node) string {
	s := k.field
	args := make(map[string]any, len(k.args))
	for a, v := range k.args {
		if t, ok := v.(string); ok {
			v = fc.disp(t) // a place or a path, as the checkout names it
		}
		args[a] = v
	}
	if a := argString(args); a != "" {
		s += "(" + a + ")"
	}
	if k.key != k.field {
		s = k.key + ": " + s
	}
	return s
}

func (fc *facts) add(m *mark) {
	m.order = fc.next()
	fc.marks = append(fc.marks, m)
}

// subject is the name of what a nested field is about: the nearest function or operation above n.
func subject(n *node) string {
	for x := n.parent; x != nil; x = x.parent {
		switch x.typ {
		case "Function":
			if v := x.str("name"); v != "" {
				return shortName(v)
			}
		case "Op":
			if v := x.str("place"); v != "" {
				return "the operation at " + v
			}
		}
	}
	return "it"
}

// ownerKey is the span key of the owner the answer gives an operation.
func ownerKey(n *node) string {
	if o := n.child("owner"); o != nil {
		if file, line, ok := splitPlace(o.str("place")); ok {
			return file + ":" + strconv.Itoa(line)
		}
	}
	return ""
}

// listOwner is the nearest Function above n with a place: the function a Block or a list row belongs to.
func listOwner(n *node) *node {
	for x := n.parent; x != nil; x = x.parent {
		if x.typ == "Function" && x.str("place") != "" {
			return x
		}
	}
	return nil
}

// label is what a value question is about: an origins answer's argument (with the parameter it binds, where the
// call's arguments are in the answer), or the result whose reach it is.
func label(n *node) string {
	for x := n; x != nil; x = x.parent {
		if x.field != "origins" && x.field != "reach" {
			continue
		}
		if x.field == "reach" {
			return "the result"
		}
		a, ok := x.args["argument"]
		if !ok {
			if op := x.parent; op != nil && op.typ == "Op" {
				if _, l, ok := splitPlace(op.str("place")); ok {
					return fmt.Sprintf("the value of the %s on line %d", op.str("op"), l)
				}
			}
			return "the value"
		}
		what := fmt.Sprintf("argument %v", a)
		if op := x.parent; op != nil && op.field == "rows" && op.parent != nil && op.parent.field == "callers" {
			// a caller's call of the asked function: the value it passes in
			for _, arg := range op.children("arguments") {
				if fmt.Sprint(arg.scalars["position"]) == fmt.Sprint(a) {
					if b := arg.children("binds"); len(b) > 0 && b[0].str("name") != "" {
						return "the value this caller passes for " + b[0].str("name")
					}
				}
			}
			return fmt.Sprintf("the value this caller passes as argument %v", a)
		}
		if op := x.parent; op != nil {
			for _, arg := range op.children("arguments") {
				if fmt.Sprint(arg.scalars["position"]) == fmt.Sprint(a) {
					if b := arg.children("binds"); len(b) > 0 && b[0].str("name") != "" {
						what += " (" + b[0].str("name") + ")"
					}
				}
			}
			if op.field == "rows" && len(op.parent.children("rows")) > 1 {
				var names []string // several calls on the line: which of them passes it
				for _, c := range op.children("callee") {
					names = append(names, shortName(c.str("name")))
				}
				if len(names) > 0 {
					what += " of the call to " + strings.Join(names, " | ")
				}
			}
		}
		return what
	}
	return "the value"
}

func (fc *facts) gapText(g *node) string {
	s := g.str("kind")
	if r := g.str("reason"); r != "" {
		s += " (" + r + ")"
	}
	if p := g.str("place"); p != "" {
		s += " at " + fc.disp(p)
	}
	return s
}

// node reads one node of the answer.
func (fc *facts) node(n *node) {
	if n.isDropped() {
		return
	}
	for _, k := range n.null {
		if verdictFields[k] {
			fc.verdicts = append(fc.verdicts, verdict{label: k + " of " + fc.selfName(n), result: "not decided", undecided: true})
		}
	}
	switch n.typ {
	case "Function":
		fc.function(n)
	case "Op":
		if n.parent != nil && n.parent.typ == "GuardedCall" {
			return // the call a caller's condition decides: named by the condition's note
		}
		fc.op(n)
	case "Condition":
		fc.condition(n)
	case "Origin":
		fc.origin(n)
	case "PathStep":
		fc.pathStep(n)
	case "Verdict":
		fc.verdict(n)
	case "Gap":
		// a list's gaps are stated with the list (the Lists block: kind, reason, how many, where), a verdict's with the
		// verdict and a call's with its callees: a gap is tied to the fact it weakens, not to a line of its own
	case "Type":
		fc.typeDecl(n)
	case "Field":
		fc.field(n)
	case "Block":
		fc.block(n)
	case "Route":
		if file, line, ok := splitPlace(n.str("place")); ok {
			note := fmt.Sprintf("route %s %s", n.str("method"), n.str("path"))
			if h := n.child("handler"); h != nil {
				note += " → " + shortName(h.str("name"))
			}
			note += middlewareText(n)
			fc.add(&mark{file: file, line: line, sec: sectionOf(n), notes: []string{note}, field: n.field})
		}
	case "CohortRow":
		fc.cohortRow(n)
	case "FunctionResult":
		fc.functionResult(n)
	default:
		if strings.HasSuffix(n.typ, "List") && n.has("total") {
			if !fc.dispatchedTo(n) {
				fc.list(n)
			}
		}
	}
}

// dispatchedTo states the functions an interface method dispatches to where the document names them only
// (functions(implements:) with no endLine, which shows no body): each by name and place. A callee with none is asked
// about because it may be an interface method and says nothing. It reports whether l is such a list, which it states whole.
func (fc *facts) dispatchedTo(l *node) bool {
	method := l.args["implements"]
	if l.field != "functions" || method == nil || !slices.Contains(l.rowFields, "place") || slices.Contains(l.rowFields, "endLine") {
		return false
	}
	var names []string
	for _, r := range l.children("rows") {
		names = append(names, fmt.Sprintf("%s (%s)", shortName(r.str("name")), fc.disp(r.str("place"))))
	}
	if len(names) == 0 {
		return true
	}
	note := fmt.Sprintf("%v dispatches to %s", shortName(fmt.Sprint(method)), strings.Join(names, ", "))
	if more := listTotal(l) - len(names); more > 0 {
		note += fmt.Sprintf(" and %d more", more)
	}
	if c, ok := l.boolean("complete"); ok && !c {
		note += "; the list is incomplete"
	}
	fc.notes = append(fc.notes, note)
	return true
}

// middlewareText is a route's middleware in the order a request runs it, where the answer selects it, with why more may
// run when the list is not all of it.
func middlewareText(route *node) string {
	if !slices.Contains(route.selected, "middleware") {
		return ""
	}
	var names []string
	for _, m := range route.children("middleware") {
		names = append(names, shortName(m.str("name")))
	}
	out := "; middleware: none"
	if len(names) > 0 {
		out = "; middleware: " + strings.Join(names, " → ")
	}
	if complete, ok := route.boolean("middlewareComplete"); ok && !complete {
		out += " (more may run"
		if open := route.strs("middlewareOpen"); len(open) > 0 {
			out += ": " + strings.Join(open, "; ")
		}
		out += ")"
	}
	return out
}

func (fc *facts) functionResult(n *node) {
	if n.child("function") != nil {
		return
	}
	if isLeadRoot(n) && len(n.children("candidates")) == 0 {
		fc.unnamed = append(fc.unnamed, fmt.Sprint(n.args["name"]))
		return
	}
	cands := n.children("candidates")
	names := n.strs("nearest")
	if isLeadRoot(n) {
		sh := &sharedName{name: fmt.Sprint(n.args["name"]), nodes: map[string]*node{}}
		for _, c := range cands {
			pl := c.str("place")
			if _, _, ok := splitPlace(pl); !ok || sh.nodes[pl] != nil {
				continue
			}
			end, _ := c.num("endLine")
			sh.nodes[pl] = c
			sh.cands = append(sh.cands, Candidate{Name: c.str("name"), Place: pl, End: end})
		}
		fc.shared = append(fc.shared, sh)
		return
	}
	switch {
	case len(cands) > 0:
		parts := make([]string, len(cands))
		for i, c := range cands {
			parts[i] = shortName(c.str("name")) + " at " + fc.disp(c.str("place"))
		}
		fc.notes = append(fc.notes, fmt.Sprintf("%s names %d functions; ask again with the place of the one you mean: %s",
			fc.rootText(n), len(cands), strings.Join(parts, "; ")))
	default:
		s := fc.rootText(n) + ": no function the graph holds is named so or spans the line"
		if len(names) > 0 {
			s += "; nearest names: " + strings.Join(names, ", ")
		}
		fc.notes = append(fc.notes, s)
	}
}

func (fc *facts) typeDecl(n *node) {
	file, line, ok := splitPlace(n.str("place"))
	if !ok {
		return
	}
	note := "declaration of type " + shortName(n.str("name"))
	if k := n.str("kind"); k != "" {
		note += " (" + k + ")"
	}
	for _, rel := range []string{"inherits", "implements"} {
		l := n.child(rel)
		if l == nil {
			continue
		}
		var names []string
		for _, r := range l.children("rows") {
			names = append(names, shortName(r.str("name")))
		}
		if more := listTotal(l) - len(names); more > 0 {
			names = append(names, fmt.Sprintf("%d more", more))
		}
		if len(names) > 0 {
			note += ", " + rel + " " + strings.Join(names, ", ")
		}
	}
	if !slices.ContainsFunc(fc.types, func(t typeDecl) bool { return t.name == n.str("name") }) {
		fc.types = append(fc.types, typeDecl{name: n.str("name"), file: file, line: line})
	}
	m := &mark{file: file, line: line, sec: secTypes, notes: []string{note}, field: n.field, own: ofAskedFunction(n.parent)}
	if f := n.child("fields"); f != nil {
		for _, r := range f.children("rows") {
			if ff, fl, ok := splitPlace(r.str("place")); ok && ff == file && fl > line {
				m.to = max(m.to, fl+1) // the line closing the declaration follows its last field
				m.fields = append(m.fields, fl)
			}
		}
	}
	fc.add(m)
}

// field is a field's declaration, with how many places read and write it; the writers are shown as code, the readers
// counted (the field's readers list gives them).
func (fc *facts) field(n *node) {
	if n.parent != nil && n.parent.parent != nil && n.parent.parent.typ == "Type" {
		return // a type's field: within the type's declaration
	}
	file, line, ok := splitPlace(n.str("place"))
	if !ok {
		return
	}
	note := "declaration of " + shortName(n.str("name"))
	if k := n.str("kind"); k != "" {
		note += " (" + k + ")"
	}
	if v := n.str("value"); v != "" {
		note += " = " + v
	}
	sec := secTypes
	if r := n.child("readers"); r != nil && slices.ContainsFunc(r.children("rows"), func(x *node) bool { return x.str("place") == fc.glance.place }) {
		sec, note = secOrigins, note+"; read on the asked line"
	}
	for _, side := range []string{"readers", "writers"} {
		l := n.child(side)
		if l == nil || n.str("kind") == "Constant" { // the compiler puts a constant's value where it is read: no read is stored
			continue
		}
		total, _ := l.num("total")
		owners := map[string]bool{}
		for _, r := range l.children("rows") {
			if o := r.child("owner"); o != nil {
				owners[o.str("name")] = true
			}
		}
		verb := map[string]string{"readers": "read", "writers": "written"}[side]
		s := fmt.Sprintf("%s at %d places", verb, total)
		if len(owners) > 0 {
			s += fmt.Sprintf(" (the %d listed in %d functions)", len(l.children("rows")), len(owners))
		}
		if c, ok := l.boolean("complete"); ok && !c {
			s += ", the list is incomplete"
		}
		note += "; " + s
	}
	m := &mark{file: file, line: line, sec: sec, notes: []string{note}, field: n.field, own: n.field == "field" && askedRow(n)}
	if root := rootField(n); root != nil && root.args["named"] != nil {
		m.initialised = n.str("kind") == "Variable" || n.str("kind") == "Constant"
	}
	for _, side := range []string{"readers", "writers"} {
		if l := n.child(side); l != nil {
			for _, r := range l.children("rows") {
				m.uses = append(m.uses, r.str("place"))
			}
		}
	}
	fc.add(m)
}

// ofAskedFunction reports whether a list is the asked function's own (function(name:) { function { <list> } }).
func ofAskedFunction(l *node) bool {
	return l != nil && l.parent != nil && l.parent.field == "function" && l.parent.parent != nil && l.parent.parent.parent != nil &&
		l.parent.parent.parent.parent == nil && !isLeadRoot(l.parent.parent)
}

func (fc *facts) function(n *node) {
	if root := rootField(n); root == nil || !isLeadRoot(root) {
		if pl := n.str("place"); pl != "" {
			fc.functions[pl] = true
		}
	} else if n.field == "candidates" {
		return // which of them the lead means is decided once the answer is read (resolveShared)
	}
	if n.field == "owner" {
		fc.spanOf(n, false) // the operation's function: its span only
		return
	}
	if n.field == "callee" && sectionOf(n) == secOwner && depth(n) >= 2 && !throughClosure(n) {
		// the asked function's calls are shown one deep, and through a closure it declares one more: the calls a
		// goroutine or a callback of it makes are its own calls too
		n.dropped = true
		return
	}
	if n.field == "callee" && n.parent.typ == "Op" && depth(n) >= 2 && sectionOf(n) != secOwner {
		// below the asked line's own callees, a callee whose calls were asked and run no repository code is a leaf
		// helper: named on its call's line, its body not shown
		if ops := n.child("ops"); ops != nil && !callsRepository(ops) {
			n.dropped = true
			return
		}
	}
	s := fc.spanOf(n, true)
	if s == nil {
		if n.field == "callee" && n.has("place") && n.str("place") == "" && !slices.Contains(fc.outside, shortName(n.str("name"))) {
			fc.outside = append(fc.outside, shortName(n.str("name")))
		}
		return
	}
	asked := n.parent.parent == nil || (n.parent.typ == "FunctionResult" && n.parent.parent.parent == nil) ||
		(n.field == "rows" && n.parent.parent != nil && n.parent.parent.parent == nil && askedRoots[n.parent.field])
	var note string
	switch {
	case n.field == "callee" && n.parent.typ == "Op":
		return // written on the call's line (op)
	case n.field == "rows" && n.parent.field == "callees":
		note = "callee of " + subject(n.parent)
	case n.field == "rows" && n.parent.field == "testedBy":
		note = "a test reaching " + subject(n.parent)
		if a, ok := n.num("asserts"); ok {
			note += fmt.Sprintf(", %d assertions", a)
		}
	case n.field == "rows" && n.parent.field == "functions" && n.parent.parent != nil && n.parent.parent.typ == "SimilarClass":
		c := n.parent.parent
		note = fmt.Sprintf("peer of %s: class %s %s", subject(c), c.str("basis"), c.str("key"))
	case n.field == "rows" && n.parent.field == "transitiveCallers":
		note = "reaches " + subject(n.parent) + " through its calls"
	case n.field == "rows" && n.parent.field == "covers":
		note = "covered by " + subject(n.parent)
	case rootField(n) != nil && isLeadRoot(rootField(n)):
		note = "named by the lead"
	case n.field == "candidates":
		note = "one of the functions the asked name names"
	case asked && n.parent.args["implements"] != nil:
		note = fmt.Sprintf("implements %v", n.parent.args["implements"])
	case asked:
		note = "the asked function"
	default:
		note = n.parent.key + " of " + subject(n.parent)
	}
	fc.add(&mark{file: s.file, line: s.start, sec: sectionOf(n), notes: []string{note}, owner: s.key(), field: n.field})
}

// callsRepository reports whether an ops list holds a call whose callee is a function of the repository.
func callsRepository(ops *node) bool {
	for _, r := range ops.children("rows") {
		for _, c := range r.children("callee") {
			if c.str("place") != "" {
				return true
			}
		}
	}
	return false
}

func (fc *facts) op(n *node) {
	file, line, ok := splitPlace(n.str("place"))
	if !ok {
		return
	}
	switch {
	case n.field == "at" && n.parent.typ == "Origin", n.field == "op" && n.parent.typ == "PathStep":
		return // written by origin and pathStep
	case n.field == "rows" && n.parent.field == "readers" && !askedAccess(n) && (!askedRow(n) || listTotal(n.parent) > fieldReadersShown):
		return // a field's readers are counted on its declaration
	case n.field == "rows" && (n.parent.field == "readers" || n.parent.field == "writers") && n.str("place") == fc.glance.place:
		return // the asked line itself
	case n.field == "rows" && n.parent.field == "callers" && fc.glance.place == n.str("place"):
		return // the asked call itself
	}
	var notes []string
	kind := n.str("op")
	isAsked := n.parent.parent != nil && n.parent.parent.parent == nil && askedRoots[n.parent.field] && n.field == "rows"
	switch {
	case isAsked && n.parent.field == "uses":
		verb := "reads it"
		if strings.Contains(kind, "Write") || kind == "Assign" || kind == "Define" {
			verb = "writes it"
		}
		notes = append(notes, merge(verb, kind))
	case isAsked:
	case n.field == "rows" && n.parent.field == "callers":
		if sectionOf(n) == secPeers {
			notes = append(notes, "another call site of "+subject(n.parent))
		} else {
			notes = append(notes, "call site of "+subject(n.parent))
		}
	case n.field == "rows" && n.parent.field == "reach":
		notes = append(notes, merge(label(n.parent)+" reaches here", kind))
	case n.field == "rows" && n.parent.field == "readers" && askedAccess(n):
		notes = append(notes, "reads "+subject2(n.parent))
	case n.field == "rows" && n.parent.field == "writers" && askedRow(n):
		notes = append(notes, "another write of "+subject2(n.parent))
	case n.field == "rows" && n.parent.field == "readers":
		notes = append(notes, "another read of "+subject2(n.parent))
	case n.field == "rows" && n.parent.field == "writers":
		notes = append(notes, "writes "+subject2(n.parent))
	case n.field == "takenAt":
		notes = append(notes, "lock taken here")
	}
	// what it calls, with whether that is all, and what its arguments bind
	callees := n.children("callee")
	var callText string
	if len(callees) > 0 || n.has("calleeComplete") {
		complete, known := n.boolean("calleeComplete")
		var names []string
		for _, c := range callees {
			s := shortName(c.str("name"))
			if p := c.str("place"); p != "" {
				s += " (" + fc.disp(p) + ")"
			} else if c.has("place") {
				s += " (outside the repository)"
			}
			names = append(names, s)
		}
		inside := slices.ContainsFunc(callees, func(c *node) bool { return c.str("place") != "" })
		switch {
		case len(names) > 0 && !inside && (!known || complete) && !isAsked:
			// a call of code outside the repository only: the line shows the call, the header names such callees
		case len(names) > 0 && known && complete:
			callText = "calls " + strings.Join(names, ", ")
			if len(names) > 1 {
				callText += fmt.Sprintf("; the callee set is complete: %d functions", len(names))
			}
		case len(names) > 0 && known:
			callText = fmt.Sprintf("calls %s; the callee set is OPEN: more may run", strings.Join(names, ", "))
		case len(names) > 0:
			callText = "calls " + strings.Join(names, ", ")
		case known && !complete:
			callText = "calls code the graph does not resolve"
		case len(names) == 0 && n.str("dispatch") == "Unresolved":
			// the answer says the callee set is complete and names none: the call's callee is not resolved, whatever
			// the completeness says (the line names it; ask it by name)
			callText = "calls code the graph does not resolve (dispatch Unresolved, no callee and no gap in the answer): ask the callee by its name"
		}
		for _, g := range n.children("calleeGaps") {
			callText += "; callee gap: " + fc.gapText(g)
		}
	}
	if d := n.str("dispatch"); d != "" && d != "Exact" && d != "Unresolved" && callText != "" {
		callText += "; dispatch " + d
		if dt := n.child("dispatchTypes"); dt != nil {
			var tn []string
			for _, t := range dt.children("rows") {
				tn = append(tn, shortName(t.str("name")))
			}
			if len(tn) > 0 {
				callText += " over " + strings.Join(tn, ", ")
			}
		}
		if d == "CandidateSet" && len(callees) > 1 {
			callText += "; each implementation listed may run"
		}
	}
	var binds, loose []string
	for _, a := range n.children("arguments") {
		var bs []string
		for _, b := range a.children("binds") {
			if !slices.Contains(bs, b.str("name")) {
				bs = append(bs, b.str("name"))
			}
		}
		if exact, ok := a.boolean("exact"); ok && !exact {
			pos, _ := a.num("position")
			switch {
			case len(bs) == 0:
				loose = append(loose, fmt.Sprintf("argument %d binds no known parameter", pos))
			default:
				loose = append(loose, fmt.Sprintf("argument %d binds one of %s", pos, strings.Join(bs, ", ")))
			}
			continue
		}
		if len(bs) > 0 {
			binds = append(binds, strings.Join(bs, "|"))
		}
	}
	if len(binds) > 0 {
		if callText != "" {
			callText += "; "
		}
		callText += "arguments bind " + strings.Join(binds, ", ")
	}
	if len(loose) > 0 {
		if callText != "" {
			callText += "; "
		}
		callText += strings.Join(loose, "; ")
	}
	if callText != "" {
		notes = append(notes, callText)
		if isAsked {
			fc.glance.calls = append(fc.glance.calls, callText)
		}
		if root := rootField(n); root != nil && root.field == "function" && !isLeadRoot(root) && n.field == "rows" &&
			n.parent.field == "ops" && n.parent.parent != nil && n.parent.parent.parent == root {
			nc := nearbyCall{text: callText}
			for _, c := range callees {
				if f, l, ok := splitPlace(c.str("place")); ok && c.has("endLine") {
					nc.callees = append(nc.callees, f+":"+strconv.Itoa(l))
				}
			}
			if fc.glance.nearby == nil {
				fc.glance.nearby = map[int]nearbyCall{}
			}
			fc.glance.nearby[line] = nc
		}
	}
	if n.field == "rows" && n.parent.field == "callers" {
		notes = append(notes, fc.ownGuards(n)...)
	}
	for _, h := range n.children("heldLocks") {
		at := ""
		if t := h.child("takenAt"); t != nil {
			at = " (taken at " + fc.disp(t.str("place")) + ")"
		}
		notes = append(notes, "lock held here"+at+sameText(h))
	}
	for _, e := range n.children("events") {
		s := "event " + e.str("kind")
		if o := e.child("object"); o != nil {
			s += " on " + o.str("name")
		}
		notes = append(notes, s)
	}
	for _, t := range n.children("storeTouches") {
		s := "store: " + t.str("mode")
		if c := t.child("collection"); c != nil {
			s += " " + c.str("name")
		}
		notes = append(notes, s)
	}
	if f := n.child("field"); f != nil && f.str("name") != "" {
		verb := "uses field "
		switch kind {
		case "FieldRead":
			verb = "reads field "
		case "FieldWrite":
			verb = "writes field "
		}
		notes = append(notes, verb+shortName(f.str("name")))
	}
	if lib := n.child("library"); lib != nil {
		for _, h := range lib.strs("hops") {
			notes = append(notes, "library rule: "+h)
		}
		for _, g := range lib.strs("gaps") {
			notes = append(notes, "library rule gap: "+g)
		}
	}
	var own, roles []string
	for _, r := range n.children("callRoles") {
		roles = append(roles, r.str("role")+" ("+r.str("kind")+")")
	}
	if len(roles) > 0 {
		own = append(own, "roles: "+strings.Join(roles, ", "))
	}
	own = append(own, scalarFacts(n, opShown)...)
	if who := whichOp(n); who != "" {
		for i := range own {
			own[i] = who + ": " + own[i]
		}
	}
	notes = append(notes, own...)
	fc.add(&mark{file: file, line: line, sec: sectionOf(n), notes: notes, owner: ownerKey(n), field: n.field, asked: isAsked})
}

// whichOp names an operation whose own facts a reader could take for another's of the same line: one that is no call by
// its kind, a call beside another call of its line by what it calls. A line's one call needs no name.
func whichOp(n *node) string {
	kind := n.str("op")
	if kind != "" && !strings.Contains(kind, "Call") {
		return kind
	}
	if n.parent == nil || !slices.ContainsFunc(n.parent.children("rows"), func(o *node) bool {
		return o != n && o.str("place") == n.str("place") && (o.str("op") == "" || strings.Contains(o.str("op"), "Call"))
	}) {
		return ""
	}
	var names []string
	for _, c := range n.children("callee") {
		names = append(names, shortName(c.str("name")))
	}
	return strings.Join(names, " | ")
}

// callerCondition reports whether n is a condition tested in a caller, some calls up: it holds for the calls it decides,
// not for every way to the line.
func callerCondition(n *node) bool {
	d, _ := n.num("distance")
	return d > 0 && n.str("kind") != "Middleware"
}

// decidesText is what a caller's condition decides: each call it names, with the side of the condition the call is on
// (Condition.calls). A document that does not ask them leaves them unsaid, never held for every call.
func (fc *facts) decidesText(n *node) string {
	var calls []string
	for _, g := range n.children("calls") {
		when, ok := g.boolean("when")
		call := g.child("call")
		if !ok || call == nil {
			continue
		}
		if t := fmt.Sprintf("the call at %s when %t", fc.disp(call.str("place")), when); !slices.Contains(calls, t) {
			calls = append(calls, t)
		}
	}
	if len(calls) == 0 {
		return "decides some of the calls on the way here; the answer does not name them"
	}
	return "decides " + strings.Join(calls, " and ")
}

// ownGuards names the conditions of its own function a call site runs under on its own line, where its function calls
// the same callee at another line too: the conditions are marked on their lines, and only this says which of them each
// call is under.
func (fc *facts) ownGuards(call *node) []string {
	guards := call.child("guards")
	if guards == nil || ownerKey(call) == "" {
		return nil
	}
	alone := true
	for _, o := range call.parent.children("rows") {
		alone = alone && (o == call || ownerKey(o) != ownerKey(call))
	}
	if alone {
		return nil
	}
	var under []string
	for _, g := range guards.children("rows") {
		when, ok := g.boolean("when")
		if !ok || g.str("kind") == "Middleware" || callerCondition(g) {
			continue
		}
		under = append(under, fmt.Sprintf("%s is %t", fc.disp(g.str("place")), when))
	}
	if len(under) == 0 {
		if slices.ContainsFunc(guards.children("rows"), callerCondition) {
			return []string{"this call runs under no condition of its own function the answer names"}
		}
		return []string{"this call runs under no condition the answer names"}
	}
	return []string{"this call runs only when " + strings.Join(under, ", ")}
}

// askedAccess reports whether n is an access of a field the document asks by its name with each access's operation
// (fields(named:) { rows { readers { rows { op } } } }): the accesses are the question, so every read is shown as every
// write is.
func askedAccess(n *node) bool {
	root := rootField(n)
	return root != nil && root.field == "fields" && root.args["named"] != nil && n.has("op")
}

func subject2(n *node) string {
	for x := n.parent; x != nil; x = x.parent {
		if x.typ == "Field" || x.typ == "StoreField" {
			return shortName(x.str("name"))
		}
	}
	return subject(n)
}

func sameText(h *node) string {
	if s := h.str("sameInstance"); s != "" {
		return ", same instance: " + s
	}
	return ""
}

func (fc *facts) condition(n *node) {
	file, line, ok := splitPlace(n.str("place"))
	if !ok {
		return
	}
	var note string
	when, hasWhen := n.boolean("when")
	kind := n.str("kind")
	d, hasDist := n.num("distance")
	switch {
	case hasWhen && kind == "Middleware":
		note = "middleware in front of the route reaching it"
	case callerCondition(n):
		note = "condition in a caller: " + fc.decidesText(n)
		if kind != "" {
			note += " (" + kind + ")"
		}
	case hasWhen:
		note = fmt.Sprintf("guard: must be %t here", when)
		if kind != "" {
			note += " (" + kind + ")"
		}
	default:
		note = "condition"
		if kind != "" {
			note += " (" + kind + ")"
		}
	}
	if hasDist && d > 0 {
		note += fmt.Sprintf(", %d call(s) up", d)
	}
	if (peerCall(n) || under(n, "writers")) && hasDist && d > 0 {
		return // a peer call site's or another write's guards up its own callers are not this site's
	}
	if askedRow(n) && n.str("place") == fc.glance.place {
		return // the asked line's own condition guards the operations after it on the line, not the line
	}
	notes := append([]string{note}, scalarFacts(n, conditionShown)...)
	if (hasWhen || callerCondition(n)) && n.parent.parent != nil && n.parent.parent.typ == "Op" && n.parent.parent.parent != nil &&
		askedRoots[n.parent.parent.parent.field] {
		g := guardRow{place: n.str("place"), kind: kind, dist: d}
		switch {
		case callerCondition(n):
			g.decides = fc.decidesText(n)
		case kind != "Middleware":
			g.when = strconv.FormatBool(when)
		}
		if !slices.ContainsFunc(fc.glance.guards, func(x guardRow) bool { return x.place == g.place }) {
			fc.glance.guards = append(fc.glance.guards, g)
		}
	}
	fc.add(&mark{file: file, line: line, sec: sectionOf(n), notes: notes, field: n.field})
}

func (fc *facts) origin(n *node) {
	at := n.child("at")
	if at == nil {
		return
	}
	file, line, ok := splitPlace(at.str("place"))
	if !ok {
		return
	}
	note := fmt.Sprintf("%s comes from here: %s", label(n), n.str("kind"))
	if v := cmp.Or(strings.Join(n.strs("inputs"), ", "), n.str("input")); v != "" {
		note += ", outside input " + v
	}
	if e := n.strs("entry"); len(e) > 0 {
		note += ", entered as " + strings.Join(e, ", ")
	}
	for _, c := range n.children("config") {
		if k := c.str("key"); k != "" {
			note += ", configuration " + k
		} else if u := c.str("unknown"); u != "" {
			note += ", configuration not known: " + u
		}
	}
	fc.add(&mark{file: file, line: line, sec: sectionOf(n), notes: []string{note}, owner: ownerKey(at), field: "origins"})
}

// pathEnd is the place a path step's path ends at: its origin's operation, or the reach row it leads to.
func pathEnd(step *node) string {
	list := step.parent
	if list == nil || list.parent == nil {
		return ""
	}
	end := list.parent
	if end.typ == "Origin" {
		if at := end.child("at"); at != nil {
			return at.str("place")
		}
		return ""
	}
	return end.str("place")
}

// crossing are the path steps whose kind changes what a line means for the value: it crosses a call there. Every
// other step is the value flowing through the line.
var crossing = map[string]string{
	"parameter ← argument": "enters as a parameter",
	"argument":             "is passed to a call",
	"result ← callee":      "comes back from a call",
	"returned value":       "is returned",
}

func (fc *facts) pathStep(n *node) {
	file, line, ok := splitPlace(n.str("place"))
	if !ok {
		return
	}
	if p := n.str("place"); p == fc.glance.place || p == pathEnd(n) {
		return // the path's start is the asked line and its end has its own note
	}
	what := label(n.parent) + " flows through here"
	note := merge(what, "")
	if c, ok := crossing[n.str("via")]; ok {
		note = merge(what, c)
	}
	if n.str("evidence") == "candidate" {
		note = merge(what, "a candidate step")
	}
	key := ""
	if op := n.child("op"); op != nil {
		key = ownerKey(op)
	}
	fc.add(&mark{file: file, line: line, sec: sectionOf(n), notes: []string{note}, owner: key, field: "path"})
}

func (fc *facts) verdict(n *node) {
	v := verdict{label: fmt.Sprintf("%s of %s", n.key, fc.subjectOf(n)), result: n.str("result"), witness: n.strs("witness")}
	if a := argString(n.args); a != "" {
		v.label = fmt.Sprintf("%s(%s) of %s", n.key, a, fc.subjectOf(n))
	}
	for _, g := range n.children("gaps") {
		v.gaps = append(v.gaps, fc.gapText(g))
	}
	for _, a := range n.children("assumed") {
		v.assumed = append(v.assumed, fmt.Sprintf("%s at %s (%s)", a.str("kind"), fc.disp(a.str("place")), strings.Join(a.strs("callee"), ", ")))
	}
	if total, ok := n.num("assumedTotal"); ok && total > 0 && len(v.assumed) == 0 { // the answer has their number where they were not asked
		v.assumed = []string{fmt.Sprintf("%d calls into code outside the graph return; ask assumed { place callee } for them", total)}
	}
	fc.verdicts = append(fc.verdicts, v)
}

// subjectOf is what a verdict is about: the operation or function it is asked on.
func (fc *facts) subjectOf(n *node) string { return fc.selfName(n.parent) }

// selfName names n, or the nearest operation or function holding it.
func (fc *facts) selfName(n *node) string {
	for x := n; x != nil; x = x.parent {
		switch x.typ {
		case "Op":
			return "the operation at " + fc.disp(x.str("place"))
		case "Function":
			return shortName(x.str("name"))
		}
	}
	return "the answer"
}

func (fc *facts) block(n *node) {
	owner := n.child("owner")
	if owner == nil {
		owner = listOwner(n)
	}
	if owner == nil {
		return
	}
	file, _, ok := splitPlace(owner.str("place"))
	if !ok {
		return
	}
	first, okf := n.num("first")
	last, okl := n.num("last")
	var note string
	switch {
	case n.str("exit") != "" && under(n, "exits"):
		note = "exit: " + n.str("exit")
		if r := n.strs("returnOrigin"); len(r) > 0 {
			note += ", returns " + strings.Join(r, ", ")
		}
	case len(n.strs("region")) > 0:
		note = strings.Join(n.strs("region"), ", ")
		if hd, ok := n.boolean("hasDefault"); ok && !hd {
			note += " with no default arm"
		}
	default:
		note = "block " + n.str("id")
	}
	line := first
	if n.str("exit") != "" && okl {
		line = last
	}
	if !okf && !okl {
		end, ok := owner.num("endLine")
		if n.str("exit") == "" || !ok {
			fc.notes = append(fc.notes, fmt.Sprintf("%s in %s: the block holds no operation, so no line", note, shortName(owner.str("name"))))
			return
		}
		// a return block with no operation is the function's end: it falls off its last line
		line, note = end, note+" (the end of the function)"
	}
	fc.add(&mark{file: file, line: line, sec: sectionOf(n), notes: []string{note}, owner: ownerKey(n), field: n.parent.field})
}

func (fc *facts) cohortRow(n *node) {
	file, line, ok := splitPlace(n.str("place"))
	if !ok {
		return
	}
	c := n.parent
	note := "cohort " + c.str("key")
	if r := n.str("reached"); r != "" {
		place, _, _ := strings.Cut(r, " ")
		note += ": its calls reach the target at " + fc.disp(place)
		if p := n.strs("path"); len(p) > 0 {
			note += fmt.Sprintf(" (a path of %d lines)", len(p))
		}
	}
	if nm := n.str("name"); nm != "" {
		note = shortName(nm) + ", " + note
	}
	fc.add(&mark{file: file, line: line, sec: secPeers, notes: []string{note}, field: "cohorts"})
}

func (fc *facts) list(n *node) {
	l := list{path: n.path(), sec: sectionOf(n)}
	l.total, _ = n.num("total")
	l.complete, _ = n.boolean("complete")
	if !n.has("complete") {
		l.complete = true
	}
	l.shown = len(n.children("rows"))
	l.hasRows = slices.Contains(n.selected, "rows")
	for _, g := range n.children("gaps") {
		l.gaps = append(l.gaps, fc.gapText(g))
	}
	fc.lists = append(fc.lists, l)
}

// mergeSep joins a note's key and item: notes of one key on one line are written once, their items listed.
const mergeSep = "\x1f"

func merge(key, item string) string { return key + mergeSep + item }

// throughClosure reports whether a callee two or more calls below the asked function is called by a closure the asked
// function declares (its depth-1 callee lies inside the asked function's lines).
func throughClosure(n *node) bool {
	root := rootField(n)
	if root == nil {
		return false
	}
	fn := root.child("function")
	if fn == nil {
		return false
	}
	file, start, ok := splitPlace(fn.str("place"))
	end, okEnd := fn.num("endLine")
	if !ok || !okEnd {
		return false
	}
	var first *node
	for x := n.parent; x != nil; x = x.parent {
		if x.field == "callee" {
			first = x
		}
	}
	if first == nil {
		return false
	}
	f, l, ok := splitPlace(first.str("place"))
	return ok && f == file && l > start && l <= end
}

// fieldReadersShown is the most readers of a field the asked line uses that a package shows as code (each another read
// of the field, a peer); a field read in more places is counted, its readers list naming them.
const fieldReadersShown = 16

func listTotal(l *node) int {
	n, _ := l.num("total")
	return n
}
