package link

import (
	"cmp"
	"context"
	"maps"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// StartCode is the version of the code that places program starts: the record's name holds it.
func StartCode() ([32]byte, error) { return codeversion.OfPackages(codePackages...) }

// startFound is one function a program starts, with its way.
type startFound struct {
	unit     uint32
	callable model.KeyHash
	places   []startPlace
	build    *startBuild // the build that made the program, where one is known
	main     bool        // it runs only where its file is the program
	tests    *startTests // in place of a function: those a test runner calls
}

// starter places the starts of one generation.
type starter struct {
	g     *store.Generation
	files *startFiles
	tree  *tree
	byDir map[string][]string // per directory of the checkout: its files
	mains map[string][]startFound
	// bodies are, per file, the functions that run when the file does.
	bodies map[string][]startFound
	units  map[string][]uint32 // the units of each import path
	// built are the directories compose services say each build file is built in, with the line saying it.
	built map[string]map[string]startPlace
	rules []catalog.CommandRule // the rules of the commands a build runs
	// what the runner of a workflow gives its steps, nil where no rule says it, and what actions from outside do
	runner    *catalog.RunnerRule
	actions   []catalog.ActionRule
	publishes *catalog.PublishRules     // nil: what a workflow sends out is not looked for
	jobRuns   map[startJobRun]startHeld // whether a job runs, by the event
	callersOf map[string][]*startJob    // the jobs calling a workflow of the repository, by its path (callers)
	called    int                       // how many workflows the job being followed led through
	heldOf    *startPart                // the file of the workflow whose variables' secrets were added last
	read      int                       // the files whose facts were read
	failed    error                     // why the functions of a directory could not be read while a path was followed
	// follows are the followers of each build of a file (its path and the directory built), so ways are shared by the
	// programs of one image.
	follows  map[[2]string]*follower
	of       []*startChain // the chains the program followed last opens and talks to
	chains   []*startChain // all of them, in the order of their rows
	changed  []*settingRow // the settings the program followed last changes, and the files it reads
	loaded   []*settingRead
	set      []settingRows    // what is to be stored of settings
	standing []*settingBranch // what each row of the settings changed stands under, and of the files read
	reading  []*settingBranch
	starts   []*startContainer               // the containers the program followed last starts
	tagged   map[string][]*startImage        // the builds that give an image each name (imageName)
	tags     []*startImage                   // those the commands followed make
	byAction []stepImage                     // the images steps of workflows have an action build
	wanted   map[string]bool                 // the names asked for that none was known to give
	done     map[*startScope]*startContained // what each program followed starts
}

// follower is the follower of build file file, built in directory dir.
func (x *starter) follower(file, dir string) *follower {
	k := [2]string{file, dir}
	if x.follows[k] == nil {
		x.follows[k] = newFollower(x.tree, x.files, file, dir, x.rules)
	}
	return x.follows[k]
}

// oddFiles are why a file the checkout lists is no plain file of it that a program finds there.
var oddFiles = []model.FileSkip{model.SkipSymlink, model.SkipNotRegular, model.SkipVCSMetadata, model.SkipMissing}

// PlaceStarts follows the command of every build stage, compose service, container and step of a workflow of generation g's configuration
// files to the functions it starts. read counts the files whose stored facts it took: the configuration
// files, and those of the directories a program is made from, never the rest of the generation.
func PlaceStarts(ctx context.Context, g *store.Generation, rules catalog.StartRules) (r *model.StartRecord, read int, err error) {
	files, err := readStarts(ctx, g, startCut{rules.Secrets})
	if err != nil {
		return nil, 0, err
	}
	x := &starter{g: g, files: files, rules: rules.Commands, runner: rules.Runner, actions: rules.Actions, publishes: rules.Publishes, jobRuns: map[startJobRun]startHeld{}, read: files.read, tree: &tree{files: map[string]bool{}, dirs: map[string]bool{".": true}, odd: map[string]model.FileSkip{}}, byDir: map[string][]string{},
		mains: map[string][]startFound{}, bodies: map[string][]startFound{}, built: map[string]map[string]startPlace{}, tagged: map[string][]*startImage{}, follows: map[[2]string]*follower{}}
	ft := &g.Manifest.Files
	for i, ix := range ft.Path {
		p := ft.Strings.At(ix)
		if x.tree.files[p] {
			continue
		}
		x.tree.files[p] = true
		if why := ft.Skip[i]; slices.Contains(oddFiles, why) {
			x.tree.odd[p] = why
		}
		x.byDir[path.Dir(p)] = append(x.byDir[path.Dir(p)], p)
		for d := range upwards(path.Dir(p)) {
			if x.tree.dirs[d] {
				break
			}
			x.tree.dirs[d] = true
		}
	}
	x.byAction = x.stepImages()
	for _, sc := range files.scopes {
		if dir, file, ok := buildOf(sc); ok {
			if x.built[file] == nil {
				x.built[file] = map[string]startPlace{}
			}
			if _, seen := x.built[file][dir]; !seen {
				x.built[file][dir] = buildSaid(sc)[0].at
			}
			if image := sc.said[model.KeyRunImage]; image.exact {
				x.tag(&startImage{name: imageName(image.text), file: file, dir: dir, stage: sc.said[model.KeyRunBuildStage], at: image.at})
			}
		}
	}
	if r, err = x.place(ctx); err == nil && slices.ContainsFunc(x.tags, func(b *startImage) bool { return x.wanted[b.name] }) {
		// A command builds an image that something followed before it runs: now that the name is known, all is followed again.
		for _, b := range x.tags {
			x.tag(b)
		}
		r, err = x.place(ctx)
	}
	return r, x.read, err
}

// place follows every program and command, over the names of images known so far.
func (x *starter) place(ctx context.Context) (*model.StartRecord, error) {
	x.chains, x.tags, x.wanted, x.done, x.files.ran = nil, nil, map[string]bool{}, map[*startScope]*startContained{}, map[startPlace][]startRunner{}
	x.set, x.standing, x.reading, x.files.by, x.files.again = nil, nil, nil, nil, false
	x.tree.isProgram = func(dir string) bool {
		found, err := x.functions(ctx, dir)
		if err != nil && x.failed == nil {
			x.failed = err
		}
		return len(found) > 0
	}
	x.tree.module = func(p string) string {
		if m := x.files.manifests[p]; m != nil {
			return m.name
		}
		return ""
	}
	r := &model.StartRecord{}
	in := model.NewInterner(&r.Strings)
	for _, sc := range x.files.scopes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		a, err := x.contain(ctx, sc, nil)
		if err != nil {
			return nil, err
		}
		r.Head.Programs++
		addStarts(r, in, in.Intern(sc.path), sc.row, a.found, a.gaps)
		x.addChains(r, in, in.Intern(sc.path), sc.row, a.chains)
		addContainers(r, in, in.Intern(sc.path), sc.row, a.containers)
		x.set = append(x.set, settingRows{in.Intern(sc.path), sc.row, a.changed, a.loaded})
	}
	for _, j := range x.files.jobs {
		if err := x.job(ctx, r, in, j); err != nil {
			return nil, err
		}
	}
	if err := x.commands(ctx, r, in); err != nil {
		return nil, err
	}
	if x.failed != nil {
		return nil, x.failed
	}
	x.opened(r, in)
	for _, s := range x.set {
		x.addSettings(r, in, s)
	}
	x.branched(r)
	x.unfollowed(r, in)
	return r, nil
}

// unfollowed adds to r the lines whose program is not known, the scripts no command led to, and the lines of images that no list tells.
func (x *starter) unfollowed(r *model.StartRecord, in *model.Interner) {
	u := &r.Unfollowed
	byPlace := func(a, b startPlace) int { return cmp.Or(cmp.Compare(a.path, b.path), cmp.Compare(a.line, b.line)) }
	add := func(what model.UnfollowedKind, at startPlace) {
		u.What, u.At, u.Line = append(u.What, what), append(u.At, in.Intern(at.path)), append(u.Line, at.line)
	}
	for _, at := range slices.SortedFunc(maps.Keys(x.files.unnamed), byPlace) {
		add(model.UnfollowedProgram, at)
	}
	for _, p := range slices.Sorted(maps.Keys(x.files.shells)) {
		if !x.files.shells[p].ran {
			add(model.UnfollowedScript, startPlace{path: p})
		}
	}
	for _, kind := range []model.UnfollowedKind{model.UnfollowedChain, model.UnfollowedContainer, model.UnfollowedSetting} {
		for _, at := range slices.SortedFunc(maps.Keys(x.files.apart[kind]), byPlace) {
			add(kind, at)
		}
	}
}

// addStarts adds to r what the program at row scope of the file named by p starts, or the command at that row of r's
// commands, where p is NoStr.
func addStarts(r *model.StartRecord, in *model.Interner, p model.StrIx, scope uint32, found []startFound, gaps []startGap) {
	t, at, g := &r.Starts, &r.Places, &r.Gaps
	for _, f := range found {
		row := uint32(len(t.Path))
		if f.tests != nil {
			f.tests.add(r, in, row)
			f.unit = model.NoIndex
		}
		t.Path, t.Scope = append(t.Path, p), append(t.Scope, scope)
		t.Unit, t.Callable = append(t.Unit, f.unit), append(t.Callable, f.callable)
		if f.build != nil {
			made, why := &r.Builds, &r.Otherwise
			b, changed := uint32(len(made.Start)), uint8(0)
			if f.build.changed {
				changed = 1
			}
			made.Start, made.Path, made.Line = append(made.Start, row), append(made.Path, in.Intern(f.build.at.path)), append(made.Line, f.build.at.line)
			made.Module, made.Root = append(made.Module, f.build.module), append(made.Root, f.build.root)
			made.Profile, made.Changed = append(made.Profile, in.Intern(f.build.profile)), append(made.Changed, changed)
			made.Set = append(made.Set, f.build.set.store(r, in))
			for _, g := range distinctGaps(slices.Clone(f.build.gaps)) {
				why.Build, why.Reason, why.At = append(why.Build, b), append(why.Reason, g.why), append(why.At, in.Intern(g.at.path))
				why.Line, why.Read = append(why.Line, g.at.line), append(why.Read, in.Intern(g.read))
			}
		}
		for _, pl := range f.places {
			at.Start, at.Path, at.Line = append(at.Start, row), append(at.Path, in.Intern(pl.path)), append(at.Line, pl.line)
		}
	}
	for _, w := range gaps {
		g.Path, g.Scope, g.Reason = append(g.Path, p), append(g.Scope, scope), append(g.Reason, w.why)
		g.At, g.Line, g.Read = append(g.At, in.Intern(w.at.path)), append(g.Line, w.at.line), append(g.Read, in.Intern(w.read))
	}
}

// built reports that service sc says its image is built.
func built(sc *startScope) bool { return len(buildSaid(sc)) > 0 }

// buildSaid are what service sc says of its build: the directory, the build file, the stage.
func buildSaid(sc *startScope) []startWord {
	var out []startWord
	for _, r := range []model.KeyRole{model.KeyRunBuild, model.KeyRunBuildFile, model.KeyRunBuildStage} {
		if w, ok := sc.said[r]; ok {
			out = append(out, w)
		}
	}
	return out
}

// buildOf is the directory of the checkout a service's image is built from and its build file; ok is false when the
// service states no build, or one whose paths the file does not say.
func buildOf(sc *startScope) (dir, file string, ok bool) {
	if !built(sc) {
		return "", "", false
	}
	b, stated := sc.said[model.KeyRunBuild]
	if !stated {
		b = startWord{text: ".", exact: true} // compose's documented default
	}
	// A remote repository is no path: a URL, or git@host:path, which is none.
	if u, err := url.Parse(b.text); !b.exact || err != nil || u.Scheme != "" || path.IsAbs(b.text) {
		return "", "", false
	}
	dir, file = path.Join(sc.dir(), b.text), "Dockerfile" // compose's documented default
	if f, stated := sc.said[model.KeyRunBuildFile]; stated {
		if !f.exact || path.IsAbs(f.text) {
			return "", "", false
		}
		file = f.text
	}
	return dir, path.Join(dir, file), true
}

// program is what the program of scope sc starts.
func (x *starter) program(ctx context.Context, sc *startScope) ([]startFound, []startGap, error) {
	if sc.kind == model.DataScopeProcess {
		return x.process(ctx, sc)
	}
	if sc.kind == model.DataScopeStage {
		stages := x.files.stages[sc.path]
		si := slices.Index(stages, sc)
		stated := x.built[sc.path]
		if len(stated) > 0 {
			var found []startFound
			var gaps []startGap
			for _, dir := range slices.Sorted(maps.Keys(stated)) {
				fs, gs, err := x.start(ctx, x.follower(sc.path, dir), si, sc)
				if err != nil {
					return nil, nil, err
				}
				found, gaps = append(found, fs...), append(gaps, gs...)
			}
			return distinct(found), gaps, nil
		}
		return x.nearest(ctx, sc.path, si, sc)
	}
	if !built(sc) {
		if image := sc.said[model.KeyRunImage]; image.exact {
			b, gaps := x.imageOf(image, imageName(image.text))
			if b != nil {
				found, more, err := x.imaged(ctx, b, sc)
				return found, append(gaps, more...), err
			}
			if several := x.buildsOf(imageName(image.text)); len(several) > 0 {
				found, more, err := x.eitherImage(ctx, several, sc)
				return found, append(gaps, more...), err
			}
			if len(gaps) > 0 {
				x.of = x.elsewhere(sc)
				return nil, gaps, nil
			}
		}
		x.of = x.elsewhere(sc)
		image, stated := sc.said[model.KeyRunImage]
		if !stated && len(sc.entry.words) > 0 { // the host runs it, or another file states its image
			w := sc.entry.words[0]
			return nil, []startGap{{model.ReasonConfiguration, w.at, "what puts " + w.text + " where the service runs: the file states no image"}}, nil
		}
		if !stated {
			return nil, []startGap{{model.ReasonConfiguration, sc.at, "the image: the file states none"}}, nil
		}
		return nil, []startGap{{model.ReasonConfiguration, image.at, "what the image " + image.text + " is built from: the file does not say it"}}, nil
	}
	unread := func(read string) ([]startFound, []startGap, error) {
		return nil, []startGap{{model.ReasonConfiguration, buildSaid(sc)[0].at, read}}, nil
	}
	dir, file, ok := buildOf(sc)
	if !ok {
		return unread("the build directory: it is no path of the checkout the file says")
	}
	stages := x.files.stages[file]
	if len(stages) == 0 {
		return unread("the build file " + file + ": the index holds none with a stage")
	}
	si := len(stages) - 1
	if t, stated := sc.said[model.KeyRunBuildStage]; stated {
		si = slices.IndexFunc(stages, func(s *startScope) bool { return t.exact && strings.EqualFold(s.name, t.text) })
		if si < 0 {
			return unread("the stage " + t.text + " of " + file)
		}
	}
	return x.start(ctx, x.follower(file, dir), si, sc)
}

// nearest is what the command of scope sc starts in the image of stage si of build file file, no file saying which directory is built: the
// nearest one in which the command leads to a function.
func (x *starter) nearest(ctx context.Context, file string, si int, sc *startScope) ([]startFound, []startGap, error) {
	var first []startGap
	for i, dir := range buildDirs(file) {
		found, gaps, err := x.start(ctx, x.follower(file, dir), si, sc)
		if err != nil {
			return nil, nil, err
		}
		if len(found) > 0 || len(gaps) == 0 { // or what it leads to is known to start nothing
			return found, append(gaps, startGap{model.ReasonConfiguration, x.files.stages[file][si].at, "the directory the image is built from: no file states it, and " + dir + " is the nearest that holds the source"}), nil
		}
		// Of the ways that lead to none, the one that finds its source in the checkout says most.
		if i == 0 || x.reached(gaps) && !x.reached(first) {
			first = gaps
		}
	}
	return nil, first, nil
}

// reached reports of a way to no function, with the gaps gs, that it leads to a source of the checkout, or to a script of it.
func (x *starter) reached(gs []startGap) bool {
	return gs[len(gs)-1].why == model.ReasonNotBuilt || slices.ContainsFunc(gs, func(g startGap) bool { return x.files.shells[g.at.path] != nil })
}

// start is what the command of scope sc (a service, or stage si itself) starts in the image of stage si.
func (x *starter) start(ctx context.Context, f *follower, si int, sc *startScope) ([]startFound, []startGap, error) {
	var gaps []startGap
	own := sc != f.stages[si]
	command := func(of func(*startScope) startCommand) (startCommand, bool, startWord) {
		if c := of(sc); own && c.stated {
			return c, true, startWord{}
		}
		return inherited(f, si, func(s *startScope) (startCommand, bool) { c := of(s); return c, c.stated })
	}
	c, stated, image := command(func(s *startScope) startCommand { return s.entry })
	if !stated {
		c, stated, _ = command(func(s *startScope) startCommand { return s.command })
		if !stated {
			return nil, []startGap{{model.ReasonConfiguration, sc.at, "the program: no file states a command, and the image " + image.text + " may"}}, nil
		}
		if image.text != "scratch" { // the empty image: it states no entrypoint
			gaps = append(gaps, startGap{model.ReasonConfiguration, c.at, "whether these words start the program: the image " + image.text + " may state an entrypoint, which then takes them"})
		}
	}
	if len(c.words) == 0 || !c.words[0].exact {
		x.files.notNamed(c.at)
		return nil, append(gaps, startGap{model.ReasonUnexpandedMacro, c.at, "the program: a shell or a variable decides it"}), nil
	}
	if words := x.whole(f, si, sc, c); x.interprets(words) {
		found, more, err := x.interpreted(ctx, f, si, sc, c, words)
		return found, append(gaps, more...), err
	}
	name := c.words[0].text
	// at is the way of the program at path p, unless something mounted there takes its place.
	at := func(p string) startWay {
		hidden, doubts := sc.mounts.over(p)
		if hidden != nil {
			return startWay{gap: *hidden}
		}
		w := f.follow(si, p, -1, true)
		w.doubts = append(w.doubts, doubts...)
		return w
	}
	var way startWay
	if path.Base(name) != name { // a path; a name alone is looked for
		p := shellline.Join(c.within(f.runsIn(si, sc)), name)
		if !path.IsAbs(p) {
			return nil, append(gaps, startGap{model.ReasonConfiguration, c.at, "the directory " + name + " is looked for in"}), nil
		}
		way = at(p)
	} else {
		set, _, _ := inherited(f, si, func(s *startScope) (*startWord, bool) { return s.searched, s.searched != nil })
		if own && sc.searched != nil {
			set = sc.searched
		}
		if way, _ = byName(name, searchPath(set), at); way.none {
			way.gap = startGap{model.ReasonConfiguration, c.at, "the program " + name + ": no step of the build file puts one of the name where programs are looked for"}
		}
		if way.found {
			gaps = append(gaps, startGap{model.ReasonConfiguration, c.at, anotherProgram(name)})
		}
	}
	if !way.found { // a command that may have made it says why
		var found []startFound
		for _, e := range way.either { // one of them is there: each is given, and the gap says so
			fs, err := x.functions(ctx, e.source)
			if err != nil {
				return nil, nil, err
			}
			for _, fn := range fs {
				found = append(found, startFound{unit: fn.unit, callable: fn.callable, places: append([]startPlace{c.at}, e.places...), build: e.build})
			}
		}
		return distinct(found), distinctGaps(append(append(gaps, way.gap), way.doubts...)), nil
	}
	if x.files.shells[way.source] != nil {
		found, more, err := x.interpreted(ctx, f, si, sc, c, x.whole(f, si, sc, c))
		return found, distinctGaps(append(gaps, more...)), err
	}
	gaps = append(gaps, way.doubts...)
	if !way.file {
		return nil, append(gaps, startGap{model.ReasonConfiguration, c.at, "the program " + name + ": a directory is there, which no system runs"}), nil
	}
	found, err := x.functions(ctx, way.source)
	if err != nil {
		return nil, nil, err
	}
	places := append([]startPlace{c.at}, way.places...)
	if len(found) == 0 {
		return nil, append(gaps, startGap{model.ReasonNotBuilt, places[len(places)-1], "the function " + way.source + " starts: the index holds no entry point there"}), nil
	}
	if len(found) > 1 {
		gaps = append(gaps, startGap{model.ReasonHostDependent, places[len(places)-1], "which of them the program starts: " + way.source + " declares several, and the system it is built for decides"})
	}
	out := make([]startFound, len(found))
	for i, fn := range found {
		out[i] = startFound{unit: fn.unit, callable: fn.callable, places: places, build: way.build}
	}
	return out, gaps, nil
}

func exactText(w startWord) string {
	if !w.exact {
		return ""
	}
	return w.text
}

// functions are the functions of role Main the source at path p of the checkout declares: a file, or the files of a
// directory.
func (x *starter) functions(ctx context.Context, p string) ([]startFound, error) {
	if fs, ok := x.mains[p]; ok {
		return fs, nil
	}
	files := x.byDir[p]
	if x.tree.files[p] {
		files = []string{p}
	}
	var out []startFound
	for _, file := range files {
		rows, err := x.g.File(file)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if r.Unit == model.NoIndex || r.Class != model.CodeClassSource {
				continue
			}
			x.read++
			f, err := x.g.Fragment(ctx, store.FileRow{Path: r.Path, Unit: r.Unit, Part: r.Part, Key: r.Key})
			if err != nil {
				return nil, err
			}
			for i, role := range f.Callables.Role {
				if role == model.RoleMain {
					out = append(out, startFound{unit: r.Unit, callable: f.Decls.Key[f.Callables.Decl[i]]})
				}
			}
		}
	}
	x.mains[p] = distinct(out)
	return x.mains[p], nil
}

// distinct are the functions of fs, each once, the first way to it kept.
func distinct(fs []startFound) []startFound {
	type fn struct {
		unit uint32
		key  model.KeyHash
		run  *startTests
	}
	seen := map[fn]bool{}
	return slices.DeleteFunc(fs, func(f startFound) bool {
		k := fn{f.unit, f.callable, f.tests}
		if seen[k] {
			return true
		}
		seen[k] = true
		return false
	})
}
