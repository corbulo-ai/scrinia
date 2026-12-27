package link

import (
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/buildstep"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
)

// starting is a call of make that s follows for what it starts: the commands of the recipes are followed as those of a script are. via are the
// places the call is reached by.
type starting struct {
	s   *scripter
	via []startPlace
}

// makes follows command c, where it is a call of make, into the recipes of its targets. The answer takes for granted that the environment sets
// none of the variables that decide it, which is a gap naming them (makeRun.taken).
func (r *scripter) makes(c *buildstep.Command, via []startPlace) bool {
	read, ok := catalog.ReadCommand(r.rules, c.Words)
	if !ok || read.Runs == nil {
		return false
	}
	at := r.place(via)
	unknown := func(why model.Reason, what string) bool {
		r.gap(why, at, what)
		r.anything(via)
		return true
	}
	if c.Perhaps {
		r.maybe(c, at)
	}
	if !read.Runs.Exact {
		return unknown(model.ReasonUnexpandedMacro, "which targets make runs: a variable decides a word of the call")
	}
	dir := c.Dir
	if read.Dir != "" {
		dir = shellline.Join(dir, read.Dir)
	}
	if dir == "" || shellline.Varies(dir) {
		return unknown(model.ReasonConfiguration, "the makefile make reads: the directory it runs in is not known")
	}
	names := makeNames
	if read.Runs.File != "" {
		names = []string{read.Runs.File}
	}
	// the files as the call finds them
	found := &scripter{files: r.files, tree: r.tree, rules: r.rules, at: r.at, look: r.look, steps: slices.Clip(r.steps)}
	i := slices.IndexFunc(names, func(n string) bool { return !found.find(shellline.Join(dir, n), false).none })
	if i < 0 {
		return unknown(model.ReasonConfiguration, "what make runs: no "+names[len(names)-1]+" is found in the directory it runs in")
	}
	name := names[i]
	p := shellline.Join(dir, name)
	w := found.find(p, false)
	r.doubt(w.doubts)
	if !w.found {
		return unknown(w.gap.why, "what make runs: "+w.gap.read)
	}
	file := r.files.makes[w.source]
	if file == nil {
		return unknown(model.ReasonNotBuilt, "what make runs: "+w.source+" is not read as a makefile")
	}
	words := []string{"make", p}
	for _, w := range slices.Concat(c.Words, c.Sets) {
		words = append(words, w.Text)
	}
	key := strings.Join(words, "\x00")
	if r.in[key] {
		return unknown(model.ReasonConfiguration, "what make runs: the call leads to itself")
	}
	r.in[key] = true
	defer delete(r.in, key)
	if r.spent == nil {
		r.spent = &makeSpent{}
		defer func() { r.spent = nil }()
	}
	env := envWith(r.env, c.Sets)
	m := &makeRun{files: r.files, rules: r.rules, step: &startStep{key: dir, at: r.at, via: via, run: &startRun{file: read.Runs.File}}, file: file, name: name,
		unread: slices.Clone(file.unread), path: p, tool: makeToolOf(r.rules), spent: r.spent, starts: &starting{r, via},
		sh:     &scripter{files: r.files, tree: r.tree, built: r.built, rules: r.rules, at: r.at, paths: r.paths, in: map[string]bool{}, look: found.find, named: r.named},
		unsure: r.mayNot, decide: map[string]bool{}, may: map[string]makeMay{}, calls: map[string]*makeNode{},
		there: func(name string) bool { return !found.find(shellline.Join(dir, name), false).none },
		sure: func(name string) bool {
			w := found.find(shellline.Join(dir, name), false)
			return w.found && len(w.doubts) == 0
		}}
	for _, n := range names[:i] {
		m.first = append(m.first, shellline.Join(dir, n))
	}
	outer, given := r.env, r.given
	m.flat(m.call(makeCall{dir: dir, env: maps.Clone(env)}, read.Runs.Args, nil, nil, at))
	r.env, r.given = outer, given
	if m.spent.over {
		return unknown(model.ReasonConfiguration, "what the calls of make run: their text grows past what is read, at "+path.Base(m.spent.at.path))
	}
	m.taken("the machine it runs on", func(line *startPlace, read string) {
		if line == nil {
			line = &at
		}
		r.gap(model.ReasonConfiguration, *line, read)
	})
	if c.Perhaps {
		r.anything(via)
	}
	r.into(c, via)
	return true
}

// started are the items of line l of a recipe that is followed for what it starts.
func (r *makeRun) started(in *makeInner, l *makeLine) []makeItem {
	r.decides(l, func(text string) bool {
		return slices.EqualFunc(r.told(l.text, in.call.dir), r.told(text, in.call.dir), slices.Equal)
	})
	via := []startPlace{l.at}
	cs, all := lineCommands(l.text, in.call.dir)
	var out []makeItem
	for i := range cs {
		c := &cs[i]
		effects := buildstep.Effects(r.rules, &c.Command)
		if at := slices.IndexFunc(effects, func(e buildstep.Effect) bool { return e.Run != nil }); at >= 0 && !in.open && !l.passes &&
			effects[at].To == in.call.dir && effects[at].Run.File == r.step.run.file {
			out = append(out, r.again(in, l, &makeEffect{effects[at], append(slices.Clip(c.written.Words), c.written.Sets...)}))
			continue
		}
		if r.idle(c.Words) {
			for j := range effects {
				effects[j].May = effects[j].May || l.passes && !effects[j].Adds
				out = append(out, r.item(&effects[j], in.call.env, via, l.target))
			}
			continue
		}
		run := c.Command
		run.Perhaps = run.Perhaps || l.when
		run.Regardless = run.Regardless || l.passes
		if read, ok := catalog.ReadCommand(r.rules, run.Words); ok && read.Runs != nil { // another makefile: make hands on what its command line gave
			run.Words = slices.Clone(run.Words)
			for _, name := range slices.Sorted(maps.Keys(in.call.given)) {
				value := in.call.given[name]
				run.Words = append(run.Words, catalog.CommandWord{Text: name + "=" + value, Exact: !shellline.Varies(value)})
			}
		}
		out = append(out, makeItem{runs: &run, env: in.call.env, via: via, target: l.target, starts: true})
	}
	if !all && len(cs) == 0 {
		out = append(out, makeItem{step: anyStep(r.step, via, ""), target: l.target, lacks: "what this line runs"})
	}
	return out
}

// idle reports a command that runs nothing and, but for what the shell writes of it, makes no file of another.
func (r *makeRun) idle(words []catalog.CommandWord) bool {
	if len(words) == 0 {
		return false
	}
	if p, ok := catalog.ReadProgram(r.rules, words); ok || p.Name != "" {
		return false
	}
	c, ok := catalog.ReadCommand(r.rules, words)
	return ok && c.Runs == nil && len(c.Files) == 0
}

// told is what the commands of a line say of what they start: the words of each that is not idle.
func (r *makeRun) told(text, dir string) [][]string {
	var out [][]string
	cs, _ := lineCommands(text, dir)
	for i := range cs {
		c := &cs[i]
		var words []string
		if !r.idle(c.Words) {
			words = append(words, c.Dir)
			for _, w := range slices.Concat(c.Sets, c.Words) {
				words = append(words, w.Text)
			}
		}
		for _, w := range c.Into {
			words = append(words, w.Text)
		}
		out = append(out, words)
	}
	return out
}

// does follows item it of the calls of make r, in the order they run, reached within them by the places via. made is what the items before it
// wrote.
func (x *starting) does(r *makeRun, it *makeItem, via []startPlace, made *makeMade) {
	via = slices.Concat(x.via, via, it.via)
	stood := x.s.mark()
	switch {
	case it.starts:
		x.s.env = it.env
		x.s.command(it.runs, via)
	case it.runs != nil: // for what it prints
		r.sh.steps, r.sh.ways, r.sh.env = slices.Clone(x.s.steps), nil, it.env
		r.sh.look, r.sh.mayNot = x.s.look, x.s.mayNot
		before := r.sh.mark()
		r.sh.build(it.runs, via)
		x.s.steps = append(x.s.steps, r.sh.since(before)...)
	case it.look != nil && !it.ends:
		it.look.found = made.holds(it.look.path, it.target, r.jobs && !it.look.makefile) || it.look.makefile && made.any
	case it.look != nil:
		if it.look.found {
			what := "whether the lines of this target run: a line before may have made its file"
			if it.look.makefile {
				what = "which makefile make reads: a line it runs before may write one"
			}
			x.s.gap(model.ReasonConfiguration, x.s.place(via), what)
			x.s.anything(via)
		}
	default:
		s := it.step
		s.via = append(via, s.via...)
		if it.lacks != "" {
			x.s.gap(model.ReasonConfiguration, x.s.place(s.via), it.lacks)
		}
		x.s.steps = append(x.s.steps, s)
	}
	for _, s := range x.s.since(stood) {
		made.add(&makeItem{step: s, target: it.target})
	}
}
