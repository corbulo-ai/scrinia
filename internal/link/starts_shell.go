package link

import (
	"cmp"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/buildstep"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
	"github.com/corbulo-ai/scrinia/internal/shellrun"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// A shell script that a command runs is followed for that call: with the words, the variables and the directory it was given
// (shellrun), and each program it runs is a command as any other, at its line.

// startShell is a shell script as the index stores it.
type startShell struct {
	shell string // what its first line names, with the options it gives it; "" for none
	part  bool   // from some line on it could not be read
	ran   bool   // a command followed runs it
	text  strings.Builder
	line  uint32 // the lines of text

	read []shellline.Complete // text, once a command has run it
	ends []int                // where the lines of text end
}

// add adds the complete command text, which starts at line. Between two of them stand the comments that are not stored.
func (s *startShell) add(text string, line uint32) {
	for ; s.line+1 < line; s.line++ {
		s.text.WriteByte('\n')
	}
	s.text.WriteString(text)
	s.text.WriteByte('\n')
	s.line += uint32(strings.Count(text, "\n")) + 1
}

// commands are the script's commands.
func (s *startShell) commands() []shellline.Complete {
	if s.read == nil {
		text := s.text.String()
		s.read, _ = shellline.Parse(text)
		for i := range len(text) {
			if text[i] == '\n' {
				s.ends = append(s.ends, i)
			}
		}
	}
	return s.read
}

// lineAt is the line byte at of the script stands in.
func (s *startShell) lineAt(at int) uint32 { return uint32(sort.SearchInts(s.ends, at)) + 1 }

// shellsNamed are the shells whose scripts are read. sh is one or the other by the image: only what all do alike is read of it.
var shellsNamed = map[string]shellrun.Shell{"sh": shellrun.Any, "bash": shellrun.Bash, "dash": shellrun.Dash, "ash": shellrun.Busybox}

// shellCall is a command that has a shell run something: the file named, or with inline a text (-c).
type shellCall struct {
	shell  shellrun.Shell
	what   catalog.CommandWord
	named  bool // there is a file or a text; else the shell reads what it is given
	inline bool
	set    string // the options, as the command set takes them
	args   []catalog.CommandWord
	unread string // a word whose meaning is not read
}

// shellCallOf reads words as the call of a shell; ok is false where they are another's.
func shellCallOf(words []catalog.CommandWord) (c shellCall, ok bool) {
	if len(words) > 1 && words[0].Exact && path.Base(words[0].Text) == "busybox" {
		words = words[1:]
	}
	if len(words) == 0 || !words[0].Exact {
		return c, false
	}
	if c.shell, ok = shellsNamed[path.Base(words[0].Text)]; !ok {
		return c, false
	}
	words = words[1:]
	for ; len(words) > 0; words = words[1:] {
		w := words[0]
		if !w.Exact {
			if c.inline || w.One {
				break
			}
			c.unread = "the options " + w.Text + " may hold"
			return c, true
		}
		if w.Text == "-" || w.Text == "--" {
			words = words[1:]
			break
		}
		if strings.IndexAny(w.Text, "-+") != 0 {
			break
		}
		switch w.Text {
		case "--norc", "--noprofile":
			continue
		}
		if long, ok := strings.CutPrefix(w.Text, "--"); ok {
			name, _, _ := strings.Cut(long, "=")
			c.unread = "the option --" + name
			return c, true
		}
		letters := strings.ReplaceAll(w.Text[1:], "c", "")
		c.inline = c.inline || letters != w.Text[1:]
		if strings.Trim(letters, "eufxo") != "" {
			c.unread = "the option " + w.Text
			return c, true
		}
		if letters == "" {
			continue
		}
		c.set += " " + w.Text[:1] + letters
		if strings.IndexByte(letters, 'o') >= 0 {
			if len(words) < 2 || !words[1].Exact {
				c.unread = "the option " + w.Text
				return c, true
			}
			words = words[1:]
			c.set += " " + words[0].Text
		}
	}
	if len(words) > 0 {
		c.what, c.named, c.args = words[0], true, words[1:]
	}
	return c, true
}

// shell follows a command that has a shell run something.
func (r *scripter) shell(c *buildstep.Command, call *shellCall, via []startPlace) {
	at := r.place(via)
	unread := func(why model.Reason, read string) {
		r.gap(why, at, read)
		r.anything(via)
	}
	switch {
	case call.unread != "":
		unread(model.ReasonUnexpandedMacro, "what the shell runs: "+call.unread)
	case !call.named:
		unread(model.ReasonUnexpandedMacro, "what the shell runs: it reads its commands from what it is given")
	case !call.what.Exact:
		unread(model.ReasonUnexpandedMacro, "what the shell runs: a variable decides it")
	case call.inline:
		script := &startShell{}
		script.add(call.what.Text, 1)
		name := c.Words[0].Text
		if len(call.args) > 0 {
			name = call.args[0].Text
			call.args = call.args[1:]
		}
		r.follow(&shellStart{shell: call.shell, script: script, name: name, set: call.set, args: call.args, dir: c.Dir, perhaps: c.Perhaps}, via)
	default:
		file := shellline.Join(c.Dir, call.what.Text)
		if file == "" {
			unread(model.ReasonConfiguration, "the directory "+call.what.Text+" is looked for in")
			return
		}
		w := r.find(file, true)
		script := r.files.shells[w.source]
		switch {
		case !w.found:
			r.add(w.gap)
			r.doubt(w.doubts)
			r.anything(via)
		case !w.file || script == nil:
			unread(model.ReasonConfiguration, "what "+call.what.Text+" runs: "+w.source+" is no shell script the index holds")
		default:
			r.doubt(w.doubts)
			r.follow(&shellStart{shell: call.shell, script: script, source: w.source, brought: w.places, name: call.what.Text, set: call.set, args: call.args, dir: c.Dir, perhaps: c.Perhaps}, via)
		}
	}
}

// program follows the script that way w of the program written name leads to, by its first line.
func (r *scripter) program(c *buildstep.Command, w *startWay, script *startShell, name string, via []startPlace) {
	s := &shellStart{shell: shellrun.Any, script: script, source: w.source, brought: w.places, name: name, args: c.Words[1:], dir: c.Dir, perhaps: c.Perhaps}
	first := strings.Fields(script.shell)
	if len(first) == 0 {
		r.gap(model.ReasonConfiguration, r.place(via), "whether "+w.source+" runs: no first line of it names a shell, and only a shell that starts it takes it for its own")
	} else {
		s.shell = shellsNamed[first[0]]
		words := []catalog.CommandWord{{Text: first[0], Exact: true}}
		if len(first) > 1 { // the system gives them as one word
			words = append(words, catalog.CommandWord{Text: strings.Join(first[1:], " "), Exact: true})
		}
		call, _ := shellCallOf(append(words, catalog.CommandWord{Text: name, Exact: true}))
		if call.unread != "" || call.inline {
			r.gap(model.ReasonUnexpandedMacro, startPlace{w.source, 1}, "what the options of its first line have the shell do")
		}
		s.set = call.set
	}
	r.follow(s, via)
}

// shellStart is one call of a script.
type shellStart struct {
	shell   shellrun.Shell
	script  *startShell
	source  string       // its path in the checkout, "" for a text a command gives the shell
	brought []startPlace // the steps that put it where it is run
	name    string       // as it is called
	set     string
	args    []catalog.CommandWord
	dir     string
	perhaps bool
}

// key is what decides what the call does, beside the files.
func (s *shellStart) key(env map[string]string) string {
	var b strings.Builder
	word := func(t string) { b.WriteString(strconv.Quote(t)) }
	for _, t := range []string{s.source, s.name, s.set, s.dir, strconv.Itoa(int(s.shell)), strconv.FormatBool(s.perhaps)} {
		word(t)
	}
	if s.source == "" {
		word(s.script.text.String())
	}
	for _, a := range s.args {
		word(a.Text)
		word(strconv.FormatBool(a.Exact) + strconv.FormatBool(a.One))
	}
	b.WriteByte('|')
	return b.String() + makeKey(nil, env, nil, nil)
}

// given is a text the files state, or a value that is not known: one word.
func given(text string, exact bool, n int) shellrun.Value {
	switch {
	case !exact:
		return shellrun.Value{{Kind: shellrun.Unknown, Name: "given", N: -n}}
	case text == "":
		return nil
	}
	return shellrun.Value{{Kind: shellrun.Text, Text: text}}
}

// shellRead is a file a script reads into itself once the first runs of its runs were started.
type shellRead struct {
	path, source string
	runs         int
}

// shellTold is how many conditions of one command are told apart, and how many names a gap gives.
const shellTold = 3

// shellSpent bounds what one call of a script costs: its runs, each with the variables it is given.
const shellSpent = 1 << 22

// follow follows a call of a script.
func (r *scripter) follow(s *shellStart, via []startPlace) {
	at := r.place(via)
	stop := func(read string) {
		r.gap(model.ReasonUnexpandedMacro, at, read)
		r.anything(via)
	}
	if s.source != "" && r.in[s.source] || len(r.in) >= scriptRuns {
		stop("how often this script runs itself")
		return
	}
	key := s.key(r.env)
	if was, again := r.ran[key]; again {
		if was.steps > 0 && (!was.exact || was.end != r.mark()) {
			stop("what this script does when it runs again: what ran since may have written the files it reads")
		}
		return
	}
	if len(r.ran) >= scriptRuns {
		stop("what this script runs: the command leads through too many scripts to follow")
		return
	}
	if r.ran == nil {
		r.ran = map[string]scriptRun{}
	}
	r.ran[key] = scriptRun{}
	stood := r.mark()
	in := s.source
	if in == "" {
		in = "\x00" + strconv.Itoa(len(r.in))
	}
	r.in[in] = true
	outer, paths, why, names := r.env, r.paths, r.why, r.names
	r.names = oneDirectory
	r.runs(s, at, append(slices.Clip(via), s.brought...))
	r.env, r.paths, r.why, r.names = outer, paths, why, names
	delete(r.in, in)
	did := r.since(stood)
	r.ran[key] = scriptRun{steps: len(did), end: r.mark(),
		exact: !slices.ContainsFunc(did, func(s startStep) bool { return s.compiled == nil && (!s.makes || s.open) })}
}

// runs follows what the call s, stated at the place at, runs: the places via lead to the script.
func (r *scripter) runs(s *shellStart, at startPlace, via []startPlace) {
	call := &shellrun.Call{Shell: s.shell, Name: s.name, Script: s.source != "", Dir: given(s.dir, s.dir != "", 1), Env: map[string]shellrun.Value{}, EnvOpen: true}
	for i, a := range s.args {
		if !a.Exact && !a.One { // it may be any number of words
			call.ArgsOpen = true
			break
		}
		call.Args = append(call.Args, given(a.Text, a.Exact, i+2))
	}
	for name, value := range r.env {
		if !shellline.Varies(value) { // else it stays open under its own name
			call.Env[name] = given(value, true, 0)
		}
	}
	type held struct {
		*startShell
		source string
	}
	scripts, read := []held{{s.script, s.source}}, map[string]held{}
	var reads []shellRead
	kept := map[string]string{} // the environment files it reads, by the path they are read at
	call.Read = func(p string, runs int) ([]shellline.Complete, bool) {
		w := r.find(p, true)
		script := r.files.shells[w.source]
		if !w.found {
			r.add(w.gap)
		}
		if w.found && w.file && withheld.EnvironmentFile(w.source) {
			kept[p] = w.source
		}
		if !w.found || !w.file || script == nil {
			return nil, false
		}
		r.doubt(w.doubts)
		read[p] = held{script, w.source}
		scripts, reads = append(scripts, read[p]), append(reads, shellRead{path: p, source: w.source, runs: runs})
		return script.commands(), true
	}
	lies := ""
	if s.source != "" {
		lies = shellline.Join(s.dir, s.name)
	}
	call.File = func(test, p string, runs int) (holds, known bool) {
		if runs > 0 || r.hides != nil && r.hides(p) {
			return false, false
		}
		if _, holdsIt := below(lies, p); holdsIt && lies != "" && lies != p && (test == "-d" || test == "-e") {
			return true, true // the directories the script lies in, whatever ran before: it runs
		}
		w := r.find(p, true)
		if !w.found || len(w.doubts) > 0 {
			return false, false
		}
		return test == "-e" || test == "-f" && w.file || test == "-d" && !w.file, test == "-e" || test == "-f" || test == "-d"
	}
	commands := s.script.commands()
	if s.set != "" {
		set, _ := shellline.Parse("set" + s.set)
		commands = append(set, commands...)
	}
	out := shellrun.Follow(commands, call)
	x := &shellAnswer{Result: out, base: r.env, paths: r.paths, at: -1}
	place := func(file, i int) []startPlace {
		of := scripts[0]
		if file > 0 {
			of = read[out.Files[file]]
		}
		if of.source == "" {
			return via
		}
		return append(slices.Clip(via), startPlace{path: of.source, line: of.lineAt(i)})
	}
	for _, g := range out.Gaps {
		if g.Shown {
			continue
		}
		p := place(g.File, g.At)
		why, says := model.ReasonUnexpandedMacro, "what this line of the script does: "+g.What+" is not read"
		if g.Ends {
			says += ", nor whether the script goes on"
		}
		switch source := kept[g.Reads]; {
		case source != "":
			why, says = model.ReasonConfiguration, "the variables from here on: the script reads "+source+", and the values of an environment file are not stored"
		case g.What == "a script that is not there":
			why, says = model.ReasonGeneratedCodeAbsent, "what the script read here does: the checkout does not hold it, or a variable names it"
		}
		r.gap(why, r.place(p), says)
	}
	for _, script := range scripts {
		r.read = append(r.read, script.startShell)
		script.ran = script.ran || !r.files.again
		if script.part {
			r.files.notNamed(startPlace{path: script.source, line: script.line + 1})
			r.gap(model.ReasonParseRecovery, startPlace{path: script.source, line: script.line + 1}, "what the script runs from here on: it could not be read")
		}
	}
	write := 0
	writes := func(runs int) {
		for ; write < len(out.Writes) && out.Writes[write].Runs <= runs; write++ {
			w := &out.Writes[write]
			to := buildstep.Command{Into: []catalog.CommandWord{x.word(w.Path, nil)}, Dir: exactValue(w.Dir), Perhaps: s.perhaps || w.Way != 0}
			for _, e := range buildstep.Effects(nil, &to) {
				r.steps = append(r.steps, effectStep(e, r.at, place(w.File, w.At)))
			}
		}
	}
	spent, killed, outer, root := 0, 0, r.why, r.set.branch
	defer func() { r.set.branch, r.set.prints = root, nil }()
	for i := range out.Runs {
		run := &out.Runs[i]
		p := place(run.File, run.At)
		r.forget(r.place(p))
		writes(i)
		for ; killed < len(out.Kills) && out.Kills[killed].Runs <= i; killed++ {
			k := &out.Kills[killed]
			r.stops(r.place(place(k.File, k.At)))
		}
		for len(reads) > 0 && reads[0].runs <= i {
			if w := r.find(reads[0].path, true); w.source != reads[0].source {
				r.gap(model.ReasonConfiguration, at, "whether the script reads "+reads[0].source+": what it ran before may have put another there")
			} else {
				r.doubt(w.doubts)
			}
			reads = reads[1:]
		}
		if spent += len(x.env) + 1; spent > shellSpent {
			r.unnamed(r.place(p), "what the script runs from here on: it runs more than is followed")
			r.anything(p)
			break
		}
		r.env, r.paths = x.environment(run.Env)
		r.why = cmp.Or(x.why(run.Way), outer) // what decides the call decides each of its runs
		r.set.branch, r.set.prints = x.branch(run.Way, root), x.printing(i)
		stood, beside := r.mark(), r.beside
		r.beside = beside || run.How == shellrun.Beside
		r.run(x, run, s.perhaps || run.Way != 0, p)
		r.beside = beside
		if run.How == shellrun.Beside && len(r.since(stood)) > 0 { // it may write while the next ones run
			r.anything(p)
		}
	}
	writes(len(out.Runs))
	for _, k := range out.Kills[killed:] {
		r.stops(r.place(place(k.File, k.At)))
	}
}

// run follows one run of a script: where a condition decides its words, once with each.
func (r *scripter) run(x *shellAnswer, run *shellrun.Run, perhaps bool, via []startPlace) {
	words, given := passed(run)
	if !given {
		words = run.Words
	}
	if run.Fed && !given {
		if c, ok := shellCallOf(x.words(run.Words, map[int]bool{})); ok && !c.named {
			r.gap(model.ReasonUnexpandedMacro, r.place(via), "what the shell runs: the script gives it its commands")
			r.anything(via)
			return
		}
	}
	of := turns(words, run.Dir)
	if of == nil && !lists(words) || !r.loadsBy(x.words(words, map[int]bool{})) {
		r.once(x, words, exactValue(run.Dir), perhaps, via)
		return
	}
	l := &scriptNames{r: r, x: x, at: r.place(via), read: map[int]namesRead{}}
	x.names = l
	defer func() { x.names = nil }()
	if of != nil {
		if names, ok := l.oneOf(of); ok {
			for _, n := range names {
				l.each = map[int]string{of.N: n}
				dir := ""
				if w := x.word(run.Dir, nil); w.Exact && w.Text != "" && (!path.IsAbs(n) || isOneOf(run.Dir[0]) || !slices.ContainsFunc(run.Dir, isOneOf)) { // an absolute name is no part of a path
					dir = path.Clean(w.Text)
				}
				r.once(x, words, dir, perhaps, via)
			}
			return
		}
	}
	r.once(x, words, exactValue(run.Dir), perhaps, via)
}

// loadsBy reports a command that may run a file its words name, or what a directory it runs in says: of any other, which files they are
// says nothing of what runs.
func (r *scripter) loadsBy(words []catalog.CommandWord) bool {
	if len(words) == 0 || !words[0].Exact {
		return true
	}
	if _, ok := shellCallOf(words); ok {
		return true
	}
	p, _ := catalog.ReadProgram(r.rules, words)
	return p.Name != "" && !p.Leaves()
}

// once follows a command of a script, its words ws, in directory dir.
func (r *scripter) once(x *shellAnswer, ws []shellrun.Word, dir string, perhaps bool, via []startPlace) {
	all := x.alternatives(ws, map[int]bool{})
	var first []string
	before, stood, wrote, chains, calls := slices.Clone(r.steps), r.mark(), false, len(r.chains), r.calls
	containers, entered, branch := len(r.containers), r.entered, r.set.branch
	for i, words := range all {
		loads, changes := len(r.loads), len(r.set.changed)
		r.set.within = true
		if len(all) > 1 {
			r.set.branch = &settingBranch{up: branch}
		}
		r.command(&buildstep.Command{Words: words, Dir: dir, Perhaps: perhaps, Regardless: true}, via)
		if r.set.branch, r.set.within = branch, false; len(all) == 1 {
			return
		}
		for _, s := range r.set.changed[changes:] {
			s.gap(model.SettingFactChange, model.ReasonUnexpandedMacro, r.place(via), "whether the command has these words: a condition of the script decides it")
		}
		wrote = wrote || r.mark() != stood
		r.steps, r.ways = slices.Clone(before), nil // the other did not run
		var to []string
		for _, l := range r.loads[min(loads, len(r.loads)):] {
			to = append(to, l.way.source)
		}
		if i == 0 {
			first = to
		} else if !slices.Equal(first, to) {
			r.gap(model.ReasonUnexpandedMacro, r.place(via), "which program, or which file, this line runs: a condition of the script decides it")
		}
	}
	if len(r.chains) > chains && (len(r.chains) > chains+1 || r.calls-calls < len(all)) {
		r.either(chains)
	}
	if n := len(r.containers) - containers; n > 0 && r.entered-entered != n*len(all) { // else each of them says the same
		r.eitherContainer(containers)
	}
	if wrote {
		r.anything(via)
	}
}

// makesNames is the program that prints the name of a new file, another each time it runs.
const makesNames = "mktemp"

// shellAnswer is what a script does, with the environment its runs were looked at with last.
type shellAnswer struct {
	*shellrun.Result
	base  map[string]string
	paths []string // where the programs of the script's own caller are looked for

	at  int // the row of Envs env is of, -1 before the first
	env map[string]string
	in  []string

	branches map[int]*settingBranch // the conditions of its ways

	names *scriptNames // the files the words of the run looked at name, nil where nothing asks for them
}

// environment are the variables of row i of Envs, and where they have programs looked for.
func (x *shellAnswer) environment(i int) (env map[string]string, paths []string) {
	if i == x.at {
		return x.env, x.in
	}
	var rows []int
	at := i
	for ; at > 0 && at != x.at; at = x.Envs[at].Up {
		rows = append(rows, at)
	}
	from, in := x.base, x.paths
	if at > 0 {
		from, in = x.env, x.in
	}
	env = envWith(from, nil)
	for _, row := range slices.Backward(rows) {
		e := &x.Envs[row]
		if e.Any {
			for name := range env {
				env[name] = unsaid
			}
			continue
		}
		value, held := "", true
		switch {
		case e.If != (shellrun.Lit{}):
			value = unsaid
		case e.Unset:
			held = false
		default:
			w := x.word(e.Value, nil)
			value = w.Text
		}
		if held {
			env[e.Name] = value
		} else {
			delete(env, e.Name)
		}
		if e.Name == "PATH" {
			var dirs []string
			for _, d := range strings.Split(value, ":") {
				switch {
				case d == "$PATH":
					dirs = append(dirs, in...)
				case path.IsAbs(d) && !shellline.Varies(d):
					dirs = append(dirs, path.Clean(d))
				}
			}
			in = dirs
		}
	}
	x.at, x.env, x.in = i, env, in
	return env, in
}

// exactValue is the text of v, "" where it is not known.
func exactValue(v shellrun.Value) string {
	if len(v) == 1 && v[0].Kind == shellrun.Text {
		return v[0].Text
	}
	return ""
}

// alternatives are the words of a command, by what the conditions that decide them are, as pick has some of them: of more than
// shellTold of them the rest are left open.
func (x *shellAnswer) alternatives(ws []shellrun.Word, pick map[int]bool) [][]catalog.CommandWord {
	c, some := x.asks(ws, pick)
	if !some || len(pick) >= shellTold {
		return [][]catalog.CommandWord{x.words(ws, pick)}
	}
	var out [][]catalog.CommandWord
	for _, holds := range []bool{true, false} {
		pick[c] = holds
		for _, words := range x.alternatives(ws, pick) {
			if !slices.ContainsFunc(out, func(o []catalog.CommandWord) bool { return slices.Equal(o, words) }) {
				out = append(out, words)
			}
		}
	}
	delete(pick, c)
	return out
}

// asks is a condition words ws depend on that pick does not have.
func (x *shellAnswer) asks(ws []shellrun.Word, pick map[int]bool) (cond int, some bool) {
	var value func(v shellrun.Value) (int, bool)
	value = func(v shellrun.Value) (int, bool) {
		for _, p := range v {
			if p.Kind != shellrun.Choice {
				continue
			}
			holds, known := pick[p.If.Cond]
			if !known {
				return p.If.Cond, true
			}
			side := p.Y
			if holds != p.If.Not {
				side = p.X
			}
			if c, ok := value(side); ok {
				return c, true
			}
		}
		return 0, false
	}
	for _, w := range ws {
		if !w.Group {
			if c, ok := value(w.Value); ok {
				return c, true
			}
			continue
		}
		holds, known := pick[w.If.Cond]
		if !known {
			return w.If.Cond, true
		}
		side := w.Y
		if holds != w.If.Not {
			side = w.X
		}
		if c, ok := x.asks(side, pick); ok {
			return c, true
		}
	}
	return 0, false
}

// words are the words ws as pick has their conditions.
func (x *shellAnswer) words(ws []shellrun.Word, pick map[int]bool) []catalog.CommandWord {
	var out []catalog.CommandWord
	for _, w := range ws {
		if !w.Group {
			if w.Many && x.names != nil {
				if names, ok := x.names.words(w.Value); ok {
					for _, n := range names {
						out = append(out, catalog.CommandWord{Text: n, Exact: true, One: true})
					}
					continue
				}
			}
			word := x.word(w.Value, pick)
			if w.Many && word.Exact && slices.ContainsFunc(w.Value, isOneOf) && !strings.ContainsAny(word.Text, " \t\n*?[") { // not in quotes, and one word all the same
				w.Many = false
			}
			word.One, word.Exact = !w.Many, word.Exact && !w.Many
			out = append(out, word)
			continue
		}
		holds, known := pick[w.If.Cond]
		switch {
		case !known:
			out = append(out, catalog.CommandWord{Text: unsaid})
		case holds != w.If.Not:
			out = append(out, x.words(w.X, pick)...)
		default:
			out = append(out, x.words(w.Y, pick)...)
		}
	}
	return out
}

// word is value v as pick has its conditions: what is not known of it stands as a variable.
func (x *shellAnswer) word(v shellrun.Value, pick map[int]bool) catalog.CommandWord {
	out := catalog.CommandWord{Exact: true, One: true}
	var b strings.Builder
	for _, p := range v {
		switch p.Kind {
		case shellrun.Text:
			b.WriteString(p.Text)
			continue
		case shellrun.Outside:
			b.WriteString("$" + p.Name)
		case shellrun.Unknown:
			if x.names != nil && isOneOf(p) {
				if name, ok := x.names.each[p.N]; ok {
					b.WriteString(name)
					continue
				}
			}
			b.WriteString(unsaid)
		case shellrun.Choice:
			if holds, known := pick[p.If.Cond]; known {
				side := p.Y
				if holds != p.If.Not {
					side = p.X
				}
				w := x.word(side, pick)
				b.WriteString(w.Text)
				out.Exact = out.Exact && w.Exact
				continue
			}
			b.WriteString(unsaid)
		default:
			b.WriteString(unsaid)
		}
		out.Exact = false
	}
	out.Text = b.String()
	if len(v) == 1 && v[0].Kind == shellrun.Output && v[0].Name == makesNames {
		out.Made = v[0].N
	}
	out.Withheld = slices.ContainsFunc(v, isWithheld)
	if out.Withheld {
		for _, p := range v {
			switch {
			case p.Kind == shellrun.Text:
				out.Stored += p.Text
			case !isWithheld(p):
				out.Stored += unsaid
			case len(p.X) > 0:
				out.Stored += p.X[0].Text
			default:
				out.Stored += withheld.Mark
			}
		}
	}
	return out
}

// isWithheld reports a part of a word that is not stored.
func isWithheld(p shellrun.Piece) bool {
	return p.Kind == shellrun.Unknown && p.Name == shellrun.WithheldText
}

// why says what decides whether the script gets to way: the variables and arguments its conditions name.
func (x *shellAnswer) why(way int) string {
	if way == 0 {
		return ""
	}
	var names []string
	fails, more := true, false // only the failure of what ran before keeps it from there
	left := scriptRuns
	conds, ways := map[int]bool{}, map[int]bool{}
	var words func(ws []shellrun.Word)
	var lit func(l shellrun.Lit)
	var value func(v shellrun.Value)
	name := func(n string) {
		if !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	value = func(v shellrun.Value) {
		for _, p := range v {
			left--
			if left < 0 {
				more = true
				return
			}
			switch p.Kind {
			case shellrun.Outside:
				name(p.Name)
			case shellrun.Argument:
				name("$" + p.Name)
			case shellrun.Choice:
				lit(p.If)
				value(p.X)
				value(p.Y)
			}
		}
	}
	words = func(ws []shellrun.Word) {
		for _, w := range ws {
			value(w.Value)
			if w.Group {
				lit(w.If)
				words(w.X)
				words(w.Y)
			}
		}
	}
	var to func(way int)
	lit = func(l shellrun.Lit) {
		if l.Cond == 0 || conds[l.Cond] {
			return
		}
		if conds[l.Cond] = true; len(conds) > scriptRuns {
			more = true
			return
		}
		switch c := &x.Conds[l.Cond]; c.Kind {
		case shellrun.Succeeds:
		case shellrun.Both, shellrun.Either, shellrun.Once:
			lit(c.A)
			lit(c.B)
		case shellrun.Reached:
			to(c.Run)
		default:
			fails = false
			value(c.X)
			value(c.Y)
			words(c.Words)
		}
	}
	to = func(way int) {
		for ; way > 0; way = x.Ways[way].Up {
			if ways[way] {
				return
			}
			if ways[way] = true; len(ways) > scriptRuns {
				more = true
				return
			}
			if w := x.Ways[way]; w.Unless {
				to(w.If.Cond)
			} else {
				lit(w.If)
			}
		}
	}
	to(way)
	slices.Sort(names)
	switch {
	case more || len(names) > shellTold:
		return "several conditions of the script decide it"
	case len(names) > 0:
		return "the script asks for " + strings.Join(names, ", ")
	case fails:
		return "only if what the script ran before it did not fail, or did"
	}
	return "a condition of the script decides it"
}
