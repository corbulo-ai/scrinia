package link

import (
	"cmp"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/buildstep"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
)

// scripter follows commands run one after another, each over the files as the ones before left them, where a tool runs
// something else: a script of a package, a command, a compiler, a file.
type scripter struct {
	files      *startFiles
	rules      []catalog.CommandRule
	at         startPlace                                                   // the command followed
	look       func(p string, program bool) startWay                        // where a path comes from before any of the commands
	tree       *tree                                                        // what the checkout holds
	names      patternNames                                                 // how the shell that runs the commands reads a pattern
	targets    bool                                                         // a call of make is followed into the recipes of its targets
	spent      *makeSpent                                                   // what reading the calls of make of the command cost, nil while none is read
	built      bool                                                         // the files are those of an image
	env        map[string]string                                            // the variables the commands run with, as far as the files say them
	kept       map[string]string                                            // the variables a file gives them with a value the index does not hold, and the file
	given      map[string]startGiven                                        // the values of variables env does not say that whoever builds may change
	paths      []string                                                     // the directories a program is looked for in by its name
	steps      []startStep                                                  // what the commands so far did to the files
	loads      []startLoad                                                  // what they start
	gaps       []startGap                                                   // why that is not all, or not for certain
	in         map[string]bool                                              // the scripts being run: one that runs itself has no end
	lines      []string                                                     // the lines of those, the outermost first
	ran        map[string]scriptRun                                         // the scripts run already by the command, by what decides what one does
	ways       map[followed]startWay                                        // the ways found already
	asked      map[string]bool                                              // the variables some rule asks for, in lower case: true for one whose value is read
	named      func(name string) *startPlace                                // the step that puts a file of the name anywhere, nil when none is known to
	unheld     []startImport                                                // the files of variables given to them that the checkout does not hold
	nets       []*catalog.NetworkCall                                       // the networks the commands name, each once
	hides      func(p string) bool                                          // a mount covers the path: what the image holds there is not what is there
	why        string                                                       // what decides whether the command of a script runs, "" where its line does
	said       map[startGap]bool                                            // the gaps, and each reason and place of them with no text
	read       []*startShell                                                // the shell scripts it was led through
	forgot     int                                                          // how often one step was put for those so far (forget)
	chains     []*startChain                                                // the chains the command opens and talks to
	calls      int                                                          // how many calls of such tools were met, those that say the same too
	served     []*startChain                                                // the chains opened so far, by this command or one before it, that run beside what follows
	containers []*startContainer                                            // the images the command builds, and the containers it starts or enters
	entered    int                                                          // how many of them were met, those that say the same too
	images     []*startImage                                                // the images built so far, by this command or one before it
	running    []*startContainer                                            // the containers started so far that were given a name
	host       *starter                                                     // who follows them
	contained  func(sc *startScope, b *startImage) (*startContained, error) // what a container started from here starts, nil where the commands run in an image
	failed     error                                                        // why that could not be read
	homes      []startHome                                                  // those made so far that a program then starts
	beside     bool                                                         // what follows does not wait for the command
	set        settings                                                     // what the commands so far did to files of settings
	mayNot     bool                                                         // the command followed may not run
	asks       bool                                                         // the command runs what a manifest states, though that may be nothing
	sends      *catalog.PublishRules                                        // nil where nothing asks what is published
	text       string                                                       // the lines of the step the command is one of
	sent       []startSent                                                  // what the command publishes, and where it logs in
	apart      bool                                                         // the command calls a tool of containers where nobody follows those (contained is nil)
	own        []startPlace                                                 // the lines that set a variable for the target alone whose recipe the command is of, and are not read
}

// startLoad is something a command starts: the source way leads to, by the lines via after the command's own. program says
// that the source is one a program is made from; else it is a file run as it is, or, with contract, functions of a contract
// it declares. loaded says that the file runs before the program and is not it: what it runs only as the program is left out.
type startLoad struct {
	way       startWay
	via       []startPlace
	program   bool
	loaded    bool
	contract  *catalog.ContractCall
	contained *startContained // what a container started, in place of a way
	tests     *startTests     // the packages whose tests are run, in place of a way
}

// envWith are the variables of env with those the words NAME=value set.
func envWith(env map[string]string, sets []catalog.CommandWord) map[string]string {
	out := maps.Clone(env)
	if out == nil {
		out = map[string]string{}
	}
	for _, w := range sets {
		name, value, _ := strings.Cut(w.Text, "=")
		if !w.Exact {
			value = unsaid
		}
		out[name] = value
	}
	return out
}

// without is given but for the variables the words NAME=value set; none is left where they may set any.
func without(given map[string]startGiven, sets []catalog.CommandWord) map[string]startGiven {
	if len(given) == 0 || len(sets) == 0 {
		return given
	}
	out := maps.Clone(given)
	for _, w := range sets {
		name, _, _ := strings.Cut(w.Text, "=")
		if name == anySetName {
			return nil
		}
		delete(out, name)
	}
	return out
}

// place is the line that states a command reached by the places via.
func (r *scripter) place(via []startPlace) startPlace {
	if len(via) > 0 {
		return via[len(via)-1]
	}
	return r.at
}

// unnamed records that it is not known what program the line at runs.
func (r *scripter) unnamed(at startPlace, read string) {
	r.gap(model.ReasonUnexpandedMacro, at, read)
	r.files.notNamed(at)
}

func (r *scripter) gap(why model.Reason, at startPlace, read string) {
	if g := (startGap{why, at, read}); !r.said[g] {
		r.add(g)
	}
}

// add adds a gap.
func (r *scripter) add(g startGap) {
	if r.said == nil {
		r.said = map[startGap]bool{}
	}
	r.said[g], r.said[startGap{why: g.why, at: g.at}] = true, true
	r.gaps = append(r.gaps, g)
}

// find is where path p comes from after the commands so far.
func (r *scripter) find(p string, program bool) startWay { return r.before(p, len(r.steps), program) }

func (r *scripter) before(p string, limit int, program bool) startWay {
	k := followed{limit: limit, want: p, program: program} // the steps before limit do not change
	w, ok := r.ways[k]
	if !ok {
		r.files.followed += limit
		w = r.tree.trace(r.steps[:limit], p, program, r.before,
			func(*startStep, string) (startWay, bool) { return startWay{}, false },
			func() startWay { return r.look(p, program) })
		if r.ways == nil {
			r.ways = map[followed]startWay{}
		}
		r.ways[k] = w
	}
	w.doubts = slices.Clip(w.doubts)
	return w
}

// doubt records doubts, one at a place for each reason: what more a line may write says no more of what is not known.
func (r *scripter) doubt(doubts []startGap) {
	for _, d := range doubts {
		if !r.said[startGap{why: d.why, at: d.at}] {
			r.add(d)
		}
	}
}

// begin has r follow another command, over the files as those before it left them.
func (r *scripter) begin(at startPlace) {
	r.at, r.loads, r.gaps, r.said, r.nets, r.ran, r.read, r.chains, r.containers, r.sent, r.asks, r.apart = at, nil, nil, nil, nil, nil, nil, nil, nil, nil, false, false
	r.set.changed, r.set.loaded = nil, nil
}

// forget has one step stand for those of the commands so far where they are many: the next one is not looked for behind
// each of them, and a gap at the place at says that they may have written what it reads.
func (r *scripter) forget(at startPlace) {
	if len(r.steps) > scriptRuns {
		r.forgot++
		r.steps, r.ways = []startStep{{perhaps: true, open: true, key: buildstep.AnyFile, at: at}}, nil
	}
}

// stepMark is how far the steps are at one time. Whoever asks for those before or since holds one, and no length: what ran since
// may have one step stand for them all (forget).
type stepMark struct{ stood, forgot int }

func (r *scripter) mark() stepMark { return stepMark{stood: len(r.steps), forgot: r.forgot} }

// until is how many of the steps are those before m: where one stands for them, it stands for the ones since too.
func (r *scripter) until(m stepMark) int {
	if r.forgot != m.forgot {
		return len(r.steps)
	}
	return m.stood
}

// since is the steps after m: where one stands for them, it stands for the ones before too.
func (r *scripter) since(m stepMark) []startStep {
	if r.forgot != m.forgot {
		return r.steps
	}
	return r.steps[m.stood:]
}

// anything records that the command at the places via may write any file.
func (r *scripter) anything(via []startPlace) {
	if n := len(r.steps); n > 0 && r.steps[n-1].open && r.steps[n-1].perhaps && !r.steps[n-1].adds && r.steps[n-1].key == buildstep.AnyFile && r.steps[n-1].last() == r.place(via) {
		return // the step before it says so
	}
	r.steps = append(r.steps, startStep{perhaps: true, open: true, key: buildstep.AnyFile, at: r.at, via: via})
}

// line follows the commands of a line a shell runs in directory dir.
func (r *scripter) line(text, dir string, perhaps bool, via []startPlace) {
	cs, all := lineCommands(text, dir)
	for i := range cs {
		cs[i].Perhaps = cs[i].Perhaps || perhaps
		r.command(&cs[i].Command, via)
	}
	if !all && len(cs) == 0 {
		r.unread(via)
	}
}

// unread records a line of the places via no command of which is known.
func (r *scripter) unread(via []startPlace) {
	r.unnamed(r.place(via), "what this line runs")
	r.anything(via)
}

// lineCommand is a command of a line, and the line's own words for it.
type lineCommand struct {
	buildstep.Command
	written shellline.Command
}

// lineCommands are the commands of a line a shell runs in directory dir; all says that each runs, once, in order. One a
// substitution runs only may: nothing asks whether it succeeds.
func lineCommands(text, dir string) (cs []lineCommand, all bool) {
	certain, perhaps, all := shellline.Commands(text, dir)
	out := make([]lineCommand, 0, len(certain)+len(perhaps))
	for i, c := range append(slices.Clip(certain), perhaps...) {
		b := buildstep.Command{Words: commandWords(c.Words), Into: commandWords(c.Into), Prints: c.Prints, Adds: c.Adds, Sets: commandWords(c.Sets), Dir: c.Dir, Perhaps: i >= len(certain) || c.Within, Otherwise: c.Otherwise, Regardless: c.Regardless, Beside: c.Beside, Starts: c.Starts}
		if len(b.Words) > 1 && b.Words[0].Exact && b.Words[0].Text == "exec" { // the shell becomes the program
			b.Words = b.Words[1:]
		}
		out = append(out, lineCommand{b, c})
	}
	return out, all
}

func commandWords(ws []shellline.Word) []catalog.CommandWord {
	out := make([]catalog.CommandWord, len(ws))
	for i, w := range ws {
		out[i] = catalog.CommandWord{Text: w.Text, Exact: w.Exact}
	}
	return out
}

// command follows command c, reached by the places via.
func (r *scripter) command(c *buildstep.Command, via []startPlace) {
	r.files.followed++
	if c.Perhaps && !r.mayNot {
		r.mayNot = true
		defer func() { r.mayNot = false }()
	}
	if c.Beside && !r.beside {
		r.beside = true
		defer func() { r.beside = false }()
	}
	sent := len(r.sent)
	r.sending(c, via) // before anything the command does: what it sends goes where the files said until then
	defer r.set.under(c)()
	edits, alone := r.edits(c, via)
	if alone || r.chain(c, via) {
		return
	}
	if r.container(c, via) {
		r.touches(c, via)
		return
	}
	if call, ok := shellCallOf(c.Words); ok {
		outer := r.env
		r.env = envWith(r.env, c.Sets)
		r.shell(c, &call, via)
		r.env = outer
		r.into(c, via)
		return
	}
	p, ok := catalog.ReadProgram(r.rules, c.Words)
	if p.Name != "" {
		if put := r.put(p.Name, c.Dir); put != nil {
			r.gap(model.ReasonOutsideCode, *put, "what "+p.Name+" is: this step puts a file where it is looked for")
			r.sent = r.sent[:sent]
			r.anything(via)
			return
		}
	}
	if !ok {
		if r.targets && r.makes(c, via) {
			return
		}
		r.other(c, p.Name != "", edits, via)
		return
	}
	outer, given := r.env, r.given
	defer func() { r.env, r.given = outer, given }()
	r.env = envWith(envWith(r.env, c.Sets), p.Sets)
	r.given = without(without(r.given, c.Sets), p.Sets)
	at := r.place(via)
	starts, stood := len(r.loads)+len(r.gaps), r.mark()
	dir := c.Dir
	if p.Dir != "" {
		dir = shellline.Join(dir, p.Dir)
	}
	settled := r.first(&p, c.Dir, via)
	paths, known := r.modulePaths(&p, dir)
	placed := map[string]bool{}
	if known && p.Paths != nil {
		settled = append(settled, p.Paths.Env)
		placed = r.customized(&p, paths, via)
	}
	switch {
	case p.Leaves():
	case p.Rest != nil:
		r.set.within = true // what decides this one decides that
		r.command(&buildstep.Command{Words: p.Rest, Dir: dir, Perhaps: c.Perhaps}, via)
	case p.Scripts != nil:
		r.scripts(&p, dir, c.Perhaps, via)
	case p.Compiles != nil:
		if c.Perhaps || !r.compile(p.Compiles, dir, via) {
			r.anything(via)
		}
	case p.Builds != nil:
		r.touches(c, via) // the program it runs is given the words after its own
		if !r.builds(p.Builds, p.Name, dir, c.Perhaps, via) {
			if p.Builds.Work.Runs {
				r.gap(model.ReasonConfiguration, at, "which program "+p.Name+" builds and runs")
			}
			r.anything(via)
		}
	case p.Packages != nil:
		r.packageTests(&p, dir, via)
		r.anything(via)
	case p.Run != nil:
		r.packageRun(&p, dir, via)
		r.touches(c, via)
		r.anything(via)
	case p.TestFiles != nil:
		r.tests(&p, dir, via)
		r.anything(via)
	case p.Tests:
		r.gap(model.ReasonConfiguration, at, "the tests of the project it runs: the command names no one function")
		r.anything(via)
	default:
		from := dir
		if len(p.Dirs) > 0 && known {
			from = r.moduleHome(&p, dir, paths, via)
		}
		r.load(&p, from, via)
		r.touches(c, via)
		r.anything(via)
	}
	for _, name := range p.Placed {
		if r.named == nil {
			break
		}
		if placed[name] {
			continue // it is found, and is run
		}
		if put := r.named(name); put != nil {
			r.gap(model.ReasonConfiguration, *put, "whether "+p.Name+" runs the "+name+" this puts there before the program")
		}
	}
	if p.Rest == nil {
		for _, name := range p.Env {
			if p.Leaves() && p.OnlySkips(name) {
				continue
			}
			value, set := r.variable(name)
			for _, im := range r.unheld {
				if !set {
					r.gap(model.ReasonConfiguration, im.at, "whether this file sets "+name+", which has "+p.Name+" run more, or less: the checkout does not say")
				}
			}
			if name == p.Named && strings.HasPrefix(value, runnerRoot) { // a file of the runner holds nothing of the tool's programs but what a step before writes
				w := r.before(value, r.until(stood), false)
				r.doubt(w.doubts)
				if w.none {
					continue
				}
			}
			if value != "" && !slices.Contains(settled, name) {
				r.gap(model.ReasonConfiguration, at, "what "+name+" has "+p.Name+" run besides, or not run")
			}
		}
	}
	for _, name := range p.Settings {
		if p.Leaves() && p.Scripts == nil {
			break // what a compiler that writes nothing kept of an earlier run
		}
		for home := range upwards(dir) {
			w := r.before(shellline.Join(home, name), r.until(stood), false)
			r.doubt(w.doubts)
			sets := r.files.settings[w.source]
			if _, whole := sets[""]; w.found && w.file && whole {
				for _, s := range slices.Sorted(maps.Keys(sets)) {
					if p.Reads(s) && (!p.Leaves() || !p.OnlySkips(s)) {
						r.gap(model.ReasonConfiguration, at, "what "+p.Name+" runs besides, or not: "+w.source+" sets "+s)
					}
				}
			} else if !w.none {
				r.gap(model.ReasonConfiguration, at, "what "+p.Name+" runs besides, or in its place: "+name+" may set it")
				break
			}
			if path.IsAbs(name) {
				break
			}
		}
	}
	if p.Project != nil && len(p.Files) > 0 {
		r.project(&p, dir, stood, at)
	}
	if c.Perhaps && p.Rest == nil && len(r.loads)+len(r.gaps) > starts {
		r.maybe(c, at)
	}
	if n := p.Network; n != nil && !slices.ContainsFunc(r.nets, func(o *catalog.NetworkCall) bool {
		return o.Name == n.Name && slices.Equal(o.Settings, n.Settings) && o.Sends == n.Sends && o.Known == n.Known
	}) {
		r.nets = append(r.nets, n)
	}
	r.into(c, via)
}

// into are the files the redirections of command c write.
func (r *scripter) into(c *buildstep.Command, via []startPlace) {
	for _, w := range c.Into {
		for _, e := range buildstep.Effects(nil, &buildstep.Command{Into: []catalog.CommandWord{w}, Dir: c.Dir, Perhaps: c.Perhaps}) {
			r.steps = append(r.steps, effectStep(e, r.at, via))
		}
	}
}

// maybe records that command c at the place at may run or not.
func (r *scripter) maybe(c *buildstep.Command, at startPlace) {
	r.gap(model.ReasonUnexpandedMacro, at, "whether this command runs: "+r.decides(c))
}

// decides is what says whether command c runs.
func (r *scripter) decides(c *buildstep.Command) string {
	if c.Otherwise {
		return "only if the first fails"
	}
	return cmp.Or(r.why, "the line has a shell decide it")
}

// looked is where the program of command c is found: at the path it is written by, or by its name where programs are looked for.
func (r *scripter) looked(c *buildstep.Command) (w startWay, at string, ok bool) {
	if len(c.Words) == 0 || !c.Words[0].Exact || c.Words[0].Text == "" {
		return w, "", false
	}
	name := c.Words[0].Text
	if path.Base(name) != name {
		if at = shellline.Join(c.Dir, name); at == "" {
			return w, "", false
		}
		return r.find(at, true), at, true
	}
	w, at = byName(name, r.paths, func(p string) startWay { return r.find(p, true) })
	return w, at, w.found || len(w.either) > 0
}

// another records that the image may hold a program of the name of command c's that is found before the one found.
func (r *scripter) another(c *buildstep.Command, at startPlace) {
	if name := c.Words[0].Text; path.Base(name) == name {
		r.gap(model.ReasonConfiguration, at, anotherProgram(name))
	}
}

func anotherProgram(name string) string {
	return "whether the image holds another program named " + name + " that is found first"
}

// byName is the first program of the name in the directories dirs, and its path.
func byName(name string, dirs []string, way func(p string) startWay) (w startWay, at string) {
	w.none = true
	for _, d := range dirs {
		p := path.Join(d, name)
		if found := way(p); found.found || len(found.either) > 0 {
			return found, p
		} else if w.none && !found.none {
			w, at = found, p
		}
	}
	return w, at
}

// project records what the configuration of the program's project has tool p run besides it, or in its place: the one a flag
// names, else the nearest above the program and the nearest above the directory dir the tool runs in, for its version
// decides which of the two it takes. The steps since stood are the program's own.
func (r *scripter) project(p *catalog.Program, dir string, stood stepMark, at startPlace) {
	// reads reports that a file is there, or may be.
	reads := func(file string) bool {
		w := r.before(file, r.until(stood), false)
		r.doubt(w.doubts)
		if w.none || w.found && !w.file {
			return false
		}
		sets := r.files.settings[w.source]
		if _, whole := sets[""]; !w.found || !whole {
			r.gap(model.ReasonConfiguration, at, "what "+p.Name+" runs besides, or in its place: "+path.Base(file)+" may set it")
			return true
		}
		for _, s := range slices.Sorted(maps.Keys(sets)) {
			if s != "" {
				r.gap(model.ReasonConfiguration, at, "what "+p.Name+" runs besides, or in its place: "+w.source+" sets "+s)
			}
		}
		return true
	}
	if p.Config != "" {
		named := shellline.Join(dir, p.Config)
		if named == "" || !reads(path.Join(named, p.Project.File)) && !reads(named) {
			r.gap(model.ReasonConfiguration, at, "what "+p.Name+" runs besides, or in its place: the configuration "+p.Config+" may set it")
		}
		return
	}
	above := ""
	if program := shellline.Join(dir, p.Files[0]); program != "" {
		above = path.Dir(program)
	}
	for _, home := range []string{above, dir} {
		for d := range upwards(home) {
			if reads(path.Join(d, p.Project.File)) {
				break
			}
		}
	}
}

// put is the step that puts a file where the tool written name is looked for, nil when none does.
func (r *scripter) put(name, dir string) *startPlace {
	at := []string{shellline.Join(dir, name)}
	if path.Base(name) == name {
		at = at[:0]
		for _, d := range r.paths {
			at = append(at, path.Join(d, name))
		}
	}
	for _, p := range at {
		if p == "" {
			continue
		}
		if w := r.find(p, true); w.found && len(w.places) > 0 {
			return &w.places[0]
		} else if !w.none {
			return &w.gap.at
		}
	}
	return nil
}

// other follows a command no rule of a tool that runs something else reads; known says that there is one for the tool.
func (r *scripter) other(c *buildstep.Command, known, edits bool, via []startPlace) {
	at := r.place(via)
	r.node(c, via)
	if len(c.Words) > 0 && ends[path.Base(c.Words[0].Text)] {
		r.stops(at)
	}
	does, read := catalog.ReadCommand(r.rules, c.Words)
	var way startWay
	var found bool
	if !known && !read {
		var p string
		if way, p, found = r.looked(c); found && way.found && way.file {
			if script := r.files.shells[way.source]; script != nil {
				outer := r.env
				r.env = envWith(r.env, c.Sets)
				r.doubt(way.doubts)
				r.another(c, at)
				if c.Words[0].Text != path.Base(c.Words[0].Text) { // $0 is the path as it is written
					p = c.Words[0].Text
				}
				r.program(c, &way, script, p, via)
				r.env = outer
				r.into(c, via)
				return
			}
		}
	}
	switch {
	case edits:
	case read && !known:
		r.carries(c, &does, via)
	default:
		r.touches(c, via)
	}
	for _, e := range buildstep.Effects(r.rules, c) {
		if e.Run != nil || e.Words != nil {
			r.anything(via)
			continue
		}
		r.steps = append(r.steps, effectStep(e, r.at, via))
	}
	if len(c.Words) == 0 {
		if len(c.Into) == 0 { // else it writes a file, or what the commands in brackets before it print, and runs nothing
			r.unnamed(at, "what this line runs")
		}
		return
	}
	if !known && read && does.Runs == nil {
		return // it runs nothing of the repository
	}
	name := c.Words[0].Text
	if !c.Words[0].Exact {
		r.unnamed(at, "the program: a shell or a variable decides it")
		return
	}
	if found && way.found {
		if !way.file {
			r.gap(model.ReasonConfiguration, at, "the program "+name+": a directory is there, which no system runs")
			return
		}
		r.loads = append(r.loads, startLoad{way: way, via: via, program: true})
		r.doubt(way.doubts)
		r.another(c, at)
		if c.Perhaps {
			r.maybe(c, at)
		}
		return
	}
	if found && len(way.either) > 0 { // one of them is there: each is given, and the gap says so
		for _, e := range way.either {
			r.loads = append(r.loads, startLoad{way: e, via: via, program: true})
		}
		r.add(way.gap)
		r.doubt(way.doubts)
		if c.Perhaps {
			r.maybe(c, at)
		}
		return
	}
	r.gap(model.ReasonOutsideCode, at, "what "+name+" runs: no rule reads this command")
}

// first follows what the program p runs before its own, started in directory dir: the files its flags name, and those the
// flags of its variable do, which come first. It returns that variable where all of it is read.
func (r *scripter) first(p *catalog.Program, dir string, via []startPlace) (settled []string) {
	if value := r.env[p.Options]; p.Options != "" && value != "" && !shellline.Varies(value) {
		if o, ok := catalog.ReadOptions(r.rules, p.Options, value); ok {
			settled = append(settled, p.Options)
			own := p.Preloads
			p.Also, p.Preloads = append(o.Also, p.Also...), o.Preloads
			for _, l := range own {
				p.Preload(l)
			}
		}
	}
	var unread []string
	for _, word := range p.Also {
		if !slices.ContainsFunc(p.Preloads, func(l catalog.Preload) bool { return l.Word == word }) {
			unread = append(unread, word)
		}
	}
	if len(unread) > 0 {
		r.gap(model.ReasonConfiguration, r.place(via), "what it runs before: "+strings.Join(unread, ", "))
	}
	for _, l := range p.Preloads {
		r.file(&catalog.Program{Name: p.Name, Files: l.Files}, dir, true, via)
	}
	if len(p.Preloads) > 0 && (p.Scripts != nil || p.Compiles != nil) {
		r.anything(via) // what the tool then runs, or writes, is another program's
	}
	return settled
}

// modulePaths are the directories the variable of p's Paths names, in order, for a program started in directory dir; known is
// false where it is not known whether one is there, or not all of them are looked in. One that the directory above, which is
// there, does not hold is none: it is passed over.
func (r *scripter) modulePaths(p *catalog.Program, dir string) (paths []string, known bool) {
	if p.Paths == nil || r.env[p.Paths.Env] == "" {
		return nil, true
	}
	if p.Unpathed {
		return nil, false
	}
	for _, d := range strings.Split(r.env[p.Paths.Env], ":") {
		at := shellline.Join(dir, d) // an empty one is the directory itself
		if at == "" || shellline.Varies(d) || d != "" && d[0] == '~' {
			return nil, false
		}
		w := r.find(at, false)
		if up := r.find(path.Dir(at), false); w.none && up.found && !up.file {
			r.doubt(r.find(at, true).doubts) // a command may have made it
			continue
		}
		if !w.found || w.file {
			return nil, false
		}
		paths = append(paths, at)
	}
	return paths, true
}

// customized follows the module p runs first wherever it finds one, looked for in paths. It returns the names of the files
// that are settled by that.
func (r *scripter) customized(p *catalog.Program, paths []string, via []startPlace) map[string]bool {
	settled := map[string]bool{}
	look := func(names []string) (w startWay, name string, is bool) {
		for _, d := range paths {
			for _, n := range names {
				if w = r.find(path.Join(d, n), true); w.found && w.file || !w.found && !w.none {
					return w, n, true
				}
				r.doubt(w.doubts)
			}
		}
		return w, "", false
	}
	if w, name, is := look(p.Paths.First); is {
		if w.found {
			r.loads = append(r.loads, startLoad{way: w, via: via, loaded: true})
			settled[name] = true
		} else {
			r.add(w.gap)
		}
		r.doubt(w.doubts)
	}
	if _, name, is := look(p.Paths.Maybe); is {
		r.gap(model.ReasonConfiguration, r.place(via), "whether "+p.Name+" runs the "+name+" of a directory "+p.Paths.Env+" names before the program: it does where the packages of its user are on")
	}
	return settled
}

// moduleHome is the directory the module p runs is found in: the one it runs in, dir, or the first of paths that holds a
// module or package of the outermost name. A directory of the name that is no package counts only where none does.
func (r *scripter) moduleHome(p *catalog.Program, dir string, paths []string, via []startPlace) string {
	if dir == "" || len(paths) == 0 {
		return dir
	}
	top := p.Dirs[0]
	var plain []string
	var doubts []startGap
	for _, d := range append([]string{dir}, paths...) {
		for _, name := range []string{path.Join(top, p.Marks), top + path.Ext(p.Files[len(p.Files)-1])} {
			w := r.find(path.Join(d, name), true)
			if !w.none && (!w.found || w.file) {
				r.doubt(doubts)
				return d // load follows it from there, or says what is not known
			}
			doubts = append(doubts, w.doubts...)
		}
		if w := r.find(path.Join(d, top), false); w.found && !w.file && !slices.Contains(plain, d) {
			plain = append(plain, d)
		}
	}
	switch len(plain) {
	case 0:
		return dir
	case 1:
	default:
		r.gap(model.ReasonConfiguration, r.place(via), "which directory "+top+" it runs a module of: "+plain[0]+" and "+plain[1]+" hold one")
	}
	return plain[0]
}

// load follows a command that runs a file.
func (r *scripter) load(p *catalog.Program, dir string, via []startPlace) {
	if p.Contract != nil {
		r.contract(p, dir, via)
		return
	}
	r.file(p, dir, false, via)
}

// file follows the file p runs, in directory dir, or, with loaded, one it loads before its program.
func (r *scripter) file(p *catalog.Program, dir string, loaded bool, via []startPlace) {
	at := r.place(via)
	var doubts []startGap
	var first *startWay
	var unmarked *startWay // a package some directory of which holds no file that marks it: one installed is taken before it
	for i, name := range p.Files {
		file := shellline.Join(dir, name)
		if file == "" {
			r.gap(model.ReasonConfiguration, at, "the directory "+name+" is looked for in")
			return
		}
		w := r.find(file, true)
		switch {
		case w.found && !w.file:
			continue // a directory
		case w.found && i == 0 && !r.marked(p, p.Dirs, dir):
			unmarked = &w
			continue
		case w.found:
			if r.files.manifests[w.source] != nil && path.Ext(w.source) == ".json" { // a manifest that is code runs itself
				r.gap(model.ReasonConfiguration, at, "the file "+w.source+" names")
				return
			}
			if i > 0 {
				r.packages(p, len(p.Dirs)-1, dir, via) // the last name is the module's
			} else {
				r.packages(p, len(p.Dirs), dir, via)
			}
			r.loads = append(r.loads, startLoad{way: w, via: via, loaded: loaded})
			r.doubt(w.doubts)
			if i > 0 && len(p.Dirs) > 0 && !r.marked(p, p.Dirs[:len(p.Dirs)-1], dir) {
				r.unsure(p, w.source, at)
			}
			return
		case !w.none:
			r.add(w.gap)
			r.doubt(w.doubts)
			return
		}
		if i == 0 && len(p.Dirs) > 0 && r.marked(p, p.Dirs, dir) {
			r.packages(p, len(p.Dirs), dir, via)
			r.gap(model.ReasonConfiguration, at, "what the package "+p.Dirs[len(p.Dirs)-1]+" runs: it holds no "+path.Base(name))
			return
		}
		if first == nil {
			first, doubts = &w, w.doubts
		}
	}
	if unmarked != nil {
		r.packages(p, len(p.Dirs), dir, via)
		r.loads = append(r.loads, startLoad{way: *unmarked, via: via, loaded: loaded})
		r.doubt(unmarked.doubts)
		r.unsure(p, unmarked.source, at)
		return
	}
	for _, d := range doubts { // a command not read may have made it
		r.gap(model.ReasonGeneratedCodeAbsent, d.at, p.Files[0]+", which this may write")
	}
	switch {
	case len(doubts) > 0:
	case first != nil:
		r.add(first.gap)
	default:
		r.gap(model.ReasonConfiguration, at, "what running the directory "+p.Files[0]+" runs")
	}
}

// packages records that the first n packages of the dotted name a program is run by are loaded before it, the outermost
// first: the file that marks each runs (docs.python.org/3/reference/import.html, "Regular packages").
func (r *scripter) packages(p *catalog.Program, n int, dir string, via []startPlace) {
	for _, d := range p.Dirs[:max(n, 0)] {
		at := shellline.Join(dir, path.Join(d, p.Marks))
		if at == "" {
			continue // load has said that the directory is not known
		}
		switch w := r.find(at, true); {
		case w.found && w.file:
			r.loads = append(r.loads, startLoad{way: w, via: via, loaded: true})
			r.doubt(w.doubts)
		case !w.none:
			r.add(w.gap)
			r.doubt(w.doubts)
		default: // none is there: load says what that leaves open; a command may have made one
			for _, g := range w.doubts {
				r.gap(model.ReasonGeneratedCodeAbsent, g.at, at+", which this may write, and which runs first")
			}
		}
	}
}

// unsure records that the source found may not be what the name runs.
func (r *scripter) unsure(p *catalog.Program, source string, at startPlace) {
	r.gap(model.ReasonConfiguration, at, "whether it is "+source+": an installed package of the name is taken before a directory without "+p.Marks)
}

// marked reports that each of the directories dirs of the dotted name a program is run by holds the file that makes it a
// package.
func (r *scripter) marked(p *catalog.Program, dirs []string, dir string) bool {
	for _, d := range dirs {
		if at := shellline.Join(dir, path.Join(d, p.Marks)); at == "" || r.find(at, false).none {
			return false
		}
	}
	return true
}

// contract follows a command that runs functions of a contract.
func (r *scripter) contract(p *catalog.Program, dir string, via []startPlace) {
	c, at := p.Contract, r.place(via)
	if c.Loose {
		r.gap(model.ReasonUnexpandedMacro, at, "which function it runs: a word of the command a variable decides may say it")
	}
	if c.Resumes {
		r.gap(model.ReasonOutsideCode, at, "the transactions an earlier run saved: it runs no function, and sends those")
		return
	}
	file := shellline.Join(dir, c.File)
	if file == "" {
		r.gap(model.ReasonConfiguration, at, "the directory "+c.File+" is looked for in")
		return
	}
	w := r.find(file, true)
	if !w.found || !w.file {
		r.gap(model.ReasonConfiguration, at, "the contract "+c.File+": the checkout holds no such file")
		return
	}
	r.loads = append(r.loads, startLoad{way: w, via: via, contract: c})
	r.doubt(w.doubts)
}

// scripts follows a call that runs scripts of the package at or above directory dir.
func (r *scripter) scripts(p *catalog.Program, dir string, perhaps bool, via []startPlace) {
	call, at := p.Scripts, r.place(via)
	unread := func(read string) {
		r.gap(model.ReasonConfiguration, at, read)
		r.anything(via)
	}
	r.asks = r.asks || len(call.Runs) > 0
	needed := slices.ContainsFunc(call.Runs, func(s catalog.ScriptRun) bool { return !s.Around })
	if dir == "" {
		unread("the directory whose " + call.File + " it reads")
		return
	}
	var w startWay
	home := dir
	for home = range upwards(dir) {
		if w = r.find(path.Join(home, call.File), false); !w.none || p.Dir != "" || home == "/" {
			break
		}
		if call.Above && !r.find(path.Join(home, "node_modules"), false).none {
			unread("the package whose scripts it runs: " + home + " holds installed packages and no " + call.File)
			return
		}
	}
	switch {
	case w.none && !needed:
		return // there is no package to run a script of
	case w.none:
		unread("the scripts of " + call.File + ": no file of the name is known in " + dir + " or above it")
		return
	case !w.found:
		r.add(w.gap)
		r.doubt(w.doubts)
		r.anything(via)
		return
	}
	r.doubt(w.doubts)
	if home != dir && !call.Above {
		r.gap(model.ReasonConfiguration, at, "whether "+p.Name+" takes the "+call.File+" of a directory above the one it runs in")
	}
	if call.Install && r.installs(call, home, w.source) {
		unread("what else the install runs: another package of the checkout, or a build beside " + call.File)
	}
	pk := r.files.manifests[w.source]
	if pk == nil || pk.open && len(pk.scripts) == 0 {
		unread("the scripts " + w.source + " states: it could not be read")
		return
	}
	runs, known := call.Sure, call.Sure
	if !known && slices.ContainsFunc(call.Runs, func(s catalog.ScriptRun) bool { _, stated := pk.scripts[s.Name]; return stated && s.Around }) {
		runs, known = call.Around(r.manager(call, home))
	}
	for _, s := range call.Runs {
		script, stated := pk.scripts[s.Name]
		switch {
		case s.Around && (!stated || known && !runs):
			continue
		case !stated && call.Else != "":
			r.line(call.Else+quoted(p.Args), home, perhaps, via)
			continue
		case !stated && call.Installed:
			r.command(&buildstep.Command{Words: append([]catalog.CommandWord{{Text: s.Name, Exact: true}}, p.Args...), Dir: dir, Perhaps: perhaps}, via)
			continue
		case !stated:
			unread("the script " + s.Name + ": " + w.source + " states none of the name")
			continue
		}
		key := w.source + "\x00" + s.Name
		if r.in[key] {
			r.gap(model.ReasonUnexpandedMacro, script.at, "how often this script runs itself")
			r.anything(via)
			continue
		}
		text := script.text
		if !s.Around {
			text += quoted(p.Args)
		}
		names := r.shellOf(call, home)
		state := r.state(key+strings.Repeat("*", int(names)), text, perhaps)
		if was, again := r.ran[state]; again {
			if was.steps > 0 && (!was.exact || was.end != r.mark()) {
				r.gap(model.ReasonUnexpandedMacro, script.at, "what this script does when it runs again: what ran since may have written the files it reads")
				r.anything(append(slices.Clip(via), script.at))
			}
			continue
		}
		if len(r.ran) >= scriptRuns {
			r.gap(model.ReasonUnexpandedMacro, script.at, "what this script runs: the command leads through too many scripts to follow")
			r.anything(append(slices.Clip(via), script.at))
			continue
		}
		if r.ran == nil {
			r.ran = map[string]scriptRun{}
		}
		r.ran[state] = scriptRun{}
		stood := r.mark()
		r.files.runs(script.at, append([]startPlace{r.at}, via...), r.mayNot || perhaps || s.Around && !known)
		if s.Around && !known {
			r.gap(model.ReasonConfiguration, script.at, "whether "+p.Name+" runs this script: its version or a setting decides")
		}
		r.in[key] = true
		r.lines = append(r.lines, text)
		outer, was := r.paths, r.names
		r.paths, r.names = append(binPaths(home), outer...), names
		r.line(text, home, perhaps, append(slices.Clip(via), script.at))
		r.paths, r.names = outer, was
		delete(r.in, key)
		r.lines = r.lines[:len(r.lines)-1]
		did := r.since(stood)
		r.ran[state] = scriptRun{steps: len(did), end: r.mark(),
			exact: !slices.ContainsFunc(did, func(s startStep) bool { return s.compiled == nil && (!s.makes || s.open) })}
	}
}

// manager is the package manager, with its version, the package in directory home is for: the one the nearest manifest at or
// above it names, else the one the nearest lock file is written by; "" where neither is known.
func (r *scripter) manager(call *catalog.ScriptCall, home string) string {
	for _, name := range []string{call.File, call.Lock} {
		if name == "" {
			continue
		}
		for d := range upwards(home) {
			w := r.find(path.Join(d, name), false)
			r.doubt(w.doubts)
			if !w.none {
				if !w.found || !w.file {
					return ""
				}
				if stated := r.files.settings[w.source][managerName]; stated != "" || name == call.Lock {
					return stated
				}
			}
		}
	}
	return ""
}

// managerName is the row of a manifest or lock file naming the package manager it is for (model.ManagerSettings).
const managerName = "packageManager"

// scriptRuns is how many runs of a script one command is followed through. Each file one starts is looked for behind every
// run before it, so a command costs at most the square, 4096 steps looked at for a path, and the commands of a repository
// a fixed amount each, however its scripts call each other.
const scriptRuns = 64

// scriptRun is what a script did: how many steps, where they stood after it, and whether each is known exactly, so that
// running it again at once changes nothing.
type scriptRun struct {
	steps int
	end   stepMark
	exact bool
}

// state is what decides what a run of the script key does, beside the files: its line, whether it runs at all, and of the
// environment the variables some rule asks for: of one that holds flags or directories the value, of another only that it is
// set, and to something, is ever asked. A variable the line itself names counts by its value too.
func (r *scripter) state(key, text string, perhaps bool) string {
	if r.asked == nil {
		r.asked = map[string]bool{}
		for i := range r.rules {
			o, p := r.rules[i].Options, r.rules[i].Paths
			if f := r.rules[i].Container; f != nil {
				f.Settings(func(name string) { r.asked[strings.ToLower(name)] = true })
			}
			for _, name := range r.rules[i].Env {
				n := strings.ToLower(name)
				r.asked[n] = r.asked[n] || name == o || p != nil && name == p.Env
			}
			if b := r.rules[i].Builds; b != nil {
				for _, name := range slices.Concat(b.IntoEnv, b.MachineEnv, b.FlagsEnv, b.RootEnv) {
					r.asked[strings.ToLower(name)] = true
				}
			}
		}
	}
	parts := []string{key, text}
	if perhaps {
		parts = append(parts, "perhaps")
	}
	var set []string
	for name, value := range r.env {
		n := strings.ToLower(name)
		if read, asked := r.asked[n]; asked {
			switch {
			case read:
				n = name + "=" + value
			case value != "":
				n += "="
			}
			set = append(set, n)
		} else if refers(text, name) || r.configures(name) {
			set = append(set, name+"="+value)
		}
	}
	slices.Sort(set)
	return strings.Join(append(parts, set...), "\x00")
}

// refers reports that a line names the variable.
func refers(line, name string) bool {
	return strings.Contains(line, "$"+name) || strings.Contains(line, "${"+name)
}

// told reports that a run of each script being run is told (state) from one with another value of the variable: each names it,
// up to the one whose line sets it.
func (r *scripter) told(name string) bool {
	for _, line := range slices.Backward(r.lines) {
		if !refers(line, name) {
			return strings.Contains(line, name+"=")
		}
	}
	return true
}

// configures reports that a variable gives a setting of a tool that builds.
func (r *scripter) configures(name string) bool {
	return slices.ContainsFunc(r.rules, func(c catalog.CommandRule) bool {
		return c.Builds != nil && c.Builds.SettingEnv != "" && strings.HasPrefix(name, c.Builds.SettingEnv)
	})
}

// variable is the value of a variable a rule asks for, whatever the case of its letters.
func (r *scripter) variable(name string) (value string, set bool) {
	for n, v := range r.env {
		if strings.EqualFold(n, name) {
			set = true
			value = max(value, v) // of two that differ in case, one with a value
		}
	}
	return value, set
}

// binPaths are the directories a script's programs are looked for in first: of the packages installed beside its package or
// above it.
func binPaths(home string) []string {
	var out []string
	for d := range upwards(home) {
		out = append(out, path.Join(d, "node_modules", ".bin"))
	}
	return out
}

// installs reports that an install in directory home, whose manifest is the checkout's source, may run more than that
// manifest's scripts: those of a package of the checkout below it, or of one it is a workspace of, or a build.
func (r *scripter) installs(call *catalog.ScriptCall, home, source string) bool {
	for _, name := range call.Builds {
		if !r.find(path.Join(home, name), false).none {
			return true
		}
	}
	for d := range upwards(home) {
		if d == home {
			continue
		}
		if !r.find(path.Join(d, call.File), false).none {
			return true
		}
	}
	return slices.ContainsFunc(r.files.installing(call.Runs), func(p string) bool {
		_, in := below(path.Dir(p), path.Dir(source))
		return p != source && (in || path.Dir(source) == ".")
	})
}

// installing are the manifests that state one of the scripts runs.
func (x *startFiles) installing(runs []catalog.ScriptRun) []string {
	names := ""
	for _, s := range runs {
		names += s.Name + "\x00"
	}
	if out, ok := x.installers[names]; ok {
		return out
	}
	var out []string
	for _, p := range slices.Sorted(maps.Keys(x.manifests)) {
		if slices.ContainsFunc(runs, func(s catalog.ScriptRun) bool { _, is := x.manifests[p].scripts[s.Name]; return is }) {
			out = append(out, p)
		}
	}
	if x.installers == nil {
		x.installers = map[string][]string{}
	}
	x.installers[names] = out
	return out
}

// quoted is words as they are added to a script's line.
func quoted(words []catalog.CommandWord) string {
	var b strings.Builder
	for _, w := range words {
		if w.Exact {
			b.WriteString(" '" + strings.ReplaceAll(w.Text, "'", `'\''`) + "'")
		} else {
			b.WriteString(" " + unsaid)
		}
	}
	return b.String()
}

// compile records what a compiler's call writes, false when that is not known: no configuration is found, or it does not
// say where it writes.
func (r *scripter) compile(c *catalog.CompileCall, dir string, via []startPlace) bool {
	if dir == "" {
		return false
	}
	var w startWay
	var at string // the configuration, where the call finds it
	if c.Config != "" {
		at = shellline.Join(dir, c.Config)
		if w = r.find(at, false); w.found && !w.file {
			at = path.Join(at, c.Within)
			w = r.find(at, false)
		}
	} else {
		for home := range upwards(dir) {
			at = path.Join(home, c.File)
			if w = r.find(at, false); !w.none {
				break
			}
		}
	}
	rows := r.files.outputs[w.source]
	if !w.found || !w.file || len(rows) == 0 || len(w.doubts) > 0 {
		return false
	}
	// The rows name directories of the checkout; here each stands where it does relative to the configuration.
	here := func(p string) string {
		rel, err := filepath.Rel(path.Dir(w.source), p)
		if err != nil {
			return ""
		}
		return path.Join(path.Dir(at), filepath.ToSlash(rel))
	}
	s := startStep{key: here(rows[0].dir) + "/", at: r.at, via: via, compiled: []startOutput{}}
	for _, o := range rows {
		o.dir, o.source = here(o.dir), here(o.source)
		if o.dir == "" || o.source == "" {
			return false
		}
		if o.ext == "" {
			if s.omits == nil {
				s.omits = map[string]bool{}
			}
			s.omits[o.source] = true
			continue
		}
		s.compiled = append(s.compiled, o)
	}
	r.steps = append(r.steps, s)
	return true
}

// startRunner is a program that runs a line: by the file stating it and its row there, by way of the lines via, or, with perhaps, maybe.
type startRunner struct {
	path    string
	row     uint32
	via     []startPlace
	perhaps bool
	builds  bool // the build of the image runs it
}

// ranBy is of with by, the ways of a program that is there already kept to one: the first, or the first that is certain. of is left as it is: a copy
// of the lines so far may hold it (jobRun.step).
func ranBy(of []startRunner, by startRunner) []startRunner {
	i := slices.IndexFunc(of, func(o startRunner) bool { return o.path == by.path && o.row == by.row })
	if i >= 0 && (by.perhaps || !of[i].perhaps) {
		return of
	}
	of = slices.Clone(of)
	if i < 0 {
		return append(of, by)
	}
	of[i] = by
	return of
}

// runs records that the program followed, or the build of its image, runs the line at, by way of the lines via; perhaps: that it may.
func (x *startFiles) runs(at startPlace, via []startPlace, perhaps bool) {
	if x.by == nil {
		return
	}
	by := x.by()
	by.via, by.perhaps = slices.Clone(via), perhaps
	in := &x.ran
	if by.builds {
		in = &x.builds
	}
	if *in == nil {
		*in = map[startPlace][]startRunner{}
	}
	(*in)[at] = ranBy((*in)[at], by)
}

// follows has the lines met until the function returned is called be run by the program at row of the file at path p.
func (x *startFiles) follows(p string, row uint32) func() {
	return x.followsBy(func() startRunner { return startRunner{path: p, row: row} })
}

func (x *startFiles) followsBy(by func() startRunner) func() {
	outer, again := x.by, x.again
	x.by, x.again = by, false
	return func() { x.by, x.again = outer, again }
}

// scripted are the steps of step s, of stage si, a command that runs something else: s stands at limit of the stage's steps
// read so far.
func (x *follower) scripted(si int, s *startStep, limit int) []startStep {
	env := x.environment(si, s.run.env)
	for _, w := range s.run.sets {
		name, value, _ := strings.Cut(w, "=")
		if shellline.Varies(value) {
			value = unsaid
		}
		env[name] = value
	}
	r := x.shell(si, s.at, limit)
	r.env, r.given = env, x.givenTo(si, s.run.given)
	var sets []catalog.CommandWord
	for _, w := range s.run.sets {
		sets = append(sets, buildstep.WordOf(w))
	}
	r.given = without(r.given, sets)
	c := &buildstep.Command{Words: s.run.words, Into: s.run.into, Prints: len(s.run.into), Sets: sets, Dir: s.key, Perhaps: s.run.perhaps}
	if shellline.Varies(c.Dir) { // buildstep.UnsaidDir
		c.Dir = ""
	}
	hands := buildstep.Hands(buildstep.Kept(r.rules, c))
	r.build(c, nil)
	if !hands { // followed for what it does besides: what it does to the files stands beside it
		return nil
	}
	return r.steps
}

// build follows a command of a build, of which only what it does to the files is asked: where any of that is not known, the
// command at the place that says so may write any file. That it does what a list of the programs' own calls tells is noted, at its step.
func (r *scripter) build(c *buildstep.Command, via []startPlace) {
	r.begin(r.at)
	if shellline.Varies(c.Dir) { // buildstep.UnsaidDir
		c.Dir = ""
	}
	stood := r.mark()
	r.command(c, via)
	if len(r.chains) > 0 {
		r.files.inImages(model.UnfollowedChain, r.at)
	}
	if len(r.set.changed) > 0 {
		r.files.inImages(model.UnfollowedSetting, r.at)
	}
	if r.apart {
		r.files.inImages(model.UnfollowedContainer, r.at)
	}
	for _, g := range r.gaps {
		if !slices.ContainsFunc(r.since(stood), func(s startStep) bool {
			return s.perhaps && s.open && !s.adds && s.key == buildstep.AnyFile && s.last() == g.at
		}) {
			r.steps = append(r.steps, startStep{perhaps: true, open: true, key: buildstep.AnyFile, at: g.at})
		}
	}
}

// puts is the step of stage si before step limit (-1: all), or of the stages it starts from, that puts a file of the name
// somewhere: itself, or in a directory of the checkout it brings.
func (x *follower) puts(si int, name string, limit int) *startPlace {
	steps := x.steps(si)
	if limit >= 0 {
		steps = steps[:limit]
	}
	for i := range steps {
		s := &steps[i]
		if path.Base(s.key) == name || path.Base(s.value) == name || !s.hasFrom && !s.makes && !s.perhaps && s.compiled == nil && x.tree.files[path.Join(x.dir, path.Join("/", s.value), name)] {
			return &s.at
		}
	}
	if b, ok := x.base(si); ok {
		return x.puts(b, name, -1)
	}
	return nil
}

// shell follows commands of the step at the place at of stage si, which stands at limit of the stage's steps.
func (x *follower) shell(si int, at startPlace, limit int) *scripter {
	set, _, _ := inherited(x, si, func(s *startScope) (*startWord, bool) { return s.searched, s.searched != nil })
	return &scripter{files: x.files, tree: x.tree, built: true, rules: x.rules, at: at, paths: searchPath(set), in: map[string]bool{},
		look:  func(p string, program bool) startWay { return x.follow(si, p, limit, program) },
		named: func(name string) *startPlace { return x.puts(si, name, limit) }}
}

// givenTo are the values whoever builds may change that the steps of stage si have, given its own.
func (x *follower) givenTo(si int, own map[string]startGiven) map[string]startGiven {
	out := maps.Clone(own)
	for b, ok := x.base(si); ok; b, ok = x.base(b) {
		for name, g := range x.stages[b].given {
			if _, set := out[name]; !set && g.kept {
				if out == nil {
					out = map[string]startGiven{}
				}
				out[name] = g
			}
		}
	}
	return out
}

// environment are the variables the steps of stage si run with, given those of the stage itself: a stage starts with those
// of the one it starts from.
func (x *follower) environment(si int, own map[string]string) map[string]string {
	env := envWith(own, nil)
	for b, ok := x.base(si); ok; b, ok = x.base(b) {
		for name, value := range x.stages[b].env {
			if _, set := env[name]; !set {
				env[name] = value
			}
		}
	}
	return env
}
