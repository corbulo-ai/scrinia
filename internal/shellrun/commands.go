package shellrun

import (
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/shellline"
)

func (r *runner) list(l shellline.List) Lit {
	status, reads := yes, r.reads
	r.reads = nil // which of them reads it is not followed
	defer func() { r.reads = reads }()
	for _, st := range l {
		if r.dead {
			break
		}
		if !st.Background {
			status = r.statement(st)
			r.last = status
			r.arrived()
			continue
		}
		r.beside(func() Lit { return r.statement(st) })
		status, r.last = yes, yes
	}
	return status
}

// beside runs f while the script goes on.
func (r *runner) beside(f func() Lit) {
	how := r.how
	r.how = Beside
	r.apart(f)
	r.how = how
}

// statement runs pipelines joined by && and ||.
func (r *runner) statement(st shellline.Statement) Lit {
	pipe := func(i int) Lit {
		before := r.tested
		r.tested = before || i+1 < len(st.Pipes)
		defer func() { r.tested = before }()
		r.last = r.pipeline(st.Pipes[i])
		return r.last
	}
	status := pipe(0)
	for i := 1; i < len(st.Pipes) && !r.dead; i++ {
		at := st.Pipes[i].Commands[0].I
		if st.Ops[i-1] == "&&" {
			status = r.branch(at, status, func() Lit { return pipe(i) }, func() Lit { return no })
		} else {
			status = r.branch(at, status, func() Lit { return yes }, func() Lit { return pipe(i) })
		}
	}
	return status
}

func (r *runner) pipeline(p shellline.Pipeline) Lit {
	before := r.tested
	r.tested = before || p.Not
	defer func() { r.tested = before }()
	var status Lit
	if len(p.Commands) == 1 {
		status = r.node(p.Commands[0])
	} else {
		status = r.pipe(p.Commands)
		r.failed(p.Commands[0].I, status)
	}
	if p.Not {
		return status.not()
	}
	return status
}

// pipe runs commands each reading what the one before prints, every one as a shell of its own.
func (r *runner) pipe(commands []*shellline.Node) Lit {
	status, how, printed := yes, r.how, r.capture
	defer func() { r.how, r.capture, r.fed, r.reads = how, printed, false, nil }()
	for i, n := range commands {
		last := i+1 == len(commands)
		if r.how = how; !last {
			r.how = Beside
			r.capture = &capture{way: r.way} // the next one reads it
		} else {
			r.capture = printed
		}
		r.fed = i > 0
		c := r.capture
		s := r.apart(func() Lit { return r.node(n) })
		if !last {
			if r.reads = r.printed(c); r.reads.by() == 0 {
				r.reads = nil
			}
		}
		if last && !r.pipefail {
			return s
		}
		status = r.and(status, s)
	}
	return status
}

// failed ends the script where set -e does: under the condition that status is a failure, where that is not known.
func (r *runner) failed(at int, status Lit) {
	if r.errexit && !r.tested && !r.dead {
		r.must(at, status)
	}
}

func (r *runner) node(n *shellline.Node) Lit {
	if r.dead || !r.spend(n.I, 1) {
		return no
	}
	reads := r.reads
	defer func() { r.reads = reads }()
	if n.Kind != shellline.Simple {
		r.redirect(n.Redirects)
	}
	switch n.Kind {
	case shellline.Simple:
		return r.simple(n)
	case shellline.If:
		return r.arms(n, 0)
	case shellline.Case:
		return r.cases(n, r.valueOf(n.Words), 0)
	case shellline.For:
		return r.each(n)
	case shellline.While, shellline.Until:
		return r.while(n)
	case shellline.Group:
		return r.list(n.Body)
	case shellline.Subshell:
		status := r.apart(func() Lit { return r.list(n.Body) })
		r.failed(n.I, status)
		return status
	case shellline.Function:
		f := &function{body: n, file: r.file}
		r.define(n.Name, f)
		return yes
	case shellline.Test:
		if r.call.Shell != Bash {
			r.differs(n.I)
			return r.cond(Cond{Kind: Holds, Test: "[[", At: n.I})
		}
		status := r.test(n.I, n.Test)
		r.failed(n.I, status)
		return status
	case shellline.Arith:
		if r.call.Shell != Bash {
			r.differs(n.I)
			return r.cond(Cond{Kind: Holds, Test: "((", At: n.I})
		}
		status := r.nonzero(n.I, r.arith(n.I, partsOf(n.Words)))
		r.failed(n.I, status)
		return status
	case shellline.ForArith:
		if r.call.Shell != Bash {
			r.differs(n.I)
		}
		for _, w := range n.Words {
			for _, name := range assigned(w.Text) {
				r.set(name, cell{value: r.unknownValue("for ((…))"), set: yes, exported: r.get(name).exported})
			}
		}
		return r.rounds(n, nil, false, nil)
	}
	if r.call.Shell != Bash {
		r.differs(n.I)
	}
	r.words(n.Words)
	return r.rounds(n, nil, false, func() { // select: a round for each answer typed
		r.assign(n.Name, r.unknownValue("select"))
		r.assign("REPLY", r.unknownValue("select"))
	})
}

// mayChange has what names (of setBy) stand for be not known.
func (r *runner) mayChange(at int, why string, names []string) {
	for _, name := range names {
		switch name {
		case everything:
			r.sets(at, why)
		case itsArgs:
			r.args, r.argsOpen, r.skipped, r.inRound = nil, true, 0, r.next()
		case exports:
		case itsDir:
			r.moved(why)
		default:
			held := func() Lit { return r.cond(Cond{Kind: Holds, Test: why, At: at}) }
			r.set(name, cell{value: r.unknownValue(why), set: held(), exported: held()})
		}
	}
}

func partsOf(ws []shellline.Word) []shellline.Part {
	var out []shellline.Part
	for _, w := range ws {
		out = append(out, w.Parts...)
	}
	return out
}

func (r *runner) valueOf(ws []shellline.Word) Value {
	if len(ws) == 0 {
		return nil
	}
	return r.value(ws[0].Parts)
}

// looked runs the condition of an if or a loop.
func (r *runner) looked(l shellline.List) Lit {
	before := r.tested
	r.tested = true
	defer func() { r.tested = before }()
	return r.list(l)
}

// arms runs an if from its arm k on.
func (r *runner) arms(n *shellline.Node, k int) Lit {
	if k == len(n.Arms) {
		return yes
	}
	a := n.Arms[k]
	if a.Else {
		return r.list(a.Body)
	}
	status := r.looked(a.Cond)
	if r.dead {
		return no
	}
	return r.branch(n.I, status, func() Lit { return r.list(a.Body) }, func() Lit { return r.arms(n, k+1) })
}

// cases runs a case over v from its arm k on.
func (r *runner) cases(n *shellline.Node, v Value, k int) Lit {
	if k == len(n.Arms) {
		return yes
	}
	is := no
	for _, w := range n.Arms[k].Patterns {
		is = r.or(is, r.matches(w.I, v, w.Parts))
	}
	return r.branch(n.I, is, func() Lit {
		status := yes
		for i := k; i < len(n.Arms) && !r.dead; i++ {
			status = r.list(n.Arms[i].Body)
			if n.Arms[i].Falls == "" {
				break
			}
			if n.Arms[i].Falls != "&" {
				r.gap(n.I, ";;&", true, true)
				break
			}
			if r.call.Shell != Bash {
				r.differs(n.I)
			}
		}
		return status
	}, func() Lit { return r.cases(n, v, k+1) })
}

// matches is whether v is of the pattern parts.
func (r *runner) matches(at int, v Value, parts []shellline.Part) Lit {
	pattern, ok := r.pattern(parts)
	if !ok {
		if len(parts) == 1 && parts[0].Quoted { // "$X": a text
			return r.same(v, r.value(parts))
		}
		r.unread(at, "a pattern", "a pattern")
		return r.cond(Cond{Kind: Holds, Test: "a pattern", X: v, At: at})
	}
	exact := ""
	for _, p := range pattern {
		if p.Many || p.Any {
			exact = "\x00"
			break
		}
		exact += p.Text
	}
	if exact != "\x00" {
		return r.same(v, textValue(exact))
	}
	if !slices.ContainsFunc(pattern, func(p Pattern) bool { return !p.Many }) {
		return yes
	}
	return r.asked(v, most, func(v Value) Lit {
		if s, exact := v.text(); exact && ascii(s) {
			return litOf(match(pattern, s))
		}
		return r.cond(Cond{Kind: Matches, X: v, Pattern: pattern})
	})
}

// same is whether two texts are one.
func (r *runner) same(a, b Value) Lit {
	choices := each(a, b)
	return r.asked(a, choices, func(a Value) Lit {
		return r.asked(b, choices, func(b Value) Lit {
			s, one := a.text()
			t, other := b.text()
			switch {
			case one && other:
				return litOf(s == t)
			case sameValue(a, b):
				return yes
			case one && s == "":
				return r.filled(b).not()
			case other && t == "":
				return r.filled(a).not()
			case one:
				return r.cond(Cond{Kind: Same, X: b, Y: a})
			}
			return r.cond(Cond{Kind: Same, X: a, Y: b})
		})
	})
}

func (r *runner) nonzero(at int, v Value) Lit {
	if s, ok := v.text(); ok {
		return litOf(s != "0" && s != "")
	}
	return r.cond(Cond{Kind: Compares, Test: "-ne", X: v, Y: textValue("0"), At: at})
}

// block runs f, and after it goes on where one of the ends that are here was reached.
func (r *runner) block(f func() Lit, here func(end) bool) Lit {
	way, held, from, mark, before := r.way, len(r.held), len(r.ends), len(r.journal), r.mode
	status := r.now(f()) // what the way through it has settled is not asked again after it
	r.forget(held)
	var ends []end
	for _, e := range r.ends[from:] {
		if here(e) {
			ends = append(ends, e)
		}
	}
	r.join(way, mark, before, ends, r.ends[from:])
	status = r.ended(way, from, status, here)
	r.way = way
	for _, e := range r.ends[from:] {
		r.way = r.unless(r.way, e.way)
	}
	return status
}

// round runs the body of a loop once.
func (r *runner) round(body shellline.List) Lit {
	return r.block(func() Lit { return r.list(body) }, func(e end) bool { return e.kind == continues && e.loops == 1 })
}

// loop runs f, the rounds of a loop.
func (r *runner) loop(f func() Lit) Lit {
	from := len(r.ends)
	r.depth++
	r.loops = append(r.loops, len(r.journal))
	status := r.block(f, func(e end) bool { return e.kind == breaks && e.loops == 1 })
	r.loops = r.loops[:len(r.loops)-1]
	r.depth--
	for i := from; i < len(r.ends); i++ {
		if k := r.ends[i].kind; k == breaks || k == continues {
			r.ends[i].loops--
		}
	}
	return status
}

// each runs a for.
func (r *runner) each(n *shellline.Node) Lit {
	var over []Word
	if n.In {
		over = r.words(n.Words)
	} else {
		over = r.argWords()
	}
	if r.dead {
		return no
	}
	return r.loop(func() Lit { return r.taken(n, over) })
}

func (r *runner) argWords() []Word {
	var out []Word
	for _, a := range r.args {
		out = append(out, Word{Value: a})
	}
	if r.argsOpen {
		out = append(out, Word{Value: r.rest(), Many: true, Whole: true})
	}
	return out
}

// taken runs a for over words.
func (r *runner) taken(n *shellline.Node, over []Word) Lit {
	status := yes
	for _, w := range over {
		if r.dead || !r.spend(n.I, 1) {
			return no
		}
		switch {
		case w.Group:
			status = r.branch(n.I, w.If, func() Lit { return r.taken(n, w.X) }, func() Lit { return r.taken(n, w.Y) })
		case w.Many:
			v := Value{{Kind: Unknown, Name: OneOf, N: r.next(), X: w.Value}}
			status = r.rounds(n, nil, false, func() { r.assign(n.Name, v) })
		default:
			r.assign(n.Name, w.Value)
			status = r.round(n.Body)
		}
	}
	return status
}

// while runs a while or an until: round by round as long as its condition is a test that is decided, else as any number of rounds.
func (r *runner) while(n *shellline.Node) Lit {
	var lines Value
	if readsLines(n) {
		lines = r.reads
	}
	return r.loop(func() Lit {
		plain, fixed := r.plain(n.Cond)
		for !r.dead && plain {
			if !r.spend(n.I, 1) {
				return no
			}
			holds := r.now(r.looked(n.Cond))
			if n.Kind == shellline.Until {
				holds = holds.not()
			}
			if holds == no || r.dead {
				return yes
			}
			if holds != yes || fixed {
				break
			}
			before := r.changes
			r.round(n.Body)
			if r.changes == before && !r.dead {
				fixed = true
				break
			}
		}
		if r.dead {
			return no
		}
		r.lines = lines
		return r.rounds(n, n.Cond, fixed, nil)
	})
}

// readsLines reports a loop whose rounds each read one line of what it is given, to the last.
func readsLines(n *shellline.Node) bool {
	if n.Kind != shellline.While || len(n.Cond) != 1 || n.Cond[0].Background || slices.Contains(n.Cond[0].Ops, "&&") {
		return false
	}
	for i, p := range n.Cond[0].Pipes { // read f || [ -n "$f" ]: the last line may have no end
		if p.Not || len(p.Commands) != 1 {
			return false
		}
		c := p.Commands[0]
		if i == 0 && (c.Kind != shellline.Simple || len(c.Words) == 0 || c.Words[0].Text != "read" || len(c.Redirects) > 0) ||
			i > 0 && c.Kind != shellline.Test && (c.Kind != shellline.Simple || len(c.Words) == 0 || c.Words[0].Text != "[") {
			return false
		}
	}
	return true
}

// plain reports a condition that runs no program and changes nothing; fixed one that says the same whenever it is asked.
func (r *runner) plain(l shellline.List) (plain, fixed bool) {
	fixed = true
	for _, st := range l {
		for _, p := range st.Pipes {
			for _, n := range p.Commands {
				if n.Kind == shellline.Test && r.call.Shell == Bash {
					fixed = false
					continue
				}
				if n.Kind != shellline.Simple || len(n.Words) == 0 || len(n.Sets) > 0 || r.fns[n.Words[0].Text] != nil ||
					!slices.Contains([]string{"[", "test", "true", "false", ":"}, n.Words[0].Text) || st.Background {
					return false, false
				}
				for _, w := range n.Words {
					for _, p := range w.Parts {
						if p.Kind == shellline.PartCommand || p.Kind == shellline.PartProcess || p.Kind == shellline.PartParam && strings.HasSuffix(p.Op, "=") {
							return false, false
						}
						fixed = fixed && p.Kind == shellline.PartText
					}
				}
				fixed = fixed && n.Words[0].Text != "[" && n.Words[0].Text != "test"
			}
		}
	}
	return true, fixed
}

// rounds runs the body of n as it is in any round: what a round changes is not known when one starts. first is run before each.
// An endless one goes on only where it is left.
func (r *runner) rounds(n *shellline.Node, cond shellline.List, endless bool, first func()) Lit {
	if !r.spend(n.I, 1) {
		return no
	}
	lines := r.lines
	r.lines = nil
	before, sets, runs := map[string]cell{}, r.setBy(n), len(r.out.Runs)
	started := r.unknown
	mayExport := r.export || slices.Contains(sets, exports)
	for _, name := range sets {
		switch name {
		case exports:
		case everything:
			r.sets(n.I, "a round may set any variable")
		case itsArgs:
			r.args, r.argsOpen, r.skipped, r.inRound = nil, true, 0, r.next()
		case itsDir:
			r.moved("cd")
		default:
			c := r.get(name)
			before[name] = c
			exported := c.exported
			if mayExport {
				exported = r.either(r.cond(Cond{Kind: Holds, Test: "round", At: n.I}), yes, exported)
			}
			round := Value{{Kind: Unknown, Name: "round", N: r.next()}}
			if c.array {
				r.set(name, cell{array: true, list: []Word{{Value: round, Many: true}}, set: c.set, exported: exported})
				continue
			}
			r.set(name, cell{value: round, set: r.either(r.cond(Cond{Kind: Holds, Test: "round", At: n.I}), yes, c.set), exported: exported})
		}
	}
	way, from, mark, start := r.way, len(r.ends), len(r.journal), r.mode
	round := r.cond(Cond{Kind: Round, At: n.I})
	r.way = r.where(way, round)
	inside := r.way
	if first != nil {
		first()
	}
	lists := map[string][]Word{} // the arrays as a round leaves them
	body := func() Lit {
		took := r.took
		status := r.round(n.Body)
		for name, was := range before {
			if now := r.get(name); was.array && now.array && !r.dead && (lines == nil || len(r.out.Runs) == runs && r.took == took) { // what the body runs may read some of the lines
				lists[name] = now.list
			}
		}
		return status
	}
	if cond == nil {
		body()
	} else {
		r.lines = lines
		holds := r.looked(cond)
		r.lines = nil
		if n.Kind == shellline.Until {
			holds = holds.not()
		}
		if !r.dead {
			r.branch(n.I, holds, body, func() Lit { return yes })
		}
	}
	var out []*end // the ways out of the loop but its end after which the script goes on
	for i := range r.ends[from:] {
		if e := &r.ends[from+i]; e.kind != exits && e.kind != replaced {
			out = append(out, e)
		}
	}
	made := map[string]bool{}
	for _, c := range r.journal[mark:] {
		if c.isFn {
			made[c.name] = true
		}
	}
	for _, e := range out {
		for name := range e.state.fns {
			made[name] = made[name] || e.state.fns[name] != r.fns[name]
		}
	}
	r.flags(n.I, start, r.mode)
	r.globs = eitherGlobs(r.globs, start.globs)
	last, dead := r.way, r.dead
	r.way, r.dead = way, false
	for _, e := range r.ends[from:] {
		r.way = r.unless(r.way, e.way)
	}
	after := map[string]cell{}
	for _, name := range sets {
		was, ok := before[name]
		if !ok {
			continue
		}
		some := r.cond(Cond{Kind: Holds, Test: "rounds", At: n.I})
		now := r.get(name)
		c := cell{value: r.unknownValue("rounds"), set: r.either(some, now.set, was.set), exported: r.either(some, now.exported, was.exported)}
		one, when, same := Value(nil), no, !was.array
		add := func(way int, now cell) {
			v, l, ok := r.oneValue(now.value, started)
			if now.array || !ok && !r.kept(now.value, started) || ok && len(v) == 0 && now.set != yes || ok && when != no && !sameValue(one, v) {
				same = false
			} else if ok {
				one, when = v, r.or(when, r.and(r.reached(inside, way, nil), l))
			}
		}
		if len(out) == 0 {
			v, l, ok := r.oneValue(now.value, started)
			one, when, same = v, l, same && ok && !now.array && (len(v) > 0 || now.set == yes)
		} else {
			if !dead {
				add(last, now)
			}
			for _, e := range out {
				add(e.way, r.side(e.state, name))
			}
			same = same && when != no
			c.set = some
		}
		if same {
			l := r.cond(Cond{Kind: Once, A: r.and(round, when)})
			c.value, c.set = r.eitherValue(l, one, was.value), r.either(l, yes, was.set)
		}
		if was.array {
			c = cell{array: true, set: was.set, exported: c.exported, list: []Word{{Value: r.unknownValue("rounds"), Many: true}}}
			if list, ok := r.eachRound(lists[name], started); ok && len(out) == 0 {
				c.list = append(slices.Clone(was.list), list...)
			}
		}
		after[name] = c
	}
	for _, name := range sets {
		if c, ok := after[name]; ok {
			r.set(name, c)
		}
	}
	for _, name := range names(made, nil) {
		r.gap(n.I, "a function made in a loop", false, false)
		r.define(name, &function{})
	}
	if slices.Contains(sets, everything) { // in a round, if there was one
		r.anyVariable()
	}
	if slices.Contains(sets, itsArgs) {
		r.args, r.argsOpen, r.skipped, r.inRound = nil, true, 0, r.next()
	}
	if slices.Contains(sets, itsDir) {
		r.moved("cd")
	}
	for _, e := range out { // which round it was is not known
		m := &e.state.mode
		m.args, m.argsOpen, m.skipped, m.inRound, m.dir, m.old, m.env = r.args, r.argsOpen, r.skipped, r.inRound, r.dir, r.old, r.env
		for name := range after {
			e.state.vars[name] = r.vars[name]
		}
		for name := range made {
			e.state.fns[name] = r.fns[name]
		}
	}
	r.dead = endless
	return yes
}

// eachRound are the words all rounds together put after those an array had, where each puts the same there but for what the round is
// of, once: list is the array after one.
func (r *runner) eachRound(list []Word, started int) (out []Word, ok bool) {
	if len(list) == 0 || !list[0].Many || !r.kept(list[0].Value, started) {
		return nil, false
	}
	if len(list) > 2 { // of a round they stand together
		return nil, false
	}
	for _, w := range list[1:] {
		rounds := 0
		for _, p := range w.Value {
			switch {
			case p.Kind == Unknown && p.Name == OneOf && p.N > started && !p.Split:
				rounds++
			case p.Kind != Text:
				return nil, false
			}
		}
		if w.Group || w.Many || rounds != 1 {
			return nil, false
		}
		out = append(out, Word{Many: true, Value: Value{{Kind: Unknown, Name: EachOf, N: r.next(), X: w.Value}}})
	}
	return out, true
}

// by is the run that alone prints v, as Piece.By has it.
func (v Value) by() int {
	if len(v) != 1 {
		return 0
	}
	return v[0].By
}

// kept reports a value a round left as it was.
func (r *runner) kept(v Value, started int) bool {
	return len(v) == 1 && v[0].Kind == Unknown && v[0].Name == "round" && v[0].N > started
}

// oneValue is the one value a round gives a variable, where it gives one, and when: v is a choice between it and what the
// variable was. Nothing made in a round (numbered after started) is in it.
func (r *runner) oneValue(v Value, started int) (one Value, when Lit, ok bool) {
	when, found, left := no, false, 100
	var look func(v Value, l Lit) bool
	look = func(v Value, l Lit) bool {
		left--
		if left < 0 {
			return false
		}
		if len(v) == 1 && v[0].Kind == Choice {
			return look(v[0].X, r.and(l, v[0].If)) && look(v[0].Y, r.and(l, v[0].If.not()))
		}
		if r.kept(v, started) {
			return true
		}
		if slices.ContainsFunc(v, func(p Piece) bool { return p.Kind != Text && p.Kind != Outside }) || found && !sameValue(one, v) {
			return false
		}
		one, found, when = v, true, r.or(when, l)
		return true
	}
	ok = look(v, yes) && found
	return one, when, ok
}

// Names setBy has beside those of variables.
const everything, itsArgs, itsDir, exports = "*", "@", "/", "!"

// besides are the variables a builtin may set with none of them named.
var besides = map[string][]string{"getopts": {"OPTARG", "OPTIND"}, "read": {"REPLY"}, "mapfile": {"MAPFILE"}, "readarray": {"MAPFILE"}}

// commandOf is the command a word names: of a variable, the one it holds here.
func (r *runner) commandOf(w shellline.Word) string {
	if len(w.Parts) == 1 && w.Parts[0].Kind == shellline.PartParam && w.Parts[0].Op == "" && isName(w.Parts[0].Name) {
		s, _ := r.get(w.Parts[0].Name).value.text()
		first, _, _ := strings.Cut(s, " ")
		return first
	}
	return w.Text
}

// defined is a command and how often a function was made before it was looked at.
type defined struct {
	n  *shellline.Node
	at int
}

// setBy is what running n may change, in order: names of variables, and those above.
func (r *runner) setBy(n *shellline.Node) []string {
	key := defined{n, r.defined}
	if out, ok := r.names[key]; ok {
		return out
	}
	r.names[key] = nil // one that calls itself adds nothing
	set := map[string]bool{}
	add := func(names ...string) {
		for _, name := range names {
			set[name] = true
		}
	}
	var list func(shellline.List)
	var node func(*shellline.Node)
	parts := func(ps []shellline.Part) {
		for _, p := range ps {
			if p.Kind == shellline.PartParam && strings.HasSuffix(p.Op, "=") {
				add(p.Name)
			}
			if p.Kind == shellline.PartArith {
				for _, a := range p.Arg {
					add(assigned(a.Text)...)
				}
			}
		}
	}
	node = func(n *shellline.Node) {
		for _, w := range n.Sets {
			if w.Set != nil {
				add(w.Set.Name)
			}
			parts(w.Parts)
		}
		for _, w := range n.Words {
			parts(w.Parts)
		}
		switch n.Kind {
		case shellline.Select:
			add(n.Name, "REPLY")
		case shellline.For:
			add(n.Name)
		case shellline.Arith, shellline.ForArith:
			for _, w := range n.Words {
				add(assigned(w.Text)...)
			}
		case shellline.Subshell, shellline.Function:
			return
		}
		if n.Kind == shellline.Simple && len(n.Words) > 0 {
			ws := n.Words
			name := r.commandOf(ws[0])
			for len(ws) > 1 && (name == "command" || name == "builtin") {
				ws = ws[1:]
				name = r.commandOf(ws[0])
			}
			if f := r.fns[name]; f != nil {
				if f.body == nil {
					add(everything, itsArgs, itsDir, exports)
				} else {
					for _, st := range f.body.Body {
						list(shellline.List{st})
					}
				}
			}
			switch name {
			case ".", "source", "eval":
				add(everything, itsArgs, itsDir, exports)
			case "shift", "set":
				add(itsArgs)
			case "cd", "pushd", "popd":
				add(itsDir)
			case "read", "getopts", "export", "local", "declare", "typeset", "readonly", "unset", "let", "mapfile", "readarray", "printf":
				if name == "export" || name == "declare" || name == "typeset" {
					add(exports)
				}
				for i, w := range ws[1:] {
					m, _, _ := strings.Cut(w.Text, "=")
					if m = strings.TrimSuffix(m, "+"); isName(m) {
						add(m)
					} else if name == "let" {
						add(assigned(w.Text)...)
					} else if strings.Contains(m, "$") && (name != "printf" || i == 1 && ws[1].Text == "-v") {
						add(everything) // the name is made of values
					}
				}
				add(besides[name]...)
			}
		}
		list(n.Cond)
		for _, a := range n.Arms {
			list(a.Cond)
			list(a.Body)
		}
		list(n.Body)
	}
	seen := 0
	list = func(l shellline.List) {
		seen++
		if seen > longest { // functions that call each other
			add(everything, itsArgs, itsDir, exports)
			return
		}
		for _, st := range l {
			for _, p := range st.Pipes {
				if len(p.Commands) > 1 || st.Background { // shells of their own
					continue
				}
				node(p.Commands[0])
			}
		}
	}
	node(n)
	var out []string
	for name := range set {
		out = append(out, name)
	}
	slices.Sort(out)
	r.names[key] = out
	return out
}

func isName(s string) bool { return name.FindString(s) == s && s != "" }
