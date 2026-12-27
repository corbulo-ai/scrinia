package link

import (
	"cmp"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/buildstep"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
)

// A call of make is read in three steps: the file's variables as the call gives them (starts_make_expand.go), the lines it
// runs (starts_make_rules.go), and what those do to the files, a call of make among them read the same way (this file).
// Nothing of a makefile that is not read is passed over: what is not named as leaving the answer alone makes the call one
// that may write any file.

// makeVariable is an assignment of a makefile, as written, as the word before it (override, private). when says that it
// stands below a conditional.
type makeVariable struct {
	name, op, as, value string
	when                bool
	at                  startPlace
	after               int  // of one target, in a joined file: the assignments make has read where it stands
	late                bool // of one target, by += to a value the target does not set: what it adds is replaced where the variable is read
}

// makeLine is one line of a target's recipe. when says that it stands below a conditional.
type makeLine struct {
	text  string
	when  bool
	at    startPlace
	after int // of a joined file: the assignments make has read where a conditional stands

	// of a line maker.lines gives:
	asks   []makeAsk // the parts the environment decides
	runs   []string  // the commands that ran before it, to replace the variables of its target's lines
	target string    // its target
	file   bool      // the target is a file
	held   bool      // the directory holds that file, or may: make may not run the line
	before int       // the lines that ran when make looked for that file
	passes bool      // make goes on when it fails
	by     *maker    // who read it, with the variables its target has
}

// makeTarget is one rule's target.
type makeTarget struct {
	name      string
	needs     []string
	recipe    []makeLine // one empty line for a recipe that runs nothing
	variables bool       // the line gives the target the assignments own, and no needs
	own       []makeVariable
	when      bool
	double    bool // the rule has two colons: each such rule of the target is run by itself
	at        startPlace
	after     int // of a joined file: the assignments make has read where the rule stands
}

// makeExport is a variable the file has make give the commands it runs, or with not, keep from them. name is * for all.
type makeExport struct {
	name      string
	not, when bool
}

// makeFile is a makefile as the index stores it.
type makeFile struct {
	variables  []makeVariable
	targets    []makeTarget
	includes   []makeInclude
	unread     []startPlace // the lines that may set or add anything
	exports    []makeExport
	conditions []makeLine     // the texts its conditionals compare, and those of its lines that print a message
	scopes     map[uint32]int // per scope of the file's rows: its target
	prefix     bool           // it sets what a recipe's line starts with
	joined     bool           // it is made of a makefile and the files that one includes
}

// makeCall is one run of make: the directory it runs in, the variables its command line gives and those of its
// environment, and by variable the ones of the outer environment that may give it another value.
type makeCall struct {
	dir        string
	given, env map[string]string
	asks       map[string][]string
	open       bool // no file says who calls it: a variable nothing sets is that one's to give
}

// makeTool is what the rules say of make itself (catalog.CommandRule).
type makeTool struct {
	sources []string          // the endings of the files make's own rules make a file from
	preset  map[string]string // the variables make sets before it reads a file
}

func makeToolOf(rules []catalog.CommandRule) makeTool {
	out := makeTool{preset: map[string]string{}}
	for i := range rules {
		out.sources = append(out.sources, rules[i].Sources...)
		for _, p := range rules[i].Preset {
			name, value, known := strings.Cut(p, "=")
			if !known {
				value = unsaid
			}
			out.preset[name] = value
		}
	}
	return out
}

// makeNames are the makefiles make looks for in the directory it runs in, in order (GNU make manual §3.2).
var makeNames = []string{"GNUmakefile", "makefile", "Makefile"}

// makeShells are the shells whose lines are read as shell lines.
var makeShells = map[string]bool{"sh": true, "ash": true, "bash": true, "dash": true, "zsh": true}

// makeQuiet are the options a file may give make in MAKEFLAGS that change nothing a recipe writes.
var makeQuiet = map[string]bool{"-k": true, "-r": true, "-s": true, "--keep-going": true, "--no-builtin-rules": true,
	"--no-print-directory": true, "--output-sync": true, "--quiet": true, "--silent": true, "--warn-undefined-variables": true}

// makeJobs are the options with which make runs targets beside each other.
var makeJobs = map[string]bool{"-j": true, "--jobs": true}

// makeRun is what a build step's call of make does: the steps its targets take in the step's place.
type makeRun struct {
	files  *startFiles
	rules  []catalog.CommandRule
	step   *startStep
	file   *makeFile
	name   string   // the makefile as the call names it, or as make finds it
	first  []string // the paths make looks for a makefile at before that one
	path   string   // the path of the makefile
	tool   makeTool
	there  func(name string) bool // the directory make runs in holds something of the name
	sure   func(name string) bool // it does for certain before the first call; nil from then on, for a line of that one may take it away
	spent  *makeSpent
	decide map[string]bool      // the variables the image's environment, or a file of may, may set that decide a step
	may    map[string]makeMay   // by the name it has in decide: a variable a file that is not there may set
	calls  map[string]*makeNode // the calls read, by what they are given: nil while one is read
	jobs   bool                 // targets run beside each other
	unread []startPlace         // the lines of the makefiles that may set or add anything
	starts *starting            // nil for a build, of which only what it does to the files is asked
	sh     *scripter            // what follows the commands of a tool that runs something else, over the steps of the lines before
	unsure bool                 // the call may not run
}

// makeNode is what one call of make does, in order. A call that is given the same does the same, so it is read once.
type makeNode struct {
	items []makeItem
	times float64     // how often it runs
	reads []*makeLook // the makefiles it may read in place of the one followed
}

// makeItem is one thing a call does: a step, another call at the places via of the makefile, a command there of a tool that
// runs something else, started with the variables env, or a look for a file.
type makeItem struct {
	step   startStep
	target string
	call   *makeNode
	runs   *buildstep.Command
	env    map[string]string
	via    []startPlace
	look   *makeLook
	ends   bool   // the lines that run where look found nothing are over
	starts bool   // what runs starts is asked too, and not only what it writes
	lacks  string // of a step: what the call runs besides is not known, and why

	perhaps bool      // a conditional of the makefile, or the shell, decides whether its line runs
	unless  *makeLook // where this one finds the file its line may not run
}

// makeLook is make looking for the file at path: where a line before has made it, the lines of its target may not run.
type makeLook struct {
	path     string
	makefile bool // a makefile a call reads, whichever target writes it
	found    bool
}

// ran are the steps the targets of step s, of stage si, take: s stands at limit of the stage's steps read so far. What
// is not known is a step that may write any file.
func (x *follower) ran(si int, s *startStep, limit int) []startStep {
	file, name := x.makefile(si, s, limit)
	if file == nil {
		return []startStep{anyStep(s, nil, "")}
	}
	env := x.environment(si, s.run.env)
	h := x.holding(si, limit)
	r := &makeRun{files: x.files, rules: x.rules, step: s, file: file, name: name, unread: slices.Clone(file.unread), path: shellline.Join(s.key, name), tool: makeToolOf(x.rules), spent: &makeSpent{}, sh: x.shell(si, s.at, limit),
		unsure: s.perhaps || s.run.perhaps, decide: map[string]bool{}, may: map[string]makeMay{}, calls: map[string]*makeNode{}, there: func(name string) bool { return h.holds(shellline.Join(s.key, name)) },
		sure: func(name string) bool {
			w := x.follow(si, shellline.Join(s.key, name), limit, false)
			return w.found && len(w.doubts) == 0
		}}
	if s.run.file == "" {
		for _, n := range makeNames[:slices.Index(makeNames, name)] {
			r.first = append(r.first, shellline.Join(s.key, n))
		}
	}
	out := r.flat(r.call(makeCall{dir: s.key, env: env}, s.run.args, s.run.sets, nil, s.at))
	if r.spent.over { // no more was read
		return []startStep{anyStep(s, []startPlace{r.spent.at}, "what the calls of make run: their text grows past what is read, here")}
	}
	r.taken("the image the step runs in", func(at *startPlace, read string) {
		var via []startPlace
		if at != nil {
			via = []startPlace{*at}
		}
		out = append(out, anyStep(s, via, read))
	})
	return out
}

// taken gives say what the calls read take for granted: that the environment, which is that of host, does not set the variables another
// value of which decides what they do, nor a file that is not there, and that a line of a makefile that is not read sets none. at is the
// line that says it, nil for the call itself.
func (r *makeRun) taken(host string, say func(at *startPlace, read string)) {
	var outer []string
	files := map[makeMay][]string{} // by file and place
	for _, name := range slices.Sorted(maps.Keys(r.decide)) {
		if of, file := r.may[name]; file {
			of, name = makeMay{file: of.file, at: of.at}, of.name
			files[of] = append(files[of], name)
		} else {
			outer = append(outer, name)
		}
	}
	if len(outer) > 0 {
		say(nil, "whether "+host+" sets "+strings.Join(outer, ", ")+": make then takes that value")
	}
	for _, of := range slices.SortedFunc(maps.Keys(files), func(a, b makeMay) int {
		return cmp.Or(cmp.Compare(a.at.path, b.at.path), cmp.Compare(a.at.line, b.at.line), cmp.Compare(a.file, b.file))
	}) {
		say(&of.at, strings.Join(files[of], ", ")+", which "+of.file+" may set: the checkout does not hold it")
	}
	for i := range r.unread {
		say(&r.unread[i], "what this line of the makefile sets and adds")
	}
}

// anyStep is a step in place of s, at the places via of a makefile, that may write any file. said is what is not known,
// "" for whether it writes the file asked for.
func anyStep(s *startStep, via []startPlace, said string) startStep {
	return startStep{perhaps: true, open: true, key: buildstep.AnyFile, at: s.at, via: via, said: said}
}

// effectStep is the step of an effect that runs nothing, of a command of the step at, at the places via.
func effectStep(e buildstep.Effect, at startPlace, via []startPlace) startStep {
	if e.Adds {
		return startStep{perhaps: true, adds: true, open: true, key: e.To, at: at, via: via}
	}
	s := startStep{makes: !e.May, perhaps: e.May, open: e.From == "", copy: e.Copy, key: e.To, value: e.From, at: at, via: via}
	if e.Packages != "" {
		s.packages = &startPackages{word: e.Packages, dir: e.In, form: e.Form, unsaid: e.Unsaid}
	}
	return s
}

// makefile is the makefile step s reads and its name, nil when the checkout's files do not say which.
func (x *follower) makefile(si int, s *startStep, limit int) (file *makeFile, name string) {
	names := makeNames
	if s.run.file != "" {
		names = []string{s.run.file}
	}
	for _, n := range names {
		w := x.follow(si, shellline.Join(s.key, n), limit, false)
		if w.none {
			continue
		}
		if !w.found || len(w.doubts) > 0 {
			return nil, ""
		}
		return x.makes[w.source], n
	}
	return nil, ""
}

// call reads one call of make: args are its targets and NAME=value words, sets the variables set for it alone. asks are,
// by word of both, the variables of the outer environment that decide its value.
func (r *makeRun) call(c makeCall, args, sets []string, asks map[string][]string, at startPlace) *makeNode {
	unread := &makeNode{items: []makeItem{{step: anyStep(r.step, nil, ""), lacks: "what a call of make runs: it calls itself, or its words are not known"}}}
	given, env, by := maps.Clone(c.given), maps.Clone(c.env), maps.Clone(c.asks)
	if given == nil {
		given = map[string]string{}
	}
	if by == nil {
		by = map[string][]string{}
	}
	delete(env, "PWD") // the shell sets it
	for _, w := range sets {
		name, value, _ := strings.Cut(w, "=")
		if shellline.Varies(name) { // a command before it may have set any
			return unread
		}
		env[name] = value
		if _, over := given[name]; !over {
			by[name] = asks[w]
		}
	}
	var targets []string
	for _, w := range args {
		name, value, sets := strings.Cut(w, "=")
		switch {
		case makeJobs[w]:
			r.jobs = true
		case !sets:
			for _, n := range asks[w] {
				r.decide[n] = true
			}
			targets = append(targets, w)
		case name != strings.TrimRight(name, "+?!:"): // it adds to a value, gives one where there is none, or runs a command
			if bare := strings.TrimRight(name, ":"); name != bare && bare == strings.TrimRight(bare, "+?!") {
				given[bare], by[bare] = value, asks[w]
				continue
			}
			if name != strings.TrimRight(name, "!") {
				return unread
			}
			given[strings.TrimRight(name, "+?:")] = unsaid
		default:
			given[name], by[name] = value, asks[w]
		}
	}
	key := makeKey(targets, given, env, by)
	if n, ok := r.calls[key]; ok {
		if n == nil { // it calls itself
			return unread
		}
		return n
	}
	if r.spent.spend(makeLeast+len(key)+r.file.size(), at) {
		return unread
	}
	r.calls[key] = nil
	c.given, c.env, c.asks = given, env, by
	n := r.read(c, targets)
	r.calls[key] = n
	return n
}

// makeKey is what a call is given, as one text.
func makeKey(targets []string, given, env map[string]string, asks map[string][]string) string {
	var b strings.Builder
	word := func(s string) {
		b.WriteString(strconv.Itoa(len(s)))
		b.WriteByte(':')
		b.WriteString(s)
	}
	for _, t := range targets {
		word(t)
	}
	for _, of := range []map[string]string{given, env} {
		b.WriteByte('|')
		for _, name := range slices.Sorted(maps.Keys(of)) {
			word(name)
			word(of[name])
		}
	}
	b.WriteByte('|')
	for _, name := range slices.Sorted(maps.Keys(asks)) {
		word(name)
		for _, a := range asks[name] {
			word(a)
		}
		b.WriteByte(';')
	}
	return b.String()
}

// size is about the bytes of the file, which each call reads again.
func (f *makeFile) size() int {
	n := 0
	for i := range f.variables {
		n += len(f.variables[i].name) + len(f.variables[i].value)
	}
	for i := range f.targets {
		t := &f.targets[i]
		n += len(t.name) + 16*len(t.needs) + 16*len(t.recipe)
	}
	return n
}

// read is what the call c of the targets does.
func (r *makeRun) read(c makeCall, targets []string) *makeNode {
	n := &makeNode{}
	open := func() {
		n.items = append(n.items, makeItem{step: anyStep(r.step, nil, ""), lacks: "what else the targets of " + r.name + " run: the makefile decides it in a way that is not read"})
	}
	m := r.maker(c)
	rs := m.rules()
	again := m.remakes(rs, makeWords(r.name)[0], false) || m.remakes(rs, path.Base(r.path), false)
	for _, f := range m.included {
		again = again || m.remakes(rs, f.name, f.absent)
	}
	if again || !m.plain(rs) {
		open()
		return n
	}
	r.jobs = r.jobs || m.jobs()
	// A line before may have written the makefile, one it includes, or one make looks for first: this call then reads
	// another. So may a command that runs while make reads them. That is said after the lines the call runs, for it is
	// about each of them.
	var read []makeItem
	reads := func(p string) {
		look := &makeLook{path: p, makefile: true}
		n.items, read, n.reads = append(n.items, makeItem{look: look}), append(read, makeItem{look: look, ends: true}), append(n.reads, look)
	}
	for _, p := range r.first {
		reads(p)
	}
	for _, cmd := range slices.Concat(m.reads(), m.runs, rs.runs) {
		n.items = append(n.items, r.shell(c, cmd, nil, "")...)
	}
	reads(r.path)
	for _, f := range m.included {
		reads(f.path)
	}
	if len(targets) == 0 {
		targets = m.goal(rs)
	}
	if len(targets) == 0 {
		open()
		return n
	}
	lines, all := m.linesOf(rs, m, makeWords(strings.Join(targets, " ")))
	for _, at := range m.unfollowed {
		if !slices.Contains(r.unread, at) {
			r.unread = append(r.unread, at)
		}
	}
	inners := map[*maker]*makeInner{m: r.inner(m, rs)}
	for i := range lines {
		if by := lines[i].by; inners[by] == nil {
			inners[by] = r.inner(by, rs)
		}
	}
	gives := false // a recipe's environment may hold anything
	for _, in := range inners {
		gives = gives || in.open
	}
	items := make([][]makeItem, len(lines)) // by line
	looks := map[int][]makeItem{}           // by line: the files make looks for before it
	ends := map[int]makeItem{}              // by line: the look its target's lines depend on, at the last of them
	for i := 0; i < len(lines); {
		first := i
		leaves := true // the lines write nothing but what is not there: whether they run does not matter
		for ; i < len(lines) && lines[i].target == lines[first].target; i++ {
			items[i] = r.recipe(inners[lines[i].by], &lines[i])
			for k, it := range items[i] {
				items[i][k].perhaps = it.perhaps || lines[i].when
				leaves = leaves && it.call == nil && it.runs == nil && it.step.adds
			}
		}
		switch l := &lines[first]; {
		case leaves || !l.file:
		case l.held:
			all = false
			for k := first; k < i; k++ {
				items[k] = nil
			}
		default:
			look := &makeLook{path: shellline.Join(c.dir, l.target)}
			looks[l.before] = append(looks[l.before], makeItem{look: look, target: l.target})
			ends[i-1] = makeItem{look: look, ends: true}
			for k := first; k < i; k++ {
				for m := range items[k] {
					items[k][m].unless = look
				}
			}
		}
	}
	for i := range lines {
		n.items = append(append(n.items, looks[i]...), items[i]...)
		if e, ok := ends[i]; ok {
			n.items = append(n.items, e)
		}
	}
	n.items = append(n.items, read...)
	if !all || m.changes || gives {
		open()
	}
	return n
}

// reads are the commands make runs while it reads the file, whether a target needs what they print or not: those of the
// values it replaces at once, and of what its conditionals compare and its messages say.
func (m *maker) reads() []string {
	var out []string
	for i := range m.file.variables {
		switch v := &m.file.variables[i]; {
		case v.op == "!=":
			t := m.expandAt(v.value, i, v.at)
			out = append(append(out, t.runs...), t.text)
		case v.op != "=" && v.op != "?=" && shellline.Varies(v.value), shellline.Varies(v.name):
			out = append(append(out, m.expandAt(v.value, i, v.at).runs...), m.expandAt(v.name, i, v.at).runs...)
		}
	}
	for _, l := range m.file.conditions {
		out = append(out, m.expandAt(l.text, m.limit(l.at, l.after), l.at).runs...)
	}
	return out
}

// makeInner is what a call of make in a recipe starts with: the variables given to the outer one, and its environment as
// the file leaves it.
type makeInner struct {
	call makeCall
	open bool // the file may give it any variable
}

// inner is what a call in a recipe of m's file starts with (§5.7.2): a variable of the environment has the value the file
// gives it, and one the file exports is added.
func (r *makeRun) inner(m *maker, rs *makeRules) *makeInner {
	out := &makeInner{call: makeCall{dir: m.call.dir, given: m.call.given, env: maps.Clone(m.call.env), asks: maps.Clone(m.call.asks)}}
	if !slices.ContainsFunc(m.file.targets, func(t makeTarget) bool { return len(t.recipe) > 0 }) {
		return out
	}
	give := func(name string) {
		if _, given := m.call.given[name]; given {
			return
		}
		if _, in := m.call.env[name]; len(m.named[name]) == 0 && (!in || len(m.absent) == 0) {
			return // as it was, or not set
		}
		t := m.read(name, len(m.file.variables))
		out.call.env[name], out.call.asks[name] = t.text, t.names()
	}
	for name := range m.call.env {
		give(name)
	}
	_, all := rs.of[".EXPORT_ALL_VARIABLES"]
	for _, e := range m.file.exports {
		names := []string{e.name}
		if shellline.Varies(e.name) {
			t := m.expand(e.name, len(m.file.variables)).text
			if names = strings.Fields(t); shellline.Varies(t) {
				out.open = true
				continue
			}
		}
		for _, name := range names {
			switch {
			case name == "*":
				all = all || !e.not
			case e.when:
				out.call.env[name], out.call.asks[name] = unsaid, nil
			case e.not:
				delete(out.call.env, name)
			default:
				give(name)
			}
		}
	}
	if all {
		for name := range m.named {
			if !makeOwn[name] {
				give(name)
			}
		}
	}
	return out
}

// shell are the items of a command make runs for what it prints: whether it did what it is for, make does not ask.
func (r *makeRun) shell(c makeCall, cmd string, at []startPlace, target string) []makeItem {
	var out []makeItem
	r.besides(cmd, c.dir, at)
	for _, e := range r.effects(cmd, c.dir, true) {
		out = append(out, r.item(&e.Effect, c.env, at, target))
	}
	return out
}

// makeEffect is an effect of a command, and by word of a call of make the variables of the environment that decide it.
type makeEffect struct {
	buildstep.Effect
	words []shellline.Word
}

// effects are the effects of a line a shell runs in directory dir. passes says that make goes on when it fails.
func (r *makeRun) effects(line, dir string, passes bool) []makeEffect {
	var out []makeEffect
	cs, _ := lineCommands(line, dir)
	for i := range cs {
		c := &cs[i]
		c.Perhaps = c.Perhaps || passes
		ws := append(slices.Clip(c.written.Words), c.written.Sets...)
		for _, e := range buildstep.Effects(r.rules, &c.Command) {
			out = append(out, makeEffect{e, ws})
		}
	}
	return out
}

// besides notes what the commands of a line a shell runs in directory dir do that a list tells of a program's own commands, at the step that runs
// make; one of which it is not known what it runs at the line itself, the last of via.
func (r *makeRun) besides(line, dir string, via []startPlace) {
	itself := r.step.at
	if len(via) > 0 {
		itself = via[len(via)-1]
	}
	r.files.besides(r.rules, line, dir, r.step.at, itself)
}

// besides is that of makeRun, noted at the place at; itself is the line's own.
func (x *startFiles) besides(rules []catalog.CommandRule, line, dir string, at, itself startPlace) {
	cs, _ := lineCommands(line, dir)
	for i := range cs {
		does := buildstep.BesidesOf(rules, &cs[i].Command)
		if does.Unread {
			x.notNamed(itself)
		}
		if does.Chain {
			x.inImages(model.UnfollowedChain, at)
		}
		if does.Container {
			x.inImages(model.UnfollowedContainer, at)
		}
		if does.Setting {
			x.inImages(model.UnfollowedSetting, at)
		}
	}
}

// item is the step of an effect that is no call of make, at the places via, of a command started with the variables env.
func (r *makeRun) item(e *buildstep.Effect, env map[string]string, via []startPlace, target string) makeItem {
	if e.Words != nil {
		return makeItem{runs: &buildstep.Command{Words: e.Words, Dir: e.To, Perhaps: e.May}, env: envWith(env, e.Sets), via: via, target: target}
	}
	s := effectStep(*e, r.step.at, via)
	if e.Run != nil { // a call whose words are not all known, or that may not run
		s = anyStep(r.step, via, "")
	}
	return makeItem{step: s, target: target}
}

// recipe are the items of line l of a recipe.
func (r *makeRun) recipe(in *makeInner, l *makeLine) []makeItem {
	via := []startPlace{l.at}
	var out []makeItem
	for _, cmd := range l.runs {
		out = append(out, r.shell(in.call, cmd, via, l.target)...)
	}
	if l.headless(in.call.dir) {
		r.files.notNamed(l.at)
	}
	if r.starts != nil {
		return append(out, r.started(in, l)...)
	}
	r.besides(l.text, in.call.dir, via)
	effects := r.effects(l.text, in.call.dir, l.passes)
	r.decides(l, func(text string) bool {
		return slices.EqualFunc(effects, r.effects(text, in.call.dir, l.passes), makeEffect.same)
	})
	for i := range effects {
		e := &effects[i]
		if e.Run == nil {
			out = append(out, r.item(&e.Effect, in.call.env, via, l.target))
			continue
		}
		if in.open || e.To != in.call.dir || e.Run.File != r.step.run.file { // another makefile: what this one gives it is not read
			out = append(out, makeItem{step: anyStep(r.step, via, ""), target: l.target})
			continue
		}
		out = append(out, r.again(in, l, e))
	}
	return out
}

// headless reports a line, run in directory dir, of which a variable nothing in the files gives a value would be the program of a command, or a part
// of its name: which program that is, the machine decides.
func (l *makeLine) headless(dir string) bool {
	var empty []string
	for _, a := range l.asks {
		if a.i == a.j {
			empty = append(empty, a.name)
		}
	}
	if len(empty) == 0 {
		return false
	}
	slices.Sort(empty)
	unnamed := func(text string) (n int) {
		cs, _ := lineCommands(text, dir)
		for i := range cs {
			if ws := cs[i].Words; len(ws) > 0 && !ws[0].Exact {
				n++
			}
		}
		return n
	}
	return unnamed(l.without(slices.Compact(empty))) > unnamed(l.text)
}

// again is the call e, in line l of a recipe, of make on the makefile being read.
func (r *makeRun) again(in *makeInner, l *makeLine, e *makeEffect) makeItem {
	var sets []string
	for _, w := range e.Sets {
		name, value, _ := strings.Cut(w.Text, "=")
		if !w.Exact {
			value = unsaid
		}
		sets = append(sets, name+"="+value)
	}
	asks := map[string][]string{}
	if len(l.asks) > 0 {
		for _, w := range e.words {
			if names := (makeText{text: l.text, asks: l.asks}).slice(w.I, w.J).names(); len(names) > 0 {
				asks[w.Text] = names
			}
		}
	}
	return makeItem{call: r.call(in.call, e.Run.Args, sets, asks, l.at), via: []startPlace{l.at}, target: l.target, perhaps: e.May}
}

// decides records the variables of the environment another value of which changes what line l does: same reports that it does as much with
// the text given. Whether any does is asked for all of them at once, then for halves of them, down to the ones that do.
func (r *makeRun) decides(l *makeLine, same func(text string) bool) {
	names := (makeText{asks: l.asks}).names()
	names = slices.DeleteFunc(names, func(n string) bool { return r.decide[n] })
	var split func([]string)
	split = func(names []string) {
		if len(names) == 0 || r.spent.spend(len(l.text), l.at) {
			return
		}
		if same(l.without(names)) {
			return
		}
		if len(names) == 1 {
			r.decide[names[0]] = true
			return
		}
		half := len(names) / 2
		before := len(r.decide)
		split(names[:half])
		split(names[half:])
		if len(r.decide) == before { // only together do they
			for _, n := range names {
				r.decide[n] = true
			}
		}
	}
	split(names)
}

// without is the line where the values the variables named decide are not known.
func (l *makeLine) without(names []string) string {
	asks := slices.DeleteFunc(slices.Clone(l.asks), func(a makeAsk) bool { _, in := slices.BinarySearch(names, a.name); return !in })
	slices.SortFunc(asks, func(a, b makeAsk) int {
		if a.i != b.i {
			return a.i - b.i
		}
		return b.j - a.j
	})
	var b strings.Builder
	at := 0
	for _, a := range asks {
		if a.i < at || a.i == at && a.j == at && at > 0 { // within the one before
			continue
		}
		b.WriteString(l.text[at:a.i])
		b.WriteString(unsaid)
		at = a.j
	}
	b.WriteString(l.text[at:])
	return b.String()
}

// same reports that two effects do the same to the files. Of a call of make the value of a variable is not compared: the
// call is read with what decides it.
func (e makeEffect) same(o makeEffect) bool {
	if e.To != o.To || e.From != o.From || e.Packages != o.Packages || e.In != o.In || e.May != o.May || e.Adds != o.Adds || (e.Run == nil) != (o.Run == nil) || !slices.Equal(e.Words, o.Words) || e.Words != nil && !slices.Equal(e.Sets, o.Sets) {
		return false
	}
	if e.Run == nil {
		return true
	}
	return e.Run.File == o.Run.File && slices.EqualFunc(e.Run.Args, o.Run.Args, func(a, b string) bool {
		name, _, sets := strings.Cut(a, "=")
		other, _, too := strings.Cut(b, "=")
		return a == b || sets && too && name == other
	})
}

// flat are the steps of the call root in the order they are taken. Of a call that runs more than once only the last time
// is given: what it does before is done again, and may leave no more doubt than that.
func (r *makeRun) flat(root *makeNode) []startStep {
	order := []*makeNode{} // each after the calls it makes
	var visit func(*makeNode)
	visit = func(n *makeNode) {
		if n.times != 0 {
			return
		}
		n.times = -1
		for i := range n.items {
			if c := n.items[i].call; c != nil {
				visit(c)
			}
		}
		order = append(order, n)
	}
	visit(root)
	for _, n := range order {
		n.times = 0
	}
	root.times = 1
	made := &makeMade{by: map[string]string{}, below: map[string]string{}}
	open := false // a line of targets that run beside each other may write any file
	for _, n := range slices.Backward(order) {
		for i := range n.items {
			it := &n.items[i]
			switch {
			case it.call != nil:
				it.call.times += n.times
			case it.starts: // it is followed as the last time finds the files
				open = open || r.jobs || n.times > 1
			case it.runs != nil && (r.jobs || n.times > 1): // what it writes when is not followed: only what it does besides
				r.sh.steps, r.sh.env = nil, it.env
				r.sh.build(it.runs, it.via)
				*it = makeItem{step: anyStep(r.step, it.via, ""), target: it.target, perhaps: it.perhaps, unless: it.unless}
				open = true
			case it.look == nil && it.runs == nil:
				open = open || it.step.perhaps && !it.step.adds && shellline.Varies(it.step.key)
				open = open || n.times > 1 // of the second time a file may be there
				if r.jobs || n.times > 1 { // it is there, or may be, when any other line runs
					made.add(it)
				}
			}
		}
	}
	type placed struct {
		*makeItem
		via    []startPlace
		unsure []func() bool // each says that something on the way decides whether it runs, once the lines before it are followed
	}
	unsure := func(p *placed) bool {
		return r.unsure || slices.ContainsFunc(p.unsure, func(says func() bool) bool { return says() })
	}
	var items, met []placed // met: the calls too
	defer func() {
		for i := range met {
			p := &met[i]
			r.files.runs(p.lines()[0], slices.Concat([]startPlace{r.step.at}, r.step.via, p.via), r.spent.over || unsure(p))
		}
	}()
	given := map[*makeNode]bool{}
	var last func(*makeNode, []startPlace, []func() bool)
	last = func(n *makeNode, via []startPlace, outer []func() bool) {
		given[n] = true
		if len(n.reads) > 0 {
			outer = append(slices.Clip(outer), func() bool { return slices.ContainsFunc(n.reads, func(l *makeLook) bool { return l.found }) })
		}
		for i := range n.items {
			it := &n.items[len(n.items)-1-i]
			p := placed{it, via, outer}
			if it.perhaps || it.unless != nil {
				p.unsure = append(slices.Clip(outer), func() bool { return it.perhaps || it.unless != nil && it.unless.found })
			}
			if len(it.lines()) > 0 {
				met = append(met, p)
			}
			if it.call != nil {
				if !given[it.call] {
					last(it.call, append(slices.Clip(via), it.via...), p.unsure)
				}
				continue
			}
			if r.spent.spend(16*len(via), r.step.at) {
				return
			}
			items = append(items, p)
		}
	}
	last(root, nil, nil)
	if r.starts != nil {
		slices.Reverse(items)
		s, outer := r.starts.s, r.starts.s.mayNot
		for _, p := range items {
			s.mayNot = unsure(&p)
			r.starts.does(r, p.makeItem, p.via, made)
		}
		s.mayNot = outer
		if r.jobs && (made.races || open) {
			r.starts.s.anything(r.starts.via)
		}
		return nil
	}
	var out []startStep
	for _, p := range slices.Backward(items) {
		switch {
		case p.runs != nil:
			r.sh.steps, r.sh.env = slices.Clip(out), p.env
			stood := r.sh.mark()
			r.sh.mayNot = unsure(&p)
			r.sh.build(p.runs, append(slices.Clip(p.via), p.makeItem.via...))
			for _, s := range r.sh.since(stood) {
				made.add(&makeItem{step: s, target: p.target})
			}
			out = r.sh.steps
		case p.look == nil:
			s := p.step
			s.via = append(slices.Clip(p.via), s.via...)
			made.add(p.makeItem)
			out = append(out, s)
		case !p.ends:
			p.look.found = made.holds(p.look.path, p.target, r.jobs && !p.look.makefile) || p.look.makefile && made.any
		case p.look.found:
			out = append(out, anyStep(r.step, p.via, ""))
		}
	}
	if r.jobs && (made.races || open) {
		out = append(out, anyStep(r.step, nil, ""))
	}
	return out
}

// lines are the places of the makefile it stands at, the recipe's line first.
func (it *makeItem) lines() []startPlace { return append(slices.Clip(it.via), it.step.via...) }

// makeMade are the paths the lines write.
type makeMade struct {
	by    map[string]string // by path: the target that writes it, "*" for more than one
	below map[string]string // by directory: the target that writes a path at or below it, "*" for more than one
	races bool              // two targets write one path, or one below the other's
	any   bool              // a line may write any file
}

// add records what an item writes.
func (m *makeMade) add(it *makeItem) {
	p := strings.TrimSuffix(it.step.key, "/")
	if p == "" || shellline.Varies(p) {
		m.any = m.any || !it.step.adds
		return
	}
	note := func(of map[string]string, p string) {
		if t, ok := of[p]; ok && t != it.target {
			of[p] = "*"
			return
		}
		of[p] = it.target
	}
	other := func(of map[string]string, p string) bool { t, ok := of[p]; return ok && t != it.target }
	if !it.step.adds {
		m.races = m.races || other(m.below, p)
	}
	for d := range upwards(p) {
		if !it.step.adds {
			m.races = m.races || other(m.by, d)
			note(m.below, d)
		} else {
			note(m.below, d+"/") // it is there, and holds nothing of a line's
		}
	}
	if !it.step.adds {
		note(m.by, p)
	}
}

// holds reports that something is at path p, or below it; with jobs, that another target than the one named writes it.
func (m *makeMade) holds(p, target string, jobs bool) bool {
	for _, at := range []string{p, p + "/"} {
		if t, ok := m.below[at]; ok && (!jobs || t != target) {
			return true
		}
	}
	return false
}

// steps are the steps of stage si, each call of make replaced by what its targets do.
func (x *follower) steps(si int) []startStep {
	if out, ok := x.read[si]; ok {
		return out
	}
	x.read[si] = nil
	defer x.files.followsBy(func() startRunner { return startRunner{path: x.stages[si].path, row: x.stages[si].row, builds: true} })()
	for i := range x.stages[si].steps {
		s := &x.stages[si].steps[i]
		switch {
		case s.run != nil && s.run.words != nil:
			x.read[si] = append(x.read[si], x.scripted(si, s, len(x.read[si]))...)
			continue
		case s.run != nil:
			x.read[si] = append(x.read[si], x.ran(si, s, len(x.read[si]))...)
			continue
		}
		x.read[si] = append(x.read[si], *s)
	}
	return x.read[si]
}
