package link

import (
	"cmp"
	"context"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/buildstep"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// checkoutRoot is where the checkout stands for a command that runs in it: no file says where it is, so a path that is not
// below it is outside.
const checkoutRoot = "/checkout"

// within is the directory the command runs in, started in directory dir.
func (c *startCommand) within(dir string) string {
	switch c.dir {
	case "":
		return dir
	case unsaid:
		return ""
	}
	return shellline.Join(dir, c.dir)
}

// wordsOf are the words of command c as a rule reads them.
func wordsOf(c startCommand) []catalog.CommandWord {
	out := make([]catalog.CommandWord, len(c.words))
	for i, w := range c.words {
		out[i] = catalog.CommandWord{Text: w.text, Exact: w.exact}
	}
	return out
}

// interprets reports words that run a tool that runs something else.
func (x *starter) interprets(words []catalog.CommandWord) bool {
	p, ok := catalog.ReadProgram(x.rules, words)
	_, shell := shellCallOf(words)
	_, chain := catalog.ReadChain(x.rules, words)
	call, container := catalog.ReadContainer(x.rules, words)
	return ok || shell || chain || container && call.Tells() || p.Name != ""
}

// whole are the words the program of scope sc is started with, c being its entrypoint, or its command where it has none: an
// entrypoint takes the words of the command stated in the same scope or one nearer than it, for an entrypoint takes the
// place of the command an image had (docs.docker.com/reference/dockerfile, "Understand how CMD and ENTRYPOINT interact").
func (x *starter) whole(f *follower, si int, sc *startScope, c startCommand) []catalog.CommandWord {
	words := wordsOf(c)
	scopes := []*startScope{f.stages[si]}
	if sc != f.stages[si] {
		scopes = []*startScope{sc, f.stages[si]}
	}
	for b, ok := f.base(si); ok; b, ok = f.base(b) {
		scopes = append(scopes, f.stages[b])
	}
	if slices.ContainsFunc(scopes, func(s *startScope) bool {
		return s.kind == model.DataScopeStage && s.entry.stated && s.entry.at == c.at && !c.list
	}) {
		return words // a shell runs the entrypoint's line, and is given no words
	}
	for _, s := range scopes {
		if s.command.stated && (s.entry.stated && s.entry.at == c.at || s.command.at != c.at) {
			switch add := s.command; {
			case len(add.words) == 0, !add.list && s.kind == model.DataScopeStage: // a shell's line is given as sh -c
				return append(words, catalog.CommandWord{Text: unsaid})
			default:
				return append(words, wordsOf(add)...)
			}
		}
		if s.entry.stated || s.command.stated {
			break // the entrypoint: what stands below it is not given; or the command itself
		}
	}
	return words
}

// interpreted is what the program of scope sc starts in the image of stage si, whose words run a tool that runs something
// else.
func (x *starter) interpreted(ctx context.Context, f *follower, si int, sc *startScope, c startCommand, words []catalog.CommandWord) ([]startFound, []startGap, error) {
	own := sc != f.stages[si]
	dir := f.runsIn(si, sc)
	set, _, _ := inherited(f, si, func(s *startScope) (*startWord, bool) { return s.searched, s.searched != nil })
	env := f.environment(si, f.stages[si].env)
	r := &scripter{files: x.files, tree: x.tree, built: true, rules: x.rules, at: c.at, in: map[string]bool{}, kept: map[string]string{}}
	if own {
		if sc.searched != nil {
			set = sc.searched
		}
		for _, im := range sc.imports { // what the service sets itself counts over them
			p := path.Join(sc.dir(), im.name)
			if im.name == "" || path.IsAbs(im.name) || x.files.sets[p] == nil {
				r.unheld = append(r.unheld, im)
				continue
			}
			for name, value := range x.files.sets[p] {
				env[name] = value
				delete(r.kept, name)
				if shellline.Varies(value) {
					r.kept[name] = p
				}
			}
		}
		for name, value := range sc.env {
			env[name] = value
			delete(r.kept, name)
		}
	}
	for _, w := range c.sets {
		name, value, _ := strings.Cut(w, "=")
		env[name] = value
	}
	r.env, r.paths = env, searchPath(set)
	r.named = func(name string) *startPlace { return f.puts(si, name, -1) }
	r.hides = func(p string) bool {
		_, mounted, doubts := sc.mounts.brings(p, sc.dir(), x.tree)
		return mounted || len(doubts) > 0
	}
	r.look = func(p string, program bool) startWay {
		w, mounted, doubts := sc.mounts.brings(p, sc.dir(), x.tree)
		if !mounted {
			w = f.follow(si, p, -1, program)
		}
		w.doubts = append(w.doubts, doubts...)
		return w
	}
	r.command(&buildstep.Command{Words: words, Dir: c.within(dir)}, nil)
	x.of, x.changed, x.loaded = r.chains, r.set.changed, r.set.loaded
	if r.apart {
		x.files.inImages(model.UnfollowedContainer, c.at)
	}
	return x.started(ctx, r, r.loads, r.gaps)
}

// process is what a process type of a Procfile starts: it runs in the directory of its file, as the checkout holds it.
func (x *starter) process(ctx context.Context, sc *startScope) ([]startFound, []startGap, error) {
	c := sc.command
	if len(c.words) == 0 {
		x.files.notNamed(sc.at)
		return nil, []startGap{{model.ReasonUnexpandedMacro, sc.at, "the program: a shell or a variable decides it"}}, nil
	}
	env := map[string]string{}
	for _, w := range c.sets {
		name, value, _ := strings.Cut(w, "=")
		env[name] = value
	}
	r := x.inCheckout(ctx, c.at)
	r.env = env
	r.command(&buildstep.Command{Words: wordsOf(c), Dir: c.within(path.Join(checkoutRoot, path.Dir(sc.path)))}, nil)
	x.of, x.starts, x.changed, x.loaded = r.chains, r.containers, r.set.changed, r.set.loaded
	r.gap(model.ReasonConfiguration, c.at, "what the platform that runs this does to the files, and sets, before it starts the program: no file states it")
	return x.started(ctx, r, r.loads, r.gaps)
}

// inCheckout follows commands stated at the line at that run over the files as the checkout holds them.
func (x *starter) inCheckout(ctx context.Context, at startPlace) *scripter {
	r := &scripter{files: x.files, tree: x.tree, rules: x.rules, at: at, in: map[string]bool{}, host: x, contained: x.containing(ctx)}
	r.look = func(p string, _ bool) startWay {
		rel, in := below(p, checkoutRoot)
		if !in {
			return startWay{none: true, gap: startGap{model.ReasonOutsideCode, r.at, p + ": it is outside the checkout"}}
		}
		if rel == "" {
			rel = "."
		}
		if x.tree.holds(rel) {
			return startWay{found: true, file: x.tree.files[rel], source: rel}
		}
		return startWay{none: true, gap: startGap{model.ReasonGeneratedCodeAbsent, r.at, "what makes " + rel + ": the checkout does not hold it"}}
	}
	return r
}

// started are the functions of the loads r's commands made, and the gaps of that beside gaps.
func (x *starter) started(ctx context.Context, r *scripter, loads []startLoad, gaps []startGap) ([]startFound, []startGap, error) {
	if r.failed != nil {
		return nil, nil, r.failed
	}
	var out []startFound
	gaps = slices.Clone(gaps)
	for _, l := range loads {
		if l.contained != nil {
			for _, fn := range l.contained.found {
				fn.places = slices.Concat([]startPlace{r.at}, l.via, fn.places)
				out = append(out, fn)
			}
			gaps = append(gaps, l.contained.gaps...)
			continue
		}
		places := slices.Concat([]startPlace{r.at}, l.via, l.way.places)
		last := places[len(places)-1]
		if l.tests != nil {
			more, err := x.unheldTests(l.tests, last)
			if err != nil {
				return nil, nil, err
			}
			out, gaps = append(out, startFound{tests: l.tests, places: places}), append(gaps, more...)
			continue
		}
		var found []startFound
		var err error
		switch {
		case l.contract != nil:
			var more []startGap
			found, more, err = x.contractStarts(ctx, l.way.source, l.contract, places[len(l.via)])
			gaps = append(gaps, more...)
		case l.program:
			found, err = x.functions(ctx, l.way.source)
			if len(found) > 1 {
				gaps = append(gaps, startGap{model.ReasonHostDependent, last, "which of them the program starts: " + l.way.source + " declares several, and the system it is built for decides"})
			}
		default:
			found, err = x.body(ctx, l.way.source)
			if l.loaded {
				found = slices.DeleteFunc(slices.Clone(found), func(f startFound) bool { return f.main })
			}
		}
		if err != nil {
			return nil, nil, err
		}
		if len(found) == 0 && l.contract == nil {
			gaps = append(gaps, startGap{model.ReasonNotBuilt, last, "the function " + l.way.source + " starts: the index holds no entry point there"})
		}
		for _, fn := range found {
			out = append(out, startFound{unit: fn.unit, callable: fn.callable, places: places, build: l.way.build})
		}
	}
	return distinct(out), distinctGaps(gaps), nil
}

func distinctGaps(gs []startGap) []startGap {
	seen := map[startGap]bool{}
	return slices.DeleteFunc(gs, func(g startGap) bool {
		is := seen[g]
		seen[g] = true
		return is
	})
}

// body are the functions that run when the file at path p of the checkout is run as it is: its own body, and those that run
// only where it is the program.
func (x *starter) body(ctx context.Context, p string) ([]startFound, error) {
	if fs, ok := x.bodies[p]; ok {
		return fs, nil
	}
	var out []startFound
	err := x.fragments(ctx, p, func(unit uint32, f *model.FileFragment) {
		for i, role := range f.Callables.Role {
			d := f.Callables.Decl[i]
			body := f.Decls.Kind[d] == model.DeclCallable && model.CallableKind(f.Decls.Sub[d]) == model.CallablePackageInit
			if role == model.RoleMain || body {
				out = append(out, startFound{unit: unit, callable: f.Decls.Key[d], main: !body})
			}
		}
	})
	if err != nil {
		return nil, err
	}
	x.bodies[p] = distinct(out)
	return x.bodies[p], nil
}

// fragments gives do the facts of the file at path p of the checkout, for each unit that holds it, unless it is a copy of another's: a script stands among
// the tests or tools as often as not.
func (x *starter) fragments(ctx context.Context, p string, do func(unit uint32, f *model.FileFragment)) error {
	rows, err := x.g.File(p)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.Unit == model.NoIndex || r.Class == model.CodeClassVendored {
			continue
		}
		x.read++
		f, err := x.g.Fragment(ctx, store.FileRow{Path: r.Path, Unit: r.Unit, Part: r.Part, Key: r.Key})
		if err != nil {
			return err
		}
		do(r.Unit, f)
	}
	return nil
}

// commands adds to r the commands of package scripts and make targets, with the programs of the generation that run each, the build of the image
// one runs in among them. Each is followed by itself, over the files as the checkout holds them: what is not known of one that a
// program runs was told when that was followed, with what the program gives it, and is not told again.
func (x *starter) commands(ctx context.Context, r *model.StartRecord, in *model.Interner) error {
	for _, f := range x.follows {
		for si := range f.stages {
			f.steps(si) // what the builds run
		}
	}
	ran := maps.Clone(x.files.ran) // building an image for a script below adds those that runs
	for at, by := range x.files.builds {
		for _, b := range by {
			ran[at] = ranBy(ran[at], b)
		}
	}
	may := map[uint32]bool{} // the rows of commands that their own line may not run: a condition within it decides
	// one has do follow what stands at the place at, which gets the rows do adds.
	one := func(at startPlace, do func() error) error {
		by := ran[at]
		tags, row := len(x.tags), uint32(len(r.Commands.Path))
		x.files.again = len(by) > 0
		err := do()
		if x.files.again {
			x.files.again, x.tags = false, x.tags[:tags]
		}
		for ; row < uint32(len(r.Commands.Path)); row++ {
			addRuns(r, in, row, by, may[row])
		}
		return err
	}
	add := func(s *scripter, line, text string, dir string, perhaps bool) error {
		cs, all := lineCommands(line, dir)
		written, _ := lineCommands(text, dir)
		if line != text { // a makefile's: its $(NAME) is a variable of make, and no command
			written = slices.DeleteFunc(written, func(c lineCommand) bool { return c.written.Within })
		}
		outer := 0 // the commands of the line itself
		for _, c := range cs {
			if line == text || !c.written.Within {
				outer++
			}
		}
		next := 0
		for i := range cs {
			s.forget(s.at)
			s.begin(s.at)
			own, row := cs[i].Perhaps, uint32(len(r.Commands.Path))
			cs[i].Perhaps = own || perhaps
			s.command(&cs[i].Command, nil)
			if len(s.loads)+len(s.gaps)+len(s.containers)+len(s.chains) > 0 && slices.ContainsFunc(cs[i].Words, func(w catalog.CommandWord) bool { return strings.Contains(w.Text, unsaid) }) {
				for _, at := range s.own {
					s.gap(model.ReasonConfiguration, at, "a variable of this target alone: this line sets it in a way that is not read")
				}
			}
			as, said := text, []catalog.CommandWord(nil)
			if line == text || !cs[i].written.Within {
				if len(written) == outer && len(written[next].written.Words) > 0 { // else a variable holds several commands
					ws := written[next].written.Words
					as, said = text[ws[0].I:ws[len(ws)-1].J], commandWords(ws)
				}
				next++
			}
			if err := x.addCommand(ctx, r, in, s, "", model.NoIndex, as, said); err != nil {
				return err
			}
			for ; own && row < uint32(len(r.Commands.Path)); row++ {
				may[row] = true
			}
		}
		if !all && len(cs) == 0 {
			s.begin(s.at)
			s.unread(nil)
			return x.addCommand(ctx, r, in, s, "", model.NoIndex, text, nil)
		}
		return nil
	}
	for _, p := range slices.Sorted(maps.Keys(x.files.manifests)) {
		scripts := x.files.manifests[p].scripts
		names := slices.SortedFunc(maps.Keys(scripts), func(a, b string) int { // several may stand on one line
			return cmp.Or(cmp.Compare(scripts[a].at.line, scripts[b].at.line), cmp.Compare(a, b))
		})
		for _, name := range names {
			sc := scripts[name]
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := one(sc.at, func() error {
				s, home := x.inCheckout(ctx, sc.at), path.Join(checkoutRoot, path.Dir(p))
				s.names = s.packaged(home)
				return add(s, sc.text, sc.text, home, false)
			}); err != nil {
				return err
			}
		}
	}
	for _, p := range slices.Sorted(maps.Keys(x.files.makes)) {
		if err := x.targets(ctx, p, ran, one, add); err != nil {
			return err
		}
	}
	return nil
}

// addRuns adds to r that the programs by run the line of the command at row; may: the line may not run the command.
func addRuns(r *model.StartRecord, in *model.Interner, row uint32, by []startRunner, may bool) {
	t, at := &r.RunBy, &r.RunPlaces
	for _, b := range by {
		run, perhaps := uint32(len(t.Command)), uint8(0)
		if b.perhaps || may {
			perhaps = 1
		}
		t.Command, t.Path, t.Scope, t.Perhaps = append(t.Command, row), append(t.Path, in.Intern(b.path)), append(t.Scope, b.row), append(t.Perhaps, perhaps)
		for _, pl := range b.via {
			at.Run, at.Path, at.Line = append(at.Run, run), append(at.Path, in.Intern(pl.path)), append(at.Line, pl.line)
		}
	}
}

// targets gives add the commands of the recipes of the makefile at path p, those of a line within one, each over the files as what its target
// needs leaves them. ran are the lines a program runs.
func (x *starter) targets(ctx context.Context, p string, ran map[startPlace][]startRunner, one func(at startPlace, do func() error) error, add func(s *scripter, line, text, dir string, perhaps bool) error) error {
	file := x.files.makes[p]
	if len(file.includes) > 0 { // the files it includes are read for a call of make only: here they may set or add anything
		f := *file
		f.unread = slices.Clip(f.unread)
		for _, d := range f.includes {
			f.unread = append(f.unread, d.at)
		}
		file = &f
	}
	read := func(dir string) (*maker, *makeRules) {
		m := newMaker(file, makeCall{dir: dir, open: true})
		m.tool = makeToolOf(x.rules)
		m.there = func(name string) bool {
			return dir != "" && !x.inCheckout(ctx, startPlace{}).look(shellline.Join(dir, name), false).none
		}
		rs := m.rules()
		return m, rs
	}
	m, rs := read(path.Join(checkoutRoot, path.Dir(p)))
	if !slices.Contains(makeNames, path.Base(p)) || !m.plain(rs) { // of a file another includes, or whose lines share a shell, the directory a line runs in is not known
		m, rs = read("")
	}
	dir := m.call.dir
	first := x.inCheckout(ctx, startPlace{path: p, line: 1}) // what make runs while it reads the file
	for _, cmd := range append(m.reads(), rs.runs...) {
		first.line(cmd, dir, true, nil)
		x.files.besides(x.rules, cmd, dir, startPlace{path: p}, startPlace{path: p})
	}
	if m.changes || len(m.file.unread) > 0 {
		first.anything(nil)
	}
	first.forget(first.at)
	for _, t := range rs.in {
		if err := ctx.Err(); err != nil {
			return err
		}
		x.files.again = !slices.ContainsFunc(t.recipe, func(l makeLine) bool { return len(ran[l.at]) == 0 }) // what it needs, then, the program ran too
		s := x.inCheckout(ctx, t.at)
		s.steps = slices.Clip(first.steps)
		m.changes = false // what this target's lines do
		m.unfollowed = nil
		of := m
		if len(t.names) == 1 {
			of = m.scoped(rs, t.names[0], m)
		} else { // each has its own: none is read where one has
			for _, name := range t.names {
				for _, v := range rs.own(name) {
					of, m.unfollowed = newMaker(&makeFile{unread: file.unread}, m.call), append(m.unfollowed, v.at)
				}
			}
		}
		s.own = m.unfollowed
		var before []makeLine // what the targets it needs do first
		all := true
		if len(t.needs) > 0 {
			before, all = m.linesOf(rs, of, t.needs)
		}
		if len(before) > scriptRuns {
			before, all = nil, false
		}
		for _, l := range before {
			s.begin(l.at)
			for _, cmd := range l.runs {
				s.line(cmd, dir, true, nil)
			}
			s.line(l.text, dir, l.passes || l.held, nil)
		}
		x.files.again = false
		if !all {
			s.begin(t.at)
			s.anything(nil)
		}
		texts := make([]makeText, len(t.recipe)) // make replaces the variables of every line before the first runs
		for i, l := range t.recipe {
			texts[i] = of.expandAt(l.text, len(of.file.variables), l.at)
			for _, cmd := range texts[i].runs {
				s.begin(l.at)
				x.files.again = len(ran[l.at]) > 0
				s.line(cmd, dir, true, nil)
				if !x.files.again { // else it is told of what ran it
					x.files.besides(x.rules, cmd, dir, l.at, l.at)
				}
				x.files.again = false
			}
		}
		if of.changes {
			s.begin(t.at)
			s.anything(nil)
		}
		for i, l := range t.recipe {
			s.forget(t.at)
			s.begin(l.at)
			text := strings.TrimLeft(l.text, "@-+ \t")
			for _, read := range of.linesIn(texts[i]) {
				line := strings.TrimLeft(read.text, "@-+ \t")
				if line == "" {
					continue
				}
				if err := one(l.at, func() error { return add(s, line, text, dir, l.when) }); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// addCommand adds to r the command s has followed, of the step at row scope of the file of (model.NoIndex for none), written as
// text at the place s stands at; own are its words as
// written, nil where the text holds more than it. One that made none runs nothing of the repository, and has no row.
func (x *starter) addCommand(ctx context.Context, r *model.StartRecord, in *model.Interner, s *scripter, of string, scope uint32, text string, own []catalog.CommandWord) error {
	if len(s.loads)+len(s.gaps)+len(s.chains)+len(s.containers)+len(s.set.changed)+len(s.set.loaded) == 0 {
		return nil
	}
	found, gaps, err := x.started(ctx, s, s.loads, s.gaps)
	if err != nil {
		return err
	}
	network, settings, sends := model.NoStr, model.NoStr, model.SendsUnknown
	known := func(n *catalog.NetworkCall) model.CommandSends {
		switch {
		case !n.Known:
			return model.SendsUnknown
		case n.Sends:
			return model.SendsAll
		}
		return model.SendsNot
	}
	for i, n := range s.nets {
		if k := known(n); i == 0 {
			sends = k
		} else if k != sends {
			sends = model.SendsUnknown
		}
	}
	if len(s.nets) > 1 {
		gaps = append(gaps, startGap{model.ReasonConfiguration, s.at, "the network: the commands it runs name several, or none"})
	}
	if len(s.nets) == 1 {
		n := s.nets[0]
		name := n.Name
		if w := x.networkOf(own); w != "" { // before a makefile's variables take their values
			name = w
		}
		switch {
		case name == "":
			settings = in.Intern(strings.Join(n.Settings, ","))
		case strings.Contains(name, unsaid):
			gaps = append(gaps, startGap{model.ReasonUnexpandedMacro, s.at, "the network: a variable decides it"})
		default:
			network = in.Intern(withheld.Text(name))
		}
	}
	c := &r.Commands
	row := uint32(len(c.Path))
	c.Path, c.Line, c.Text = append(c.Path, in.Intern(s.at.path)), append(c.Line, s.at.line), append(c.Text, in.Intern(text))
	c.Network, c.Settings, c.Sends = append(c.Network, network), append(c.Settings, settings), append(c.Sends, sends)
	file := model.NoStr
	if scope != model.NoIndex {
		file = in.Intern(of)
	}
	c.Scope, c.In = append(c.Scope, scope), append(c.In, file)
	addStarts(r, in, model.NoStr, row, found, gaps)
	x.addChains(r, in, model.NoStr, row, s.chains)
	addContainers(r, in, model.NoStr, row, s.containers)
	x.set = append(x.set, settingRows{model.NoStr, row, s.set.changed, s.set.loaded})
	return nil
}

// networkOf is the network the words of a command name, "" for none.
func (x *starter) networkOf(words []catalog.CommandWord) string {
	for len(words) > 0 {
		p, ok := catalog.ReadProgram(x.rules, words)
		switch {
		case !ok:
			return ""
		case p.Network != nil:
			return p.Network.Name
		case p.Scripts != nil && len(p.Scripts.Runs) == 1 && p.Scripts.Installed: // a tool run by its name
			words = append([]catalog.CommandWord{{Text: p.Scripts.Runs[0].Name, Exact: true}}, p.Args...)
		default:
			words = p.Rest
		}
	}
	return ""
}
