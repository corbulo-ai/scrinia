package link

import (
	"path"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// startPackages are the packages a build names with one word (./...) from directory dir: it writes a file for each program among them.
type startPackages struct {
	word, dir string
	form      *catalog.PackageTestForm
	unsaid    bool // a variable gives the command words that may name others too
}

// packagesAt is a word that names packages from a directory of the checkout, packagesNamed those it names: by the name the program made of each
// would have, their directories in the checkout, with why they are not all known.
type packagesAt struct{ dir, word string }

type packagesNamed struct {
	dirs map[string][]string
	why  startGap
}

// inCheckout is the directory the checkout is taken to be at while the packages are looked for.
const inCheckout = "/checkout"

// named are the packages p names where its directory is dir of the checkout.
func (t *tree) named(p *startPackages, dir string) packagesNamed {
	k := packagesAt{dir, p.word}
	if out, ok := t.packs[k]; ok {
		return out
	}
	above := func(from, name string) string {
		for d := from; ; d = path.Dir(d) {
			if t.files[path.Join(d, name)] {
				return d
			}
			if d == "." {
				return ""
			}
		}
	}
	out := packagesNamed{dirs: map[string][]string{}}
	home := above(dir, p.form.Module)
	if home == "" {
		out.why = startGap{why: model.ReasonConfiguration, read: "the packages " + p.word + " names: no " + p.form.Module + " is found from " + dir}
	} else {
		of := &testModule{form: p.form, home: path.Join(inCheckout, home), joined: above(home, p.form.Workspace) != "", nested: map[string]bool{}, holds: map[string][]string{}}
		if t.module != nil {
			of.name = t.module(path.Join(home, p.form.Module))
		}
		var all []startEntry
		for f := range t.files {
			if home == "." {
				all = append(all, startEntry{rel: f})
			} else if rel, in := strings.CutPrefix(f, home+"/"); in {
				all = append(all, startEntry{rel: rel})
			}
		}
		of.read(all)
		var dirs []string
		dirs, out.why = of.packages(path.Join(inCheckout, dir), p.word)
		for _, d := range dirs {
			name := p.form.Program(path.Join(of.name, d))
			if of.name == "" && d == "." {
				out.why = startGap{why: model.ReasonConfiguration, read: "how the program of " + home + " is named: its " + p.form.Module + " names no module that is read"}
				continue
			}
			out.dirs[name] = append(out.dirs[name], path.Join(home, d))
		}
	}
	if t.packs == nil {
		t.packs = map[packagesAt]packagesNamed{}
	}
	t.packs[k] = out
	return out
}

// programOf is where path want, rel below the directory step s writes programs in, comes from: the package among those s names whose program
// has the name. ok is false where s writes none of it. before is where a path comes from before the step.
func (t *tree) programOf(s *startStep, want, rel string, program bool, before func(string) startWay) (w startWay, ok bool) {
	if path.Dir(rel) != "." { // below the directory
		return w, false
	}
	gap := func(g startGap) (startWay, bool) {
		g.at, g.read = s.last(), "what this command writes at "+want+": "+g.read
		return startWay{gap: g}, true
	}
	from := before(s.packages.dir)
	if !from.found || from.file {
		return gap(startGap{why: model.ReasonConfiguration, read: "the packages it builds are those of " + s.packages.dir + ", and no step says what of the checkout is there"})
	}
	named := t.named(s.packages, from.source)
	dirs, programs := named.dirs[rel], []string(nil)
	if len(dirs) > 1 && t.isProgram != nil { // the others are packages, of which a build writes nothing
		if programs = slices.DeleteFunc(slices.Clone(dirs), func(d string) bool { return !t.isProgram(d) }); len(programs) > 0 {
			dirs = programs
		}
	}
	// of is the program made of the package in directory d of the checkout.
	of := func(d string) startWay {
		at := s.packages.dir
		if rel, in := strings.CutPrefix(d+"/", from.source+"/"); in || from.source == "." {
			at = path.Join(at, rel)
		} else { // a word that leads out of the directory (../...)
			w, _ := gap(startGap{why: model.ReasonConfiguration, read: "the package " + d + " is above the directory it runs in"})
			return w
		}
		w := s.through(before(at))
		w.file = true // what the command makes, whatever its source is
		return w
	}
	switch {
	case len(dirs) == 0 && named.why.why == model.ReasonInvalid:
		return w, false
	case len(dirs) == 0:
		return gap(named.why)
	case !program:
		return startWay{gap: startGap{model.ReasonGeneratedCodeAbsent, s.at, "the source " + want + ", which a command makes"}}, true
	case len(dirs) > 1:
		w, _ = gap(startGap{why: model.ReasonConfiguration, read: "it is made of one of the packages of that name: " + strings.Join(dirs, " and ")})
		for _, d := range programs {
			if e := of(d); e.found {
				w.either = append(w.either, e)
			}
		}
	default:
		if w = of(dirs[0]); !w.found {
			return w, true
		}
	}
	if s.packages.unsaid {
		w.doubts = append(slices.Clip(w.doubts), startGap{model.ReasonUnexpandedMacro, s.last(), "whether this command builds " + rel + " of another package: a variable gives it words that are not known"})
	}
	if named.why.why != model.ReasonInvalid {
		named.why.at = s.last()
		w.doubts = append(slices.Clip(w.doubts), named.why)
	}
	return w, true
}
