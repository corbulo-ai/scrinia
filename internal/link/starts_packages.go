package link

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
)

// The tests of packages a command names: the packages are stored, and their functions are the reader's to list.

// startTests are the tests one command runs: the directories of the checkout holding the packages, their test files, and which functions of them.
type startTests struct {
	dirs, files              []string
	names, skips, benchmarks string
	tags, host               []string
}

// add adds t to r as what row of its starts runs.
func (t *startTests) add(r *model.StartRecord, in *model.Interner, row uint32) {
	or := func(text string) model.StrIx {
		if text == "" {
			return model.NoStr
		}
		return in.Intern(text)
	}
	run := uint32(len(r.Tests.Start))
	r.Tests.Start, r.Tests.Names, r.Tests.Skips = append(r.Tests.Start, row), append(r.Tests.Names, or(t.names)), append(r.Tests.Skips, or(t.skips))
	r.Tests.Benchmarks, r.Tests.Tags = append(r.Tests.Benchmarks, or(t.benchmarks)), append(r.Tests.Tags, or(strings.Join(t.tags, ",")))
	r.Tests.Host = append(r.Tests.Host, or(strings.Join(t.host, ",")))
	for _, d := range t.dirs {
		r.TestDirs.Run, r.TestDirs.Dir = append(r.TestDirs.Run, run), append(r.TestDirs.Dir, in.Intern(d))
	}
}

// packageTests follows a call that runs the tests of the packages its words name, from directory dir.
func (r *scripter) packageTests(p *catalog.Program, dir string, via []startPlace) {
	call, at := p.Packages, r.place(via)
	if call.Nothing {
		return
	}
	for _, w := range call.Unsaid {
		r.gap(model.ReasonUnexpandedMacro, at, "which tests "+p.Name+" runs: a variable decides "+w)
	}
	if call.Runner != "" {
		r.gap(model.ReasonOutsideCode, at, "whether the tests run: they are handed to "+call.Runner)
	}
	t := r.whichTests(call, at)
	of, source, ok := r.moduleOf(call.Form, dir, at, "the packages whose tests "+p.Name+" runs")
	if !ok {
		return
	}
	dirs := map[string]bool{}
	named := call.Named
	if len(named) == 0 && len(call.Unsaid) == 0 {
		named = []catalog.CommandWord{{Text: ".", Exact: true}}
	}
	for _, n := range named {
		found, why := of.packages(dir, n.Text)
		if why.why != model.ReasonInvalid {
			r.gap(why.why, at, why.read)
		}
		for _, d := range found {
			dirs[d] = true
		}
	}
	for _, d := range slices.Sorted(maps.Keys(dirs)) {
		if len(of.holds[d]) == 0 {
			continue // it has no test
		}
		t.dirs = append(t.dirs, path.Join(source, d))
		for _, f := range of.holds[d] {
			t.files = append(t.files, path.Join(source, f))
		}
	}
	if len(t.dirs) > 0 {
		r.loads = append(r.loads, startLoad{tests: t, via: via})
	}
}

// moduleOf is the module directory dir is in, as the commands so far leave it, and its directory in the checkout. ok is false where it is not
// known: what is then a gap of the command at the place at.
func (r *scripter) moduleOf(form *catalog.PackageTestForm, dir string, at startPlace, what string) (of *testModule, source string, ok bool) {
	home := r.nearest(dir, form.Module)
	if home == "" {
		r.gap(model.ReasonConfiguration, at, what+": no "+form.Module+" is found from the directory it runs in")
		return nil, "", false
	}
	of = &testModule{form: form, home: home, joined: r.nearest(home, form.Workspace) != "", nested: map[string]bool{}, holds: map[string][]string{}}
	w := r.find(home, true)
	if m := r.files.manifests[path.Join(w.source, form.Module)]; m != nil {
		of.name = m.name
	}
	all, ok := r.entries(home, at)
	if !ok {
		return nil, "", false
	}
	of.read(all)
	return of, w.source, true
}

// packageRun follows a call that makes the program of one package and runs it, from directory dir.
func (r *scripter) packageRun(p *catalog.Program, dir string, via []startPlace) {
	call, at := p.Run, r.place(via)
	if call.Nothing {
		return
	}
	for _, w := range call.Unsaid {
		r.gap(model.ReasonUnexpandedMacro, at, "which program "+p.Name+" runs: a variable decides "+w)
	}
	if call.Runner != "" {
		r.gap(model.ReasonOutsideCode, at, "whether the program runs: it is handed to "+call.Runner)
	}
	var paths []string
	switch {
	case len(call.Files) > 0 && dir == "":
		r.gap(model.ReasonConfiguration, at, "the directory "+call.Files[0]+" is looked for in")
		return
	case len(call.Files) > 0:
		for _, f := range call.Files {
			paths = append(paths, shellline.Join(dir, f))
		}
	case call.Package == "":
		return // a variable decides it, and that is said
	case call.Outside():
		r.gap(model.ReasonOutsideCode, at, "what "+call.Package+" does: it is a package of another module, at a version of its own")
		return
	default:
		of, _, ok := r.moduleOf(call.Form, dir, at, "the package whose program "+p.Name+" runs")
		if !ok {
			return
		}
		dirs, why := of.packages(dir, call.Package)
		if why.why != model.ReasonInvalid {
			r.gap(why.why, at, why.read)
		}
		for _, d := range dirs {
			paths = append(paths, path.Join(of.home, d))
		}
	}
	var ways []startWay
	for _, p := range paths {
		w := r.find(p, true)
		r.doubt(w.doubts)
		if !w.found {
			r.add(w.gap)
			continue
		}
		ways = append(ways, w)
	}
	if len(ways) > 1 { // of files one holds the main function; of a pattern only a program counts
		if programs := slices.DeleteFunc(slices.Clone(ways), func(w startWay) bool { return !r.tree.isProgram(w.source) }); len(programs) > 0 {
			ways = programs
		}
		if len(ways) > 1 {
			var names []string
			for _, w := range ways {
				names = append(names, w.source)
			}
			r.gap(model.ReasonConfiguration, at, "which program "+p.Name+" runs: its words name several, and it runs none of several: "+strings.Join(names, ", "))
			return
		}
	}
	for _, w := range ways {
		r.loads = append(r.loads, startLoad{way: w, via: via, program: true})
	}
}

// whichTests is which functions of its packages call runs, with a gap at the place at for each word that does not say it.
func (r *scripter) whichTests(call *catalog.PackageTestCall, at startPlace) *startTests {
	t := &startTests{host: call.Form.Host}
	for _, o := range []struct {
		word *catalog.CommandWord
		flag string
		into *string
	}{{call.Names, call.Form.Names, &t.names}, {call.Skips, call.Form.Skips, &t.skips}, {call.Benchmarks, call.Form.Benchmarks, &t.benchmarks}} {
		if o.word == nil {
			continue
		}
		if _, err := catalog.NewTestChoice(o.word.Text, "", "", nil, nil); !o.word.Exact || err != nil {
			r.gap(model.ReasonUnexpandedMacro, at, "which tests run: "+o.flag+" "+o.word.Text+" is not known, or no pattern")
			continue
		}
		*o.into = o.word.Text
	}
	if call.None {
		t.names, t.benchmarks = catalog.NoTest, ""
	}
	for _, w := range call.Tags {
		if !w.Exact {
			r.gap(model.ReasonUnexpandedMacro, at, "which test files are built: a variable decides "+call.Form.Tags+" "+w.Text)
			t.tags = append(t.tags, catalog.OpenTag)
			continue
		}
		t.tags = append(t.tags, strings.FieldsFunc(w.Text, func(c rune) bool { return c == ',' || c == ' ' })...)
	}
	return t
}

// nearest is the nearest directory at or above dir that holds a file of the name, "" for none.
func (r *scripter) nearest(dir, name string) string {
	for d := range upwards(dir) {
		if w := r.find(path.Join(d, name), true); !w.none {
			r.doubt(w.doubts)
			return d
		}
	}
	return ""
}

// testModule is what one module holds, by the paths from its directory home: per directory with a source file the test files, and the
// directories that are modules of their own; joined says that a workspace may have those among the packages a pattern names.
type testModule struct {
	form       *catalog.PackageTestForm
	home, name string
	joined     bool
	nested     map[string]bool
	holds      map[string][]string
}

func (m *testModule) read(all []startEntry) {
	for _, e := range all {
		dir, base := path.Dir(e.rel), path.Base(e.rel)
		switch {
		case e.dir:
		case base == m.form.Module && dir != ".":
			m.nested[dir] = true
		case !strings.HasSuffix(base, m.form.Source) || base[0] == '.' || base[0] == '_':
		case strings.HasSuffix(base, m.form.Tests):
			m.holds[dir] = append(m.holds[dir], e.rel)
		default:
			m.holds[dir] = append([]string{}, m.holds[dir]...)
		}
	}
}

// other reports a directory that belongs to a module below this one.
func (m *testModule) other(dir string) bool {
	for d := range upwards(dir) {
		if m.nested[d] { // never ".", its own (read)
			return true
		}
	}
	return false
}

// packages are the directories of the packages a word names for a command that runs in directory dir, and why they are not all known.
func (m *testModule) packages(dir, word string) (dirs []string, why startGap) {
	unknown := func(because string) startGap {
		return startGap{why: model.ReasonConfiguration, read: "the packages " + word + " names: " + because}
	}
	pattern := ""
	switch first, _, _ := strings.Cut(word, "/"); {
	case word == m.form.All:
		return nil, unknown("those its packages are made with are among them")
	case strings.HasSuffix(word, m.form.Source):
		return nil, unknown("files make a package of their own")
	case first == "" || first == "." || first == "..":
		at := shellline.Join(dir, word)
		rel, in := below(at, m.home)
		if !in && at != m.home {
			return nil, unknown("they are not in the module of " + m.form.Module)
		}
		pattern = path.Clean(rel)
	case m.name != "" && (word == m.name || strings.HasPrefix(word, m.name+"/")):
		pattern = path.Clean(strings.TrimPrefix(strings.TrimPrefix(word, m.name), "/"))
	default:
		return nil, startGap{why: model.ReasonOutsideCode, read: "the packages " + word + " names: they are of another module"}
	}
	some := strings.Contains(pattern, m.form.Wildcard)
	_, is := m.form.Matches(pattern)
	for _, d := range slices.Sorted(maps.Keys(m.holds)) {
		switch {
		case !is(d):
		case !m.other(d):
			dirs = append(dirs, d)
		case m.joined || !some:
			why = unknown(fmt.Sprintf("%s is of another module, which a %s may join to this one", d, m.form.Workspace))
		}
	}
	if len(dirs) == 0 && !some && why.why == model.ReasonInvalid {
		why = unknown("no source file is there")
	}
	return dirs, why
}

// unheldTests are the test files of t the generation holds no function of, as gaps at the place at.
func (x *starter) unheldTests(t *startTests, at startPlace) (out []startGap, err error) {
	for _, f := range t.files {
		rows, err := x.g.File(f)
		if err != nil {
			return nil, err
		}
		held := false
		for _, r := range rows {
			held = held || r.Unit != model.NoIndex
		}
		if !held {
			out = append(out, startGap{model.ReasonNotBuilt, at, "the tests of " + f + ": the index holds no function of the file"})
		}
	}
	return out, nil
}
