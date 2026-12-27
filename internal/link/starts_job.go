package link

import (
	"context"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/buildstep"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
)

// startJob is a job of a workflow: its steps run one after another in one workspace, which no other job shares.
type startJob struct {
	path      string
	file, job *startPart
	steps     []*startPart // the job itself, where it runs another workflow in place of steps
}

// startAction is an action of the repository made of steps: they run as a part of the step that uses it.
type startAction struct {
	file  *startPart // its inputs, by name in lower case, are those with a default
	steps []*startPart
}

// startPart is the file, a job or a step of a workflow or of an action, with what it says of how its commands run.
type startPart struct {
	row    uint32
	at     startPlace
	said   map[model.KeyRole]startWord // of a property it states once; the text of an expression is no exact word
	runsOn []startWord
	inputs map[string]startWord  // what it hands to the action it runs, by the input's name in lower case
	varies map[string][]string   // of a job: the values its matrix gives a path, the places in a list left out (matrix.os)
	matrix []catalog.MatrixEntry // its rows as they are
	env    []startSet
	hands  []startSet // what it hands to the action or the workflow it runs, by the key as the file writes it (with.token)
	uses   string     // the key that names what it runs in place of commands: an action has one for each program
	// name is a job's, by which others need it, and id a step's, by which others read its outputs; after are the jobs a job needs, events those
	// that start the file's workflow, and rights those the file or the job states for the token of its run
	name, id      string
	from          uint32 // where it begins in the file
	after, events []string
	rights        []startSet
	declared      map[string]startWord // of a file, the entries no rule takes, by key: those of the inputs it declares for a workflow calling it are among them
	filters       map[string][]string  // of an event, as the file limits it ("types: labeled")
}

// startSet is a variable a part sets: the text as written, which may hold expressions; said is false where the file gives none.
type startSet struct {
	name, text string
	said       bool
	at         startPlace
}

// addJobs reads the jobs and steps of workflow f, at path p, or the steps of an action. It returns its parts, by scope; none
// for a file that is neither.
func (x *startFiles) addJobs(f *model.FileFragment, p string, at func(model.Site) startPlace) map[uint32]*startPart {
	s := &f.Scopes
	if !slices.Contains(s.Kind, model.DataScopeJob) && !slices.Contains(s.Kind, model.DataScopeAction) {
		return nil
	}
	parts := map[uint32]*startPart{}
	part := func(i uint32) *startPart {
		if parts[i] == nil {
			parts[i] = &startPart{row: i, from: s.Site[i].Start, at: at(s.Site[i]), said: map[model.KeyRole]startWord{}, inputs: map[string]startWord{}, varies: map[string][]string{}}
			if s.Name[i] != model.NoStr {
				parts[i].name = f.Strings.At(s.Name[i])
			}
		}
		return parts[i]
	}
	jobs := map[uint32]*startJob{}
	for i, k := range s.Kind {
		if k == model.DataScopeAction {
			if x.acts[p] == nil {
				x.acts[p] = &startAction{file: part(s.Parent[i])}
			}
			x.acts[p].steps = append(x.acts[p].steps, part(uint32(i)))
		}
		if k != model.DataScopeJob {
			continue
		}
		up := s.Parent[i]
		if j := jobs[up]; j != nil {
			j.steps = append(j.steps, part(uint32(i)))
			continue
		}
		jobs[uint32(i)] = &startJob{path: p, file: part(up), job: part(uint32(i))}
		x.jobs = append(x.jobs, jobs[uint32(i)])
	}
	for _, j := range jobs {
		if len(j.steps) == 0 {
			j.steps = []*startPart{j.job}
		}
	}
	return parts
}

// addID gives the step of parts, in the order of the file, that the entry key, at from, is written in its id, where it is one.
func addID(parts []*startPart, from uint32, key, text string) {
	if path.Ext(key) != stepID {
		return
	}
	if i := sort.Search(len(parts), func(i int) bool { return parts[i].from > from }); i > 0 {
		parts[i-1].id = text
	}
}

// stepID ends the key of the entry that names a step.
const stepID = ".id"

// add reads row i of workflow f, stated at the line at.
func (s *startPart) add(f *startRows, i int, at startPlace) {
	d := &f.Data
	key, text, said := "", "", d.Lit[i] != model.NoLit
	if d.Key[i] != model.NoStr {
		key = f.Strings.At(d.Key[i])
	}
	switch {
	case said:
		text = f.text[i]
	case d.Value[i] == model.ValueRef: // one variable or one secret: the expression for it
		name := f.Strings.At(f.DataRefs.Name[d.Refs[i].Off])
		if f.DataRefs.Cell[d.Refs[i].Off] == model.CellEnv {
			name = "env." + name
		} else {
			name = strings.Replace(name, "/", ".", 1)
		}
		text, said = "${{ "+name+" }}", true
	}
	w := startWord{text: text, exact: d.Value[i] == model.ValueLiteral, at: at}
	switch role := d.Role[i]; role {
	case model.KeySets, model.KeyPasses:
		if d.Cell[i] == model.CellEnv {
			s.env = append(s.env, startSet{key, text, said, at})
		}
	case model.KeyRunKind:
		s.runsOn = append(s.runsOn, w)
	case model.KeyRunInput:
		if f.Scopes.Kind[d.Scope[i]] != model.DataScopeFile {
			s.hands = append(s.hands, startSet{key, text, said, at})
		}
		if name, is := strings.CutPrefix(key, "with."); is || f.Scopes.Kind[d.Scope[i]] == model.DataScopeFile && said {
			s.inputs[strings.ToLower(name)] = w
		}
	case model.KeyRunVaries:
		var p strings.Builder
		for rest := key; rest != ""; {
			before, after, _ := strings.Cut(rest, "[")
			p.WriteString(before)
			_, rest, _ = strings.Cut(after, "]")
		}
		of := strings.Replace(p.String(), "matrix.include.", "matrix.", 1)
		s.varies[of] = append(s.varies[of], text)
		s.matrix = append(s.matrix, catalog.MatrixEntry{Key: key, Text: text, Known: w.exact && said})
	case model.KeyRunUses:
		s.said[role], s.uses = w, key
	case model.KeyRunAfter:
		s.after = append(s.after, key)
	case model.KeyRunEvent:
		if !slices.Contains(s.events, key) {
			s.events = append(s.events, key)
		}
		if said {
			if s.filters == nil {
				s.filters = map[string][]string{}
			}
			s.filters[key] = append(s.filters[key], text)
		}
	case model.KeyRunRight:
		s.rights = append(s.rights, startSet{key, text, said, at})
	case model.KeyRunCommand, model.KeyRunDirectory, model.KeyRunShell, model.KeyRunCondition, model.KeyRunApproval:
		s.said[role] = w
	case model.KeyData:
		if said {
			if s.declared == nil {
				s.declared = map[string]startWord{}
			}
			s.declared[key] = w
		}
	case model.KeyBrings, model.KeyDeployedAddress, model.KeyDeployedAdmin, model.KeyDeployedArgument, model.KeyDeployedCommit,
		model.KeyDeployedGrant, model.KeyDeployedImplementation, model.KeyDeployedListed, model.KeyDeployedOutcome, model.KeyDeployedOwner,
		model.KeyDeployedRevoke, model.KeyDeployedScript, model.KeyDeployedSender, model.KeyDeployedTime, model.KeyDeployedTransaction, model.KeyDeployedUnread,
		model.KeyDocuments, model.KeyImportsAll, model.KeyMakes, model.KeyMayMake, model.KeyMentions, model.KeyNames, model.KeyNeeds, model.KeyRecipe,
		model.KeyRunAlive, model.KeyRunAttempts, model.KeyRunBuild, model.KeyRunBuildFile, model.KeyRunBuildStage,
		model.KeyRunCopies, model.KeyRunCopiesMax, model.KeyRunCopiesMin, model.KeyRunEntrypoint, model.KeyRunFrom, model.KeyRunImage, model.KeyRunLimit,
		model.KeyRunMemory, model.KeyRunMount, model.KeyRunName, model.KeyRunOverlap, model.KeyRunPort, model.KeyRunProfile, model.KeyRunReady, model.KeyRunReplace, model.KeyRunRestart,
		model.KeyRunRestartWait, model.KeyRunSchedule, model.KeyRunStartsMax, model.KeyRunStartsWindow, model.KeyRunStopSignal,
		model.KeyRunStopTime, model.KeyRunTimeLimit, model.KeyRunUser, model.KeyRunsTarget, model.KeyTarget:
		// when it runs, or what else is said of it: nothing that says what its commands start
	}
}

// startWorkspace is the directory the steps of a job work in: the repositories checked out into it, the last one first.
type startWorkspace struct {
	tree *tree
	held []startCheckout
}

// startCheckout is a repository standing at dir: this one, or another, of which gap says that its files are not known.
type startCheckout struct {
	dir   string
	other *startGap
}

// runRoot is where the repository stands, as the run has it, for an action named so: no step writes there.
const runRoot = "/run"

// find is where the path p, which a command at the line at reads, comes from as the checkouts left it.
func (w *startWorkspace) find(p string, at startPlace) startWay {
	if rel, in := below(p, runRoot); in {
		if w.tree.holds(rel) {
			return startWay{found: true, file: w.tree.files[rel], source: rel}
		}
		return startWay{none: true, gap: startGap{model.ReasonConfiguration, at, rel + ": the repository does not hold it"}}
	}
	if _, in := below(p, checkoutRoot); !in {
		return startWay{none: true, gap: startGap{model.ReasonOutsideCode, at, p + ": it is outside the workspace"}}
	}
	for _, c := range w.held {
		rel, in := below(p, c.dir)
		switch {
		case !in:
			continue
		case c.other != nil:
			return startWay{gap: *c.other}
		case rel == "":
			rel = "."
		}
		if w.tree.holds(rel) {
			return startWay{found: true, file: w.tree.files[rel], source: rel}
		}
		return startWay{none: true, gap: startGap{model.ReasonGeneratedCodeAbsent, at, "what makes " + rel + ": the checkout does not hold it"}}
	}
	return startWay{none: true, gap: startGap{model.ReasonConfiguration, at, p + ": no step before this one puts a repository there"}}
}

// jobRun is a job being followed.
type jobRun struct {
	x      *starter
	j      *startJob
	s      *scripter // follows the commands of its steps, one after another
	work   startWorkspace
	set    map[string]string // the variables a step set for those after it
	added  []string          // the directories one added to where programs are looked for
	of     *startPart        // the workflow's step being followed: the calling job for those of a workflow it calls
	inFile string            // the file that one is stated in
	call   *startCall        // the call the job is reached by, nil where it is followed by itself
	in     *startUse         // the action whose steps are, nil for the workflow's own
	uses   int               // how many steps of actions this one led through
	// earlier is why what the steps before may have written, or set, is not known: gaps of each step after them that starts
	// something, the last one of each reason, so that they are as many whatever the steps before it are
	earlier []startLater
	when    []startGap      // the conditions the step followed stands under
	posts   []func() error  // what the actions of the steps so far run after the job's last step
	logins  []startLogin    // what the steps so far logged in with
	wrote   map[string]bool // the variables one wrote for those after it, not an action
	loose   bool            // one of them may have in a way that is not followed
	text    string          // the lines being followed
	script  *startSent      // the command of a script, whose publish is being read
	// one is the job of the matrix whose publish is being read, nil for none in particular; asked says that this read something of the matrix
	one   *catalog.MatrixRun
	asked bool
}

// startUse is a use of an action of the repository: the variables step env has set for it and the texts of its inputs, their
// expressions read where the step stands, by name in lower case. dir is the action's directory, up the use it stands in.
type startUse struct {
	env, inputs map[string]string
	holds       map[string][]string // the secrets its env's variables hold, as jobRun.secretsOf says them
	hands       map[string][]string // those its inputs hold
	dir         string
	up          *startUse
	by          *startPart   // the step
	steps       []*startPart // the action's
}

// startLater is a gap the steps after it have, and how many of its reason there are up to it.
type startLater struct {
	startGap
	n int
}

// later gives the steps after this one gap g.
func (j *jobRun) later(g startGap) {
	next := startLater{g, 1}
	j.earlier = slices.DeleteFunc(slices.Clone(j.earlier), func(e startLater) bool {
		if e.why == g.why {
			next.n += e.n
		}
		return e.why == g.why
	})
	j.earlier = append(j.earlier, next)
}

// before are the gaps the steps before give this one.
func (j *jobRun) before() []startGap {
	var out []startGap
	for _, e := range j.earlier {
		if e.n > 1 {
			e.read += fmt.Sprintf(" (the last of %d such steps)", e.n)
		}
		out = append(out, e.startGap)
	}
	return out
}

// job adds to r what the commands of the steps of job j start.
func (x *starter) job(ctx context.Context, r *model.StartRecord, in *model.Interner, j *startJob) error {
	if x.runner == nil {
		for _, st := range j.steps {
			addStarts(r, in, in.Intern(j.path), st.row, nil, []startGap{{model.ReasonNotBuilt, st.at, "what the step runs: no rule says what runs a workflow"}})
		}
		return nil
	}
	run := x.running(ctx, j)
	defer x.files.followsBy(func() startRunner { return startRunner{path: run.inFile, row: run.of.row} })()
	x.called = 0
	x.held(r, in, run)
	return run.all(func(st *startPart) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		r.Head.Programs++
		run.of = st
		gaps, err := run.step(ctx, r, in, st)
		if err != nil {
			return err
		}
		addStarts(r, in, in.Intern(j.path), st.row, nil, distinctGaps(gaps))
		return nil
	})
}

// running is job j before its first step.
func (x *starter) running(ctx context.Context, j *startJob) *jobRun {
	run := &jobRun{x: x, j: j, inFile: j.path, work: startWorkspace{tree: x.tree}, set: map[string]string{}}
	run.s = &scripter{targets: true, files: x.files, tree: x.tree, rules: x.rules, sends: x.publishes, at: j.job.at, in: map[string]bool{}, host: x, contained: x.containing(ctx)}
	run.s.look = func(p string, _ bool) startWay { return run.work.find(p, run.s.at) }
	return run
}

// all has step follow the job's steps, then what runs after the last of them.
func (j *jobRun) all(step func(*startPart) error) error {
	for _, st := range j.j.steps {
		j.uses = 0
		if err := step(st); err != nil {
			return err
		}
	}
	for _, post := range slices.Backward(j.posts) { // the last one first
		if err := post(); err != nil {
			return err
		}
	}
	return nil
}

// step follows step st, and leaves the job as the steps after it find it. It returns the gaps that are of no one command of it.
func (j *jobRun) step(ctx context.Context, r *model.StartRecord, in *model.Interner, st *startPart) ([]startGap, error) {
	s := j.s
	s.forget(st.at)
	when, conditional := st.said[model.KeyRunCondition]
	if job := j.j.job; st == job { // the condition of a job that has no steps is that of nothing after it
		conditional = false
	}
	was, ran := *j, j.x.files.ran
	j.set = maps.Clone(j.set) // was keeps what was set before
	steps, forgot := slices.Clone(s.steps), s.forgot
	never := when.exact && when.text == "false"
	if never { // it never runs: what it would start is found, what it would leave behind is not there
		j.x.files.ran = maps.Clone(ran)
	}
	settled, outer := s.set, s.set.branch
	switch {
	case never:
		s.set = s.set.apart()
	case conditional:
		s.set.branch = &settingBranch{up: outer}
		j.when = append(slices.Clip(j.when), startGap{model.ReasonUnexpandedMacro, when.at, "whether this step runs: its condition decides it"})
	}
	gaps, err := j.does(ctx, r, in, st)
	if err != nil {
		return nil, err
	}
	s.set.branch, j.when = outer, was.when
	j.loose = j.loose || len(gaps) > 0
	switch {
	case never:
		was.posts = j.posts
		*j = was
		j.x.files.ran, s.steps, s.ways, s.set = ran, steps, nil, settled
	case conditional: // it may have run, or not
		from := len(steps)
		if s.forgot != forgot {
			from = 0
		}
		for i := from; i < len(s.steps); i++ {
			w := &s.steps[i]
			w.makes, w.adds, w.compiled, w.omits, w.perhaps = false, false, nil, nil, true
		}
		s.ways = nil
		for name, v := range j.set {
			if old, had := was.set[name]; !had || old != v {
				j.set[name] = unsaid
			}
		}
	}
	return gaps, nil
}

// does follows what step st runs. It returns the gaps that are of no one command of it.
func (j *jobRun) does(ctx context.Context, r *model.StartRecord, in *model.Interner, st *startPart) ([]startGap, error) {
	if uses, ok := st.said[model.KeyRunUses]; ok {
		return j.action(ctx, r, in, st, uses)
	}
	c, ok := st.said[model.KeyRunCommand]
	if !ok {
		return nil, nil
	}
	env := j.environment(st)
	shell, stated, unread := j.shell(st, env)
	if unread {
		j.s.at = c.at
		j.s.anything(nil)
		return []startGap{{model.ReasonNotBuilt, c.at, "what the step runs: its lines are read by " + shell + ", which is not followed"}}, nil
	}
	var doubt []startGap
	if !stated {
		doubt = j.system(c.at)
		if len(doubt) == 1 && doubt[0].why == model.ReasonNotBuilt && doubt[0].read == otherShell {
			j.s.at = c.at
			j.s.anything(nil)
			return doubt, nil
		}
	}
	return nil, j.lines(ctx, r, in, st, c, env, doubt)
}

// environment are the variables step st runs with: its own over those of the steps using the actions it is a part of, over those
// a step before set, over the job's, over the file's.
func (j *jobRun) environment(st *startPart) map[string]string {
	env := map[string]string{}
	add := func(p *startPart) { maps.Copy(env, j.variablesOf(p, env)) }
	add(j.j.file)
	if st != j.j.job {
		add(j.j.job)
	}
	maps.Copy(env, j.set)
	if j.in != nil {
		maps.Copy(env, j.in.env)
	}
	add(st)
	return env
}

// variablesOf are the variables part p sets, its expressions read with those of env.
func (j *jobRun) variablesOf(p *startPart, outer map[string]string) map[string]string {
	env := map[string]string{}
	for _, v := range p.env {
		value := unsaid
		if text, known := j.expand(v.text, outer); v.said && known {
			value = text
		}
		env[v.name] = value
	}
	return env
}

// inner is what the innermost of step st, its job and the file states of role, with its expressions read. A step of an action
// has nothing of the workflow's.
func (j *jobRun) inner(st *startPart, role model.KeyRole, env map[string]string) (text string, known, stated bool) {
	from := []*startPart{st, j.j.job, j.j.file}
	if j.in != nil {
		from = from[:1]
	}
	for _, p := range from {
		if w, ok := p.said[role]; ok {
			text, known = j.expand(w.text, env)
			return text, known, true
		}
	}
	return "", false, false
}

// shell is the shell the files give the lines of step st to; unread says that it is none whose lines are read here.
func (j *jobRun) shell(st *startPart, env map[string]string) (name string, stated, unread bool) {
	name, known, stated := j.inner(st, model.KeyRunShell, env)
	return name, stated, stated && (!known || !slices.Contains(j.x.runner.Shells, name))
}

// otherShell is what a gap says of a step whose runner has a shell of its own.
const otherShell = "what the step runs: the system of its runner gives its lines to a shell that is not followed"

// system is what the runner of a step that states no shell leaves open: nothing for one known to have a shell whose lines are
// read here. The gap otherShell stands alone where every runner of the job has another.
func (j *jobRun) system(at startPlace) []startGap {
	labels := j.labels()
	has := func(label string, names []string) bool {
		return slices.ContainsFunc(names, func(n string) bool { return strings.Contains(strings.ToLower(label), n) })
	}
	read, other := 0, 0
	for _, l := range labels {
		if has(l, j.x.runner.Unread) {
			other++
		} else if has(l, j.x.runner.Systems) {
			read++
		}
	}
	list := len(j.j.job.runsOn) > 1 // the labels one runner has to have, not several runners
	switch {
	case other > 0 && (read == 0 || list):
		return []startGap{{model.ReasonNotBuilt, at, otherShell}}
	case other > 0:
		return []startGap{{model.ReasonNotBuilt, at, "what the step runs on one of its runners: the system gives its lines to a shell that is not followed"}}
	case len(labels) > 0 && read == 0:
		return []startGap{{model.ReasonConfiguration, at, "which shell reads the step's lines: no file says the system of the runner " + strings.Join(labels, ", ")}}
	}
	return nil
}

// labels are those of the job's runners, a path of its matrix by each of its values.
func (j *jobRun) labels() []string {
	var labels []string
	for _, w := range j.j.job.runsOn {
		name, is := expression(w.text)
		if is && catalog.OfMatrix(name) {
			if value, known := j.varied(name); known {
				labels = append(labels, value)
				continue
			}
		}
		if is && len(j.j.job.varies[name]) > 0 {
			labels = append(labels, j.j.job.varies[name]...)
			continue
		}
		text, _ := j.expand(w.text, nil)
		labels = append(labels, text)
	}
	return labels
}

// lines follows the lines of a step, the text c, each command a row of r; doubt are gaps of every one that starts something.
func (j *jobRun) lines(ctx context.Context, r *model.StartRecord, in *model.Interner, st *startPart, c startWord, env map[string]string, doubt []startGap) error {
	s := j.s
	dir := checkoutRoot
	if d, known, stated := j.inner(st, model.KeyRunDirectory, env); stated {
		if dir = shellline.Join(dir, d); !known {
			dir = ""
		}
	}
	text, _ := j.expand(c.text, env)
	line := j.variables(text, env)
	cs, all := lineCommands(line, dir)
	written, _ := lineCommands(c.text, dir)
	first := c.at.line
	if shellline.SeveralLines(c.text) {
		first++ // a text of several lines begins on the line after its key
	}
	s.env, s.paths, s.text, j.text = j.withPaths(env), j.added, c.text, c.text
	stood := slices.Concat(doubt, j.before())
	files := map[string]int{} // how often the lines name each of the files a step tells the next ones something by
	for _, name := range []string{j.x.runner.Sets, j.x.runner.Paths} {
		files[runnerFile(name)] = strings.Count(line, runnerFile(name))
	}
	told := map[string]bool{} // those of them a script may have written
	finish := func(as string, own []catalog.CommandWord) error {
		if len(s.loads)+len(s.gaps)+len(s.chains)+len(s.containers)+len(s.set.changed)+len(s.set.loaded) == 0 && (!s.asks || len(stood) == 0) {
			return nil // it runs nothing of the repository, or nothing but what a manifest states, which no step before may have written
		}
		s.gaps = append(s.gaps, stood...)
		for _, c := range s.chains {
			for _, g := range stood {
				c.gaps = append(c.gaps, chainGap{model.ChainFactCall, g})
			}
		}
		for _, c := range s.containers {
			for _, g := range stood {
				c.gaps = append(c.gaps, containerGap{model.ContainerFactCall, g})
			}
		}
		for _, c := range s.set.changed {
			for _, g := range slices.Concat(stood, j.when) {
				c.gaps = append(c.gaps, settingGap{model.SettingFactChange, g})
			}
		}
		for _, d := range s.set.loaded {
			for _, g := range stood {
				d.gaps = append(d.gaps, settingGap{model.SettingFactRead, g})
			}
		}
		return j.x.addCommand(ctx, r, in, s, j.inFile, j.of.row, as, own)
	}
	alone := j.alone(line, cs)
	// expressions records the lines before byte limit that no command read here holds an expression of: a variable set to it, a text given
	// to a command, a comment. Its text stands there before the shell reads the line all the same.
	expressions := func(limit int) error {
		for len(alone) > 0 && alone[0].from < limit {
			at := startPlace{c.at.path, first + uint32(strings.Count(line[:alone[0].from], "\n"))}
			s.begin(at)
			s.gap(model.ReasonUnexpandedMacro, at, putsOn(alone[0].text))
			s.anything(nil)
			if err := finish(strings.TrimSpace(strings.Split(c.text, "\n")[at.line-first]), nil); err != nil {
				return err
			}
			alone = alone[1:]
		}
		return nil
	}
	for i := range cs {
		at, as, own := startPlace{c.at.path, first}, strings.TrimSpace(c.text), []catalog.CommandWord(nil)
		begins, ends := span(&cs[i].written)
		if err := expressions(begins); err != nil {
			return err
		}
		at.line += uint32(strings.Count(line[:begins], "\n"))
		if len(written) == len(cs) {
			if b, e := span(&written[i].written); e > b {
				as, own = c.text[b:e], commandWords(written[i].written.Words)
			}
		}
		s.forget(at)
		s.begin(at)
		unknown := j.unknown(line[strings.LastIndexByte(line[:begins], '\n')+1 : ends])
		if ws := cs[i].Words; unknown != "" && (len(ws) == 0 || !shellline.HasExpression(ws[0].Text)) { // else the program itself is not known
			s.gap(model.ReasonUnexpandedMacro, at, putsOn(unknown))
		}
		cs[i].Regardless = cs[i].Regardless && strings.Contains(line, unsets) // every shell read here is given -e
		s.command(&cs[i].Command, nil)
		if unknown != "" {
			s.anything(nil)
			for k, n := range s.nets { // the text may end the command before a word that follows it
				open := *n
				open.Known = false
				s.nets[k] = &open
			}
		}
		j.tells(&cs[i], files)
		for _, name := range []string{j.x.runner.Sets, j.x.runner.Paths} {
			if s.scriptTells(name, runnerFile(name)) {
				told[runnerFile(name)] = true
			}
		}
		sent, row := s.sent, uint32(len(r.Commands.Path))
		if err := finish(as, own); err != nil {
			return err
		}
		if j.x.publishes == nil {
			continue
		}
		if int(row) == len(r.Commands.Path) {
			row = model.NoIndex // it runs nothing of the repository
		}
		j.sentBy(r, in, st, sent, piped(line, cs, i), row, j.loose)
		j.script, j.text = nil, c.text
		j.unsure(&cs[i])
	}
	if !all && len(cs) == 0 {
		s.begin(startPlace{c.at.path, first})
		s.unread(nil)
		if err := finish(strings.TrimSpace(c.text), nil); err != nil {
			return err
		}
	}
	if err := expressions(len(line)); err != nil {
		return err
	}
	for _, name := range []string{j.x.runner.Sets, j.x.runner.Paths} {
		if files[runnerFile(name)] > 0 || told[runnerFile(name)] {
			j.later(startGap{model.ReasonUnexpandedMacro, c.at, "what this step sets for the ones after it, by " + name})
		}
	}
	return nil
}

// putsOn is what the text of expression e leaves open of a line it stands on.
func putsOn(e string) string {
	return "what " + noTexts(e) + " puts on this line: its text stands there before the shell reads the line, and may hold commands"
}

// textsWritten are the texts an expression states ('main'; two quotes inside stand for one).
var textsWritten = regexp.MustCompile(`'(?:[^']|'')*'`)

// noTexts is text without the texts its expressions state, one of which may be a key given for where its secret is not set.
func noTexts(text string) string {
	if !shellline.HasExpression(text) {
		return text
	}
	return textsWritten.ReplaceAllString(text, "'…'")
}

// startExpression is an expression of a step's lines, and where it starts.
type startExpression struct {
	text string
	from int
}

// alone are the expressions of line, the first of each of its lines, that none of its commands cs holds or follows on its
// line, and whose value may be more than one plain word.
func (j *jobRun) alone(line string, cs []lineCommand) []startExpression {
	var out []startExpression
	at := 0
	for l := range strings.SplitSeq(line, "\n") {
		if e := j.unknown(l); e != "" {
			first, _, _ := shellline.NextExpression(l)
			from := at + first.From
			if !slices.ContainsFunc(cs, func(c lineCommand) bool {
				begins, ends := span(&c.written)
				return strings.LastIndexByte(line[:begins], '\n') < from && from < ends
			}) {
				out = append(out, startExpression{e, from})
			}
		}
		at += len(l) + 1
	}
	return out
}

// span is where a command stands in its line, without what it is given or writes to.
func span(c *shellline.Command) (from, to int) {
	ws := c.Words
	if len(ws) == 0 {
		ws = c.Into
	}
	if len(ws) == 0 {
		return 0, 0
	}
	return ws[0].I, ws[len(ws)-1].J
}

// tells reads what command c, a print into one of the runner's files, sets for the steps after it, and counts it off files.
func (j *jobRun) tells(c *lineCommand, files map[string]int) {
	for _, into := range c.Into {
		if files[into.Text] == 0 || len(c.Words) != 2 || c.Words[0].Text != j.x.runner.Prints {
			continue
		}
		w := c.Words[1]
		if into.Text == runnerFile(j.x.runner.Paths) {
			if w.Exact {
				j.added = append(slices.Clip(j.added), w.Text)
				files[into.Text]--
			}
			continue
		}
		name, value, sets := strings.Cut(w.Text, "=")
		if !sets || !shellline.IsName(name) || shellline.SeveralLines(w.Text) {
			continue
		}
		if !w.Exact || c.Perhaps {
			value = unsaid
		}
		j.set[name] = value
		j.wrote = maps.Clone(j.wrote)
		if j.wrote == nil {
			j.wrote = map[string]bool{}
		}
		j.wrote[name] = true
		files[into.Text]--
	}
}

// scriptTells reports that a shell script the command leads through may write the runner's file at path p, which variable name holds:
// it names the variable, or a line of it writes to the path, by whatever name it was given.
func (r *scripter) scriptTells(name, p string) bool {
	return slices.ContainsFunc(r.read, func(s *startShell) bool { return strings.Contains(s.text.String(), name) }) ||
		len(r.read) > 0 && slices.ContainsFunc(r.steps, func(s startStep) bool { return s.key == p && s.at == r.at && len(s.via) > 0 })
}

// action follows step st, which runs an action in place of commands.
func (j *jobRun) action(ctx context.Context, r *model.StartRecord, in *model.Interner, st *startPart, uses startWord) ([]startGap, error) {
	later := func(why model.Reason, what string) {
		j.later(startGap{why, uses.at, "what " + what + " wrote and set before this"})
	}
	text, known := j.expand(uses.text, nil)
	name, ref, _ := strings.Cut(text, "@")
	name = strings.ToLower(name)
	_, _, own := j.x.runner.OfRepository(text)
	switch {
	case !known:
		j.used(r, in, st, uses, model.UsedUnknown)
	case !own:
		j.used(r, in, st, uses, j.x.runner.NamedBy(text))
	}
	switch {
	case !known:
		later(model.ReasonUnexpandedMacro, "the action an expression names")
		return []startGap{{model.ReasonUnexpandedMacro, uses.at, "the action it runs: an expression decides it"}}, nil
	case own && st == j.j.job:
		return j.calls(ctx, r, in, st, uses, text)
	case own:
		return j.own(ctx, r, in, st, uses, text)
	}
	j.publishing(r, in, st, uses, name, ref)
	i := slices.IndexFunc(j.x.actions, func(a catalog.ActionRule) bool { return a.Name == name })
	if i < 0 || slices.ContainsFunc(j.x.actions[i].Elsewhere, func(input string) bool { return st.inputs[input].text != "" }) {
		later(model.ReasonOutsideCode, "the action "+text)
		return []startGap{{model.ReasonOutsideCode, uses.at, "what the action " + text + " runs: it is no part of the repository, and no rule says what it does here"}}, nil
	}
	rule := &j.x.actions[i]
	reads, dated := rule.Reads(ref)
	if !reads {
		later(model.ReasonOutsideCode, "the action "+text)
		return []startGap{{model.ReasonOutsideCode, uses.at, "what the action " + text + " runs: it is no part of the repository, and " + ref + " is no version of it whose work is known here"}}, nil
	}
	for _, name := range rule.Sets {
		j.set[name] = unsaid
	}
	if st.inputs[rule.SetsWith].text != "" {
		for _, v := range rule.SetsGiven {
			j.set[v.Name] = unsaid
			if dir, name, is := strings.Cut(v.File, "/"); is {
				j.set[v.Name] = path.Join(runnerFile(dir), name)
			}
		}
	}
	for _, dir := range rule.Writes {
		j.s.steps = append(j.s.steps, startStep{perhaps: true, open: true, key: path.Join(checkoutRoot, dir), at: uses.at})
	}
	if rule.Checkout != nil {
		j.checkout(st, uses, rule.Checkout)
	}
	if !dated {
		return []startGap{{model.ReasonConfiguration, uses.at, "which version of " + name + " it runs: the commit " + ref + " is of no release known here, and is taken to do what the action does in " + strings.Join(rule.Versions, ", ")}}, nil
	}
	return nil, nil
}

// own follows the steps of the repository's action at the path text of the workspace, which step st uses. It returns the gaps
// that are of none of their commands.
func (j *jobRun) own(ctx context.Context, r *model.StartRecord, in *model.Interner, st *startPart, uses startWord, text string) ([]startGap, error) {
	s := j.s
	s.at = uses.at
	dir := shellline.Join(checkoutRoot, text)
	if p, same, _ := j.x.runner.OfRepository(text); same {
		dir = path.Join(runRoot, p)
	}
	nested := 1
	for u := j.in; u != nil; u = u.up {
		nested++
		if u.dir == dir {
			nested = j.x.runner.Nested + 1
		}
	}
	unread := func(why model.Reason, read string) []startGap {
		s.anything(nil)
		j.used(r, in, st, uses, model.UsedUnknown)
		j.later(startGap{why, uses.at, "what the action " + text + " set before this"})
		return []startGap{{why, uses.at, read}}
	}
	if nested > j.x.runner.Nested || j.uses > scriptRuns {
		return unread(model.ReasonUnexpandedMacro, "what the action "+text+" runs: it leads through itself, or through too many actions to follow"), nil
	}
	w := startWay{none: true}
	var doubts []startGap
	for _, name := range j.x.runner.ActionFiles {
		w = s.find(path.Join(dir, name), false)
		if doubts = append(doubts, w.doubts...); !w.none {
			break
		}
	}
	gaps := doubts
	if j.in == nil { // in another action, what a step of that may have written is a gap of the step using both already
		gaps = append(gaps, j.before()...)
	}
	switch act := j.x.files.acts[w.source]; {
	case w.none:
		return append(unread(model.ReasonConfiguration, "what the action "+text+" runs: the workspace holds no "+strings.Join(j.x.runner.ActionFiles, " or ")+" there"), gaps...), nil
	case !w.found:
		j.used(r, in, st, uses, model.UsedUnknown)
		s.anything(nil)
		return append([]startGap{w.gap}, gaps...), nil
	case act == nil:
		return append(unread(model.ReasonNotBuilt, "what the action "+text+" runs: the file there states no steps that are known, but a program or an image, or a step before wrote it"), gaps...), nil
	default:
		env := j.environment(st)
		use := &startUse{env: j.variablesOf(st, env), inputs: map[string]string{}, dir: dir, up: j.in, by: st, steps: act.steps}
		use.holds, use.hands = j.handing(act.file, st)
		if j.in != nil {
			outer := maps.Clone(j.in.env)
			maps.Copy(outer, use.env)
			use.env = outer
		}
		for name, v := range act.file.inputs {
			use.inputs[name] = v.text
		}
		for name, v := range st.inputs {
			use.inputs[name], _ = j.expand(v.text, env)
		}
		up := j.in
		j.in = use
		defer func() { j.in = up }()
		for _, part := range act.steps {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			j.uses++
			if part.uses == j.x.runner.Main || part.uses == j.x.runner.Post {
				if err := j.program(ctx, r, in, st, act.file, part, uses, text); err != nil {
					return nil, err
				}
				continue
			}
			more, err := j.step(ctx, r, in, part)
			if err != nil {
				return nil, err
			}
			gaps = append(gaps, more...)
		}
		return gaps, nil
	}
}

// program follows part, a program of the action text that step st uses: now, or, where it is the one run after the job's last
// step, then. file is what the action's file states.
func (j *jobRun) program(ctx context.Context, r *model.StartRecord, in *model.Interner, st, file, part *startPart, uses startWord, text string) error {
	of, use, runs := j.of, j.in, part.said[model.KeyRunUses]
	follow := func(doubts ...startGap) error {
		j.of, j.in = of, use
		s := j.s
		s.forget(runs.at)
		s.begin(runs.at)
		s.env, s.paths = j.environment(st), nil
		s.command(&buildstep.Command{Words: []catalog.CommandWord{{Text: j.x.runner.Program, Exact: true}, {Text: path.Join(use.dir, runs.text), Exact: true}}, Dir: checkoutRoot}, nil)
		s.gaps = slices.Concat(s.gaps, doubts, j.before())
		return j.x.addCommand(ctx, r, in, s, j.inFile, of.row, runs.text, nil)
	}
	if part.uses == j.x.runner.Post {
		var doubts []startGap
		if when, is := file.said[model.KeyRunCondition]; is {
			doubts = append(doubts, startGap{model.ReasonConfiguration, runs.at, "whether it runs: " + noTexts(when.text) + " decides it"})
		}
		j.posts = append(slices.Clip(j.posts), func() error { return follow(doubts...) })
		return nil
	}
	err := follow()
	j.later(startGap{model.ReasonUnexpandedMacro, uses.at, "what the action " + text + " set before this: it is a program"})
	return err
}

// checkout puts the repository step st checks out into the workspace.
func (j *jobRun) checkout(st *startPart, uses startWord, c *catalog.CheckoutForm) {
	env := j.environment(st)
	is := func(w startWord, names []string) bool {
		name, only := expression(w.text)
		return only && slices.Contains(names, name)
	}
	open := func(read string) {
		j.later(startGap{model.ReasonConfiguration, uses.at, read})
	}
	held := startCheckout{dir: checkoutRoot}
	if w, stated := st.inputs[c.Path]; stated && w.text != "" {
		text, known := j.expand(w.text, env)
		if held.dir = shellline.Join(checkoutRoot, text); !known {
			open("which directory the repository was checked out into")
			return
		}
	}
	if w, stated := st.inputs[c.Repository]; stated && w.text != "" && !is(w, c.Own) {
		held.other = &startGap{model.ReasonOutsideCode, uses.at, "the files of the repository " + noTexts(w.text) + ", which stands there: the index does not hold it"}
	}
	if w, stated := st.inputs[c.Version]; stated && w.text != "" && !is(w, c.Same) && held.other == nil {
		open("the files of the version " + noTexts(w.text) + ", which was checked out: these may be another's")
	}
	when, conditional := st.said[model.KeyRunCondition]
	if conditional && when.text != "false" {
		open("whether the repository was checked out: the step doing it has a condition")
	}
	if held.dir == checkoutRoot && st.inputs[c.Keeps].text != "false" && !conditional { // what stood there is removed
		j.work.held, j.s.steps, j.s.ways = nil, nil, nil
	}
	j.work.held = append([]startCheckout{held}, j.work.held...)
	j.s.ways = nil
}

// runnerFile is where the runner's file that variable name holds the path of stands: a place that is none of the workspace.
func runnerFile(name string) string { return runnerRoot + strings.ToLower(name) }

const runnerRoot = "/runner/"

// expression is the expression text is, where it is one and nothing else.
func expression(text string) (string, bool) {
	text = strings.TrimSpace(text)
	e, _, closed := shellline.NextExpression(text)
	return e.Text, closed && e.From == 0 && e.To == len(text)
}

// expand is text with each expression the files give one text for replaced by it, the variables being env; known says that
// it holds no other.
func (j *jobRun) expand(text string, env map[string]string) (out string, known bool) {
	var b strings.Builder
	known = true
	for {
		e, some, closed := shellline.NextExpression(text)
		if !closed {
			return b.String() + text, known && !some
		}
		b.WriteString(text[:e.From])
		value, is := "", false
		input, handed := "", false
		if name, of := strings.CutPrefix(e.Text, j.x.runner.Inputs); of {
			input, handed = j.given(name)
		}
		if name, of := strings.CutPrefix(e.Text, "env."); of {
			value, is = env[name]
			is = is && !shellline.Varies(value) && !shellline.SeveralLines(value)
		} else if handed {
			value, is = input, !shellline.SeveralLines(input) // else the lines after it are not the file's
			known = known && !shellline.HasExpression(value)
		} else {
			value, is = j.path(func(p catalog.RunnerPath) string { return p.Expression }, e.Text)
		}
		if !is {
			value, known = text[e.From:e.To], false
		}
		b.WriteString(value)
		text = text[e.To:]
	}
}

// path is the path of the runner whose name, by of, is name.
func (j *jobRun) path(of func(catalog.RunnerPath) string, name string) (string, bool) {
	if name == "" {
		return "", false
	}
	if of(j.x.runner.Workspace) == name {
		return checkoutRoot, true
	}
	if j.in != nil && of(j.x.runner.Action) == name {
		return j.in.dir, true
	}
	for _, f := range j.x.runner.Files {
		if of(f) == name {
			return runnerFile(f.Variable), true
		}
	}
	return "", false
}

// variables is line with the runner's own variables ($GITHUB_ENV, ${GITHUB_ENV}) replaced by the paths they hold, but for one
// the files set, which env holds.
func (j *jobRun) variables(line string, env map[string]string) string {
	var b strings.Builder
	for {
		name, from, to, some := shellline.NextVariable(line)
		if !some {
			return b.String() + line
		}
		p, is := j.path(func(p catalog.RunnerPath) string { return p.Variable }, name)
		if _, set := env[name]; set || !is {
			p = line[from:to]
		}
		b.WriteString(line[:from] + p)
		line = line[to:]
	}
}

// withPaths is env with the runner's own variables it does not set: what a script that a step runs finds there.
func (j *jobRun) withPaths(env map[string]string) map[string]string {
	out := maps.Clone(env)
	add := func(p catalog.RunnerPath) {
		if _, set := env[p.Variable]; !set {
			if at, is := j.path(func(p catalog.RunnerPath) string { return p.Variable }, p.Variable); is {
				out[p.Variable] = at
			}
		}
	}
	add(j.x.runner.Workspace)
	add(j.x.runner.Action)
	for _, f := range j.x.runner.Files {
		add(f)
	}
	return out
}

// stated reports that the job's matrix states every value of the expression e, and none holds what a shell reads as anything
// but words.
func (j *jobRun) stated(e string) bool {
	values := j.j.job.varies[e]
	return len(values) > 0 && len(j.j.job.varies["matrix"]) == 0 && !slices.ContainsFunc(values, func(v string) bool { return strings.ContainsAny(v, "$`\"'\\;&|<>()*?[]{}~#!\n") })
}

// unknown is the first expression of text whose value may be more than one plain word, "" for none.
func (j *jobRun) unknown(text string) string {
	for {
		e, some, _ := shellline.NextExpression(text)
		if !some {
			return ""
		}
		if !slices.Contains(j.x.runner.Plain, e.Text) && !j.stated(e.Text) {
			return "${{ " + e.Text + " }}"
		}
		text = text[e.To:]
	}
}
