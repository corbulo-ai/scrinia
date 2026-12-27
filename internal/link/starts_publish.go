package link

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/buildstep"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// startSent is a command that publishes something, or logs in where another then does, as a step runs it.
type startSent struct {
	call catalog.PublishCall
	sets []catalog.CommandWord // the variables its line sets for it
	dir  string
	at   startPlace
	// manifest is the file of the package it publishes and settings the nearest file of settings, as the commands before left them; up says
	// that the latter stands above the directory it runs in
	manifest, settings startWay
	up                 bool
	perhaps            bool // the line has a shell decide whether it runs
	// inner is a command of a script the step's runs, with the variables env it has there; scripts are the shell scripts it was led through
	inner   bool
	env     map[string]string
	scripts []*startShell
}

// sending is the call of a command with a rule that c is, with the files that say where it goes.
func (r *scripter) sending(c *buildstep.Command, via []startPlace) {
	words, dir, at := c.Words, c.Dir, r.place(via)
	if r.sends == nil {
		return
	}
	var plain []catalog.CommandWord
	for _, w := range words {
		in, known := shellline.ArrayWords(r.text, w.Text)
		if !known || w.Exact || len(via) > 0 {
			plain = append(plain, w)
			continue
		}
		for _, e := range in {
			plain = append(plain, catalog.CommandWord{Text: e, Exact: !shellline.Varies(e)})
		}
	}
	call, is := catalog.ReadPublish(r.sends.Commands, plain)
	if !is {
		return
	}
	s := startSent{call: call, sets: c.Sets, dir: dir, perhaps: c.Perhaps, inner: len(via) > 0, env: r.env, scripts: r.read, at: at, manifest: startWay{none: true}, settings: startWay{none: true}}
	if call.Rule.Manifest != "" {
		from := dir
		if call.Rule.Package && len(call.Operands) == 1 && call.Operands[0].Exact {
			from = shellline.Join(dir, call.Operands[0].Text)
		}
		if s.manifest = r.find(shellline.Join(from, call.Rule.Manifest), false); from == "" {
			s.manifest = startWay{}
		}
		for home := range upwards(dir) {
			for _, name := range call.Rule.Files {
				if s.settings = r.find(path.Join(home, name), false); !s.settings.none {
					s.up = home != dir
					break
				}
			}
			if !s.settings.none {
				break
			}
		}
	}
	r.sent = append(r.sent, s)
}

// startLogin is what a step left for the commands after it that publish: with what they identify themselves at host, "" for one not known.
type startLogin struct {
	of      *catalog.PublishRule // the command's rule, nil for an action
	host    string
	server  string // as it is written, where the host is not known
	with    []startCredential
	gaps    []startGap
	when    []startCondition // it was done only where these hold
	perhaps bool             // a shell decides whether it was
	other   bool             // it stands for what may have logged in where none of the logins known did
	// setting is, of an action writing npm's file of settings, the setting it states, value and at the registry, and token the variables of a token
	setting, value string
	at             startPlace
	token          []string
}

// startCredential is a credential: name as secretName takes it, "" for a text or a right. Of kind CredentialInvalid it is the secret name of a called
// workflow, which the job calling it does not hand on: it is empty.
type startCredential struct {
	kind model.CredentialKind
	name string
	at   startPlace
}

// startCondition is the condition of a step, or a job, with what its names give there.
type startCondition struct {
	word startWord
	env  map[string]string
	in   *startUse
	call *startCall
}

// some reports that the login gives something to identify itself with, or may.
func (l *startLogin) some() bool {
	return len(l.gaps) > 0 || slices.ContainsFunc(l.with, func(w startCredential) bool { return w.kind != model.CredentialInvalid })
}

// startPublish is something a step sends out of the repository.
type startPublish struct {
	what        model.PublishedAs
	command     uint32
	at, stated  startPlace
	place       string
	with        []startLogin // each with what it may identify itself with
	places      []startGap   // what is not known of the place
	credentials []startGap   // and of the credentials
	when        []startCondition
}

// variable is variable name as step st has it, with the words sets of a command over it. said is false for one whose value is not known.
func (j *jobRun) variable(st *startPart, name string, sets []catalog.CommandWord, at startPlace) (v startSet, has bool) {
	for _, w := range slices.Backward(sets) {
		if n, value, _ := strings.Cut(w.Text, "="); n == name {
			return startSet{name, value, true, at}, true
		}
	}
	if j.script != nil {
		if value, set, theirs := j.script.gives(name, j.s.env); theirs {
			return startSet{name, value, value != unsaid, at}, set
		}
	}
	of := func(p *startPart) bool {
		i := slices.IndexFunc(p.env, func(s startSet) bool { return s.name == name })
		if i >= 0 {
			v = p.env[i]
		}
		return i >= 0
	}
	if st != j.j.job && of(st) {
		return v, true
	}
	for u := j.in; u != nil; u = u.up {
		if of(u.by) {
			return v, true
		}
	}
	if value, set := j.set[name]; set {
		return startSet{name, value, value != unsaid, at}, true
	}
	return v, of(j.j.job) || of(j.j.file)
}

// gives is what a script sets variable name to before command s of it runs; theirs is false where it leaves it as outer has it.
func (s *startSent) gives(name string, outer map[string]string) (value string, set, theirs bool) {
	value, set = s.env[name]
	was, had := outer[name]
	if value != was || set != had {
		return value, set, true
	}
	// both may hold a value that is not known, and not the same one
	if value == unsaid && slices.ContainsFunc(s.scripts, func(of *startShell) bool { return shellline.Mentions(of.text.String(), name) }) {
		return unsaid, true, true
	}
	return value, set, false
}

// longestText is the length up to which what the files give is put into a text: Linux hands a program no longer word
// (MAX_ARG_STRLEN, include/uapi/linux/binfmts.h: 32 pages, of 4 KiB each), so none that is longer names a place.
const longestText = 128 << 10

// startText is a text the files give, stated at a place; shell says that a shell reads it.
type startText struct {
	text  string
	at    startPlace
	shell bool
}

// startTexts are what is known of the texts one question led to, each found once however many name it; nil is one being found.
type startTexts[T any] map[startText]*T

// once is what find finds of text t. ok is false for one that is being found: it names itself.
func (x startTexts[T]) once(t startText, find func() T) (v T, ok bool) {
	if known, is := x[t]; is {
		if known == nil {
			return v, false
		}
		return *known, true
	}
	x[t] = nil
	v = find()
	x[t] = &v
	return v, true
}

// settledText is a text with what the files give put in, and what is open of it, each once. long says that it would be longer than longestText:
// the text is then as the files state it.
type settledText struct {
	text string
	open []string
	long bool
}

func (t *settledText) lacks(what ...string) {
	for _, w := range what {
		if !slices.Contains(t.open, w) {
			t.open = append(t.open, w)
		}
	}
}

// settled is text with what the files give for its variables, where a shell reads it (shell), and its expressions put in; open are the
// others, but for those that only say which repository it is. One that names itself stays as it is written, and is open; so do all
// of a text that would be longer than longestText.
func (j *jobRun) settled(st *startPart, text string, sets []catalog.CommandWord, at startPlace, shell bool) (out string, open []string) {
	t := j.settle(startTexts[settledText]{}, st, startText{text, at, shell}, sets)
	return t.text, t.open
}

func (j *jobRun) settle(texts startTexts[settledText], st *startPart, of startText, sets []catalog.CommandWord) (out settledText) {
	var b strings.Builder
	text, at, shell := of.text, of.at, of.shell
	// follow writes text t the files give in place of written.
	follow := func(t startText, written string) {
		value, ok := texts.once(t, func() settledText { return j.settle(texts, st, t, nil) })
		switch {
		case !ok:
			b.WriteString(written)
			out.lacks(written)
		case value.long || b.Len()+len(value.text) > longestText:
			out.long = true
			out.lacks(written + ", whose text is longer than a command can be given")
		default:
			b.WriteString(value.text)
			out.lacks(value.open...)
		}
	}
	// put writes the value of variable name, or what stands for it.
	put := func(name, written string) {
		v, has := j.variable(st, name, sets, at)
		if j.script != nil && written == unsaid || !has || !v.said || shell && shellline.Mentions(j.text, name) {
			b.WriteString(written)
			out.lacks(written)
			return
		}
		follow(startText{text: v.text, at: v.at}, written)
	}
	plain := func(part string) {
		for shell {
			name, from, to, some := shellline.NextVariable(part)
			if !some {
				if shellline.Varies(part) {
					out.lacks("what the shell puts into " + part)
				}
				break
			}
			b.WriteString(part[:from])
			put(name, part[from:to])
			part = part[to:]
		}
		b.WriteString(part)
	}
	for {
		e, _, closed := shellline.NextExpression(text)
		if !closed {
			plain(text)
			if out.text = b.String(); out.long {
				out.text = of.text
			}
			return out
		}
		plain(text[:e.From])
		written := text[e.From:e.To]
		text = text[e.To:]
		names, _ := shellline.ExpressionNames(e.Text)
		one := len(names) == 1 && names[0].From == 0 && names[0].To == len(e.Text)
		input, handed := strings.CutPrefix(e.Text, j.x.runner.Inputs)
		switch {
		case one && names[0].Context == "env" && names[0].Name != "":
			put(names[0].Name, written)
		case one && handed:
			value, is := j.given(input)
			if !is {
				b.WriteString(written)
				out.lacks(written)
				continue
			}
			follow(startText{text: value, at: at}, written)
		default:
			if catalog.OfMatrix(e.Text) {
				if value, known := j.varied(e.Text); known {
					b.WriteString(value)
					continue
				}
			}
			b.WriteString(written)
			if !slices.Contains(j.x.runner.Settled, e.Text) {
				out.lacks(written)
			}
		}
	}
}

// credentialsOf are what the text, at the line at, identifies a command or an action with, and what is not known of it.
func (j *jobRun) credentialsOf(st *startPart, text string, sets []catalog.CommandWord, at startPlace, shell bool) (with []startCredential, gaps []startGap) {
	t := j.credentials(startTexts[textCredentials]{}, st, startText{text, at, shell}, sets)
	return t.with, t.gaps
}

// textCredentials are the credentials a text holds, and what is not known of them, each once.
type textCredentials struct {
	with []startCredential
	gaps []startGap
}

func (t *textCredentials) add(with []startCredential, gaps []startGap) {
	for _, w := range with {
		if !slices.Contains(t.with, w) {
			t.with = append(t.with, w)
		}
	}
	for _, g := range gaps {
		if !slices.Contains(t.gaps, g) {
			t.gaps = append(t.gaps, g)
		}
	}
}

func (j *jobRun) credentials(texts startTexts[textCredentials], st *startPart, of startText, sets []catalog.CommandWord) (out textCredentials) {
	text, at, shell := of.text, of.at, of.shell
	said := false // the part of the text being read says something of a credential
	holds := func(kind model.CredentialKind, name string) {
		said = true
		out.add([]startCredential{{kind, name, at}}, nil)
	}
	unknown := func(what string) {
		said = true
		out.add(nil, []startGap{{model.ReasonConfiguration, at, "the credential: " + what}})
	}
	variable := func(name, written string) {
		v, has := j.variable(st, name, sets, at)
		switch {
		case shell && shellline.Mentions(j.text, name) && !slices.ContainsFunc(sets, func(w catalog.CommandWord) bool { n, _, _ := strings.Cut(w.Text, "="); return n == name }):
			unknown("the lines may set " + written)
		case !has, !v.said, j.script != nil && "$"+name == unsaid:
			unknown("what " + written + " holds")
		default:
			t := startText{v.text, v.at, v.at == at && (len(sets) > 0 || j.script != nil)}
			more, ok := texts.once(t, func() textCredentials { return j.credentials(texts, st, t, nil) })
			if !ok { // it names itself
				unknown("what " + written + " holds")
				return
			}
			said = said || len(more.with)+len(more.gaps) > 0
			out.add(more.with, more.gaps)
		}
	}
	held, _ := j.secretsOf(st)
	varies := false
	plain := func(part string) {
		for shell {
			name, _, to, some := shellline.NextVariable(part)
			if !some {
				if shellline.Varies(part) {
					varies = true
					unknown("what the shell puts there")
				}
				return
			}
			varies = true
			variable(name, "$"+name)
			part = part[to:]
		}
	}
	for rest := text; ; {
		e, _, closed := shellline.NextExpression(rest)
		if !closed {
			plain(rest)
			break
		}
		plain(rest[:e.From])
		varies = true
		names, _ := shellline.ExpressionNames(e.Text)
		said = false
		others := map[string][]string{}
		for _, n := range names {
			if n.Context == "env" && n.Name != "" && !n.Asked {
				variable(n.Name, "env."+n.Name)
			} else if n.Context == "env" {
				others = held
			}
		}
		for _, n := range j.secretsIn(rest[e.From:e.To], others) {
			switch n {
			case openSecret:
				unknown("the output of an earlier step or job")
			case runToken:
				holds(model.CredentialToken, n)
			default:
				holds(model.CredentialSecret, n)
			}
		}
		for _, n := range names {
			if j.call == nil || n.Context != "secrets" || n.Name == "" || n.Asked {
				continue
			}
			if _, handed := j.call.secret(n.Name); !handed {
				holds(model.CredentialInvalid, secretObject+n.Name)
			}
		}
		if !said {
			unknown("what " + noTexts(rest[e.From:e.To]) + " gives")
		}
		rest = rest[e.To:]
	}
	if !varies && strings.TrimSpace(text) != "" {
		holds(model.CredentialText, "")
	}
	return out
}

// conditions are those step st runs under: its own, and those of the steps using the actions it is a part of.
func (j *jobRun) conditions(st *startPart) []startCondition {
	var out []startCondition
	if w, is := st.said[model.KeyRunCondition]; is && st != j.j.job {
		out = append(out, startCondition{w, j.environment(st), j.in, j.call})
	}
	for u := j.in; u != nil; u = u.up {
		if w, is := u.by.said[model.KeyRunCondition]; is {
			out = append(out, startCondition{w, nil, u.up, j.call})
		}
	}
	return out
}

// unsure notes that a step may have logged in, or written what a command identifies itself with, in a way that is not followed.
func (j *jobRun) unsure(c *lineCommand) {
	keeps := len(c.Words) > 0 && c.Words[0].Exact && slices.Contains(j.x.publishes.Keeps, c.Words[0].Text)
	if len(c.Words) > 0 && !keeps {
		j.loose = true
	}
}

// piped are the words of command i of cs whose print is given to the next one, by the line both stand on; nil for none.
func piped(line string, cs []lineCommand, i int) []catalog.CommandWord {
	if i == 0 {
		return nil
	}
	_, ended := span(&cs[i-1].written)
	begins, _ := span(&cs[i].written)
	if ended >= begins || strings.TrimSpace(line[ended:begins]) != "|" {
		return nil
	}
	return cs[i-1].Words
}

// sentBy adds to r what the commands sent of step st publish, and keeps the logins. row is that of their command, given what the one before
// it on the line prints to it.
func (j *jobRun) sentBy(r *model.StartRecord, in *model.Interner, st *startPart, sent []startSent, given []catalog.CommandWord, row uint32, loose bool) {
	when := []startCondition(nil)
	if len(sent) > 0 {
		when = j.conditions(st)
	}
	for i := range sent {
		s := &sent[i]
		rule := s.call.Rule
		if j.script = nil; s.inner { // what is known of the step's own lines says nothing of it
			j.script, j.text = s, ""
			given, loose = nil, true
		}
		if rule.Login {
			j.login(st, s, given, when)
			continue
		}
		j.published(r, in, func() *startPublish {
			p := &startPublish{what: rule.What, command: row, at: s.at, when: when}
			if rule.Package {
				j.packagePlace(st, s, p)
			} else {
				j.commandPlace(st, s, p)
			}
			j.commandCredentials(st, s, p, loose)
			return p
		})
	}
}

// logged keeps login l, in the place of those before it at its host where it is certain.
func (j *jobRun) logged(l startLogin) {
	logins := slices.Clone(j.logins)
	if l.host != "" && len(l.when) == 0 && !l.perhaps {
		logins = slices.DeleteFunc(logins, func(o startLogin) bool {
			image := (o.of == nil || o.of.Image) == (l.of == nil || l.of.Image)
			return image && o.host == l.host && o.setting == l.setting
		})
	}
	logins = append(logins, l)
	j.logins = logins
}

// login keeps what the command s logs in with.
func (j *jobRun) login(st *startPart, s *startSent, given []catalog.CommandWord, when []startCondition) {
	rule, l := s.call.Rule, startLogin{when: when, perhaps: s.perhaps}
	l.of = rule
	server, tokens := rule.Default, s.call.Tokens
	switch {
	case len(s.call.Into) > 0:
		server, _ = j.settled(st, s.call.Into[0].Text, s.sets, s.at, true)
	case rule.Operand && len(s.call.Operands) > 0:
		server, _ = j.settled(st, s.call.Operands[0].Text, s.sets, s.at, true)
	}
	if l.host, l.server = server, server; rule.Image {
		l.host = catalog.ServerHost(server)
	}
	if !rule.Operand && len(tokens) == 0 {
		tokens = s.call.Operands
	}
	if s.call.Stdin || len(tokens) == 0 {
		if len(given) > 1 && slices.Contains(j.x.publishes.Prints, given[0].Text) {
			tokens = given[1:]
		} else {
			l.gaps = append(l.gaps, startGap{model.ReasonConfiguration, s.at, "the credential: what this logs in with is read from what it is given"})
		}
	}
	for _, t := range tokens {
		with, gaps := j.credentialsOf(st, t.Text, s.sets, s.at, true)
		l.with, l.gaps = append(l.with, with...), append(l.gaps, gaps...)
	}
	j.logged(l)
}

// opened are the gaps of a place, of which what is open is not known.
func opened(at startPlace, open []string) []startGap {
	if len(open) == 0 {
		return nil
	}
	return []startGap{{model.ReasonConfiguration, at, "where it goes: what " + noTexts(strings.Join(open, " and ")) + " is"}}
}

// goes puts the texts a flag, a variable or an input names the place by into p.
func (j *jobRun) goes(st *startPart, p *startPublish, texts []string, sets []catalog.CommandWord, at startPlace, shell bool) {
	var names []string
	for _, t := range texts {
		if id, output, is := j.outputOf(t); is && !shell {
			if images, from, open := j.named(st, id, output); images != nil {
				names, at, p.places = append(names, images...), from, append(p.places, opened(from, open)...)
				continue
			}
		}
		text, open := j.settled(st, t, sets, at, shell)
		p.places = append(p.places, opened(at, open)...)
		if e, only := expression(text); only && e != "" && len(open) > 0 {
			continue // nothing of the place is said
		}
		names = append(names, catalog.Listed(text)...)
	}
	p.place, p.stated = strings.Join(distinctNames(names), ","), at
}

// outputOf is the step and the output text reads, where it is that and nothing else.
func (j *jobRun) outputOf(text string) (id, output string, is bool) {
	e, only := expression(text)
	if !only {
		return "", "", false
	}
	return catalog.OutputOf(e)
}

// named are the images step id of those beside st names in its output, by the rule of the action it uses, and where they are stated; nil where
// no rule says it.
func (j *jobRun) named(st *startPart, id, output string) (images []string, at startPlace, open []string) {
	steps := j.j.steps
	if j.in != nil {
		steps = j.in.steps
	}
	i := slices.IndexFunc(steps, func(s *startPart) bool { return s.id == id && s != st })
	if i < 0 {
		return nil, at, nil
	}
	name, _, _ := strings.Cut(steps[i].said[model.KeyRunUses].text, "@")
	n := slices.IndexFunc(j.x.publishes.Names, func(a catalog.NamingAction) bool {
		return strings.EqualFold(a.Name, name) && slices.Contains(a.Outputs, output)
	})
	if n < 0 {
		return nil, at, nil
	}
	w, stated := steps[i].inputs[j.x.publishes.Names[n].Images]
	if !stated {
		return nil, at, nil
	}
	text, open := j.settled(steps[i], w.text, nil, w.at, false)
	return catalog.Listed(text), w.at, open
}

// commandPlace finds where command s of step st sends what it publishes, by its flags, its operand, a variable, or its own default.
func (j *jobRun) commandPlace(st *startPart, s *startSent, p *startPublish) {
	rule := s.call.Rule
	var texts []string
	for _, w := range s.call.Into {
		texts = append(texts, w.Text)
	}
	if rule.Operand && len(s.call.Operands) > 0 {
		texts = []string{s.call.Operands[0].Text}
	}
	if len(texts) > 0 {
		j.goes(st, p, texts, s.sets, s.at, true)
		return
	}
	if s.call.Loose || rule.Elsewhere != "" && !j.sets(st, s, rule.Env) || rule.Operand {
		by := rule.Elsewhere
		if by == "" {
			by = "a word of the command"
		}
		p.places = append(p.places, startGap{model.ReasonConfiguration, s.at, "where it goes: " + by + " decides it"})
		return
	}
	for _, name := range rule.Env {
		if v, has := j.variable(st, name, s.sets, s.at); has {
			j.goes(st, p, []string{"${{ env." + name + " }}"}, s.sets, s.at, false)
			p.stated = v.at
			return
		}
	}
	p.place = rule.Default
	if rule.Manifest == "" {
		return
	}
	// cargo: the manifest's own list, where it names one registry
	names := j.x.files.settings[s.manifest.source][rule.Words[1]]
	switch listed := catalog.Listed(names); {
	case s.call.Apart || !s.manifest.found:
		if j.x.files.lists(rule.Manifest, rule.Words[1]) {
			p.place = ""
			p.places = append(p.places, startGap{model.ReasonConfiguration, s.at, "where it goes: the manifest of the package may name a registry"})
		}
	case len(listed) == 1:
		p.place, p.stated = listed[0], j.x.files.settingAt(s.manifest.source, rule.Words[1])
	case len(listed) > 1:
		p.place = ""
		p.places = append(p.places, startGap{model.ReasonConfiguration, j.x.files.settingAt(s.manifest.source, rule.Words[1]), "where it goes: the manifest allows several registries"})
	}
	p.places = append(p.places, written(s.manifest)...)
	if !s.settings.none && p.stated.path == "" {
		p.places = append(p.places, startGap{model.ReasonConfiguration, s.at, "where it goes: " + path.Base(rule.Files[0]) + " may name another registry"})
	}
}

// written are the gaps of a file a step before may have written.
func written(w startWay) []startGap {
	var out []startGap
	for _, d := range w.doubts {
		d.read = "where it goes: " + d.read
		out = append(out, d)
	}
	return distinctGaps(out)
}

// sets reports that a variable of names is set for command s.
func (j *jobRun) sets(st *startPart, s *startSent, names []string) bool {
	return slices.ContainsFunc(names, func(n string) bool { _, has := j.variable(st, n, s.sets, s.at); return has })
}

// settingAt is where file states its setting name.
func (x *startFiles) settingAt(file, name string) startPlace {
	return startPlace{file, x.settingLines[[2]string{file, name}]}
}

// lists reports that a manifest of the checkout with the file name base states the setting name.
func (x *startFiles) lists(base, name string) bool {
	for file, sets := range x.settings {
		if _, is := sets[name]; is && path.Base(file) == base {
			return true
		}
	}
	return false
}

// packagePlace finds the registry npm sends the package of command s to: for each setting that names one, the one of the package's scope first,
// a flag, the manifest, a variable, the file of settings of the project, the one an action wrote; else npm's own.
func (j *jobRun) packagePlace(st *startPart, s *startSent, p *startPublish) {
	rule, files := s.call.Rule, j.x.files
	gap := func(at startPlace, read string) {
		p.places = append(p.places, startGap{model.ReasonConfiguration, at, "where it goes: " + read})
	}
	m := files.manifests[s.manifest.source]
	if m == nil || !s.manifest.found || s.call.Loose {
		read := "which package it publishes: no " + rule.Manifest + " of the checkout is known to stand there"
		if s.call.Loose {
			read = "a flag of the command may name another package, or registry"
		}
		gap(s.at, read)
		return
	}
	p.places = append(p.places, distinctGaps(append(written(s.manifest), written(s.settings)...))...)
	stated := files.settings[s.settings.source]
	if _, whole := stated[""]; !s.settings.none && (!s.settings.found || !whole || s.up) {
		gap(s.at, "what "+rule.Files[0]+" says of it: it is written by a step, stands in a directory above, or is not read")
	}
	for _, name := range catalog.RegistrySettings(m.name) {
		for _, w := range s.call.Scoped {
			if n, value, _ := strings.Cut(w.Text, "="); n == name {
				j.goes(st, p, []string{value}, s.sets, s.at, true)
				return
			}
		}
		plain := name == catalog.ScopeSetting("")
		if plain && len(s.call.Into) > 0 {
			j.goes(st, p, []string{s.call.Into[len(s.call.Into)-1].Text}, s.sets, s.at, true)
			return
		}
		own := manifestSetting + name
		if value, is := files.settings[s.manifest.source][own]; is {
			p.place, p.stated = value, files.settingAt(s.manifest.source, own)
			return
		}
		for _, n := range rule.Env {
			if v, has := j.variable(st, n, s.sets, s.at); has && plain {
				j.goes(st, p, []string{"${{ env." + n + " }}"}, s.sets, s.at, false)
				p.stated = v.at
				return
			}
		}
		if value, is := stated[name]; is {
			j.goes(st, p, []string{value}, s.sets, files.settingAt(s.settings.source, name), true)
			return
		}
		for _, l := range slices.Backward(j.logins) {
			if l.setting == name {
				j.goes(st, p, []string{l.value}, nil, l.at, false)
				return
			}
		}
	}
	p.place = rule.Default
}

// manifestSetting is what begins the name of a setting the manifest of a package states for itself.
const manifestSetting = "publishConfig."

// commandCredentials finds what command s of step st may identify itself with at the place of p. loose says that a command before may have logged in.
func (j *jobRun) commandCredentials(st *startPart, s *startSent, p *startPublish, loose bool) {
	rule := s.call.Rule
	if rule.Image {
		j.imageLogins(p, s.at, loose)
		return
	}
	var own startLogin
	add := func(with []startCredential, gaps []startGap) {
		own.with, own.gaps = append(own.with, with...), append(own.gaps, gaps...)
	}
	variables := func(names []string, all bool) {
		for _, name := range names {
			v, has := j.variable(st, name, s.sets, s.at)
			mentioned := shellline.Mentions(j.text, name)
			if !has && !mentioned || has && v.said && v.text == "" {
				continue
			}
			with, gaps := j.credentialsOf(st, "$"+name, s.sets, s.at, true)
			add(with, gaps)
			if !all {
				return
			}
		}
	}
	for _, w := range s.call.Tokens {
		add(j.credentialsOf(st, w.Text, s.sets, s.at, true))
	}
	switch {
	case len(s.call.Tokens) > 0:
	case rule.Package:
		if at, is := j.identity(); is {
			add([]startCredential{{model.CredentialIdentity, j.x.runner.Identity, at}}, nil)
		}
		for _, l := range j.logins {
			for _, name := range l.token {
				if v, has := j.variable(st, name, s.sets, s.at); has && !v.said && !j.wrote[name] {
					add(l.with, l.gaps)
				} else {
					variables([]string{name}, true)
				}
			}
		}
		sets := j.x.files.settings[s.settings.source]
		for _, name := range slices.Sorted(maps.Keys(sets)) {
			if !catalog.TokenSetting(name, p.place) {
				continue
			}
			if v := sets[name]; v != "" {
				variables([]string{v}, true)
			} else {
				add([]startCredential{{model.CredentialText, "", j.x.files.settingAt(s.settings.source, name)}}, nil)
			}
		}
		if _, whole := sets[""]; s.settings.found && s.settings.file && !whole {
			add(nil, []startGap{{model.ReasonConfiguration, s.at, "the credential: " + s.settings.source + " may state one, and was not read to its end"}})
		}
	default:
		if v := rule.TokenVariable(p.place); v != "" && p.place != rule.Default {
			variables([]string{v}, true)
		} else {
			variables(rule.TokenEnv, false)
		}
		for _, l := range j.logins {
			if l.of != nil && l.of.Words[0] == rule.Words[0] && !l.of.Image && l.host == p.place && len(own.with)+len(own.gaps) == 0 {
				p.with = append(p.with, l)
			}
		}
	}
	if len(own.with)+len(own.gaps)+len(p.with) == 0 {
		own.gaps = []startGap{{model.ReasonConfiguration, s.at, "the credential: " + rule.Unsaid}}
	}
	p.with = append(p.with, own)
}

// imageLogins gives p the logins before it at the registries of its images, all of them where one is not known.
func (j *jobRun) imageLogins(p *startPublish, at startPlace, loose bool) {
	hosts, all := []string{}, p.place == ""
	for _, name := range catalog.Listed(p.place) {
		h := catalog.ImageHost(name)
		all = all || h == ""
		hosts = append(hosts, h)
	}
	for _, l := range j.logins {
		if l.host == "" && l.server != "" {
			server, _ := j.settled(j.j.job, l.server, nil, l.at, false)
			l.host = catalog.ServerHost(server)
		}
		if (l.of == nil || l.of.Image) && l.setting == "" && (all || l.host == "" || slices.Contains(hosts, l.host)) {
			p.with = append(p.with, l)
		}
	}
	if _, own := j.hosted(); loose || !own || len(j.earlier) > 0 {
		p.with = append(p.with, startLogin{other: true, gaps: []startGap{{model.ReasonConfiguration, at, "the credential: no step before is known to log in there, and one that is not followed, or an earlier run, may have"}}})
	}
}

// identity is where the file gives the job's run the right to ask for a token that says which run it is. Each workflow it is called through has to
// give it, or to state no rights, but for the first: with none stated a run has not this one.
func (j *jobRun) identity() (at startPlace, is bool) {
	job, call := j.j, j.call
	for {
		rights := job.job.rights
		if len(rights) == 0 {
			rights = job.file.rights
		}
		i := slices.IndexFunc(rights, func(w startSet) bool { return j.x.runner.Identifies(w.name, w.text) })
		switch {
		case i < 0 && len(rights) > 0:
			return startPlace{}, false
		case i >= 0 && !is:
			at, is = rights[i].at, true
		}
		if call == nil {
			return at, is && len(rights) > 0
		}
		job, call = call.by, call.up
	}
}

// hosted reports that the runner of the job is one of the service's own, by its labels; else label is one that is none.
func (j *jobRun) hosted() (label string, is bool) {
	labels := j.labels()
	for _, l := range labels {
		if !j.x.runner.Hosts(l) {
			return l, false
		}
	}
	return "", len(labels) > 0
}

// publishing adds to r what the action name, at version ref, that step st uses sends out, or keeps the login it makes.
func (j *jobRun) publishing(r *model.StartRecord, in *model.Interner, st *startPart, uses startWord, name, ref string) {
	if j.x.publishes == nil {
		return
	}
	i := slices.IndexFunc(j.x.publishes.Actions, func(a catalog.PublishAction) bool { return a.Name == name })
	if i < 0 {
		return
	}
	a := &j.x.publishes.Actions[i]
	known, _ := a.Same(ref)
	tokens := func() (l startLogin) {
		for _, n := range a.Token {
			if w := st.inputs[n]; w.text != "" {
				l.with, l.gaps = j.credentialsOf(st, w.text, nil, w.at, false)
				return l
			}
		}
		for _, n := range a.TokenEnv {
			if v, has := j.variable(st, n, nil, uses.at); has && v.text != "" {
				l.with, l.gaps = j.credentialsOf(st, "${{ env."+n+" }}", nil, uses.at, false)
				return l
			}
		}
		if a.TokenDefault != "" {
			l.with, l.gaps = j.credentialsOf(st, a.TokenDefault, nil, uses.at, false)
			return l
		}
		l.gaps = []startGap{{model.ReasonConfiguration, uses.at, "the credential: what the action " + name + " is given names none"}}
		return l
	}
	version := startGap{model.ReasonOutsideCode, uses.at, "what the action " + name + " does at " + ref + ": it is no version of it whose inputs are known here"}
	switch {
	case a.Login && a.Package:
		if w := st.inputs[a.Into[0]]; w.text != "" {
			scope, _ := j.settled(st, st.inputs[a.Scope].text, nil, uses.at, false)
			l := startLogin{setting: catalog.ScopeSetting(scope), value: w.text, at: w.at, token: a.TokenEnv, when: j.conditions(st)}
			for _, n := range a.TokenEnv { // the action hands on what the variable holds here, or a text that is no token
				if v, has := j.variable(st, n, nil, uses.at); has && v.text != "" {
					l.with, l.gaps = j.credentialsOf(st, "${{ env."+n+" }}", nil, uses.at, false)
				}
			}
			j.logged(l)
		}
		return
	case a.Login:
		l := tokens()
		if l.when = j.conditions(st); !known {
			l.gaps = append(l.gaps, version)
		}
		server, _ := j.settled(st, st.inputs[a.Into[0]].text, nil, uses.at, false)
		l.host, l.server = catalog.ServerHost(server), server
		j.logged(l)
		return
	}
	j.published(r, in, func() *startPublish { return j.actionPublish(st, uses, a, known, version, tokens) })
}

// actionPublish is what the action a that step st uses sends out, nil for nothing. known says that its version is; else version is the
// gap of what it does. tokens gives what it identifies itself with.
func (j *jobRun) actionPublish(st *startPart, uses startWord, a *catalog.PublishAction, known bool, version startGap, tokens func() startLogin) *startPublish {
	p := &startPublish{what: a.What, command: model.NoIndex, at: uses.at, when: j.conditions(st)}
	images, sends := catalog.Outputs(st.inputs[a.Outputs].text)
	if when := st.inputs[a.When]; a.When != "" && !sends && known {
		text, _ := j.settled(st, when.text, nil, when.at, false)
		if text == "" {
			return nil
		}
		p.when = append(p.when, startCondition{startWord{text: text, at: when.at}, nil, nil, j.call})
	}
	var texts []string
	at := uses.at
	for _, n := range a.Into {
		if w := st.inputs[n]; w.text != "" {
			texts, at = append(texts, w.text), w.at
		}
	}
	if len(texts) == 0 && len(images) > 0 {
		texts, at = images, st.inputs[a.Outputs].at
	}
	switch {
	case !known:
		p.places = []startGap{version}
	case len(texts) > 0:
		j.goes(st, p, texts, nil, at, false)
	case a.Default != "":
		p.place = a.Default
	default:
		by := a.Elsewhere
		if by == "" {
			by = "no input of the action names it: what it builds with"
		}
		p.places = []startGap{{model.ReasonConfiguration, uses.at, "where it goes: " + by + " decides it"}}
	}
	if a.Image {
		j.imageLogins(p, uses.at, j.loose)
	} else {
		p.with = append(p.with, tokens())
	}
	if !known {
		p.with = append(p.with, startLogin{gaps: []startGap{version}})
	}
	return p
}

// varied is what the path name of the matrix is in the job of it being read.
func (j *jobRun) varied(name string) (text string, known bool) {
	j.asked = true
	if j.one == nil {
		return "", false
	}
	return j.one.Value(name)
}

// startAnswer is a publish with who can start it, and why.
type startAnswer struct {
	*startPublish
	use         model.OutsiderUse
	why         string
	runsFor     []string
	environment string
}

// published adds to r what publish reads, but for one no event of the workflow has run: once, or, where that asks what the job's matrix gives, for
// each job this makes whose answer is another.
func (j *jobRun) published(r *model.StartRecord, in *model.Interner, publish func() *startPublish) {
	answer := func() (a startAnswer, ever bool) {
		if a.startPublish = publish(); a.startPublish == nil {
			return a, false
		}
		a.use, a.why, a.runsFor, ever = j.outsiders(a.startPublish)
		a.environment, _ = j.settled(j.j.job, j.j.job.said[model.KeyRunApproval].text, nil, a.at, false)
		return a, ever
	}
	j.asked = false
	a, ever := answer()
	var runs []catalog.MatrixRun
	varies := false
	if j.asked && len(j.j.job.matrix) > 0 {
		runs, varies = catalog.MatrixRuns(j.j.job.matrix)
	}
	if !varies {
		if ever {
			j.add(r, in, a)
		}
		return
	}
	defer func() { j.one = nil }()
	had := map[string]bool{}
	for i := range runs {
		j.one = &runs[i]
		a, ever := answer()
		if !ever {
			continue
		}
		is := []any{a.place, a.stated, a.places, a.credentials, a.use, a.why, a.runsFor, a.environment}
		for _, l := range a.with {
			is = append(is, l.with, l.gaps)
		}
		if key := fmt.Sprintf("%q", is); !had[key] {
			had[key] = true
			j.add(r, in, a)
		}
	}
}

// placeStored is what is stored of a publish's place: each of the names with commas between them without its secrets. A variable in it has the
// value the files give it, which no command's text says: an address with the key its host is paid by.
func placeStored(place string) string {
	names := strings.Split(withheld.Addresses(place), ",")
	for i, n := range names {
		names[i] = withheld.Text(n)
	}
	return strings.Join(names, ",")
}

// add adds the publish a to r. Every text of it goes through withheld here: until then the raw ones are compared.
func (j *jobRun) add(r *model.StartRecord, in *model.Interner, a startAnswer) {
	p := a.startPublish
	t, c, g := &r.Publish, &r.With, &r.Open
	row := uint32(len(t.In))
	text := func(s string) model.StrIx {
		if s == "" {
			return model.NoStr
		}
		return in.Intern(s)
	}
	t.Environment = append(t.Environment, text(withheld.Text(a.environment)))
	t.In, t.Scope, t.Command = append(t.In, in.Intern(j.inFile)), append(t.Scope, j.of.row), append(t.Command, p.command)
	t.Path, t.Line, t.What = append(t.Path, in.Intern(p.at.path)), append(t.Line, p.at.line), append(t.What, p.what)
	if p.place == "" {
		p.stated = startPlace{}
	}
	t.Place, t.PlacePath, t.PlaceLine = append(t.Place, text(placeStored(p.place))), append(t.PlacePath, text(p.stated.path)), append(t.PlaceLine, p.stated.line)
	t.Outsiders, t.Why, t.RunsFor = append(t.Outsiders, a.use), append(t.Why, text(withheld.Addresses(a.why))), append(t.RunsFor, text(strings.Join(a.runsFor, ",")))
	var with []startCredential
	for _, l := range p.with {
		for _, w := range l.with {
			if !slices.Contains(with, w) {
				with = append(with, w)
			}
		}
		p.credentials = append(p.credentials, l.gaps...)
	}
	for _, w := range with {
		if w.kind == model.CredentialInvalid {
			p.credentials = append(p.credentials, startGap{model.ReasonConfiguration, w.at, "the credential: the job calling the workflow hands on no " + w.name + ", which is empty here"})
			continue
		}
		c.Publish, c.Kind, c.Name = append(c.Publish, row), append(c.Kind, w.kind), append(c.Name, text(withheld.Text(w.name)))
		c.Path, c.Line = append(c.Path, in.Intern(w.at.path)), append(c.Line, w.at.line)
	}
	add := func(of model.PublishOf, gaps []startGap) {
		for _, w := range distinctGaps(gaps) {
			g.Publish, g.Of, g.Reason = append(g.Publish, row), append(g.Of, of), append(g.Reason, w.why)
			g.Path, g.Line, g.Read = append(g.Path, in.Intern(w.at.path)), append(g.Line, w.at.line), append(g.Read, in.Intern(withheld.Addresses(w.read)))
		}
	}
	add(model.PublishOfPlace, p.places)
	add(model.PublishOfCredential, p.credentials)
}
