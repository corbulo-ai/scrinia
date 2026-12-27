package link

import (
	"slices"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/shellline"
)

// makeInclude is a directive that reads other makefiles at its place: the names as written. optional says that one that is
// not there is passed over.
type makeInclude struct {
	names    string
	optional bool
	at       startPlace
}

// makeIncludes are the directives that include (§3.3), by whether a file that is not there is passed over.
var makeIncludes = map[string]bool{"include": false, "-include": true, "sinclude": true}

// makeIncluded is a file a makefile names to include: by what name, and the path make looks at.
type makeIncluded struct {
	name, path string
	absent     bool
}

// before is how many of the file's assignments stand before a line of it.
func (f *makeFile) before(line uint32) int {
	return sort.Search(len(f.variables), func(i int) bool { return f.variables[i].at.line >= line })
}

// maker reads the makefile for call c, and the files it includes where each directive stands.
func (r *makeRun) maker(c makeCall) *maker {
	file := r.file
	if len(file.includes) > 0 {
		file = &makeFile{joined: true}
	}
	m := newMaker(file, c)
	m.tool, m.there, m.spent, m.decide, m.may, m.at = r.tool, r.there, r.spent, r.decide, r.may, r.step.at
	m.sure, r.sure = r.sure, nil
	if file.joined {
		r.join(m, r.file, map[string]bool{r.path: true})
	}
	for _, at := range m.file.unread {
		if !slices.Contains(r.unread, at) {
			r.unread = append(r.unread, at)
		}
	}
	return m
}

// join adds what f holds to the makefile m reads, in the order make reads it: the lines of an included file take the place
// of the directive. within are the files being read.
func (r *makeRun) join(m *maker, f *makeFile, within map[string]bool) {
	variable, target, condition := 0, 0, 0 // the first of each not added yet
	upTo := func(line uint32) {
		// after is how many assignments make has read where line at of f stands.
		first, added := variable, len(m.file.variables)
		after := func(at startPlace) int { return added + f.before(at.line) - first }
		for ; variable < len(f.variables) && f.variables[variable].at.line < line; variable++ {
			m.file.variables = append(m.file.variables, f.variables[variable])
		}
		m.names(added)
		for ; target < len(f.targets) && f.targets[target].at.line < line; target++ {
			t := f.targets[target]
			t.after = after(t.at)
			m.file.targets = append(m.file.targets, t)
		}
		for ; condition < len(f.conditions) && f.conditions[condition].at.line < line; condition++ {
			l := f.conditions[condition]
			l.after = after(l.at)
			m.file.conditions = append(m.file.conditions, l)
		}
	}
	m.file.unread = append(m.file.unread, f.unread...)
	m.file.exports = append(m.file.exports, f.exports...)
	for i := range f.includes {
		d := &f.includes[i]
		upTo(d.at.line)
		names := m.expandAt(d.names, len(m.file.variables), d.at)
		m.decides(names.names())
		m.runs = append(m.runs, names.runs...)
		for _, name := range makeWords(names.text) {
			if !r.include(m, name, d, within) {
				m.file.unread = append(m.file.unread, d.at)
			}
		}
	}
	upTo(^uint32(0))
}

// include reads the file named name in the place of directive d. It reports whether what make reads there is known: a name
// is looked for in the directory make runs in, whatever file it stands in.
func (r *makeRun) include(m *maker, name string, d *makeInclude, within map[string]bool) bool {
	if makeUnknown(name) {
		return false
	}
	p := shellline.Join(m.call.dir, name)
	if within[p] {
		return false
	}
	w := r.sh.look(p, false)
	if w.none {
		m.included = append(m.included, makeIncluded{name, p, true})
		if !d.optional || len(r.sh.look(p, true).doubts) > 0 { // a command before the step may have made it
			return false
		}
		m.file.variables = append(m.file.variables, makeVariable{name: name, op: makeAbsent, at: d.at})
		m.names(len(m.file.variables) - 1)
		return true
	}
	f := r.files.makes[w.source]
	if !w.found || !w.file || len(w.doubts) > 0 || f == nil || f.prefix || r.file.prefix || r.spent.spend(makeLeast+f.size(), d.at) {
		return false // the mark of a recipe's line holds from one file to the next: each was read with its own
	}
	m.included = append(m.included, makeIncluded{name, p, false})
	within[p] = true
	r.join(m, f, within)
	delete(within, p)
	return true
}

// remakes reports that make may first make a makefile it has read, or one it did not find, and then start again (§3.5): a
// rule names it, or one for a pattern, an ending or one of make's own fits. A phony one is not made.
func (m *maker) remakes(rs *makeRules, name string, absent bool) bool {
	if rs.phony()[name] {
		return false
	}
	if _, named := rs.of[name]; named {
		return true
	}
	for _, p := range rs.patterns {
		if len(p.recipe) > 0 && (absent || len(p.needs) > 0) && slices.ContainsFunc(p.names, func(n string) bool { return makePattern(n, name) }) {
			return true
		}
	}
	return slices.ContainsFunc(rs.suffixes, func(n string) bool {
		last := n[strings.LastIndexByte(n, '.'):]
		return last == n || strings.HasSuffix(name, last)
	}) || slices.ContainsFunc(m.tool.sources, func(end string) bool { return m.there(name + end) })
}
