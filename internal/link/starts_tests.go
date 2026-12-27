package link

import (
	"path"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
	"github.com/corbulo-ai/scrinia/internal/shellrun"
)

// The files of a project's tests, and those a pattern names.

// tests follows a call that runs a project's tests from directory dir: the configuration it loads, then the files its words name,
// else those the configuration says. Each is loaded, in an order the tool takes from the directory.
func (r *scripter) tests(p *catalog.Program, dir string, via []startPlace) {
	at, call := r.place(via), p.TestFiles
	config, home := r.configuration(p, dir, via, "the tests of the project it runs")
	if config == nil {
		return
	}
	if len(call.Unread) > 0 {
		r.gap(model.ReasonConfiguration, at, "what "+strings.Join(call.Unread, " ")+" has "+p.Name+" run besides, or not run: a plugin may add a flag, and none is read")
	}
	load := func(file string) {
		r.file(&catalog.Program{Name: p.Name, Files: []string{file}}, dir, true, via)
	}
	if len(call.Named) > 0 {
		for _, w := range call.Named {
			switch {
			case w.Exact:
				load(w.Text)
			case w.One || strings.ContainsAny(w.Text, "$`{"):
				r.gap(model.ReasonUnexpandedMacro, at, "which files it runs: "+w.Text+" decides it")
			default:
				named := r.matching(dir, w.Text, at)
				if len(named) == 0 { // the shell leaves the pattern as it is
					load(w.Text)
				}
				for _, f := range named {
					load(f)
				}
			}
		}
		return
	}
	sets, form := r.files.settings[config.source], call.Form
	tests := sets[form.Setting]
	if tests == "" {
		r.gap(model.ReasonConfiguration, at, "the tests of the project it runs: where they are was not read from "+config.source+", or is no constant there")
		return
	}
	endings := form.Endings
	if slices.Contains(form.TypedBy, path.Ext(config.source)) || sets[form.Package] != form.Version {
		endings = append(slices.Clone(endings), form.Typed...)
	}
	if sets[form.Package] != form.Version {
		r.gap(model.ReasonConfiguration, at, "which files below "+tests+" it runs: the version of "+form.Package+", or the plugins it has, decide it")
	}
	for _, f := range r.among(shellline.Join(home, tests), at, func(rel string) bool {
		return slices.Contains(endings, strings.ToLower(path.Ext(rel)))
	}) {
		load(f)
	}
}

// configuration loads the configuration of a call that runs tests, the one a flag names or the nearest at or above directory dir, and
// is where it comes from and the directory it stands in; nil, with a gap that says what is then not known, where that is not known.
func (r *scripter) configuration(p *catalog.Program, dir string, via []startPlace, what string) (from *startWay, home string) {
	at, call := r.place(via), p.TestFiles
	var names []string
	home = dir
	if w := call.Config; w.Text != "" {
		file := shellline.Join(dir, w.Text)
		if !w.Exact {
			file = ""
		}
		if file != "" {
			home, names = path.Dir(file), []string{path.Base(file)}
		} else {
			home = ""
		}
	} else {
		names = call.Form.Config
	}
	for d := range upwards(home) {
		var found []string
		for _, n := range names {
			if w := r.find(path.Join(d, n), true); !w.none {
				if from == nil {
					from = &w
				}
				found = append(found, n)
			}
		}
		if len(found) > 0 {
			if len(found) > 1 {
				r.gap(model.ReasonConfiguration, at, "which configuration "+p.Name+" reads: "+strings.Join(found, " and ")+" stand in one directory")
			}
			r.file(&catalog.Program{Name: p.Name, Files: []string{path.Join(d, found[0])}}, d, true, via)
			if !from.found || !from.file {
				return nil, "" // its gap is said
			}
			return from, d
		}
		if call.Config.Text != "" {
			break
		}
	}
	r.gap(model.ReasonConfiguration, at, what+": no configuration of "+p.Name+" is found from the directory it runs in")
	return nil, ""
}

// matching are the files the pattern of a shell names from directory dir, two stars as r.names has them.
func (r *scripter) matching(dir, pattern string, at startPlace) []string {
	n, ok := shellrun.PatternNames(pattern, shellrun.Globs{Deep: r.names == anyDirectories})
	if !ok {
		r.gap(model.ReasonUnexpandedMacro, at, "which files "+pattern+" names: the pattern is not read")
		return nil
	}
	if r.names == unsaidNames && slices.Contains(strings.Split(pattern, "/"), "**") {
		r.gap(model.ReasonConfiguration, at, "which files "+pattern+" names: the version of the client that runs the script decides how many directories two stars are")
	}
	from := shellline.Join(dir, n.From)
	var out []string
	for _, e := range r.fitting(n, from, pattern, at) {
		if !e.dir {
			out = append(out, path.Join(from, e.rel))
		}
	}
	return out
}

// fitting are the entries below directory from that n, written as pattern, names.
func (r *scripter) fitting(n *shellrun.Names, from, pattern string, at startPlace) (out []startEntry) {
	all, _ := r.entries(from, at)
	for _, e := range all {
		is, above, ok := n.Fits(e.rel)
		switch {
		case !ok:
			r.gap(model.ReasonConfiguration, at, "which files "+pattern+" names: the language of the shell decides whether "+e.rel+" is one")
		case (above || is && n.Dirs && !e.dir) && e.odd != model.SkipInvalid && e.odd != model.SkipVCSMetadata:
			r.gap(model.ReasonConfiguration, at, "which files "+pattern+" names: "+e.rel+" is a link, or was not read")
		}
		if is && (e.dir || !n.Dirs) {
			out = append(out, e)
		}
	}
	return out
}

// patternNames is what two stars alone between slashes stand for in a pattern.
type patternNames uint8

const (
	oneDirectory   patternNames = iota // as one star does: sh, and bash unless it is told otherwise
	anyDirectories                     // any number of directories, none too
	unsaidNames                        // the version of a client decides it
)

// shellOf is how the client of call reads a pattern of a script of the package in directory home.
func (r *scripter) shellOf(call *catalog.ScriptCall, home string) patternNames {
	if !call.OwnShell {
		return oneDirectory
	}
	switch sh, known := (&catalog.ScriptCall{Tool: call.Tool, Majors: call.Majors}).Around(r.manager(call, home)); {
	case !known:
		return unsaidNames
	case sh:
		return oneDirectory
	}
	return anyDirectories
}

// packaged is how a script of the package in directory home reads a pattern where nobody was found to run it: as the client its
// manifest or lock file is for has it.
func (r *scripter) packaged(home string) patternNames {
	for i := range r.rules {
		if s := r.rules[i].Scripts; s != nil && s.OwnShell {
			call := &catalog.ScriptCall{File: s.File, Lock: s.Lock, Tool: r.rules[i].Words[0], Majors: s.Majors, OwnShell: true}
			if sh, known := call.Around(r.manager(call, home)); known && !sh {
				return anyDirectories
			}
		}
	}
	return oneDirectory
}

// startEntry is a file or a directory below another, by its path from there. Odd says of one that is no plain file or directory
// what it is.
type startEntry struct {
	rel string
	dir bool
	odd model.FileSkip
}

// among are the files below directory dir that keep asks for by their path from there, in order (entries).
func (r *scripter) among(dir string, at startPlace, keep func(rel string) bool) []string {
	all, _ := r.entries(dir, at)
	var out []string
	for _, e := range all {
		if !e.dir && keep(e.rel) {
			out = append(out, path.Join(dir, e.rel))
		}
	}
	return out
}

// entries are the files and directories below directory dir, as the commands so far leave it, each after those it is in: those the
// checkout holds, with a gap for each command that may have put another there, or have taken one. ok is false where dir is not
// known to be a directory of the checkout.
func (r *scripter) entries(dir string, at startPlace) (out []startEntry, ok bool) {
	if dir == "" {
		r.gap(model.ReasonConfiguration, at, "the directory the files are looked for in")
		return nil, false
	}
	w := r.find(dir, true)
	r.doubt(w.doubts)
	if w.found && w.file {
		r.gap(model.ReasonConfiguration, at, "which files "+dir+" holds: it is no directory of the checkout")
		return nil, false
	}
	if !w.found {
		r.add(w.gap)
		return nil, false
	}
	for i := range r.steps {
		s := &r.steps[i]
		in, is := below(s.key, dir)
		if s.adds && is && in != "" && !r.tree.dirs[path.Join(w.source, in)] { // a directory it makes
			out = append(out, startEntry{rel: in, dir: true, odd: model.SkipMissing})
		}
		if is && in != "" && !s.adds {
			r.doubt([]startGap{{model.ReasonUnexpandedMacro, s.last(), "which files " + dir + " holds: this command writes below it"}})
		}
	}
	if r.built {
		r.gap(model.ReasonConfiguration, at, "which files "+dir+" holds: other steps of the image may put more there")
	}
	for i, held := range []map[string]bool{r.tree.files, r.tree.dirs} {
		for p := range held {
			rel, in := below(p, w.source)
			if w.source == "." {
				rel, in = p, p != "."
			}
			if in && rel != "" {
				out = append(out, startEntry{rel: rel, dir: i == 1, odd: r.tree.odd[p]})
			}
		}
	}
	slices.SortFunc(out, func(a, b startEntry) int { return strings.Compare(a.rel, b.rel) })
	return out, true
}
