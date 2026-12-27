package shellrun

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/shellline"
)

// longest is how much work one call of a script may take: words, rounds, sides, conditions and text made, each counted as it is followed. A script that
// needs more has a gap where it was met. The largest of the public scripts takes a few thousand.
const longest = 1 << 17

// statesOfOne is how many variables kept for a way that leaves count as one piece of work.
const statesOfOne = 16

// nested is how deep functions, files read into each other and the brackets of an expression may stand in one another: each takes a
// part of this process' own stack. A script a person writes has a handful.
const nested = 100

// cell is a variable: its value, which is empty where set does not hold, exported where that holds. At counts the changes made before it.
type cell struct {
	value    Value
	list     []Word // of an array
	array    bool
	set      Lit
	exported Lit
	fixed    bool // readonly, perhaps: a shell stops where it is set again
	at       int
}

// change is what a variable or a function was before it was changed.
type change struct {
	name string
	was  *cell
	fn   *function
	isFn bool
}

// function is a function's body, and what holds where it is one. A nil body: not known.
type function struct {
	body *shellline.Node
	file int
}

// named is a variable or a function.
type named struct {
	name string
	isFn bool
}

// mode is the state that is no variable. A branch or a subshell gets a copy.
type mode struct {
	args     []Value
	argsOpen bool
	skipped  int // the arguments not known that were shifted out
	inRound  int // the round of a loop that shifted, 0 outside
	name     string
	dir      Value
	old      Value // the directory before, nil where the script was in no other
	env      int   // the exports so far
	errexit  bool  // set -e
	nounset  bool  // set -u
	pipefail bool
	export   bool // set -a
	split    bool // IFS is not the usual one
	globs    Globs
	open     int // with it every variable is open that was not changed since: the count of changes at the gap, and 1
	trap     string
}

// leaving is why the script leaves a list of commands before its end.
type leaving uint8

const (
	exits leaving = iota + 1
	returns
	breaks
	continues
	replaced // exec: no trap runs
)

// state is what a way has made of the script: the variables and functions changed since a point all that are compared have passed.
type state struct {
	mode mode
	vars map[string]*cell
	fns  map[string]*function
}

// end is a way that leaves: loops says how many loops break and continue leave, ok what the status is there, state what it leaves
// with, since the start of what it leaves.
type end struct {
	way   int
	kind  leaving
	loops int
	ok    Lit
	state state
	log   int
}

type runner struct {
	call  *Call
	out   *Result
	index map[string]int // the conditions that are one wherever they are asked
	vars  map[string]*cell
	fns   map[string]*function
	mode

	journal []change
	log     []named // what was changed and changed back, never shorter
	guarded int     // the exits with a trap set
	changes int
	ends    []end
	way     int
	dead    bool // nothing after this runs
	tested  bool // the command's failure is looked at: set -e does not hold
	how     How
	last    Lit   // the status of the last command
	fed     bool  // the command reads what another prints
	stands  int   // the line of the command being run
	went    Lit   // the last cd arrived
	held    []Lit // what the way here says, for the conditions asked again
	facts   map[int]bool
	calls   []*shellline.Node // the functions being run
	reading []string          // the files being read
	sources []string          // of each of the result's files, the name it was called by
	locals  *[]change
	capture *capture
	reads   Value                // what the command that starts here reads, where another prints it
	lines   Value                // the same of the condition of a loop that reads it line by line
	took    int                  // how often a builtin read lines besides
	names   map[defined][]string // setBy
	defined int                  // how often a function was made
	file    int
	left    int  // work
	full    bool // none is left, and the gap says so
	unknown int
	depth   int   // loops
	loops   []int // where in the journal each started
	callAt  int   // where the function or the script read started, -1 outside
}

// capture is what the commands of a $(…) print, as long as that is known.
type capture struct {
	value Value
	way   int
	lost  string // the program that prints something not known, or a reason
	by    int    // Piece.By
	mixed bool   // it is not of one run alone, or goes elsewhere
}

// printed is what c holds, as one piece where a program prints it.
func (r *runner) printed(c *capture) Value {
	if c.lost == "" {
		return c.value
	}
	out := Piece{Kind: Output, Name: c.lost, N: r.next(), By: c.by}
	if c.mixed || len(c.value) > 0 {
		out.By = 0
	}
	return Value{out}
}

// Follow follows a script.
func Follow(script []shellline.Complete, call *Call) *Result {
	r := &runner{
		call: call, out: &Result{Conds: []Cond{{Kind: Always}}, Ways: []Way{{}}, Envs: []Env{{}}, Files: []string{call.Name}}, sources: []string{call.Name},
		index: map[string]int{}, vars: map[string]*cell{}, fns: map[string]*function{}, how: Waited, facts: map[int]bool{}, names: map[defined][]string{}, left: longest, callAt: -1,
		mode: mode{args: slices.Clone(call.Args), argsOpen: call.ArgsOpen, name: call.Name, dir: call.Dir},
	}
	before := r.mode
	r.script(script)
	r.trapped(before)
	return r.out
}

// script runs the complete commands of a text.
func (r *runner) script(script []shellline.Complete) Lit {
	status := yes
	for _, c := range script {
		if r.dead {
			break
		}
		status = r.list(c.List)
	}
	return status
}

// trapped runs what trap … EXIT says, wherever the script ended but by exec: with what holds at each of those ends. Before is the
// state the script started in.
func (r *runner) trapped(before mode) {
	text, way, some := "", 0, no
	var with []end
	if !r.dead {
		text = r.trap
	}
	for _, e := range r.ends {
		switch t := e.state.mode.trap; {
		case e.kind == replaced || t == "":
			way = r.unless(way, e.way)
		case text != "" && t != text:
			r.way = 0
			r.gap(0, "trap", true, false)
			return
		default:
			text, with, some = t, append(with, e), r.or(some, r.reached(0, e.way, nil))
		}
	}
	if text == "" {
		return
	}
	r.forget(0)
	if !r.dead && r.trap == "" {
		way, r.dead = r.where(way, some), true
	}
	if len(with) <= most {
		r.join(0, 0, before, with, r.ends)
	} else {
		r.blur(with)
	}
	read, unread := shellline.Parse(text)
	r.trap, r.way, r.dead, r.ends = "", way, false, nil
	r.script(read)
	if unread >= 0 {
		r.gap(0, "trap", true, false)
	}
}

// blur goes on with what holds at all of the ends, and here if this goes on: what was changed since the first of them is not known.
func (r *runner) blur(ends []end) {
	modes, since := []mode{r.mode}, r.log[ends[0].log:]
	if r.dead {
		modes = nil
	}
	r.take(ends[0].state)
	for _, e := range ends[1:] {
		modes = append(modes, e.state.mode)
	}
	for _, m := range modes {
		r.flags(0, r.mode, m)
		if m.open != r.open {
			r.anyVariable()
		}
		if !sameValue(r.dir, m.dir) || !sameValue(r.old, m.old) {
			r.moved("trap")
		}
		if r.argsOpen != m.argsOpen || r.skipped != m.skipped || r.inRound != m.inRound || !slices.EqualFunc(r.args, m.args, sameValue) {
			r.args, r.argsOpen, r.skipped, r.inRound = nil, true, 0, r.next()
		}
	}
	vars, fns := map[string]bool{}, map[string]bool{}
	for _, c := range since {
		if c.isFn {
			fns[c.name] = true
		} else {
			vars[c.name] = true
		}
	}
	is := func(what string) Lit { return r.cond(Cond{Kind: Holds, Test: what}) }
	for _, name := range names(vars, nil) {
		r.set(name, cell{value: r.unknownValue("trap"), set: is("set at the end"), exported: is("exported at the end")})
	}
	for _, name := range names(fns, nil) {
		r.define(name, &function{})
	}
}

// spend takes n from the work left; false where there is none: that is a gap, and nothing after it is followed.
func (r *runner) spend(at, n int) bool {
	if r.left -= n; r.left > 0 {
		return true
	}
	if !r.full { // the work may have run out before this, in what counts without asking
		r.full = true
		r.gap(at, "size", true, true)
	}
	r.dead = true
	return false
}

func (r *runner) gap(at int, what string, all, ends bool) {
	r.out.Gaps = append(r.out.Gaps, Gap{What: what, All: all, Ends: ends, Way: r.way, File: r.file, At: at})
	if all {
		r.anyVariable()
		r.args, r.argsOpen, r.skipped, r.inRound = nil, true, 0, r.next()
		r.moved("gap")
	}
}

// moved is a change to a directory that is not known.
func (r *runner) moved(why string) { r.dir, r.old = r.unknownValue(why), r.unknownValue(why) }

// anyVariable has every variable open: one of a name that is not known was set. The directory and the arguments stay.
func (r *runner) anyVariable() {
	r.changes++
	r.open = r.changes
	r.gives(Env{If: yes, Any: true})
}

// sets is the gap what, after which any variable may be another.
func (r *runner) sets(at int, what string) {
	r.gap(at, what, false, false)
	r.anyVariable()
}

// unread is the unknown value name, with the gap what for it: whatever it decides or is a word of shows that it is not known.
func (r *runner) unread(at int, what, name string) Value {
	r.gap(at, what, false, false)
	r.out.Gaps[len(r.out.Gaps)-1].Shown = true
	return r.unknownValue(name)
}

func (r *runner) unknownValue(why string) Value {
	r.unknown++
	return Value{{Kind: Unknown, Name: why, N: r.unknown}}
}

// Conditions.

// cond is the row of c: one it has already, where the answer is the same whenever it is asked.
func (r *runner) cond(c Cond) Lit {
	key := ""
	if c.Kind != File && c.Kind != Succeeds && c.Kind != Asked && c.Kind != Round && c.Kind != Holds {
		key = c.key()
		if i, ok := r.index[key]; ok {
			return Lit{Cond: i}
		}
	}
	r.left--
	i := len(r.out.Conds)
	r.out.Conds = append(r.out.Conds, c)
	if key != "" {
		r.index[key] = i
	}
	return Lit{Cond: i}
}

// key tells what c asks from what any other does, wherever it is asked.
func (c Cond) key() string {
	return string(fmt.Append(c.Y.key(append(c.X.key(nil), 0)), 0, c.Kind, c.Test, c.A, c.B, c.Run, c.Pattern))
}

func (r *runner) and(a, b Lit) Lit {
	a, b = r.now(a), r.now(b)
	switch {
	case a == no, b == yes, a == b:
		return a
	case b == no, a == yes:
		return b
	case a == b.not():
		return no
	}
	return r.cond(Cond{Kind: Both, A: a, B: b})
}

func (r *runner) or(a, b Lit) Lit {
	a, b = r.now(a), r.now(b)
	switch {
	case a == yes, b == no, a == b:
		return a
	case b == yes, a == no:
		return b
	case a == b.not():
		return yes
	}
	return r.cond(Cond{Kind: Either, A: a, B: b})
}

// either is a where l holds, else b.
func (r *runner) either(l, a, b Lit) Lit {
	l = r.now(l)
	switch {
	case l == yes, a == b:
		return a
	case l == no:
		return b
	case a == yes:
		return r.or(l, b)
	case b == yes:
		return r.or(l.not(), a)
	}
	return r.or(r.and(l, a), r.and(l.not(), b))
}

// deepest is how far a condition made of others is looked into for what is known of them.
const deepest = 3

// now is l as the way here decides it.
func (r *runner) now(l Lit) Lit { return r.look(l, deepest) }

func (r *runner) look(l Lit, deep int) Lit {
	if l.known() || len(r.held) == 0 {
		return l
	}
	if holds, ok := r.facts[l.Cond]; ok {
		return litOf(holds != l.Not)
	}
	c := &r.out.Conds[l.Cond]
	if deep == 0 || c.Kind != Both && c.Kind != Either {
		return l
	}
	a, b := r.look(c.A, deep-1), r.look(c.B, deep-1)
	stop := litOf(c.Kind == Either)
	var out Lit
	switch {
	case a == stop || b == stop:
		out = stop
	case a == stop.not():
		out = b
	case b == stop.not():
		out = a
	default:
		return l
	}
	if l.Not {
		return out.not()
	}
	return out
}

// here is v without the choices the way here decides.
func (r *runner) here(v Value) Value {
	if len(r.held) == 0 {
		return v
	}
	for len(v) == 1 && v[0].Kind == Choice {
		switch r.now(v[0].If) {
		case yes:
			v = v[0].X
			continue
		case no:
			v = v[0].Y
			continue
		}
		break
	}
	return v
}

// learn takes l as held from here on, until forget; of two that hold both do, and of two one of which holds neither does where
// the contrary is held.
func (r *runner) learn(l Lit) {
	if l.known() {
		return
	}
	if _, ok := r.facts[l.Cond]; ok {
		return
	}
	r.facts[l.Cond] = !l.Not
	r.held = append(r.held, l)
	if c := r.out.Conds[l.Cond]; c.Kind == Both && !l.Not || c.Kind == Either && l.Not {
		a, b := c.A, c.B
		if l.Not {
			a, b = a.not(), b.not()
		}
		r.learn(a)
		r.learn(b)
	}
}

func (r *runner) forget(mark int) {
	for _, l := range r.held[mark:] {
		delete(r.facts, l.Cond)
	}
	r.held = r.held[:mark]
}

// Ways.

func (r *runner) where(up int, l Lit) int {
	r.out.Ways = append(r.out.Ways, Way{Up: up, If: l})
	return len(r.out.Ways) - 1
}

func (r *runner) unless(up, way int) int {
	r.out.Ways = append(r.out.Ways, Way{Up: up, If: Lit{Cond: way}, Unless: true})
	return len(r.out.Ways) - 1
}

// leave ends the list of commands here.
func (r *runner) leave(kind leaving, loops int, ok Lit) {
	e := end{way: r.way, kind: kind, loops: loops, ok: ok, log: len(r.log), state: state{mode: r.mode, vars: map[string]*cell{}, fns: map[string]*function{}}}
	since := -1
	if kind == returns && r.callAt < 0 {
		kind = exits
	}
	switch kind {
	case returns:
		since = r.callAt
	case breaks, continues:
		since = r.loops[len(r.loops)-loops]
	case exits:
		if r.trap != "" { // else nobody looks at it
			r.guarded++
			if r.guarded <= most+1 { // of more only the first is
				since = 0
			}
		}
	}
	if since >= 0 {
		r.left -= (len(r.journal) - since) / statesOfOne
		for _, c := range r.journal[since:] {
			if c.isFn {
				e.state.fns[c.name] = r.fns[c.name]
			} else {
				e.state.vars[c.name] = r.vars[c.name]
			}
		}
	}
	r.ends = append(r.ends, e)
	r.dead = true
}

// join goes on with what holds at the ends, one of which was reached, or none and what holds here: since the mark in the journal,
// when before held, on way. Others are all that were not reached where the script goes on, those among them.
func (r *runner) join(way, mark int, before mode, ends, others []end) {
	if len(ends) == 0 {
		return
	}
	at := state{mode: r.mode}
	at.vars, at.fns = r.back(mark)
	some := !r.dead
	for _, e := range slices.Backward(ends) {
		if !some {
			at, some = e.state, true
			continue
		}
		r.mode = before
		r.both(0, r.reached(way, e.way, others), e.state, at)
		at.mode = r.mode
		at.vars, at.fns = r.back(mark)
	}
	r.mode = before
	r.take(at)
}

// Variables.

func (r *runner) set(name string, c cell) {
	was := r.get(name)
	r.changes++
	c.at, c.fixed = r.changes, c.fixed || was.fixed
	r.journal = append(r.journal, change{name: name, was: r.vars[name]})
	r.log = append(r.log, named{name: name})
	r.vars[name] = &c
	is := r.and(c.exported, c.set)
	if before := r.and(was.exported, was.set); is != yes && is != before && before != no { // else it was in no export either where this is not
		r.gives(Env{Name: name, If: yes, Unset: true})
	}
	if is != no {
		r.gives(Env{Name: name, Value: c.value, If: is})
	}
}

// gives adds a row to the exports.
func (r *runner) gives(e Env) {
	e.Up = r.env
	r.out.Envs = append(r.out.Envs, e)
	r.env = len(r.out.Envs) - 1
}

func (r *runner) define(name string, f *function) {
	r.journal = append(r.journal, change{name: name, fn: r.fns[name], isFn: true})
	r.log = append(r.log, named{name, true})
	r.fns[name] = f
	r.defined++
}

// back undoes the changes since mark, and gives what they had made.
func (r *runner) back(mark int) (vars map[string]*cell, fns map[string]*function) {
	vars, fns = map[string]*cell{}, map[string]*function{}
	for i := len(r.journal) - 1; i >= mark; i-- {
		c := r.journal[i]
		r.log = append(r.log, named{c.name, c.isFn})
		if c.isFn {
			if _, ok := fns[c.name]; !ok {
				fns[c.name] = r.fns[c.name]
			}
			r.fns[c.name] = c.fn
			continue
		}
		if _, ok := vars[c.name]; !ok {
			vars[c.name] = r.vars[c.name]
		}
		if r.vars[c.name] = c.was; c.was == nil {
			delete(r.vars, c.name)
		}
	}
	r.journal = r.journal[:mark]
	return vars, fns
}

// get is a variable as it is here.
func (r *runner) get(name string) cell {
	if name == "PWD" && r.vars[name] == nil { // the shell keeps it
		return cell{value: r.here(r.dir), set: yes, exported: yes}
	}
	if name == "OLDPWD" && r.vars[name] == nil && r.old != nil {
		return cell{value: r.here(r.old), set: yes, exported: yes}
	}
	if c := r.vars[name]; c != nil && c.at >= r.open {
		out := *c
		out.value, out.set = r.here(c.value), r.now(c.set)
		return out
	}
	if r.open > 0 {
		v := Value{{Kind: Unknown, Name: "gap", N: -r.open, Text: name}}
		return cell{value: v, set: r.cond(Cond{Kind: IsSet, X: v}), exported: r.cond(Cond{Kind: Holds, Test: "exported", X: v})}
	}
	if v, ok := r.call.Env[name]; ok {
		return cell{value: v, set: yes, exported: yes}
	}
	if !r.call.EnvOpen {
		return cell{set: no, exported: no}
	}
	v := Value{{Kind: Outside, Name: name}}
	is := r.cond(Cond{Kind: IsSet, X: v})
	return cell{value: v, set: is, exported: is}
}

// Sides.

// branch runs then where l holds and other where it does not: both, each with what holds there, where l is not known. After them a
// variable they leave different is a choice. The status is that of the side.
func (r *runner) branch(at int, l Lit, then, other func() Lit) Lit {
	switch l = r.now(l); l {
	case yes:
		return then()
	case no:
		return other()
	}
	if !r.spend(at, 1) {
		return no
	}
	way, held, from := r.way, len(r.held), len(r.ends)
	before := r.mode
	type side struct {
		state
		status Lit
		dead   bool
	}
	run := func(l Lit, f func() Lit) (s side) {
		mark := len(r.journal)
		r.mode, r.way, r.dead = before, r.where(way, l), false
		r.learn(l)
		s.status = f()
		s.dead, s.mode = r.dead, r.mode
		s.vars, s.fns = r.back(mark)
		r.forget(held)
		return s
	}
	a, b := run(l, then), run(l.not(), other)
	r.mode, r.way, r.dead = before, way, a.dead && b.dead
	for _, e := range r.ends[from:] {
		r.way = r.unless(r.way, e.way)
	}
	switch {
	case r.dead:
		return no
	case a.dead:
		r.learn(l.not())
		r.take(b.state)
		return b.status
	case b.dead:
		r.learn(l)
		r.take(a.state)
		return a.status
	}
	r.both(at, l, a.state, b.state)
	return r.either(l, a.status, b.status)
}

// both goes on with a where l holds, else with b.
func (r *runner) both(at int, l Lit, a, b state) {
	r.merge(at, l, a.mode, b.mode)
	for _, name := range names(a.vars, b.vars) {
		r.set(name, r.eitherCell(l, r.side(a, name), r.side(b, name)))
	}
	for _, name := range names(a.fns, b.fns) {
		if r.fns[name] != a.fns[name] || r.fns[name] != b.fns[name] {
			r.define(name, &function{})
		}
	}
}

// names are the keys of both, in order.
func names[T any](a, b map[string]T) []string {
	var out []string
	for name := range a {
		out = append(out, name)
	}
	for name := range b {
		if _, ok := a[name]; !ok {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func (r *runner) side(s state, name string) cell {
	if c := s.vars[name]; c != nil && c.at >= s.mode.open {
		return *c
	}
	return r.get(name)
}

// take goes on with s.
func (r *runner) take(s state) {
	m, vars, fns := s.mode, s.vars, s.fns
	open := m.open > r.open
	r.mode = m
	if open { // what the side changed after its gap is known, what it changed before is not
		r.changes++
		r.open = r.changes
	}
	for _, name := range names(vars, nil) {
		if c := vars[name]; c != nil && c.at >= m.open {
			env := r.env
			r.set(name, *c)
			r.env = env // the side's own holds it
		}
	}
	for _, name := range names(fns, nil) {
		r.define(name, fns[name])
	}
}

// merge is the state after two sides.
func (r *runner) merge(at int, l Lit, a, b mode) {
	if a.open != b.open {
		r.anyVariable()
	}
	r.flags(at, a, b)
	r.globs = eitherGlobs(a.globs, b.globs)
	r.errexit, r.nounset, r.pipefail, r.export, r.split = a.errexit, a.nounset, a.pipefail, a.export, a.split || b.split
	if r.trap = a.trap; r.trap == "" {
		r.trap = b.trap
	}
	r.dir = r.eitherValue(l, a.dir, b.dir)
	if r.old = a.old; !sameValue(a.old, b.old) {
		r.old = r.unknownValue("cd") // of one side perhaps none
	}
	if a.argsOpen != b.argsOpen || len(a.args) != len(b.args) || a.argsOpen && (a.skipped != b.skipped || a.inRound != b.inRound) { // not the same places
		r.args, r.argsOpen, r.skipped, r.inRound = nil, true, 0, r.next()
		return
	}
	r.args, r.argsOpen, r.skipped, r.inRound = nil, a.argsOpen, a.skipped, a.inRound
	for i := range a.args {
		r.args = append(r.args, r.eitherValue(l, a.args[i], b.args[i]))
	}
}

func eitherGlobs(a, b Globs) Globs {
	a.Unsure = a.Unsure || a != b
	return a
}

// flags says where two ways left what is no value: which it is, is not followed.
func (r *runner) flags(at int, a, b mode) {
	if a.name != b.name || a.errexit != b.errexit || a.nounset != b.nounset || a.pipefail != b.pipefail || a.export != b.export || a.split != b.split || a.trap != b.trap {
		r.gap(at, "set under a condition", false, true)
	}
}

func (r *runner) eitherCell(l Lit, a, b cell) cell {
	out := cell{set: r.either(l, a.set, b.set), exported: r.either(l, a.exported, b.exported), fixed: a.fixed || b.fixed}
	switch {
	case !a.array && !b.array:
		out.value = r.eitherValue(l, a.value, b.value)
	default:
		out.array, out.list = true, []Word{{Group: true, If: l, X: a.words(), Y: b.words()}}
	}
	return out
}

// words are the elements of an array; of another variable its value is the one.
func (c cell) words() []Word {
	if c.array {
		return c.list
	}
	if c.set == no {
		return nil
	}
	if c.set != yes {
		return []Word{{Group: true, If: c.set, X: []Word{{Value: c.value}}}}
	}
	return []Word{{Value: c.value}}
}

func (r *runner) eitherValue(l Lit, a, b Value) Value {
	switch l = r.now(l); {
	case l == yes, sameValue(a, b):
		return a
	case l == no:
		return b
	}
	return r.choice(l, a, b)
}

// choice is a where l holds, else b.
func (r *runner) choice(l Lit, a, b Value) Value {
	key := append([]byte("choice "), a.key(nil)...)
	key = append(key, 0)
	key = b.key(key)
	key = fmt.Append(key, 0, l.Cond, l.Not)
	n, ok := r.index[string(key)]
	if !ok {
		n = r.next()
		r.index[string(key)] = n
	}
	return Value{{Kind: Choice, If: l, X: a, Y: b, N: n}}
}

// key tells v from any other value. A choice is told by its number: values share the choices in them, and written out they grow with
// the ways through a script.
func (v Value) key(out []byte) []byte {
	for _, p := range v {
		out = strconv.AppendInt(append(out, byte(p.Kind)), int64(len(p.Name)), 10)
		if p.Split {
			out = append(out, 's')
		}
		out = append(out, p.Name...)
		out = strconv.AppendInt(append(out, 1), int64(p.N), 10)
		out = strconv.AppendInt(append(out, ':'), int64(len(p.Text)), 10)
		out = append(append(out, ':'), p.Text...)
		if p.Kind == Unknown && len(p.X) > 0 {
			out = append(p.X.key(append(out, '(')), ')')
			out = fmt.Append(out, p.Globs)
		}
	}
	return out
}

func sameValue(a, b Value) bool {
	return slices.EqualFunc(a, b, func(p, q Piece) bool {
		return p.Kind == q.Kind && p.Text == q.Text && p.Name == q.Name && p.N == q.N && p.Split == q.Split && p.By == q.By && p.Globs == q.Globs && (p.Kind != Unknown || sameValue(p.X, q.X))
	})
}

// apart runs f as a shell of its own: what it sets and where it goes stays there, and what ends it ends it alone.
func (r *runner) apart(f func() Lit) Lit {
	mark, before, way, dead, from, held := len(r.journal), r.mode, r.way, r.dead, len(r.ends), len(r.held)
	depth, guarded := r.depth, r.guarded
	r.trap, r.depth, r.guarded = "", 0, 0
	status := f()
	if r.trap != "" {
		r.gap(0, "trap in a subshell", false, false)
	}
	status = r.ended(way, from, status, func(end) bool { return true })
	r.back(mark)
	r.forget(held)
	r.mode, r.way, r.dead, r.depth, r.guarded = before, way, dead, depth, guarded
	return status
}

// ended takes out of the ends since from those that end here: after them the script goes on. The status is that of the end reached.
func (r *runner) ended(base, from int, status Lit, here func(end) bool) Lit {
	var left []end
	some := false
	if r.dead {
		status = no
	}
	for i, e := range slices.Backward(r.ends[from:]) {
		if !here(e) {
			left = append(left, e)
			continue
		}
		some = true
		if r.dead && status == no && e.way == r.way {
			status = e.ok
			continue
		}
		status = r.either(r.reached(base, e.way, r.ends[from:from+i]), e.ok, status)
	}
	slices.Reverse(left)
	r.ends = append(r.ends[:from], left...)
	r.dead = r.dead && !some
	return status
}

// reached is that way was taken, where base was: by what is asked on it, or where that is long or in a round of a loop, by its
// number. Of the others it is known that they were not.
func (r *runner) reached(base, way int, others []end) Lit {
	out := yes
	at := way
	for range deepest {
		if at == base || at == 0 {
			return out
		}
		w := r.out.Ways[at]
		at = w.Up
		switch {
		case w.Unless && slices.ContainsFunc(others, func(e end) bool { return e.way == w.If.Cond }):
		case w.Unless:
			out = r.and(r.cond(Cond{Kind: Reached, Run: w.If.Cond}).not(), out)
		case r.out.Conds[w.If.Cond].Kind == Round:
			return r.cond(Cond{Kind: Reached, Run: way})
		default:
			out = r.and(w.If, out)
		}
	}
	if at == base || at == 0 {
		return out
	}
	return r.cond(Cond{Kind: Reached, Run: way})
}
