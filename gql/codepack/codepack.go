// Package codepack renders a graph answer as code a model can read: the places the answer names, read from a
// checkout, grouped by the function that holds them, each fact the document selected written on the line it belongs
// to. The document is the selection: what a package shows is
// what its document asks, typed by the schema. Rendering reads the answer only: it never asks the graph.
package codepack

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// DefaultBodyLines is the longest body a package shows whole when it is not the asked function: a body of 120
// lines is about 5 KB, so a package of the asked function, three callee bodies and their facts stays near 30 KB.
const DefaultBodyLines = 120

// wholeSections are the sections whose functions are shown whole (under BodyLines): the code under question, what
// its calls run, the functions a lead names, the function's other callees and its peers. The others show the lines the answer names, in windows.
var wholeSections = map[section]bool{secAsked: true, secCallees: true, secDeep: true, secNamed: true, secOwner: true, secPeers: true}

// OwnerBodyLines is the longest body of the asked function's other callees shown whole: a lead at a site is often about
// another call of the same function, and a judge compares the bodies; a longer one is its signature, doc and the lines
// its own facts name.
const OwnerBodyLines = 40

// narrowSections show only the lines the answer names, with no lines around them: an origin path's steps, a guard, a
// route's registration, a declaration are one line each (a type its declaration's lines).
var narrowSections = map[section]bool{secState: true, secOrigins: true, secGuards: true, secReach: true, secTypes: true}

// InitWindow is the lines either side of the asked line shown when the only function holding it is a module's or
// package's initialiser longer than BodyLines: its body is the whole file's top level, and the lines around the
// asked one are the code under question.
const InitWindow = 40

// initKinds are the function kinds of a module's, package's or type's initialiser scope.
var initKinds = map[string]bool{"PackageInit": true, "InitFunc": true}

// Window is the lines shown either side of a marked line of a body shown in windows, before a budget narrows it.
const Window = 3

// Input is one package to render.
type Input struct {
	Document string // the GraphQL document asked
	Answer   []byte // its JSON response {data, errors}
	Checkout Checkout
	// Digests are the generation's File.digest by graph path (ParseDigests of DigestDocument's answer): a file whose
	// bytes differ is not shown; a file with none is shown, marked not verified.
	Digests map[string]string
	// Libraries are the files that are a library's copy in the checkout, by graph path (LibraryFiles of the same
	// answers): a budget cuts their bodies before any body of the repository's own code.
	Libraries map[string]bool
	// LeadFiles are the lead's files besides the asked line's (graph paths): a function they declare is meant before
	// another of its name.
	LeadFiles []string
	// Changes are the pull request's changed and removed lines; nil: none were given, and the package says so.
	Changes *Changes
	// Budget is the most bytes the package may hold (0: none); BodyLines the longest body shown whole when it is not
	// the asked function (0: DefaultBodyLines).
	Budget    int
	BodyLines int
	// Off are the parts switched off (SectionNames): a variant of one answer rendered with them left out, stated in its
	// header. SiteWindow > 0 shows the asked function as windows of that many lines around its marked lines.
	Off        []string
	SiteWindow int
	// WholeTests shows the tests reaching the asked function whole (under BodyLines): a package about tests asks for
	// their bodies; any other shows a test as the lines it reaches the code from.
	WholeTests bool
}

// Changes are a pull request's lines by graph path: the head lines it added or changed, and its removals (nil: not
// given, and the package says so).
type Changes struct {
	Changed map[string][]int
	Removed map[string][]Removal
}

// Removal is a run of removed lines: the head line it sits after (0: the file's start) and its text when known.
type Removal struct {
	After int      `json:"after"`
	Lines []string `json:"lines,omitempty"`
}

// ParseChanges reads a changed-lines file: the review's vcs.DiffLines JSON ({"changed_lines": {path: [line]},
// "deleted_at": {path: [line]}}) with, optionally, "removed": {path: [{"after": n, "lines": [text]}]} giving the
// removed text. Paths are taken as written and prefixed with prefix (a repository's paths as the graph names them).
func ParseChanges(b []byte, prefix string) (*Changes, error) {
	var raw struct {
		Changed   map[string][]int     `json:"changed_lines"`
		DeletedAt map[string][]int     `json:"deleted_at"`
		Removed   map[string][]Removal `json:"removed"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("reading the changed lines: %w", err)
	}
	c := &Changes{Changed: map[string][]int{}, Removed: map[string][]Removal{}}
	for p, ls := range raw.Changed {
		c.Changed[prefix+p] = ls
	}
	for p, rs := range raw.Removed {
		c.Removed[prefix+p] = rs
	}
	for p, ls := range raw.DeletedAt {
		for _, l := range ls {
			if !slices.ContainsFunc(c.Removed[prefix+p], func(r Removal) bool { return r.After == l }) {
				c.Removed[prefix+p] = append(c.Removed[prefix+p], Removal{After: l})
			}
		}
	}
	return c, nil
}

// Files are the graph paths whose text a package of this answer shows, sorted: the files whose digests the caller
// asks (DigestDocument) before rendering.
func Files(document string, answer []byte) ([]string, error) {
	root, _, err := parse(document, answer)
	if err != nil {
		return nil, err
	}
	fc := collect(root, func(p string) string { return p })
	seen := map[string]bool{}
	for _, s := range fc.spans {
		seen[s.file] = true
	}
	for _, m := range fc.marks {
		seen[m.file] = true
	}
	for _, sh := range fc.shared {
		for _, c := range sh.cands {
			if f, _, ok := splitPlace(c.Place); ok {
				seen[f] = true
			}
		}
	}
	for _, v := range fc.verdicts {
		for _, w := range v.witness {
			if f, _, ok := witnessPlace(w); ok {
				seen[f] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for f := range seen {
		out = append(out, f)
	}
	slices.Sort(out)
	return out, nil
}

// Related are the files every place of the answer names, sorted: those a package shows and those of the functions it
// names only (a type's users, a call's callees). A consumer's scope rule reads them: a package relates its subject to
// code in these files.
func Related(document string, answer []byte) ([]string, error) {
	root, _, err := parse(document, answer)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var visit func(n *node)
	visit = func(n *node) {
		if f, _, ok := splitPlace(n.str("place")); ok {
			seen[f] = true
		}
		for _, k := range n.kids {
			visit(k)
		}
	}
	visit(root)
	out := make([]string, 0, len(seen))
	for f := range seen {
		out = append(out, f)
	}
	slices.Sort(out)
	return out, nil
}

// DigestDocument is the one document asking the generation's digest and class of each file: an alias per file.
func DigestDocument(files []string) string {
	if len(files) == 0 {
		return ""
	}
	return "{ " + strings.Join(DigestFields(files), " ") + " }"
}

// DigestFields are DigestDocument's fields, one per file: a reader that bounds a document's size asks them in pages.
func DigestFields(files []string) []string {
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = fmt.Sprintf("f%d: files(in: %s) { rows(first: 64) { path digest class } }", i, strconv.Quote(f))
	}
	return out
}

// DigestRows is one field's answer: the files under its path with their digests.
type DigestRows struct {
	Rows []DigestRow `json:"rows"`
}

// DigestRow is one file: its digest and its class, null where the generation records none (Class also where a package
// was saved without it).
type DigestRow struct {
	Path   string  `json:"path"`
	Digest *string `json:"digest"`
	Class  *string `json:"class"`
}

// LibraryFiles are the files the answers class as a library's copy (Input.Libraries).
func LibraryFiles(answers map[string]DigestRows) map[string]bool {
	out := map[string]bool{}
	for _, l := range answers {
		for _, r := range l.Rows {
			if r.Class != nil && *r.Class == "Vendored" {
				out[r.Path] = true
			}
		}
	}
	return out
}

// Digests are the files' digests by path, for the paths the answers hold one of.
func Digests(answers map[string]DigestRows) map[string]string {
	out := map[string]string{}
	for _, l := range answers {
		for _, r := range l.Rows {
			if r.Digest != nil {
				out[r.Path] = *r.Digest
			}
		}
	}
	return out
}

// ParseDigests reads DigestDocument's answer: each file's digest by path, for the paths the answer holds one of.
func ParseDigests(answer []byte) (map[string]string, error) {
	rows, err := ParseDigestRows(answer)
	if err != nil {
		return nil, err
	}
	return Digests(rows), nil
}

// ParseDigestRows reads DigestDocument's answer whole: what Digests and LibraryFiles read.
func ParseDigestRows(answer []byte) (map[string]DigestRows, error) {
	var res struct {
		Data   map[string]DigestRows `json:"data"`
		Errors []answerError         `json:"errors"`
	}
	if err := json.Unmarshal(answer, &res); err != nil {
		return nil, fmt.Errorf("reading the digests: %w", err)
	}
	if len(res.Errors) > 0 {
		return nil, fmt.Errorf("the digests document was answered with errors: %s", res.Errors[0].Message)
	}
	return res.Data, nil
}

// ParseSavedDigests reads a saved package's digests: DigestDocument's rows by alias, as they are saved now, or each
// file's digest by path, as they were before the rows held the file's class. Of those no file's class is known, so
// LibraryFiles of them is empty and a budget cuts the package as it did when it was saved. A file of neither form, or
// of both, is an error.
func ParseSavedDigests(b []byte) (map[string]DigestRows, error) {
	var saved map[string]json.RawMessage
	if err := json.Unmarshal(b, &saved); err != nil {
		return nil, err
	}
	if saved == nil {
		return nil, errors.New("no digests: neither rows by alias nor digests by path")
	}
	rows, byPath := map[string]DigestRows{}, map[string]string{}
	for k, v := range saved {
		var digest *string
		if json.Unmarshal(v, &digest) == nil && digest != nil {
			byPath[k] = *digest
			continue
		}
		var l DigestRows
		if err := json.Unmarshal(v, &l); err != nil || l.Rows == nil {
			return nil, fmt.Errorf("%s: neither a digest nor the rows of one file's question", k)
		}
		rows[k] = l
	}
	if len(byPath) == 0 {
		return rows, nil
	}
	if len(rows) > 0 {
		return nil, errors.New("digests by path and rows by alias in one file")
	}
	for p, digest := range byPath {
		rows[p] = DigestRows{Rows: []DigestRow{{Path: p, Digest: &digest}}}
	}
	return rows, nil
}

// Render is the package of one answer.
func Render(in Input) (string, error) {
	root, errs, err := parse(in.Document, in.Answer)
	if err != nil {
		return "", err
	}
	p := &pack{in: in, root: root, fc: collect(root, func(pl string) string {
		if f, l, ok := splitPlace(pl); ok {
			return fmt.Sprintf("%s:%d", in.Checkout.Display(f), l)
		}
		return in.Checkout.Display(pl)
	}), files: map[string]file{}, errs: errs}
	if p.in.BodyLines <= 0 {
		p.in.BodyLines = DefaultBodyLines
	}
	p.notAsked = notAsked(in.Document)
	for _, o := range in.Off {
		if !slices.Contains(SectionNames, o) {
			return "", fmt.Errorf("codepack: no part %q to switch off (the parts: %s)", o, strings.Join(SectionNames, ", "))
		}
		p.off = append(p.off, o)
		if s, ok := sectionByName[o]; ok {
			p.offSecs = p.offSecs.with(s)
		}
	}
	p.resolveShared()
	p.assign()
	levels := budgetLevels(p.cutOrderOf(), slices.ContainsFunc(p.units, func(u *unit) bool { return u.library }))
	var out string
	for i, lv := range levels {
		out = p.write(lv)
		if in.Budget <= 0 || len(out) <= in.Budget {
			out = p.refill(out, lv)
			break
		}
		if i == len(levels)-1 {
			out = fmt.Sprintf("NOTE: this package is %d bytes, %d over its budget of %d: the asked site, its marked lines and the verdicts are never cut.\n",
				len(out), len(out)-in.Budget, in.Budget) + out
		}
	}
	if in.Budget <= 0 {
		out += p.writeFellows(0)
	} else if room := in.Budget - len(out); room > 0 {
		out += p.writeFellows(room)
	}
	return out + p.writeOpenNames(), nil
}

// notAsked are the document's "# not asked: …" comment lines: what the document's author states the graph cannot
// answer for this package, and why.
func notAsked(document string) []string {
	var out []string
	for _, l := range strings.Split(document, "\n") {
		l = strings.TrimSpace(l)
		if rest, ok := strings.CutPrefix(l, "# not asked:"); ok {
			out = append(out, strings.TrimSpace(rest))
		}
	}
	return out
}

// level is how much of a package is shown: the window around marked lines, the sections whose bodies are shown in
// windows and those left out (bit sets of sections), the same two of the bodies in a library's copy, and whether the
// asked functions are windowed too.
type level struct {
	window      int
	windowed    sections
	dropped     sections
	libWindowed sections
	libDropped  sections
	askedWindow bool
}

func (lv level) windows(u *unit) bool {
	return lv.windowed.has(u.sec) || u.library && lv.libWindowed.has(u.sec)
}

func (lv level) leavesOut(u *unit) bool {
	return lv.dropped.has(u.sec) || u.library && lv.libDropped.has(u.sec)
}

// sections is a set of sections.
type sections uint32

func (s sections) has(x section) bool      { return s&(1<<x) != 0 }
func (s sections) with(x section) sections { return s | 1<<x }

func (s sections) without(x section) sections { return s &^ (1 << x) }

const noSection = secOther + 1

// cutOrder is the order a budget cuts sections in, first cut first: a section's bodies become windows, then it is
// left out. Tests go first (a test is its name and the lines it reaches the code from, never its whole body); the
// callers with where their arguments come from (who passes the values in) and the definitions the line's values come
// from rank above peers; the bodies a judge compares rank last: the functions a lead names, the callee chain below the line's own
// callees (only bodies on the way to a marked fact are in it), the asked function's other callees, then the other
// call sites of what the line calls (measured on kubedock-208: a judge given the package without the chain's and
// the other callees' bodies could not decide the lead). The declarations of the state the asked function reads go last
// of all: they are a few lines, and what a lead at it is most often about.
var cutOrder = []section{secTests, secOther, secAfter, secGuards, secTypes, secPeers, secCallers, secReach, secOrigins, secOwner, secDeep, secNamed, secState}

// budgetLevels are the levels tried in order until a package fits: windows shrink first; then each section of
// cutOrder becomes windows and is then left out (named in one line); then what the asked line's calls run becomes
// windows; then the asked function. The asked site's marked lines, the first block and the verdicts are in every
// level. Where the package holds bodies of a library's copy (libraries), those go first, section by section in the
// same order and what the asked line's calls run last: a library's body never takes the place of the repository's.
func budgetLevels(order []section, libraries bool) []level {
	out := []level{{window: Window}}
	var libWindowed, libDropped sections
	if libraries {
		for _, s := range append(slices.Clone(order), secCallees) {
			libWindowed = libWindowed.with(s)
			out = append(out, level{window: Window, libWindowed: libWindowed, libDropped: libDropped})
			libDropped = libDropped.with(s)
			out = append(out, level{window: Window, libWindowed: libWindowed, libDropped: libDropped})
		}
	}
	first := len(out)
	out = append(out, level{window: 1}, level{window: 0})
	var windowed, dropped sections
	for _, s := range order {
		windowed = windowed.with(s)
		out = append(out, level{window: 0, windowed: windowed, dropped: dropped})
		dropped = dropped.with(s)
		out = append(out, level{window: 0, windowed: windowed, dropped: dropped})
	}
	windowed = windowed.with(secCallees)
	out = append(out, level{window: 0, windowed: windowed, dropped: dropped},
		level{window: 0, windowed: windowed, dropped: dropped, askedWindow: true})
	for i := first; i < len(out); i++ {
		out[i].libWindowed, out[i].libDropped = libWindowed, libDropped
	}
	return out
}

// SectionNames are the names a package's parts are switched off by (Input.Off): the first block, the asked site, the
// verdicts and each section.
var SectionNames = []string{"glance", "site", "state", "verdicts", "callers", "callees", "deeper", "named", "owner", "values", "conditions", "reach", "after", "peers", "types", "tests", "other"}

var sectionByName = map[string]section{"site": secAsked, "state": secState, "callers": secCallers, "callees": secCallees, "deeper": secDeep, "named": secNamed, "owner": secOwner, "values": secOrigins,
	"conditions": secGuards, "reach": secReach, "after": secAfter, "peers": secPeers, "types": secTypes, "tests": secTests, "other": secOther}

// unit is what a package shows as one block: a function's span, or the marks of one file no answered function holds.
type unit struct {
	span  *span
	file  string
	marks []*mark
	sec   section
	order int
	secs  sections // every section its marks are read in: it is shown in the first one not switched off
	// callerOrd is its place among the callers' units (the first CallersWhole are shown whole)
	callerOrd int
	library   bool // its file is a library's copy, and the asked function is not a library's
}

type pack struct {
	in       Input
	root     *node
	fc       *facts
	files    map[string]file
	errs     []answerError
	notAsked []string
	units    []*unit
	off      []string // the parts switched off, as named
	offSecs  sections
	// anonHolder is the anonymous function holding the asked line inside the asked function (nil: none)
	anonHolder *span
	// callersFirst: the asked function is tiny (TinyLines), so its callers are part of the asked site: shown right
	// after it and cut last
	callersFirst bool
	// open are the lead's names nothing around the asked line decides (names.go)
	open []*openName
	// fellows are the other functions of the lead's names, in the order they are shown
	fellows []*node
}

// refill gives the sections a cut to the budget left out back what room is left, the last cut first: one section too
// large for the budget takes the others with it, and those may fit without it. The bodies of a library's copy come
// back last, into what the repository's own leave.
func (p *pack) refill(out string, lv level) string {
	try := func(levels ...level) {
		for _, l := range levels {
			if got := p.write(l); len(got) <= p.in.Budget {
				out, lv = got, l
				return
			}
		}
	}
	order := p.cutOrderOf()
	for i := len(order) - 1; i >= 0; i-- {
		if s := order[i]; lv.dropped.has(s) {
			whole, windows := lv, lv
			whole.dropped, whole.windowed = lv.dropped.without(s), lv.windowed.without(s)
			windows.dropped = lv.dropped.without(s)
			try(whole, windows)
		}
	}
	back := append(slices.Clone(order), secCallees)
	slices.Reverse(back)
	for _, s := range back {
		if lv.libDropped.has(s) && !lv.dropped.has(s) {
			whole, windows := lv, lv
			whole.libDropped, whole.libWindowed = lv.libDropped.without(s), lv.libWindowed.without(s)
			windows.libDropped = lv.libDropped.without(s)
			try(whole, windows)
		}
	}
	return out
}

func (p *pack) file(path string) file {
	f, ok := p.files[path]
	if !ok {
		f = p.in.Checkout.read(path, p.in.Digests[path])
		p.files[path] = f
	}
	return f
}

// assign puts each mark in its function: the owner the answer gives it, else the innermost answered span holding its
// line, else its file's block.
func (p *pack) assign() {
	spans := make([]*span, 0, len(p.fc.spans))
	for _, s := range p.fc.spans {
		spans = append(spans, s)
	}
	slices.SortFunc(spans, func(a, b *span) int { return cmp.Compare(a.order, b.order) })
	byFile := map[string]*unit{}
	var fileUnits []*unit
	for _, m := range p.fc.marks {
		var host *span
		if s := p.fc.spans[m.owner]; s != nil && (s.end == 0 || s.holds(m.file, m.line)) && s.file == m.file {
			host = s
		}
		if host == nil {
			for _, s := range spans {
				if s.holds(m.file, m.line) && (host == nil || s.end-s.start < host.end-host.start) {
					host = s
				}
			}
		}
		if host == nil {
			u := byFile[m.file]
			if u == nil {
				u = &unit{file: m.file, sec: noSection, order: m.order}
				byFile[m.file] = u
				fileUnits = append(fileUnits, u)
			}
			u.marks = append(u.marks, m)
			u.sec = min(u.sec, m.sec)
			continue
		}
		host.marks = append(host.marks, m)
		if m.sec < host.sec {
			host.sec, host.order = m.sec, m.order
		}
	}
	// the asked function is the innermost span holding the asked line: a line inside a method of a class inside a
	// module has every one of them as an owner, and only the innermost is the code under question
	asked := p.askedSpan(spans)
	p.statementCalls()
	stateOf := asked
	if file, line, ok := splitPlace(p.fc.site); stateOf == nil && ok {
		for _, s := range spans { // a package of one function asked by its place
			if s.holds(file, line) && !initKinds[s.kind] && (stateOf == nil || s.end-s.start < stateOf.end-stateOf.start) {
				stateOf = s
			}
		}
	}
	fileUnits = p.stateUnits(stateOf, spans, fileUnits)
	// a function declared inside another the package shows is shown in it, with a note where it is declared: an
	// anonymous one moves to the outermost span holding it, any one inside the asked function to the asked function;
	// the asked function and the spans holding it are never folded (they are shown, the outer ones around it)
	for _, s := range spans {
		if s.end == 0 || s == asked || (asked != nil && s.file == asked.file && s.start <= asked.start && asked.end <= s.end) {
			continue
		}
		var outer *span
		if asked != nil && asked.file == s.file && asked.start <= s.start && s.end <= asked.end {
			outer = asked
		}
		for _, t := range spans {
			if outer == asked && outer != nil {
				break
			}
			if t != s && t.file == s.file && t.end > 0 && t.start <= s.start && s.end <= t.end && (t.start != s.start || t.end != s.end) &&
				(outer == nil || t.end-t.start > outer.end-outer.start) {
				outer = t
			}
		}
		if outer == nil || (outer != asked && !s.anon) {
			// a named function inside another span (a method in a class or module the answer names) stays a block
			// of its own: a caller is shown as its function, not as windows of the file around it
			continue
		}
		outer.marks = append(outer.marks, s.marks...)
		outer.nested = append(outer.nested, s)
		if s.named || len(s.marks) > 0 { // a function the answer names only as an owner of nothing shown is no place
			outer.marks = append(outer.marks, &mark{file: s.file, line: s.start, sec: min(s.sec, sectionOfMarks(s.marks)),
				notes: []string{fmt.Sprintf("%s is declared here (lines %d-%d)", shortName(s.name), s.start, s.end)}})
		}
		outer.sec = min(outer.sec, s.sec)
		s.marks, s.folded = nil, true
	}
	for _, s := range spans {
		// a function the answer names with neither its end nor a place of its own to show is a name on the line
		// that calls it, not a block
		if s.folded || (len(s.marks) == 0 && !s.named) || (s.end == 0 && len(s.marks) == 0) {
			continue
		}
		p.units = append(p.units, &unit{span: s, file: s.file, marks: s.marks, sec: s.sec, order: s.order})
	}
	p.units = append(p.units, fileUnits...)
	// a unit is shown in the first of its sections not switched off (a test that also calls the function is a caller
	// and a test: a variant without callers shows it with the tests)
	for _, u := range p.units {
		u.secs = u.secs.with(u.sec)
		for _, m := range u.marks {
			u.secs = u.secs.with(m.sec)
		}
		for x := secAsked; x < noSection; x++ {
			if u.secs.has(x) && !p.offSecs.has(x) {
				u.sec = x
				break
			}
		}
	}
	if !slices.ContainsFunc(p.units, func(u *unit) bool { return u.sec == secAsked && p.in.Libraries[u.file] }) {
		for _, u := range p.units {
			u.library = u.sec != secAsked && p.in.Libraries[u.file]
		}
	}
	if asked != nil {
		p.callersFirst = asked.end-asked.start < TinyLines // its lines, end-start+1, at most TinyLines
	}
	slices.SortStableFunc(p.units, func(a, b *unit) int {
		if c := cmp.Compare(p.rank(a.sec), p.rank(b.sec)); c != 0 {
			return c
		}
		if a.sec == secCallers && (a.span == nil) != (b.span == nil) {
			// the callers come before the conditions and middleware outside every one of them
			if a.span == nil {
				return 1
			}
			return -1
		}
		if a.sec == secCallers && a.library != b.library { // the first are shown whole: the repository's own
			if a.library {
				return 1
			}
			return -1
		}
		return cmp.Compare(a.order, b.order)
	})
	n := 0
	for _, u := range p.units {
		if u.sec == secCallers && u.span != nil {
			u.callerOrd, n = n, n+1
		}
	}
}

// stateUnits moves the declarations of the state the asked function reads or writes, and of the types it is declared
// with, out of the blocks holding them (a package's initialiser, their file's other places) into a block of each file.
// One on a line its function shows for another fact stays there; the block of its file shows it when that function is
// not shown.
func (p *pack) stateUnits(asked *span, spans []*span, fileUnits []*unit) []*unit {
	if asked == nil {
		return fileUnits
	}
	isState := func(m *mark) bool {
		return m.own || slices.ContainsFunc(m.uses, func(pl string) bool {
			f, l, ok := splitPlace(pl)
			return ok && asked.holds(f, l)
		})
	}
	byFile := map[string]*unit{}
	var state []*unit
	take := func(marks []*mark, host *span) []*mark {
		var keep []*mark
		for _, m := range marks {
			if !isState(m) {
				keep = append(keep, m)
				continue
			}
			if host != nil && slices.ContainsFunc(marks, func(o *mark) bool { return o.line == m.line && !isState(o) }) {
				keep = append(keep, m)
				again := *m
				again.host, m = host, &again
			}
			m.sec = secState
			u := byFile[m.file]
			if u == nil {
				u = &unit{file: m.file, sec: secState, order: m.order}
				byFile[m.file] = u
				state = append(state, u)
			}
			u.marks = append(u.marks, m)
		}
		return keep
	}
	for _, s := range spans {
		if s == asked {
			continue
		}
		n := len(s.marks)
		if s.marks = take(s.marks, s); len(s.marks) < n && !s.named {
			s.sec = sectionOfMarks(s.marks)
		}
	}
	for _, u := range fileUnits {
		u.marks = take(u.marks, nil)
		u.sec = sectionOfMarks(u.marks)
	}
	fileUnits = slices.DeleteFunc(fileUnits, func(u *unit) bool { return len(u.marks) == 0 })
	return append(state, fileUnits...)
}

// NamedDocument is document with the functions names names asked beside it, one alias each (lead0, lead1, …): a
// package of it shows each whole, marked as named by the lead, and lists the names no function has. The aliases go
// right after the operation's opening brace.
func NamedDocument(document string, names []string) string {
	if len(names) == 0 {
		return document
	}
	var b strings.Builder
	for i, n := range names {
		fmt.Fprintf(&b, "\n  %s%d: function(name: %s) { candidates { name place endLine doc } nearest function { name place endLine doc } }",
			leadPrefix, i, strconv.Quote(n))
	}
	lines := strings.Split(document, "\n")
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "#") || !strings.Contains(t, "{") {
			continue
		}
		j := strings.Index(l, "{")
		lines[i] = l[:j+1] + b.String() + "\n" + l[j+1:]
		break
	}
	return strings.Join(lines, "\n")
}

// sectionOfMarks is the first section of marks (noSection for none).
func sectionOfMarks(marks []*mark) section {
	s := noSection
	for _, m := range marks {
		s = min(s, m.sec)
	}
	return s
}

// askedSpan is the innermost span holding the asked line (nil when the answer gives none): the asked function. The
// marks of the asked line and of the lines it holds that an outer span of the answer hosts move to it, and it is the
// asked site's block.
func (p *pack) askedSpan(spans []*span) *span {
	file, line, ok := splitPlace(p.fc.glance.place)
	if !ok {
		return nil
	}
	// the innermost named function: a closure, lambda or arrow holding the line is shown whole inside it, and named
	// in the header (an anonymous function's few lines decide nothing without the function that makes it); a
	// module's or package's initialiser is no such function: an anonymous function in it is the asked one
	var asked, inner *span
	for _, s := range spans {
		if !s.holds(file, line) {
			continue
		}
		if inner == nil || s.end-s.start < inner.end-inner.start {
			inner = s
		}
		if !s.anon && !initKinds[s.kind] && (asked == nil || s.end-s.start < asked.end-asked.start) {
			asked = s
		}
	}
	if asked == nil {
		asked = inner
	}
	if asked == nil {
		return nil
	}
	if inner != asked {
		p.anonHolder = inner
	}
	asked.sec, asked.named = secAsked, true
	for _, s := range spans {
		if s == asked || !s.holds(file, line) {
			continue
		}
		keep := s.marks[:0]
		for _, m := range s.marks {
			if asked.holds(m.file, m.line) {
				asked.marks = append(asked.marks, m)
				continue
			}
			keep = append(keep, m)
		}
		s.marks = keep
		if s.sec == secAsked { // an outer function holding the asked one: shown around it, not as the asked site
			s.sec = sectionOfMarks(s.marks)
			if s.sec == secAsked {
				s.sec = secOther
			}
		}
	}
	return asked
}

// TinyLines is the longest asked function that decides nothing alone: its callers, with what each passes, are shown
// right after it and cut last.
const TinyLines = 15

// CallerBodyLines is the longest caller shown whole (the first CallersWhole of them): a caller's path to the call is
// what the asked code runs under.
const (
	CallerBodyLines = 60
	CallersWhole    = 3
)

// rank is the order a section is shown in: the callers come right after a tiny asked function, else with what
// reaches it.
func (p *pack) rank(s section) int {
	if s == secCallers && !p.callersFirst {
		return 2*int(secReach) - 1
	}
	return 2 * int(s)
}

// statementLines is how far around the asked line a package looks for the calls of its statement when the line holds
// none: a statement continued over lines (a call chain, wrapped arguments) is placed where it begins.
const statementLines = 3

// statementCalls, when the asked line holds no call, takes the asked function's calls on the lines around it as the
// line's statement's: they are stated in the first block, and their callees are shown as what the line's calls run.
func (p *pack) statementCalls() {
	g := &p.fc.glance
	_, line, ok := splitPlace(g.place)
	if !ok || len(g.calls) > 0 || len(g.nearby) == 0 {
		return
	}
	for l := line - statementLines; l <= line+statementLines; l++ {
		nc, ok := g.nearby[l]
		if !ok {
			continue
		}
		g.stmt = append(g.stmt, fmt.Sprintf("line %d: %s", l, nc.text))
		for _, k := range nc.callees {
			if s := p.fc.spans[k]; s != nil && s.sec > secCallees {
				s.sec = secCallees
			}
		}
	}
}

// cutOrderOf is cutOrder, with a tiny asked function's callers cut last.
func (p *pack) cutOrderOf() []section {
	if !p.callersFirst {
		return cutOrder
	}
	out := slices.DeleteFunc(slices.Clone(cutOrder), func(s section) bool { return s == secCallers })
	return append(out, secCallers)
}
