package link

import (
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
)

// startGap is why a program's functions are not known, or not for certain.
type startGap struct {
	why  model.Reason
	at   startPlace
	read string
}

// startWay is where a path of a build stage comes from: the path of the checkout (source, when found) with the places it
// went through, or the gap that stops it. doubts are steps written after it at a path the file does not say.
type startWay struct {
	found  bool
	file   bool // it is a file, not a directory
	source string
	places []startPlace
	gap    startGap
	none   bool        // no step of the file puts anything at the path
	build  *startBuild // the build that made it, where a rule says one
	doubts []startGap
	// either are the programs of which one is at the path, where it is not known which: the gap says why each may be it, and none is found.
	either []startWay
}

func (w startWay) through(p startPlace) startWay {
	w.places = append([]startPlace{p}, w.places...)
	either := make([]startWay, len(w.either))
	for i, e := range w.either {
		either[i] = e.through(p)
	}
	w.either = either
	return w
}

// tree is what the checkout holds: odd are those of files that are no plain ones, by what they are.
type tree struct {
	files, dirs map[string]bool
	odd         map[string]model.FileSkip
	// isProgram reports that a directory of the checkout holds the main function of a program, and module is the name the manifest at a path states.
	isProgram func(dir string) bool
	module    func(manifest string) string
	packs     map[packagesAt]packagesNamed // those looked for already
}

func (t *tree) holds(p string) bool { return t.files[p] || t.dirs[p] }

// follower follows the paths of build file stages, for a build of directory dir of the checkout.
type follower struct {
	tree   *tree
	stages []*startScope
	dir    string
	files  *startFiles           // what the checkout's files state: its makefiles, manifests and compilers' configurations
	makes  map[string]*makeFile  // the checkout's makefiles, by path
	rules  []catalog.CommandRule // the rules a recipe's commands are read by
	read   map[int][]startStep   // per stage: its steps (steps)
	ways   map[followed]startWay // the ways followed already, each once: many paths lead through one
}

// followed is a question follow answers.
type followed struct {
	stage, limit int
	want         string
	program      bool
}

func newFollower(t *tree, files *startFiles, file, dir string, rules []catalog.CommandRule) *follower {
	return &follower{tree: t, stages: files.stages[file], dir: dir, files: files, makes: files.makes, rules: rules,
		read: map[int][]startStep{}, ways: map[followed]startWay{}}
}

// stage is the stage an earlier stage's name or number, before stage si, names.
func (x *follower) stage(name string, si int) (int, bool) {
	for i := si - 1; i >= 0; i-- {
		if strings.EqualFold(x.stages[i].name, name) {
			return i, true
		}
	}
	if n, err := strconv.Atoi(name); err == nil && n >= 0 && n < si {
		return n, true
	}
	return 0, false
}

// base is the stage of the file stage si starts from.
func (x *follower) base(si int) (int, bool) {
	image, ok := x.stages[si].said[model.KeyRunImage]
	if !ok || !image.exact {
		return 0, false
	}
	return x.stage(image.text, si)
}

// follow finds where path want of stage si comes from, reading the stage's steps before step limit (-1: all) backward:
// the last one that puts something there decides. program says that want is a program: a step making it leads to its
// source.
//
// A command that may write want, or not, does not end the way: it is a doubt. Of a program that is any command not known
// to leave it alone; a source directory is taken as it was brought, unless a command names a path it is at.
func (x *follower) follow(si int, want string, limit int, program bool) startWay {
	if limit < 0 {
		limit = len(x.steps(si))
	}
	k := followed{stage: si, limit: limit, want: want, program: program}
	w, ok := x.ways[k]
	if !ok {
		w = x.way(si, want, limit, program)
		x.ways[k] = w
	}
	w.doubts = slices.Clip(w.doubts) // the caller adds its own
	return w
}

func (x *follower) way(si int, want string, limit int, program bool) startWay {
	return x.tree.trace(x.steps(si)[:limit], want, program,
		func(p string, limit int, program bool) startWay { return x.follow(si, p, limit, program) },
		func(s *startStep, rel string) (startWay, bool) { return x.brought(si, s, want, rel, program) },
		func() startWay {
			if b, ok := x.base(si); ok {
				return x.follow(b, want, -1, program)
			}
			return startWay{none: true, gap: startGap{model.ReasonConfiguration, x.stages[si].at, "what puts " + want + " in the image: no step of the build file does"}}
		})
}

// trace is where path want comes from after steps, read backward: the last one that puts something there decides, and
// where none does, then. before is where a path comes from before step limit, brings what step s puts at the path rel below
// its key.
func (t *tree) trace(steps []startStep, want string, program bool, before func(p string, limit int, program bool) startWay,
	brings func(s *startStep, rel string) (startWay, bool), then func() startWay) startWay {
	var doubts, others []startGap // others are builds after the one that made it that may have made it again
	done := func(w startWay) startWay {
		w.doubts = append(w.doubts, doubts...)
		if w.build != nil && len(others) > 0 {
			b := *w.build
			b.gaps = append(slices.Clone(b.gaps), others...)
			w.build = &b
		}
		return w
	}
	for i := len(steps) - 1; i >= 0; i-- {
		s := &steps[i]
		if s.adds { // it leaves what is there
			continue
		}
		if s.compiled != nil {
			if w, ok := s.compiles(want, func(p string) startWay { return before(p, i, false) }); ok {
				if was := before(want, i, program); w.found && !was.none { // a configuration may leave the source out, and that file stays
					w.doubts = append(slices.Clip(w.doubts), startGap{model.ReasonConfiguration, s.last(), "whether " + want + " is compiled from " + w.source + ": a file was there before"})
				}
				return done(w)
			}
			continue
		}
		if s.made != nil {
			w, ok := s.program(want, program, i, before)
			if ok {
				return done(w)
			}
			for _, d := range w.doubts {
				doubts = append(doubts, d)
				others = append(others, startGap{d.why, d.at, "whether another command builds it again: the line has a shell decide it"})
			}
			continue
		}
		if s.perhaps {
			anywhere := shellline.Varies(s.key)
			if _, covers := below(want, s.key); covers || anywhere && program {
				at := s.last()
				gap := startGap{model.ReasonUnexpandedMacro, at, "whether this command writes " + want}
				if s.said != "" {
					gap = startGap{model.ReasonConfiguration, at, s.said}
				}
				doubts = append(doubts, gap)
			}
			continue
		}
		if shellline.Varies(s.key) {
			doubts = append(doubts, startGap{model.ReasonUnexpandedMacro, s.at, "whether this step writes " + want + ": where it writes is not known"})
			continue
		}
		rel, covers := below(want, s.key)
		if !covers {
			continue
		}
		if s.makes {
			switch {
			case s.copy:
				w, ok := s.copied(want, rel, program, func(p string) startWay { return before(p, i, true) })
				if !ok {
					continue
				}
				return done(w)
			case s.packages != nil && rel != "":
				w, ok := t.programOf(s, want, rel, program, func(p string) startWay { return before(p, i, false) })
				if !ok {
					continue
				}
				return done(w)
			case s.open:
				return done(startWay{gap: startGap{model.ReasonUnexpandedMacro, s.at, "what this command writes at " + want}})
			case rel != "":
				continue // the command makes the file of that name, and want is no file below it
			case !program:
				return done(startWay{gap: startGap{model.ReasonGeneratedCodeAbsent, s.at, "the source " + want + ", which a command makes"}})
			}
			w := s.through(before(s.value, i, false))
			w.file = true // what the command makes, whatever its source is
			return done(w)
		}
		if w, ok := brings(s, rel); ok {
			return done(w.through(s.at))
		}
	}
	return done(then())
}

// program is where the program want comes from that step s, a build at limit of the steps, makes; ok is false where it makes none
// of the path, or runs only perhaps and the steps before leave something there, which is then in doubt.
func (s *startStep) program(want string, program bool, limit int, before func(p string, limit int, program bool) startWay) (w startWay, ok bool) {
	of, makes := s.made[want]
	if !makes {
		return w, false
	}
	at := s.last()
	runs := startGap{model.ReasonUnexpandedMacro, at, "whether the command that makes " + want + " runs: the line has a shell decide it"}
	if s.perhaps && !before(want, limit, program).none {
		return startWay{doubts: []startGap{runs}}, false
	}
	switch {
	case !program:
		return startWay{gap: startGap{model.ReasonGeneratedCodeAbsent, s.at, "the source " + want + ", which a command makes"}}, true
	case of.open != "":
		return startWay{gap: startGap{model.ReasonConfiguration, at, of.open}}, true
	}
	w = s.through(before(of.source, limit, false))
	w.file, w.build = true, of.build
	if s.perhaps {
		w.doubts = append(slices.Clip(w.doubts), runs)
	}
	return w, true
}

// copied is where path want comes from, rel below the key of step s, which puts one file there, or in the directory there; ok is
// false where that file is another. Of anything but a program, and where the file is not known, the step is the end.
func (s *startStep) copied(want, rel string, program bool, before func(string) startWay) (w startWay, ok bool) {
	open := startWay{gap: startGap{model.ReasonUnexpandedMacro, s.at, "what this command writes at " + want}}
	if !program || shellline.Varies(s.value) || rel == "" && shellline.NamesDirectory(s.key) {
		return open, true
	}
	if w = before(strings.TrimSuffix(s.value, "/")); !w.found || !w.file {
		return open, true
	}
	if rel != "" && rel != path.Base(s.value) {
		return w, false
	}
	if s.argument && (w.build == nil || !w.build.argument) {
		w.doubts = append(slices.Clip(w.doubts), startGap{model.ReasonUnexpandedMacro, s.last(), "which file is put at " + want + ": who builds may give another name"})
	}
	return s.through(w), true
}

// last is the line that says what the step does: the last of the places between.
func (s *startStep) last() startPlace {
	if len(s.via) > 0 {
		return s.via[len(s.via)-1]
	}
	return s.at
}

// through is way w with the step's lines before its own.
func (s *startStep) through(w startWay) startWay {
	for _, at := range slices.Backward(s.via) {
		w = w.through(at)
	}
	return w.through(s.at)
}

// compiles is the source a compiler's step makes path want from, which before finds; ok is false where the step writes
// nothing there.
func (s *startStep) compiles(want string, before func(string) startWay) (w startWay, ok bool) {
	var of []startWay
	for _, o := range s.compiled {
		rel, in := below(want, o.dir)
		stem, is := strings.CutSuffix(rel, o.ext)
		if !in || !is || stem == "" {
			continue
		}
		from := path.Join(o.source, stem+o.sourceExt)
		if w := before(from); w.found && w.file {
			if s.omits[from] {
				w.doubts = append(slices.Clip(w.doubts), startGap{model.ReasonConfiguration, s.last(), "whether " + want + " is compiled: the compiler's configuration leaves " + w.source + " out, unless a file it compiles imports it"})
			}
			of = append(of, w)
		}
	}
	switch len(of) {
	case 0:
		return w, false
	case 1:
		return s.through(of[0]), true
	}
	return startWay{gap: startGap{model.ReasonConfiguration, s.last(), "which source " + want + " is compiled from: " + of[0].source + " and " + of[1].source + " fit"}}, true
}

// stageHolds is what the steps of a stage, and of the ones it starts from, put in the image by a name they say. What the
// image the build starts from holds, and a command that may write any file, are not looked at.
type stageHolds struct {
	x      *follower
	at     map[string]bool // the paths written, and the directories they are in
	brings []stageBrings
	// compiled is what the compilers write: any file below a directory of it may be there
	compiled []startOutput
}

// stageBrings is a step of stage si that brings a path.
type stageBrings struct {
	si   int
	step *startStep
}

// holding is what stage si holds before step limit.
func (x *follower) holding(si, limit int) *stageHolds {
	h := &stageHolds{x: x, at: map[string]bool{}}
	for ok := true; ok; {
		steps := x.steps(si)
		if limit >= 0 {
			steps = steps[:limit]
		}
		for i := range steps {
			s := &steps[i]
			if s.compiled != nil {
				h.compiled = append(h.compiled, s.compiled...)
				continue
			}
			if shellline.Varies(s.key) {
				continue
			}
			for d := range upwards(strings.TrimSuffix(s.key, "/")) {
				if d == "." || h.at[d] {
					break
				}
				h.at[d] = true
			}
			if !s.makes && !s.perhaps {
				h.brings = append(h.brings, stageBrings{si, s})
			}
		}
		limit = -1
		si, ok = x.base(si)
	}
	return h
}

// holds reports that path p may be there: a step puts something at it or below it.
func (h *stageHolds) holds(p string) bool {
	if h.at[p] || slices.ContainsFunc(h.compiled, func(o startOutput) bool {
		_, in := below(p, o.dir)
		_, holds := below(o.dir, p)
		return in || holds
	}) {
		return true
	}
	return slices.ContainsFunc(h.brings, func(b stageBrings) bool {
		rel, covers := below(p, b.step.key)
		if !covers {
			return false
		}
		w, ok := h.x.brought(b.si, b.step, p, rel, false)
		return ok && !w.none
	})
}

// below is want relative to the path key: "" for the same path, else the path below the directory key.
func below(want, key string) (rel string, ok bool) {
	dir := strings.TrimSuffix(key, "/")
	if want == dir {
		return "", true
	}
	return strings.CutPrefix(want, dir+"/")
}

// brought is where path want comes from, which is rel below the destination of step s of stage si; ok is false when the
// step brings nothing there.
func (x *follower) brought(si int, s *startStep, want, rel string, program bool) (w startWay, ok bool) {
	if s.open {
		return startWay{gap: startGap{model.ReasonUnexpandedMacro, s.at, "what this step brings to " + want}}, true
	}
	sources, named := sourcesOf(s, rel)
	sources = slices.DeleteFunc(sources, func(p string) bool {
		return slices.ContainsFunc(s.except, func(e string) bool { _, in := below(p, e); return in })
	})
	if len(sources) == 0 {
		return w, false
	}
	if s.hasFrom {
		j, stage := x.stage(s.from, si)
		if !stage {
			return startWay{gap: startGap{model.ReasonOutsideCode, s.at, "the source of " + want + ": it is from the image " + s.from}}, true
		}
		if rel != "" && !named && !strings.ContainsAny(s.value, "*?[") && x.follow(j, path.Join("/", s.value), -1, true).file {
			return w, false // a file of another name put in the directory
		}
		var doubts []startGap // the steps that may write the path the gap names
		for i, p := range sources {
			if w = x.follow(j, path.Join("/", p), -1, program); !w.none {
				return w, true
			}
			if i == 0 {
				doubts = w.doubts
			}
		}
		// Nothing the stage's steps do puts one there: the stage's image may hold it, or a command not read made it.
		return startWay{none: !named, doubts: doubts, gap: startGap{model.ReasonConfiguration, s.at,
			"what makes " + path.Join("/", sources[0]) + " in the stage " + s.from + ": no step of it that is read does"}}, true
	}
	for _, p := range sources {
		if at := path.Join(x.dir, path.Join("/", p)); x.tree.holds(at) {
			return startWay{found: true, file: x.tree.files[at], source: at}, true
		}
	}
	if named {
		return startWay{gap: startGap{model.ReasonGeneratedCodeAbsent, s.at, "what makes " + sources[0] + ", brought from the build directory: the checkout does not hold it"}}, true
	}
	return w, false
}

// sourcesOf are the paths step s may bring to the path rel below its destination: its source itself, a file of that name
// put in the directory, or a path below its source, a directory, whose contents are put there. named says that the
// first is a path the step itself names.
func sourcesOf(s *startStep, rel string) (out []string, named bool) {
	src := path.Clean(s.value)
	if strings.ContainsAny(src, "*?[") {
		if rel == "" {
			return nil, false
		}
		first, rest, _ := strings.Cut(rel, "/")
		if ok, err := path.Match(path.Base(src), first); err != nil || !ok || strings.ContainsAny(path.Dir(src), "*?[") {
			return nil, false
		}
		return []string{path.Join(path.Dir(src), first, rest)}, rest == ""
	}
	if rel == "" {
		if shellline.NamesDirectory(s.key) && src != "." {
			return []string{src}, false // the directory itself: it holds what the source, a directory, holds
		}
		return []string{src}, true
	}
	if rel == path.Base(src) {
		out, named = append(out, src), true
	}
	return append(out, path.Join(src, rel)), named
}

// inherited is what stage si or the nearest stage of the file it starts from states, by said; outside is the image the
// stages start from when none does.
func inherited[T any](x *follower, si int, said func(*startScope) (T, bool)) (v T, ok bool, outside startWord) {
	for {
		if v, ok = said(x.stages[si]); ok {
			return v, true, outside
		}
		b, stage := x.base(si)
		if !stage {
			return v, false, x.stages[si].said[model.KeyRunImage]
		}
		si = b
	}
}

// runsIn is the directory in the image the program of scope sc starts in, sc being stage si itself or one that runs its image; "" where no file
// says it.
func (x *follower) runsIn(si int, sc *startScope) string {
	if d, stated := sc.said[model.KeyRunDirectory]; sc != x.stages[si] && stated && (!d.exact || d.text != "") { // an empty one is none
		return sc.runsIn()
	}
	return x.directory(si)
}

// directory is the directory the image of stage si runs its program in. A WORKDIR written without a slash at its start is below the one before
// it, that of the image the stage starts from too, and in the empty image below the root (moby, builder/dockerfile: normalizeWorkdir). It is ""
// where that one is not known, and never the checkout's folder of the name.
func (x *follower) directory(si int) string {
	d, stated := x.stages[si].said[model.KeyRunDirectory]
	if stated && (!d.exact || !path.IsAbs(d.text) && strings.ContainsAny(d.text, `\:`)) { // of Windows, the second
		return ""
	}
	before := ""
	if b, ok := x.base(si); ok {
		before = x.directory(b)
	} else if stated && x.stages[si].said[model.KeyRunImage].text == "scratch" {
		before = "/"
	}
	return shellline.Join(before, d.text)
}

// runsIn is the directory a scope that runs an image states for its program: "" where it states none, or one that is not absolute (unplaced).
func (sc *startScope) runsIn() string {
	return shellline.Join("", exactText(sc.said[model.KeyRunDirectory]))
}

// unplaced is what a scope that runs an image has open where it states a directory that is not absolute. Docker creates no container then
// (moby, daemon/container.go: translateWorkingDir), so refused says that nothing starts. No rule read says what another engine does, nor what
// Docker does with a path of Windows.
func (sc *startScope) unplaced() (gap *startGap, refused bool) {
	d, stated := sc.said[model.KeyRunDirectory]
	if !stated || !d.exact || d.text == "" || path.IsAbs(d.text) || !sc.docker && sc.kind != model.DataScopeContainer {
		return nil, false
	}
	if sc.docker && !strings.ContainsAny(d.text, `\:`) {
		return &startGap{model.ReasonConfiguration, d.at, "the program: the working directory " + d.text + " is not an absolute path, so Docker creates no container"}, true
	}
	return &startGap{model.ReasonConfiguration, d.at, "whether the program starts, and where it runs: the working directory " + d.text + " is not an absolute path"}, false
}

// standardPath are the directories a program is looked for in by its name where nothing sets PATH, in order.
var standardPath = []string{"/usr/local/sbin", "/usr/local/bin", "/usr/sbin", "/usr/bin", "/sbin", "/bin"}

// searchPath are the directories a program named without a slash is looked for in, as far as the files say.
func searchPath(set *startWord) []string {
	if set == nil {
		return standardPath
	}
	var out []string
	for _, d := range strings.Split(set.text, ":") {
		switch {
		case d == "$PATH" || d == "${PATH}":
			out = append(out, standardPath...)
		case path.IsAbs(d) && !shellline.Varies(d):
			out = append(out, path.Clean(d))
		}
	}
	return out
}

// buildDirs are the directories of the checkout a build of the build file at p may be of, when no file says it: the
// build file's own first, then those above it.
func buildDirs(p string) []string {
	return slices.Collect(upwards(path.Dir(p)))
}
