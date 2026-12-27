package shellrun

import (
	"path"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/shellline"
)

// simple runs a simple command.
func (r *runner) simple(n *shellline.Node) Lit {
	r.stands = n.I
	ws := r.words(n.Words)
	if r.dead {
		return no
	}
	if len(n.Words) == 0 {
		r.last = yes
		for _, w := range n.Sets {
			r.assignment(w, nil)
		}
		r.redirect(n.Redirects)
		status := r.last // of the last $(…) in it
		r.failed(n.I, status)
		return status
	}
	return r.command(n, ws)
}

// command runs the command ws. Where its first word is a choice, it is one of two commands.
func (r *runner) command(n *shellline.Node, ws []Word) Lit {
	if r.dead {
		return no
	}
	if len(ws) == 0 { // every word of it came to nothing
		r.redirect(n.Redirects)
		return yes
	}
	first := ws[0]
	if first.Group {
		side := func(w []Word) func() Lit {
			return func() Lit { return r.command(n, append(slices.Clone(w), ws[1:]...)) }
		}
		return r.branch(n.I, first.If, side(first.X), side(first.Y))
	}
	if first.Many && len(first.Value) == 1 && first.Value[0].Kind != Text { // $SUDO make: with no value the next word is the program
		return r.branch(n.I, r.filled(whole(first.Value)), func() Lit { return r.start(n, ws) }, func() Lit { return r.command(n, ws[1:]) })
	}
	return r.start(n, ws)
}

// whole is v as it is looked at in quotes.
func whole(v Value) Value {
	v = slices.Clone(v)
	for i := range v {
		v[i].Split = false
	}
	return v
}

func (r *runner) start(n *shellline.Node, ws []Word) Lit {
	name, exact := ws[0].Value.text()
	if !exact || ws[0].Many {
		return r.run(n, ws, r.how)
	}
	f := r.fns[name]
	build := builtins[name]
	if f != nil {
		if len(n.Sets) > 0 {
			r.gap(n.I, "a variable before a function", false, false)
			defer r.before(n, r.call.Shell == Bash)()
		}
		r.redirect(n.Redirects)
		if f.body == nil {
			r.gap(n.I, "a function made under a condition", true, true)
			return yes
		}
		status := r.function(n, f, ws[1:])
		r.failed(n.I, status)
		return status
	}
	if name == "[[" { // written so that the parser did not take it for one
		r.differs(n.I)
	}
	if build == nil {
		return r.run(n, ws, r.how)
	}
	if special[name] && len(n.Sets) > 0 && name != "exec" {
		r.gap(n.I, "a variable before "+name, false, false)
		defer r.before(n, false)()
	} else if name != "exec" {
		for _, w := range n.Sets { // for the builtin alone: what its value runs is run
			if w.Set != nil {
				r.value(w.Set.Value)
			}
		}
	}
	if name != "exec" {
		r.redirect(n.Redirects)
	}
	if name != "exit" && name != "return" { // these end with the status of the command before
		r.last = yes
	}
	status := build(r, n, ws)
	if name != "exec" && name != "exit" && name != "return" {
		r.failed(n.I, status)
	}
	return status
}

// before sets the variables before the function or builtin n runs, and gives back what is to be done after it: a shell that restores
// has them as they were, of another it is not known.
func (r *runner) before(n *shellline.Node, restores bool) func() {
	var own []change
	for _, w := range n.Sets {
		if w.Set == nil {
			r.sets(w.I, "an assignment")
			continue
		}
		was := r.get(w.Set.Name)
		own = append(own, change{name: w.Set.Name, was: &was})
		r.assignment(w, nil)
		c := r.get(w.Set.Name)
		if c.exported = yes; !restores { // the shells differ in whether what it runs gets them
			c.exported = r.cond(Cond{Kind: Holds, Test: "a variable before a command is exported", At: n.I})
		}
		r.set(w.Set.Name, c)
	}
	return func() {
		for _, c := range slices.Backward(own) {
			if c.name == "IFS" {
				r.split = true
			}
			if restores {
				r.set(c.name, *c.was)
				continue
			}
			held := func() Lit { return r.cond(Cond{Kind: Holds, Test: "a variable before a command stays", At: n.I}) }
			r.set(c.name, cell{value: r.unknownValue(c.name), set: held(), exported: held()})
		}
	}
}

// run notes a command that is a program.
func (r *runner) run(n *shellline.Node, ws []Word, how How) Lit {
	env := r.env
	for _, w := range n.Sets {
		r.assignment(w, &env)
	}
	before, writes := r.reads, len(r.out.Writes)
	if len(n.Redirects) > 0 { // what a target or a here-document sets, the process of the program has
		r.apart(func() Lit { r.redirect(n.Redirects); return yes })
	}
	if r.dead {
		return no
	}
	at, reads := len(r.out.Runs), r.reads
	r.reads = before
	r.out.Runs = append(r.out.Runs, Run{Words: ws, Env: env, Dir: r.here(r.dir), How: how, Way: r.way, Fed: r.fed || slices.ContainsFunc(n.Redirects, func(d shellline.Redirect) bool { return d.Here != nil || d.Op == "<<<" }), Reads: reads, File: r.file, At: n.I})
	if to := writtenBy(n.Redirects); to >= 0 && len(r.out.Writes) == writes+targets(n.Redirects) {
		r.out.Writes[writes+to].By = at + 1
	}
	program, _ := ws[0].Value.text()
	if c := r.capture; c != nil && c.lost != "" {
		c.mixed = true
	} else if c != nil {
		if c.lost = path.Base(program); program == "" {
			c.lost = "a program"
		}
		if r.way == c.way {
			c.by = at + 1
		}
	}
	var status Lit
	words, exact := texts(ws)
	if succeeds, known := false, false; r.call.Status != nil {
		if exact {
			succeeds, known = r.call.Status(words)
		}
		if status = litOf(succeeds); !known {
			status = r.cond(Cond{Kind: Succeeds, Run: at, At: n.I})
		}
	} else {
		status = r.cond(Cond{Kind: Succeeds, Run: at, At: n.I})
	}
	if how != InPlace {
		r.failed(n.I, status)
	}
	return status
}

// writtenBy is which of the files all of the redirections write alone takes a command's output, -1 for none.
func writtenBy(all []shellline.Redirect) int {
	to, file := -1, 0
	for _, d := range all {
		if !strings.Contains(d.Op, ">") {
			continue
		}
		if d.Op == ">&" || strings.HasPrefix(d.Op, "&") {
			return -1
		}
		if d.Stream == "" || d.Stream == "1" { // the last one gets it
			to = file
		}
		file++
	}
	return to
}

// targets is how many files the redirections write.
func targets(all []shellline.Redirect) (n int) {
	for _, d := range all {
		if strings.Contains(d.Op, ">") && d.Op != ">&" {
			n++
		}
	}
	return n
}

// texts are words that are known.
func texts(ws []Word) ([]string, bool) {
	out := make([]string, len(ws))
	for i, w := range ws {
		s, ok := w.Value.text()
		if !ok || w.Many || w.Group {
			return nil, false
		}
		out[i] = s
	}
	return out, true
}

// assignment is NAME=value: for the shell, or with env for one command.
func (r *runner) assignment(w shellline.Word, env *int) {
	s := w.Set
	if s == nil {
		r.sets(w.I, "an assignment")
		return
	}
	if s.Append && r.call.Shell != Bash { // the others look for a program NAME+=value
		r.differs(w.I)
	}
	was := r.get(s.Name)
	c := cell{set: yes, exported: was.exported}
	if r.export {
		c.exported = yes
	}
	switch {
	case s.List, s.Index != "":
		if r.call.Shell != Bash {
			r.differs(w.I)
		}
		c.array = true
		if s.List {
			keys := false
			for _, x := range s.Words {
				keys = keys || x.Set != nil && strings.HasPrefix(x.Text, "[")
			}
			c.list = r.words(s.Words)
			if keys {
				r.unread(w.I, "an array by its keys", s.Name)
				c.list = []Word{{Value: r.unknownValue(s.Name), Many: true}}
			}
			if s.Append {
				c.list = append(slices.Clone(was.words()), c.list...)
			}
		} else {
			r.value(s.Value)
			r.unread(w.I, "an element of an array", s.Name)
			c.list = []Word{{Value: r.unknownValue(s.Name), Many: true}}
		}
	default:
		c.value = r.assigned(s.Value)
		if s.Append {
			c.value = join(r.eitherValue(was.set, was.value, nil), c.value)
		}
	}
	if env != nil {
		r.out.Envs = append(r.out.Envs, Env{Up: *env, Name: s.Name, Value: c.value, If: yes})
		*env = len(r.out.Envs) - 1
		return
	}
	r.give(s.Name, c)
}

// assigned is the value of an assignment: ~ is replaced after a colon too.
func (r *runner) assigned(parts []shellline.Part) Value { return r.value(parts) }

// isFixed says that the variable may not be set again: the shell may stop there, and where it goes on it has what it had.
func (r *runner) isFixed(name string) bool {
	if !r.get(name).fixed {
		return false
	}
	r.gap(r.stands, "a read-only variable set again", false, true)
	return true
}

// give sets a variable the shell itself may look at.
func (r *runner) give(name string, c cell) {
	if r.isFixed(name) {
		return
	}
	switch name {
	case "IFS":
		s, ok := c.value.text()
		r.split = !ok || s != " \t\n"
	case "PATH", "CDPATH":
		if name == "CDPATH" {
			r.gap(0, "CDPATH", false, false)
		}
	}
	r.set(name, c)
}

func (r *runner) assign(name string, v Value) {
	c := cell{value: v, set: yes, exported: r.get(name).exported}
	if r.export {
		c.exported = yes
	}
	r.give(name, c)
}

// redirect notes the files written, and runs the commands in the targets and the lines of here-documents.
func (r *runner) redirect(all []shellline.Redirect) {
	for _, d := range all {
		if out := strings.Contains(d.Op, ">") || d.Op == "|&"; !out && (d.Stream == "" || d.Stream == "0") {
			r.reads = nil
		} else if out && r.capture != nil && (d.Stream != "2" || strings.Contains(d.Op, "&")) { // what is printed goes elsewhere, or more with it
			r.capture.mixed = true
		}
		if d.Here != nil {
			for _, p := range d.Here.Parts {
				if p.Kind != shellline.PartText {
					r.part(p)
				}
			}
			continue
		}
		if (d.Op == "&>" || d.Op == "&>>" || d.Op == "<<<") && r.call.Shell != Bash && r.call.Shell != Busybox {
			r.differs(d.Target.I)
		}
		v := r.value(d.Target.Parts)
		if in := d.Stream == "" || d.Stream == "0"; in && d.Op == "<<<" && v.by() > 0 {
			r.reads = v
		} else if in && d.Op == "<" && len(v) == 1 && v[0].X.by() > 0 {
			r.reads = v[0].X
		}
		if strings.Contains(d.Op, ">") && d.Op != ">&" {
			r.out.Writes = append(r.out.Writes, Write{Runs: len(r.out.Runs), Path: v, Dir: r.here(r.dir), Way: r.way, File: r.file, At: d.Target.I, Adds: strings.HasPrefix(d.Op, ">>")})
		}
	}
}

// function calls f with ws.
func (r *runner) function(n *shellline.Node, f *function, ws []Word) Lit {
	if slices.Contains(r.calls, f.body) || len(r.calls) > nested {
		r.gap(n.I, "a function that calls itself", false, true)
		r.mayChange(n.I, "a function that calls itself", r.setBy(n))
		return yes
	}
	args, open, skipped, round, file, locals := r.args, r.argsOpen, r.skipped, r.inRound, r.file, r.locals
	r.arguments(ws)
	var own []change
	r.locals, r.file, r.calls = &own, f.file, append(r.calls, f.body)
	depth, callAt := r.depth, r.callAt
	r.depth, r.callAt = 0, len(r.journal)
	status := r.block(func() Lit { return r.list(f.body.Body) }, func(e end) bool { return e.kind == returns })
	r.depth, r.callAt = depth, callAt
	for _, c := range slices.Backward(own) {
		if c.was != nil {
			r.set(c.name, *c.was)
		}
	}
	r.args, r.argsOpen, r.skipped, r.inRound = args, open, skipped, round
	r.locals, r.file, r.calls = locals, file, r.calls[:len(r.calls)-1]
	return status
}

// arguments makes ws the arguments.
func (r *runner) arguments(ws []Word) {
	r.changes++
	args, own := []Value{}, r.rest()
	for i, w := range ws {
		if w.Group || w.Many {
			if i+1 < len(ws) || w.Group || !w.Whole || !sameValue(w.Value, own) { // else the call's own, in the same places
				r.skipped, r.inRound = 0, r.next()
			}
			r.args, r.argsOpen = args, true
			return
		}
		args = append(args, w.Value)
	}
	r.args, r.argsOpen, r.skipped, r.inRound = args, false, 0, 0
}

// source reads another script into this one.
func (r *runner) source(n *shellline.Node, ws []Word) Lit {
	if len(ws) < 2 {
		r.gap(n.I, ".", true, true)
		return yes
	}
	if name, _ := ws[0].Value.text(); name == "source" && (r.call.Shell == Any || r.call.Shell == Dash) {
		r.differs(n.I)
	}
	if len(ws) > 2 {
		r.gap(n.I, "arguments of .", false, false)
		args, open, skipped, round := r.args, r.argsOpen, r.skipped, r.inRound
		r.arguments(ws[2:])
		if r.call.Shell == Bash {
			defer func() { r.args, r.argsOpen, r.skipped, r.inRound = args, open, skipped, round }()
		} else { // dash gives it none
			r.args, r.argsOpen, r.skipped, r.inRound = nil, true, 0, r.next()
		}
	}
	file, ok := r.path(ws[1])
	if ok && !strings.Contains(mustText(ws[1].Value), "/") {
		if r.call.Shell != Bash {
			ok = false
		} else if r.call.Read != nil { // the PATH comes first
			r.gap(n.I, ". without a slash", false, false)
		}
	}
	var script []shellline.Complete
	read := ok
	if ok && r.call.Read != nil {
		script, ok = r.call.Read(file, len(r.out.Runs))
	} else {
		ok = false
	}
	if !ok || slices.Contains(r.reading, file) || len(r.reading) > nested {
		r.gap(n.I, "a script that is not there", true, true)
		if read {
			r.out.Gaps[len(r.out.Gaps)-1].Reads = file
		}
		return yes
	}
	was := r.file
	r.out.Files, r.sources = append(r.out.Files, file), append(r.sources, mustText(ws[1].Value))
	r.file, r.reading = len(r.out.Files)-1, append(r.reading, file)
	callAt := r.callAt
	r.callAt = len(r.journal)
	status := r.block(func() Lit { return r.script(script) }, func(e end) bool { return e.kind == returns })
	r.file, r.reading, r.callAt = was, r.reading[:len(r.reading)-1], callAt
	return status
}

func mustText(v Value) string { s, _ := v.text(); return s }

// path is the path a word names, from the directory the script is in.
func (r *runner) path(w Word) (string, bool) {
	s, ok := w.Value.text()
	if !ok || w.Many || w.Group || s == "" {
		return "", false
	}
	if path.IsAbs(s) {
		return path.Clean(s), true
	}
	dir, ok := r.here(r.dir).text()
	return path.Join(dir, s), ok && path.IsAbs(dir)
}

// eval runs a text.
func (r *runner) eval(at int, text Value) Lit {
	s, ok := text.text()
	if !ok {
		r.gap(at, "eval", true, true)
		return yes
	}
	read, unread := shellline.Parse(s)
	if unread >= 0 || !r.spend(at, 1+len(s)/64) {
		r.gap(at, "eval", true, true)
		return yes
	}
	return r.script(read)
}
