package link

import (
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/shellline"
)

// makeRule is a target of the file with its names as the file has them where the rule stands.
type makeRule struct {
	*makeTarget
	names, needs []string
	asks         []string // the variables of the environment that decide a name of needs
}

// makeRules are a file's rules, by what they are looked for by.
type makeRules struct {
	of       map[string][]*makeRule // by target, in the order make takes their needs (needsOrder)
	in       []*makeRule            // in the file's order
	patterns []*makeRule            // those of a pattern (%.o)
	suffixes []string               // the rules for an ending (.c.o) that have a recipe
	unknown  bool                   // a target's name is not known: it may be any
	runs     []string               // the commands replacing the names ran
}

// makeSpecial are the targets that are none but tell make something (§4.9): true for those that leave what a recipe
// writes, and when it runs, as it is read here. With another one a call is not read.
var makeSpecial = map[string]bool{".PHONY": true, ".SUFFIXES": true, ".PRECIOUS": true, ".DELETE_ON_ERROR": true, ".LOW_RESOLUTION_TIME": true,
	".SILENT": true, ".EXPORT_ALL_VARIABLES": true, ".NOTPARALLEL": true, ".POSIX": true,
	".DEFAULT": false, ".IGNORE": false, ".INTERMEDIATE": false, ".NOTINTERMEDIATE": false, ".SECONDARY": false, ".SECONDEXPANSION": false,
	".ONESHELL": false, ".WAIT": false}

// rules are the file's rules, their targets and needs expanded where each stands.
func (m *maker) rules() *makeRules {
	out := &makeRules{of: map[string][]*makeRule{}}
	for i := range m.file.targets {
		t := &m.file.targets[i]
		n := m.limit(t.at, t.after)
		name := m.expandAt(t.name, n, t.at)
		out.runs = append(out.runs, name.runs...)
		m.decides(name.names())
		r := &makeRule{makeTarget: t, names: makeWords(name.text)}
		for _, need := range t.needs {
			w := m.expandAt(need, n, t.at)
			out.runs = append(out.runs, w.runs...)
			r.needs, r.asks = append(r.needs, makeWords(w.text)...), append(r.asks, w.names()...)
		}
		out.in = append(out.in, r)
		for _, n := range r.names {
			switch {
			case makeUnknown(n):
				out.unknown = true
			case strings.IndexByte(n, '%') >= 0: // a pattern
				out.patterns = append(out.patterns, r)
			default:
				_, special := makeSpecial[n]
				if !special && makeHidden(n) && len(t.recipe) > 0 {
					out.suffixes = append(out.suffixes, n)
				}
				out.of[n] = append(out.of[n], r)
			}
		}
	}
	for n, of := range out.of { // the needs of the rule that has the recipe come first
		k := slices.IndexFunc(of, func(r *makeRule) bool { return len(r.recipe) > 0 })
		if k > 0 {
			out.of[n] = append([]*makeRule{of[k]}, slices.Delete(slices.Clone(of), k, k+1)...)
		}
	}
	return out
}

// decides records that the variables named, which the environment may set, decide which lines run.
func (m *maker) decides(names []string) {
	for _, n := range names {
		m.decide[n] = true
	}
}

// makeWords are the names of a text, without the ./ make takes off.
func makeWords(text string) []string {
	out := strings.Fields(text)
	for i, w := range out {
		for {
			rest, ok := strings.CutPrefix(w, "./")
			if rest = strings.TrimLeft(rest, "/"); !ok || rest == "" {
				break
			}
			w = rest
		}
		out[i] = w
	}
	return out
}

// makeUnknown reports a name that is not the name of one target: a part of it no file says, or make reads it as the names
// of files (*.c), an archive's member, an escape or the mark of targets made together (a b &: c).
func makeUnknown(name string) bool {
	return shellline.Varies(name) || strings.ContainsAny(name, "*?[]~\\()&:;|")
}

// makeHidden reports a name with a dot first and no slash: never the default goal, a rule of it one for an ending.
func makeHidden(name string) bool { return name[0] == '.' && strings.IndexByte(name, '/') < 0 }

// makePattern reports that pattern t (%.o) fits a name. The directory of the name is not part of what a pattern without
// a slash is compared with.
func makePattern(t, name string) bool {
	before, after, pattern := strings.Cut(t, "%")
	if strings.IndexByte(t, '/') < 0 {
		name = name[strings.LastIndexByte(name, '/')+1:]
	}
	return pattern && len(name) > len(before)+len(after) && strings.HasPrefix(name, before) && strings.HasSuffix(name, after)
}

// own are the assignments of rs that hold for target name alone, those for a pattern that fits it first. Which of several patterns counts
// is not read: when says so.
func (rs *makeRules) own(name string) (out []makeVariable) {
	for _, p := range rs.patterns {
		if slices.ContainsFunc(p.names, func(n string) bool { return n == name || makePattern(n, name) }) {
			for _, v := range p.own {
				v.when = true
				out = append(out, v)
			}
		}
	}
	for _, r := range rs.of[name] {
		for _, v := range r.own {
			v.after = r.after
			out = append(out, v)
		}
	}
	return out
}

// scoped is by with the assignments of rs that hold for target name alone. One that is not read as make does leaves its variable unsaid, and m notes its line.
func (m *maker) scoped(rs *makeRules, name string, by *maker) *maker {
	own := rs.own(name)
	if len(own) == 0 || m.spent.spend(16*(len(m.named)+len(by.named)+len(own)), m.at) {
		return by
	}
	alone, out := m.apart(), by.apart() // its line is read without the variables of the targets that need it
	for _, v := range own {
		if word := strings.LastIndexAny(v.name, " \t"); word >= 0 { // export, override or private before the name
			v.name, v.when = v.name[word+1:], true
		}
		line := m.limit(v.at, v.after)
		if v.op == "?=" && !v.when {
			set, known := alone.sets(&v, line, len(m.file.variables))
			if set && known {
				continue
			}
			v.op, v.when = "=", !known
		}
		if v.op == "+=" && !shellline.Varies(v.name) {
			set := alone.named[v.name]
			v.late = len(set) == 0 || set[len(set)-1] < len(m.file.variables) || alone.file.variables[set[len(set)-1]].late
		}
		v.when = v.when || !alone.follows(&v, line, out)
		if v.when && !slices.Contains(m.unfollowed, v.at) {
			m.unfollowed = append(m.unfollowed, v.at)
		}
		alone.assign(v)
		out.assign(v)
	}
	return out
}

// apart is m with a list of assignments of its own, for more to be added.
func (m *maker) apart() *maker {
	file := *m.file
	file.variables = slices.Clip(file.variables)
	out := &maker{file: &file, call: m.call, tool: m.tool, there: m.there, spent: m.spent, at: m.at, decide: m.decide, may: m.may, unnamed: slices.Clip(m.unnamed), absent: m.absent,
		named: make(map[string][]int, len(m.named)), held: map[makeRead]makeHeld{}, last: map[string]makeHeld{}, below: map[makeRead]bool{}}
	for n, is := range m.named {
		out.named[n] = slices.Clip(is)
	}
	return out
}

// assign adds v after the assignments of m, which is apart.
func (m *maker) assign(v makeVariable) {
	m.file.variables = append(m.file.variables, v)
	m.until = len(m.file.variables) + 1
	m.names(len(m.file.variables) - 1)
	clear(m.held)
	clear(m.last)
}

// sets reports whether the variable of v, an assignment of one target, has a value at v's line, where ?= looks: from outside, or by one of
// the file's assignments before it, the first line ones, or an earlier one of the target, from own on. known is false where that is not decided.
func (m *maker) sets(v *makeVariable, line, own int) (set, known bool) {
	if shellline.Varies(v.name) || len(m.unnamed) > 0 || len(m.absent) > 0 {
		return false, false
	}
	_, inEnv := m.call.env[v.name]
	_, isPreset := m.tool.preset[v.name]
	if inEnv || isPreset || v.name == "CURDIR" || v.name == "MAKE" || v.name == "PWD" {
		return true, true
	}
	known = true
	for _, i := range m.named[v.name] {
		if i < own && i >= line {
			continue
		}
		if !m.file.variables[i].when {
			return true, true
		}
		known = false
	}
	return false, known
}

// follows reports that assignment v of one target, after the file's first line ones, whose others before it m has after all the file's, gives what make gives it. One
// replaced where it is read is so only where neither what the file sets after it nor the variables of the targets that need it, which in
// has, would change it.
func (m *maker) follows(v *makeVariable, line int, in *maker) bool {
	switch {
	case v.when, v.as != "", shellline.Varies(v.name), makeOwn[v.name], v.name == "" || v.name[0] == '.':
		return false
	case v.op == "=", v.late:
		return true
	case v.op == ":=", v.op == "+=":
		all := len(m.file.variables)
		there, end := m.expandAt(v.value, line, v.at), m.expandAt(v.value, all, v.at)
		return there.text == end.text && end.text == in.expandAt(v.value, len(in.file.variables), v.at).text
	}
	return false
}

// phony are the targets that are no files.
func (rs *makeRules) phony() map[string]bool {
	out := map[string]bool{}
	for _, r := range rs.of[".PHONY"] {
		for _, n := range r.needs {
			out[n] = out[n] || !r.when
		}
	}
	return out
}

// plain reports that nothing in the file or the call changes how make reads its rules or runs their lines from what is
// read here: everything that would is named, in makeSpecial, makeSettable and makeQuiet.
func (m *maker) plain(rs *makeRules) bool {
	for name := range rs.of {
		if leaves, special := makeSpecial[name]; special && !leaves {
			return false
		}
	}
	for _, r := range rs.of[".SUFFIXES"] { // an ending without a dot takes a target from the default goals
		if slices.ContainsFunc(r.needs, func(n string) bool { return n[0] != '.' }) {
			return false
		}
	}
	for _, name := range makeOutside {
		if _, given := m.call.given[name]; given {
			return false
		}
		if _, set := m.call.env[name]; set && name != "SHELL" && name != "CURDIR" && name != "MAKE" { // make takes no shell from there
			return false
		}
	}
	for name := range m.call.given {
		if name == "" || name[0] == '.' || shellline.Varies(name) {
			return false
		}
	}
	for name, is := range m.named {
		if !makeOwn[name] && name != "MAKE" && (name == "" || name[0] != '.' || name == ".DEFAULT_GOAL") {
			continue
		}
		for _, i := range is {
			if v := &m.file.variables[i]; !makeSettable(name, v) {
				return false
			}
		}
	}
	return len(m.unnamed) == 0
}

// makeOutside are the variables of a call or its environment that make takes options, assignments, files or its shell
// from.
var makeOutside = []string{"MAKE", "MAKEFLAGS", "GNUMAKEFLAGS", "MFLAGS", "MAKEFILES", "MAKEOVERRIDES", "SHELL", "CURDIR", "MAKELEVEL",
	"MAKECMDGOALS", "MAKEFILE_LIST", "SUFFIXES"}

// makeSettable reports an assignment of one of make's own variables that leaves what a recipe writes as it is read here: a
// shell whose lines are read, and options that change nothing.
func makeSettable(name string, v *makeVariable) bool {
	switch name {
	case "SHELL":
		return makeShells[strings.TrimSpace(v.value[strings.LastIndexByte(v.value, '/')+1:])]
	case "MAKEFLAGS":
		return !slices.ContainsFunc(makeFlags(v), func(flag string) bool { return !makeQuiet[flag] && !makeJobs[flag] })
	}
	return false
}

// makeFlags are the options an assignment gives make, without their numbers.
func makeFlags(v *makeVariable) []string {
	out := strings.Fields(v.value)
	for i := range out {
		flag, _, _ := strings.Cut(out[i], "=")
		out[i] = strings.TrimRight(flag, "0123456789")
	}
	return out
}

// jobs reports that the file has make run targets beside each other.
func (m *maker) jobs() bool {
	return slices.ContainsFunc(m.named["MAKEFLAGS"], func(i int) bool {
		return slices.ContainsFunc(makeFlags(&m.file.variables[i]), func(flag string) bool { return makeJobs[flag] })
	})
}

// elsewhere reports that make looks for a target in other directories too (§4.5.1).
func (m *maker) elsewhere() bool {
	for _, name := range []string{"VPATH", "GPATH"} {
		_, given := m.call.given[name]
		_, set := m.call.env[name]
		if given || set || len(m.named[name]) > 0 {
			return true
		}
	}
	return false
}

// lines are the lines a call of the targets runs, those of the targets they need first, each target once (GNU make manual
// §9.2), expanded, without make's own marks (@, -, +). all is false when something else may run: a target no rule names
// and no file is, one a pattern's recipe fits, one written twice, one the directory holds a
// file of (make runs it only when it is older than what it needs), or a line below a conditional.
func (m *maker) lines(targets ...string) (out []makeLine, all bool) {
	return m.linesOf(m.rules(), m, targets)
}

// linesOf is lines over the rules rs of the file, which m reads, where by has the variables of the target that needs them. What a line sets for
// one target counts in its recipe and in those of what it needs (§6.11).
func (m *maker) linesOf(rs *makeRules, by *maker, targets []string) (out []makeLine, all bool) {
	all = !rs.unknown
	phony, elsewhere := rs.phony(), m.elsewhere()
	seen := map[string]bool{}
	var visit func(name string, by *maker) // by has the variables of the targets that need it
	visit = func(name string, by *maker) {
		if seen[name] {
			return
		}
		seen[name] = true
		if makeUnknown(name) {
			all = false
			return
		}
		before, held := len(out), !phony[name] && (m.there(name) || elsewhere)
		of := slices.DeleteFunc(slices.Clone(rs.of[name]), func(r *makeRule) bool { return r.variables })
		by = m.scoped(rs, name, by)
		var recipe *makeRule
		fitted := false
		m.spent.spend(len(rs.patterns), m.at)
		for _, p := range rs.patterns {
			for _, n := range p.names {
				if makePattern(n, name) {
					fitted = fitted || len(p.recipe) > 0
				}
			}
		}
		for _, r := range of {
			if r.when || r.double && len(of) > 1 || len(r.recipe) > 0 && recipe != nil {
				all = false
				return
			}
			if len(r.recipe) > 0 {
				recipe = r
			}
		}
		if recipe == nil && !phony[name] { // a rule of make's own, or one for an ending, may make it
			all = all && !fitted && len(rs.suffixes) == 0 && !slices.ContainsFunc(m.tool.sources, func(end string) bool { return m.there(name + end) })
		}
		if len(of) == 0 {
			all = all && held // a file it needs, which no rule makes
			return
		}
		for _, r := range of {
			m.decides(r.asks)
			for _, n := range r.needs {
				visit(n, by)
			}
		}
		needs := func(r *makeRule) bool { return len(r.needs) > 0 }
		if recipe == nil || before == 0 && !phony[name] && !elsewhere && m.sure != nil && !slices.ContainsFunc(of, needs) && m.sure(name) {
			return // nothing to run, or it is there and needs nothing: make does not make it again
		}
		first := len(out)
		var runs []string
		for _, l := range recipe.recipe {
			if l.when {
				all = false
				continue
			}
			by.target = name
			text := by.expandAt(l.text, len(by.file.variables), l.at)
			by.target = ""
			m.changes = m.changes || by.changes
			runs = append(runs, text.runs...)
			passes := makePasses(l.text)
			for _, t := range m.linesIn(text) {
				marks := len(t.text) - len(strings.TrimLeft(t.text, "@-+ \t"))
				rest := t.slice(marks, len(t.text))
				for _, a := range t.asks {
					if a.j < marks { // what else the environment gives stands before the command, or is it
						rest = rest.askingAt(0, 0, a.name)
					}
				}
				out = append(out, makeLine{text: t.text[marks:], asks: rest.asks, at: l.at, target: name, file: !phony[name],
					before: before, held: held, passes: passes || makePasses(t.text), by: by})
			}
		}
		if len(out) > first {
			out[first].runs = runs // make replaces the variables of every line before the first runs
		}
	}
	for _, t := range targets {
		visit(t, by)
	}
	return out, all
}

// makePasses reports a line whose failure make passes over: a dash among the marks before it (§5.5).
func makePasses(line string) bool {
	return strings.IndexByte(line[:len(line)-len(strings.TrimLeft(line, "@-+ \t"))], '-') >= 0
}

// linesIn are the lines make runs of one line of a recipe, each in a shell of its own: a variable may hold several. A
// line that ends in a backslash goes on in the next.
func (m *maker) linesIn(t makeText) []makeText {
	var out []makeText
	from := 0
	for i := range len(t.text) {
		if t.text[i] == '\n' && (i-len(strings.TrimRight(t.text[:i], "\\")))%2 == 0 {
			if m.spent.spend(16*len(t.asks), m.at) {
				return out
			}
			out, from = append(out, t.slice(from, i)), i+1
		}
	}
	return append(out, t.slice(from, len(t.text)))
}

// goal are the targets a call that names none runs: the one .DEFAULT_GOAL names, else the first one that is no pattern and
// has no dot first, or a slash after it (§2.3). nil when a conditional or a name not known decides it.
func (m *maker) goal(rs *makeRules) []string {
	if is := m.named[".DEFAULT_GOAL"]; len(is) > 0 { // the rules before it set it too: only what replaces that is read
		v := &m.file.variables[is[len(is)-1]]
		if v.when || v.as != "" || v.op != "=" && v.op != ":=" {
			return nil
		}
		limit := len(m.file.variables)
		if v.op == ":=" {
			limit = is[len(is)-1]
		}
		t := m.expandAt(v.value, limit, v.at)
		m.decides(t.names())
		if words := makeWords(t.text); len(words) == 1 {
			return words
		}
		return nil
	}
	for _, r := range rs.in {
		if r.variables {
			continue
		}
		for _, n := range r.names {
			switch {
			case r.when, makeUnknown(n):
				return nil
			case !makeHidden(n) && strings.IndexByte(n, '%') < 0:
				return []string{n}
			}
		}
	}
	return nil
}
