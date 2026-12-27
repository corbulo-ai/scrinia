package link

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/shellline"
)

// makeText is a text of a makefile with its variables replaced, and what replacing them says of it.
type makeText struct {
	text string
	// asks are the parts of the text that a variable of the environment make is started in would replace, where it is
	// set there, or one a file that is not there sets (makeMay): which it is, the files do not say.
	asks []makeAsk
	runs []string // the commands the shell runs while the text is replaced ($(shell …)), whose files are theirs to write
}

// makeAsk is the part of a text from i up to j that the variable name decides.
type makeAsk struct {
	i, j int
	name string
}

// unsaid stands for a part of a text no file says: a dollar, so that the shell line holding it is not exact there
// (shellline.Word.Exact).
const unsaid = "$X"

// unsets is how a line of a shell takes back what one before it, or the call of the shell, set.
const unsets = "set +"

// add appends t to the text b builds.
func (t *makeText) add(b *strings.Builder, u makeText) {
	for _, a := range u.asks {
		t.asks = append(t.asks, makeAsk{a.i + b.Len(), a.j + b.Len(), a.name})
	}
	t.runs = append(t.runs, u.runs...)
	b.WriteString(u.text)
}

// slice is the part of the text from i up to j.
func (t makeText) slice(i, j int) makeText {
	out := makeText{text: t.text[i:j]}
	for _, a := range t.asks {
		if a.i <= j && a.j >= i {
			out.asks = append(out.asks, makeAsk{max(a.i, i) - i, min(a.j, j) - i, a.name})
		}
	}
	return out
}

// names are the variables asked, each once.
func (t makeText) names() []string {
	var out []string
	for _, a := range t.asks {
		out = append(out, a.name)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// asking is the text, all of it for the variable name to decide too.
func (t makeText) asking(name string) makeText { return t.askingAt(0, len(t.text), name) }

// askingAt is the text, its part from i up to j for the variable name to decide too.
func (t makeText) askingAt(i, j int, name string) makeText {
	t.asks = append(slices.Clip(t.asks), makeAsk{i, j, name})
	return t
}

// makeWork is the most a step's calls of make may cost to read, in bytes of text made from the makefile. A makefile whose
// variables or calls repeat each other can state a text no computer holds in a few lines; one that make runs cannot, for
// each line of a recipe is one argument of a shell, and the kernel refuses an argument longer than 128 KiB
// (MAX_ARG_STRLEN). The bound is 256 such lines: 32 MiB, replaced in about a tenth of a second.
const makeWork = 256 * (128 << 10)

// makeLeast is what a call of make, or a file it includes, costs at least, in the bytes of makeWork: the tables of one take
// about as long to fill as that much text takes to replace.
const makeLeast = 4 << 10

// makeSpent is what reading a step's calls has cost so far, and the place of the makefile where that passed makeWork.
type makeSpent struct {
	bytes int
	over  bool
	at    startPlace
}

// spend counts n bytes at the place given; it reports that there is no more to spend.
func (s *makeSpent) spend(n int, at startPlace) bool {
	if s.over {
		return true
	}
	if s.bytes += n; s.bytes > makeWork {
		s.over, s.at = true, at
	}
	return s.over
}

// maker expands the variables of one makefile for one call (GNU make manual §6).
type maker struct {
	file    *makeFile
	call    makeCall
	tool    makeTool
	there   func(name string) bool // the directory make runs in holds something of the name, or may
	sure    func(name string) bool // it holds it for certain when the call starts; nil where that is not asked
	spent   *makeSpent
	at      startPlace       // the line being read
	target  string           // the target whose recipe is read, "" for any other text
	changes bool             // a text read changes the makefile's own variables or rules, or a file, when it is replaced
	decide  map[string]bool  // the variables of the environment that decide which lines run
	named   map[string][]int // the assignments by the variable they set, in order
	unnamed []int            // the assignments of a variable whose name is not known
	absent  []int            // the files that may set any variable (makeAbsent), as assignments
	may     map[string]makeMay
	held    map[makeRead]makeHeld
	last    map[string]makeHeld
	below   map[makeRead]bool // the variables being expanded: one that refers to itself has no value
	until   int               // the text being read is the same up to this many assignments

	unfollowed []startPlace // the assignments of single targets that are not read as make does

	included []makeIncluded // the files the makefile names to include, in order
	runs     []string       // the commands replacing those names ran
}

// makeRead is a variable as it is read after the first limit assignments of the file.
type makeRead struct {
	name  string
	limit int
}

// makeHeld is a variable's value, the same after from assignments and up to until.
type makeHeld struct {
	from, until int
	value       makeText
}

func newMaker(f *makeFile, c makeCall) *maker {
	m := &maker{file: f, call: c, there: func(string) bool { return false }, spent: &makeSpent{}, decide: map[string]bool{}, may: map[string]makeMay{},
		named: map[string][]int{}, held: map[makeRead]makeHeld{}, last: map[string]makeHeld{}, below: map[makeRead]bool{}, until: len(f.variables) + 1}
	m.names(0)
	return m
}

// names notes what variable each assignment of the file from the first on sets.
func (m *maker) names(first int) {
	for i := first; i < len(m.file.variables); i++ { // a name may be made of the variables before it
		name := m.file.variables[i].name
		if m.file.variables[i].op == makeAbsent {
			m.absent = append(m.absent, i)
			continue
		}
		if shellline.Varies(name) {
			name = strings.TrimSpace(m.expand(name, i).text)
		}
		if shellline.Varies(name) {
			m.unnamed = append(m.unnamed, i)
			continue
		}
		m.named[name] = append(m.named[name], i)
	}
}

// variable is the value of the variable named name once the file is read.
func (m *maker) variable(name string) string { return m.read(name, len(m.file.variables)).text }

// read is the value of the variable named name once the first limit assignments of the file are read: the command
// line's, then the file's as they leave it, then the environment's, and empty for one nothing sets. A part no file says
// is unsaid.
func (m *maker) read(name string, limit int) makeText {
	k := makeRead{name, limit}
	if h, ok := m.held[k]; ok {
		m.until = min(m.until, h.until)
		return h.value
	}
	if h, ok := m.last[name]; ok && h.from <= limit && limit < h.until {
		m.until = min(m.until, h.until)
		return h.value
	}
	if m.below[k] {
		return makeText{text: unsaid}
	}
	m.below[k] = true
	outer := m.until
	m.until = len(m.file.variables) + 1
	for _, is := range [][]int{m.named[name], m.unnamed, m.absent} {
		if n := sort.SearchInts(is, limit); n < len(is) {
			m.until = min(m.until, is[n]+1)
		}
	}
	v := m.value(name, limit)
	delete(m.below, k)
	h := makeHeld{limit, m.until, v}
	m.held[k], m.last[name] = h, h
	m.until = min(m.until, outer)
	return v
}

// makeOwn are the variables make sets itself, whose value these files do not say (§6.14).
var makeOwn = map[string]bool{"MAKEFLAGS": true, "MAKEFILE_LIST": true, "MAKECMDGOALS": true, "MAKELEVEL": true, "MAKEOVERRIDES": true,
	"MAKE_RESTARTS": true, "MAKE_TERMOUT": true, "MAKE_TERMERR": true, "MAKEFILES": true, "MFLAGS": true, "GNUMAKEFLAGS": true, "SHELL": true,
	"MAKE_COMMAND": true, "MAKE_VERSION": true, "MAKE_HOST": true, "SUFFIXES": true}

func (m *maker) value(name string, limit int) makeText {
	if makeOwn[name] || name != "" && name[0] == '.' || strings.Trim(name, "0123456789") == "" { // make's own, or an argument of a call
		return makeText{text: unsaid}
	}
	is := m.named[name][:sort.SearchInts(m.named[name], limit)]
	unnamed := len(m.unnamed) > 0 && m.unnamed[0] < limit
	if unnamed || slices.ContainsFunc(is, func(i int) bool { return m.file.variables[i].as != "" }) {
		return makeText{text: unsaid} // override and private hold for the assignments after them too
	}
	if given, ok := m.call.given[name]; ok {
		return m.outside(name, given)
	}
	// What the variable is before the file sets it.
	text, set, asked := makeText{}, true, false
	simple := false // what is added to the value is replaced at once
	env, inEnv := m.call.env[name]
	preset, isPreset := m.tool.preset[name]
	switch {
	case name == "CURDIR":
		text.text, simple = m.call.dir, true
	case inEnv:
		text = m.outside(name, env)
	case name == "MAKE":
		text.text = "make"
	case name == "PWD": // the shell sets it to the directory it starts make in
		text.text = m.call.dir
	case isPreset:
		text.text = preset
	default:
		set = false
	}
	// The last assignment that does not add to what is there is where its value starts.
	first := 0
	for k := len(is) - 1; k > 0; k-- {
		if v := &m.file.variables[is[k]]; v.when || v.op != "?=" && v.op != "+=" {
			first = k
			break
		}
	}
	var raw []string // what is added to text, as written: it is replaced where the variable is read
	for _, i := range is[first:] {
		v := &m.file.variables[i]
		switch {
		case v.when, v.op != "?=" && v.op != "+=" && v.op != "=" && v.op != ":=": // there or not; a command's
			text, set, simple, raw, asked = makeText{text: unsaid}, true, true, nil, false
		case v.op == "?=":
			if !set {
				raw, set, asked = []string{v.value}, true, true
			}
		case v.op == "+=" && simple && !v.late:
			text = m.joined(text, m.expandAt(v.value, i, v.at))
		case v.op == "+=":
			asked = asked || !set
			raw, set = append(raw, v.value), true
		case v.op == ":=":
			text, set, simple, raw, asked = m.expandAt(v.value, i, v.at), true, true, nil, false
			text.runs = nil // they ran where the file was read
		default:
			text, raw, set, simple, asked = makeText{}, []string{v.value}, true, false, false
		}
	}
	switch {
	case !set && (m.call.open || len(m.file.unread) > 0):
		return makeText{text: unsaid} // a file it includes may set it
	case !set:
		return m.mayBe(name, makeText{}.asking(name), -1, limit)
	case len(raw) > 0:
		added := raw[0] // the space after a value is part of it
		if len(raw) > 1 {
			added = strings.TrimSpace(strings.Join(raw, " "))
		}
		text = m.joined(text, m.expandAt(added, limit, m.file.variables[is[len(is)-1]].at))
	}
	if asked {
		text = text.asking(name)
	}
	from := -1 // the assignment that replaces whatever a file before it set
	if len(is) > 0 {
		if v := &m.file.variables[is[first]]; v.op != "?=" && v.op != "+=" {
			from = is[first]
		}
	}
	return m.mayBe(name, text, from, limit)
}

// makeAbsent is the operator of an assignment that stands for a file the makefile includes where it is there, and the
// checkout does not hold: name is the file's. It may set any variable.
const makeAbsent = "absent"

// makeMay is a variable a file that is not there may set: the file by the name the makefile has for it, and the place of
// the directive.
type makeMay struct {
	name, file string
	at         startPlace
}

// mayBe is value t of the variable name, asking each absent file after the assignment from and before limit. What such a
// file sets is taken to be no variable make sets itself.
func (m *maker) mayBe(name string, t makeText, from, limit int) makeText {
	if name == "MAKE" || name == "CURDIR" {
		return t
	}
	for _, i := range m.absent {
		if i <= from || i >= limit {
			continue
		}
		v := &m.file.variables[i]
		ask := name + " " + v.name + " " + v.at.path + ":" + strconv.Itoa(int(v.at.line)) // no variable of an environment make reads has a space
		m.may[ask] = makeMay{name, v.name, v.at}
		t = t.asking(ask)
	}
	return t
}

// outside is a value from outside the file. make replaces the variables in it as in a value of the file: one with a
// dollar is not read.
func (m *maker) outside(name, value string) makeText {
	if shellline.Varies(value) {
		value = unsaid
	}
	t := makeText{text: value}
	for _, n := range m.call.asks[name] {
		t = t.asking(n)
	}
	return t
}

// joined is a value with another added to it.
func (m *maker) joined(a, b makeText) makeText {
	if a.text == "" && len(a.asks) == 0 {
		return b
	}
	if m.spent.spend(len(a.text)+16*len(a.asks), m.at) {
		return makeText{text: unsaid}
	}
	var out makeText
	var s strings.Builder
	out.add(&s, a)
	if a.text != "" { // else it is empty where the environment does not set it
		s.WriteByte(' ')
	}
	out.add(&s, b)
	out.text = s.String()
	return out
}

// expandAt is expand for a text at a place of the file.
func (m *maker) expandAt(text string, limit int, at startPlace) makeText {
	outer := m.at
	m.at = at
	t := m.expand(text, limit)
	m.at = outer
	return t
}

// expand replaces the references of text, read after the first limit assignments (GNU make manual §6.1): $$ is a dollar
// for the shell.
func (m *maker) expand(text string, limit int) makeText {
	var out makeText
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		if text[i] != '$' || i+1 == len(text) {
			b.WriteByte(text[i])
			continue
		}
		i++
		end := byte(0)
		switch text[i] {
		case '$':
			b.WriteByte('$')
			continue
		case '(':
			end = ')'
		case '{':
			end = '}'
		}
		part, n := text[i:i+1], 0 // $X
		if end != 0 {
			if n = closing(text[i:], end); n < 0 {
				b.WriteString(unsaid)
				break
			}
			part = text[i+1 : i+n]
		}
		u := m.reference(part, limit)
		if m.spent.spend(len(u.text)+16*(len(u.asks)+len(u.runs)), m.at) {
			return makeText{text: unsaid}
		}
		out.add(&b, u)
		i += n
	}
	out.text = b.String()
	return out
}

// makeChanging are make's functions that do more than give a text: they set variables, add rules or write files (§8).
var makeChanging = map[string]bool{"eval": true, "file": true, "guile": true}

// reference is what a reference of the text inside stands for: a variable, or a call of one of make's functions, of
// which only the one that prints the directory and those that print a message are read. What a call does beside giving a
// text is kept.
func (m *maker) reference(inside string, limit int) makeText {
	name := makeText{text: inside}
	if shellline.Varies(inside) {
		name = m.expand(inside, limit)
	}
	function, rest, called := strings.Cut(strings.ReplaceAll(name.text, "\t", " "), " ")
	switch {
	case called:
		rest = strings.TrimSpace(rest)
		out := makeText{text: unsaid, runs: name.runs}
		switch {
		case makeChanging[function]:
			m.changes = true
		case function == "info" || function == "warning": // it prints its text, and is replaced by nothing (§8.13)
			return makeText{runs: name.runs}
		case function == "shell" && rest == "pwd":
			return makeText{text: m.call.dir}
		case function == "shell":
			out.runs = append(out.runs, rest)
		case function == "call":
			f, _, _ := strings.Cut(rest, ",")
			out.runs = append(out.runs, m.read(strings.TrimSpace(f), limit).runs...)
		}
		return out
	case strings.ContainsAny(name.text, ":"): // a value with its endings changed
		of, _, _ := strings.Cut(name.text, ":")
		return makeText{text: unsaid, runs: append(name.runs, m.read(of, limit).runs...)}
	case inside == "@" && m.target != "" && len(m.below) == 0: // in a variable's value it is another for each target, and a value is kept
		return makeText{text: m.target}
	case name.text == "" || strings.ContainsAny(name.text, "$@<^?*+%|"): // a name not known, a rule's own variable
		return makeText{text: unsaid, runs: name.runs}
	}
	v := m.read(name.text, limit)
	if len(name.asks) > 0 || len(name.runs) > 0 { // another name would be another variable
		v.runs = append(slices.Clip(v.runs), name.runs...)
		for _, n := range name.names() {
			v = v.asking(n)
		}
	}
	return v
}

// limit is how many of the file's assignments stand before a place of it: a rule's targets and needs are read there.
func (m *maker) limit(p startPlace, after int) int {
	if m.file.joined {
		return after
	}
	return m.file.before(p.line)
}

// closing is where the bracket s starts with ends; -1 when it does not.
func closing(s string, end byte) int {
	depth := 0
	for i := range len(s) {
		switch s[i] {
		case s[0]:
			depth++
		case end:
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}
