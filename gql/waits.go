package gql

import (
	"cmp"
	"context"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// How long a call waits: its limits (Op.waitLimits) and the state each call is in (ops wait). What
// limits a call is what its callee's rule says (model.EffectWait…): an operand that is the limit, a context or a
// request whose limits end the call too, an object whose own members may limit it. A context's limits are followed by
// the stored question wait-limits; wait-unlimited is the same question that goes no further than a limit, so where it
// arrives at a value with no limit, nothing on that way limits the call.

const (
	waitRole      = "EffectWait"
	waitSeconds   = "EffectWaitSeconds"
	waitNoneRole  = "EffectWaitNoneUnlimited"
	waitZeroRole  = "EffectWaitZeroUnlimited"
	waitNegative  = "EffectWaitNegativeUnlimited"
	waitBy        = "EffectWaitBy"
	waitWithin    = "EffectWaitWithin"
	waitOwner     = "EffectWaitOwner"
	waitConnect   = "EffectWaitConnect"
	waitSilence   = "EffectWaitSilence"
	waitCandidate = "EffectWaitCandidate"
	waitNothing   = "EffectWaitNothing"
	waitAfter     = "EffectWaitAfter"
	waitCopied    = "EffectWaitCopied"
	waitSignal    = "EffectWaitSignal"
	waitMillis    = "EffectWaitMilliseconds"
	waitUnlimited = "EffectWaitUnlimited"
	limitMade     = "EffectLimitMade"
	limitNothing  = "EffectLimitNone"
	endLimited    = "limited" // the end of a way at a call that makes a limit (wait-limits)
	partWhole     = "Whole"
	waysEvery     = "Every"
	waysSome      = "Some"
	waysNone      = "None"
)

// waitParts are the parts of a wait a role limits.
var waitParts = map[string]string{waitRole: partWhole, waitConnect: "Connect", waitSilence: "Silence", waitAfter: "AfterProgram"}

// partProgram is the part a context limits of a call that waits for a program: the program, not what copies its output.
const partProgram = "Program"

// waitsOf answers Op.waitLimits for op node n; nil where no rule says how long the operation waits.
func (e *Engine) waitsOf(ctx context.Context, n *query.Node) (any, error) {
	if attr(n, "op") != "Call" {
		return (*obj)(nil), nil
	}
	if !e.rn.rd.WaitsRecorded() {
		o := newObj("WaitLimits")
		o.vals["unlimited"], o.vals["rows"], o.vals["complete"] = nil, []*obj{}, false
		o.vals["gaps"] = []*obj{notRecorded(waitsNotRecorded)}
		return o, nil
	}
	s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{n.Handle}, Family: "effect-operand", Dir: query.Forward}})
	if err != nil {
		return nil, err
	}
	w := wrap(s)
	w1 := &waits{e: e, n: n, w: w, rows: []*obj{}, gaps: []*obj{}}
	of := map[string]*query.Node{} // role → the operand that has it
	for _, ed := range s.Edges {
		to := w.byID[ed.To]
		if to == nil || !strings.HasPrefix(ed.Form, waitRole) {
			continue
		}
		// one per pipe; and one per argument that may be the options, where the call does not say which is
		if of[ed.Form] != nil && of[ed.Form].Handle != to.Handle && ed.Form != waitCopied && ed.Form != waitOwner {
			return nil, defect("call %s: two operands are its %s", n.ID, ed.Form)
		}
		of[ed.Form] = to
	}
	stated := attrs(n, "libWait")
	own := slices.Contains(attrs(n, "waits"), waitUnlimited)
	if len(of) == 0 && len(stated) == 0 && !own {
		if slices.Contains(attrs(n, "waits"), waitCandidate) {
			w1.gap("the call goes through an interface: a library function that waits is among those it may run")
			return w1.answer(), nil
		}
		return (*obj)(nil), nil
	}
	if own {
		w1.ways = append(w1.ways, waysEvery)
	}
	if err := w1.operands(ctx, of); err != nil {
		return nil, err
	}
	if w1.replaced { // what the library's own object limits is not of this call, or only on some way to it
		stated = nil
	}
	for _, x := range stated {
		if err := w1.stated(ctx, x); err != nil {
			return nil, err
		}
	}
	timed, err := e.ownTimers(ctx, n)
	if err != nil {
		return nil, err
	}
	for _, t := range timed {
		w1.gap("the function that started this one stops waiting for its result at " + place(t) +
			" when another case of its select comes first (a timer, a cancelled context): the caller stops waiting, the call itself goes on without a limit")
	}
	return w1.answer(), nil
}

// waits gathers the limits of one call.
type waits struct {
	e    *Engine
	n    *query.Node
	w    *section
	rows []*obj
	gaps []*obj
	part string   // the part of the wait the context's limits end; "" the whole
	ways []string // per thing that may limit the whole call, on which ways to the call it does not; "" not known
	// replaced: something may make the call in the library's place, whose own limits are not read (EffectWaitBy)
	replaced bool
}

func (a *waits) answer() *obj {
	o := newObj("WaitLimits")
	o.vals["unlimited"] = nilIfEmpty(together(a.ways))
	o.vals["rows"], o.vals["gaps"], o.vals["complete"] = a.rows, a.gaps, len(a.gaps) == 0
	return o
}

func (a *waits) gap(read string) { a.gaps = append(a.gaps, notRecorded(read)) }

// together is on which ways nothing limits the call, from what each thing that may limit it says of itself: none where
// one always limits it, every where none ever does. Two that each limit it on some ways may limit it on all: not known.
func together(ways []string) string {
	if slices.Contains(ways, waysNone) {
		return waysNone
	}
	if len(ways) == 0 || slices.Contains(ways, "") {
		return ""
	}
	some := 0
	for _, x := range ways {
		if x == waysSome {
			some++
		}
	}
	switch some {
	case 0:
		return waysEvery
	case 1:
		return waysSome
	}
	return ""
}

// operands adds the limits the call's operands state, by their roles: a limit of the whole call or of a part, a context
// or a request whose limits end the call, an object whose members may.
func (a *waits) operands(ctx context.Context, of map[string]*query.Node) error {
	m := meaning{zero: limitZero, negative: limitZero, absent: limitUnknown}
	if of[waitZeroRole] != nil {
		m.zero = limitNone
	}
	if of[waitNoneRole] != nil {
		m.absent = limitNone
	}
	if of[waitNegative] != nil {
		m.negative = limitNone
	}
	in := unitNanoseconds // Go's time.Duration
	switch {
	case of[waitSeconds] != nil:
		in = unitSeconds
	case of[waitMillis] != nil:
		in = unitMilliseconds
	}
	if x := of[waitRole]; x != nil {
		l, err := a.e.limit(ctx, x, a.w, m)
		if err != nil {
			return err
		}
		part, ways := partWhole, unlimitedWays(l)
		if s := of[waitSignal]; s != nil {
			if part, ways, err = a.signalled(ctx, s, ways); err != nil {
				return err
			}
		}
		a.ways = append(a.ways, ways)
		if is, _ := l.vals["is"].([]string); of[waitOwner] == nil || !slices.Equal(is, []string{limitNone}) { // a client that states no limit has no row
			a.row(part, func(context.Context) (*obj, *query.Node, error) { return l, x, nil }, in, a.n)
		}
	}
	for _, role := range []string{waitConnect, waitSilence} {
		if x := of[role]; x != nil {
			a.row(waitParts[role], func(ctx context.Context) (*obj, *query.Node, error) {
				l, err := a.e.limit(ctx, x, a.w, m)
				return l, x, err
			}, in, a.n)
		}
	}
	if x := of[waitAfter]; x != nil {
		a.part = partProgram
		m := meaning{zero: limitNone, negative: limitZero, absent: limitUnknown}
		l, err := a.e.limit(ctx, x, a.w, m)
		if err != nil {
			return err
		}
		if is, _ := l.vals["is"].([]string); !slices.Equal(is, []string{limitNone}) { // a command that states no WaitDelay has no row
			a.row(waitParts[waitAfter], func(context.Context) (*obj, *query.Node, error) { return l, x, nil }, in, a.n)
		}
	}
	if x := of[waitWithin]; x != nil {
		if err := a.within(ctx, x); err != nil {
			return err
		}
	}
	if x := of[waitAfter]; x != nil && slices.Contains(a.ways, waysNone) {
		if err := a.program(ctx, x); err != nil {
			return err
		}
	}
	x, by := of[waitOwner], of[waitBy]
	switch {
	case x == nil, of[waitSignal] != nil: // its members are read: the limit and the signal
	case by != nil && of[waitRole] != nil:
		is, _, err := a.e.numberIs(ctx, meaning{zero: limitNone, negative: limitUnknown, absent: limitNone}, by.Handle)
		if err != nil {
			return err
		}
		if a.replaced = !slices.Equal(is, []string{limitNone}); a.replaced {
			a.ways = append(a.ways, "")
			a.gap("what the object at " + place(x) + " makes its calls through (a client's transport) may set limits of its own: they are not read")
		}
	default:
		a.ways = append(a.ways, "")
		a.gap("the members of the object at " + place(x) + " that limit its calls (a client's timeout) are not read")
	}
	return nil
}

// program corrects what a limited context says of a call that waits for a program, whose limit after the program is
// after: the context ends the program, and the call only where nothing goes on copying what the program writes. The
// states of ops(wait:) decide it, so that the two never differ.
func (a *waits) program(ctx context.Context, after *query.Node) error {
	call, err := callReading(after, waitAfter)
	if err != nil {
		return err
	}
	whole, err := a.e.inWaitState(ctx, call, waitLimited)
	if err != nil || whole {
		return err
	}
	a.ways = []string{waysEvery}
	part, err := a.e.inWaitState(ctx, call, waitPart)
	if err != nil || part {
		return err
	}
	a.ways = []string{""}
	a.gap("the context ends the program, but whether the call then goes on waiting (for a child of the program that holds " +
		"its output, or for a program that ignores the signal it is sent) is not known")
	return nil
}

// callReading is the one call whose operand of role is n.
func callReading(n *query.Node, role string) (recipe, error) {
	st, err := queryStep(map[string]any{"name": "the call that reads it", "ask": "follow", "direction": "forward",
		"rules": []any{map[string]any{"via": "read by", "family": "effect-operand", "adj": "in", "edge": map[string]any{"aux": []string{role}}}},
		"ends":  []any{map[string]any{"name": query.EndTarget, "when": map[string]any{"ops": []string{"Call"}}}}}, []string{n.Handle}, false)
	return recipe{st}, err
}

// signalled is what a limit at which the program is sent signal limits, and on which ways nothing limits the call, where on
// ways nothing limits what it does limit: the whole where the signal is always one no program ignores, the program alone
// where it never is.
func (a *waits) signalled(ctx context.Context, signal *query.Node, ways string) (part, whole string, err error) {
	call, err := callReading(signal, waitSignal)
	if err != nil {
		return "", "", err
	}
	in := func(pick func(kills, asks int) int) (bool, error) {
		p := &stateRecipe{steps: slices.Clone(call)}
		x := pick(p.signals())
		p.do(query.AskUnion, x, x)
		if p.err != nil {
			return false, p.err
		}
		s, err := a.e.rn.run(ctx, p.steps)
		return err == nil && len(wrap(s).results()) > 0, err
	}
	kills, err := in(func(kills, _ int) int { return kills })
	if err != nil || kills {
		return partWhole, ways, err
	}
	asks, err := in(func(_, asks int) int { return asks })
	if err != nil || asks || ways == waysEvery {
		return partProgram, waysEvery, err
	}
	a.gap("the program is sent the signal at " + place(signal) + " at the limit; whether that is SIGKILL, which it cannot ignore, is not known")
	return partProgram, "", nil
}

// inWaitState reports whether the one call r names is in state.
func (e *Engine) inWaitState(ctx context.Context, r recipe, state string) (bool, error) {
	p, of, err := e.statesOf(ctx, r, nil)
	if err != nil {
		return false, err
	}
	p.do(query.AskUnion, of[state], of[state])
	s, err := e.rn.run(ctx, p.steps)
	return err == nil && len(wrap(s).results()) > 0, err
}

// unlimitedWays says on which ways limit l is none.
func unlimitedWays(l *obj) string {
	is, _ := l.vals["is"].([]string)
	switch {
	case slices.Equal(is, []string{limitNone}):
		return waysEvery
	case slices.Contains(is, limitNone):
		return waysSome
	case slices.Contains(is, limitUnknown):
		return ""
	}
	return waysNone
}

// within adds the limits of value of, a context or a request whose limits end the call too.
func (a *waits) within(ctx context.Context, of *query.Node) error {
	all, err := a.follow(ctx, "wait-limits", of.Handle)
	if err != nil {
		return err
	}
	var open bool
	var makers []*query.Node // the calls that give a limit
	for _, r := range all.results() {
		switch ends := attrs(r, "end"); {
		case slices.Contains(ends, query.EndTarget):
		case slices.Contains(ends, endLimited):
			makers = append(makers, r)
		default:
			open = true
			a.gap("the value from " + place(r) + " (" + attr(r, "end") + "): whether it has a limit is not known")
		}
	}
	if err := a.madeBy(ctx, makers); err != nil {
		return err
	}
	read := noLimitStated(all)
	a.gaps = append(a.gaps, a.e.gaps(read)...)
	known := read.Complete && !open && len(read.results()) > 0
	free, err := a.follow(ctx, "wait-unlimited", of.Handle)
	if err != nil {
		return err
	}
	none, limited := false, len(free.results()) > 0 // some way ends at a value with no limit; every way at a limit
	for _, r := range free.results() {
		ends := attrs(r, "end")
		none = none || slices.Contains(ends, query.EndTarget)
		limited = limited && slices.Contains(ends, endLimited)
	}
	switch {
	case none && known && len(makers) == 0:
		a.ways = append(a.ways, waysEvery)
	case none:
		a.ways = append(a.ways, waysSome)
	case free.Complete && limited:
		a.ways = append(a.ways, waysNone)
	default:
		a.ways = append(a.ways, "")
	}
	return nil
}

// noLimitStated is follow s without the breaks at a call whose rule states that it sets no limit: what else the call does
// was not asked.
func noLimitStated(s *section) *section {
	stated := func(b query.Break) bool {
		at := s.byID[b.At]
		return at != nil && slices.Contains(attrs(at, "end"), query.EndTarget) && slices.Contains(attrs(at, "waits"), limitNothing)
	}
	if !slices.ContainsFunc(s.Breaks, stated) {
		return s
	}
	out := *s.Section // the answer is shared
	out.Breaks = slices.DeleteFunc(slices.Clone(s.Breaks), stated)
	out.Complete = len(out.Breaks) == 0 && len(out.Frontier) == 0
	return wrap(&out)
}

// limitMaker is a call that gives what it makes a limit, and its operand that states the limit.
type limitMaker struct{ maker, of *query.Node }

// madeBy adds the limit each of makers gives what it makes: one question for the operands of all of them.
func (a *waits) madeBy(ctx context.Context, makers []*query.Node) error {
	if len(makers) == 0 {
		return nil
	}
	hs := make([]string, len(makers))
	for i, m := range makers {
		hs[i] = m.Handle
	}
	s, err := a.e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: hs, Family: "effect-operand", Dir: query.Forward}})
	if err != nil {
		return err
	}
	w := wrap(s)
	stated := map[string]*query.Node{} // maker's handle → the operand
	for _, ed := range s.Edges {
		if from := w.byID[ed.From]; from != nil && ed.Form == limitMade {
			stated[from.Handle] = w.byID[ed.To]
		}
	}
	made := make([]limitMaker, len(makers))
	for i, m := range makers {
		if made[i] = (limitMaker{m, stated[m.Handle]}); made[i].of == nil {
			return defect("call %s makes a limit no operand of it states", m.ID)
		}
	}
	for _, x := range made {
		a.row(cmp.Or(a.part, partWhole), func(ctx context.Context) (*obj, *query.Node, error) {
			l, err := a.e.limit(ctx, x.of, w, meaning{zero: limitZero, negative: limitZero, absent: limitUnknown})
			return l, x.of, err
		}, unitNanoseconds, x.maker)
	}
	return nil
}

func (a *waits) follow(ctx context.Context, name, h string) (*section, error) {
	st, err := queryStep(wholeFlow(storedQuery(name), "Op.waitLimits reads every context the call is given"), []string{h}, false)
	if err != nil {
		return nil, err
	}
	s, err := a.e.rn.run(ctx, recipe{st})
	if err != nil {
		return nil, err
	}
	return wrap(s), nil
}

// limitOf reads a limit and the operand that states it (nil: the library does).
type limitOf func(context.Context) (*obj, *query.Node, error)

// How many of the unit a limit is stated in make a second: what the rule says of the operand, else its type (a Go duration).
const (
	unitSeconds      = 1
	unitMilliseconds = 1e3
	unitNanoseconds  = 1e9
)

// row adds a limit of part, of which perSecond make a second, set by call by.
func (a *waits) row(part string, l limitOf, perSecond float64, by *query.Node) *obj {
	o := newObj("WaitLimit")
	o.vals["part"], o.vals["setBy"] = part, a.e.opRow(by, a.w)
	o.lazy["limit"] = func(ctx context.Context, _ call) (any, error) {
		x, _, err := l(ctx)
		return x, err
	}
	o.lazy["seconds"] = func(ctx context.Context, _ call) (any, error) {
		x, of, err := l(ctx)
		if err != nil || of == nil {
			return nil, err
		}
		return a.e.secondsOf(ctx, x, of, perSecond)
	}
	o.lazy["eachRoundOf"] = func(ctx context.Context, _ call) (any, error) { return a.e.loopsRound(ctx, a.n, by) }
	a.rows = append(a.rows, o)
	return o
}

// stated adds what the rule states with no operand (attribute libWait): a limit the library sets, in seconds, or the
// package variable whose members may limit the call.
func (a *waits) stated(ctx context.Context, text string) error {
	role, what, _ := strings.Cut(text, " ")
	if role != waitOwner {
		sec, err := strconv.ParseFloat(what, 64)
		if err != nil || waitParts[role] == "" {
			return defect("call %s states the wait %q", a.n.ID, text)
		}
		l := a.e.fixedLimit(a.n.Handle, limitLibrary)
		a.row(waitParts[role], func(context.Context) (*obj, *query.Node, error) { return l, nil, nil }, unitSeconds, a.n).vals["seconds"] = sec
		return nil
	}
	changed, err := a.e.changed(ctx, []string{what})
	if err != nil {
		return err
	}
	at := changed[what]
	if len(at) == 0 {
		a.ways = append(a.ways, waysEvery) // the library's own, as its rule states it
		return nil
	}
	a.ways = append(a.ways, "")
	for _, p := range at {
		a.gap("the program may set a limit on " + what + ", which this call uses, at " + p)
	}
	return nil
}

// changed are, per library package variable of names, the places where the program may put another object into it, or change
// the one it holds: each use of it but as the receiver of a call. A name with none is absent.
func (e *Engine) changed(ctx context.Context, names []string) (map[string][]string, error) {
	if len(names) == 0 {
		return nil, nil
	}
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = regexp.QuoteMeta(n)
	}
	f, err := findStep([]string{"decl"}, when{"name": nameOf("decl", "^("+strings.Join(quoted, "|")+")$")})
	if err != nil {
		return nil, err
	}
	s, err := e.rn.run(ctx, recipe{f})
	if err != nil {
		return nil, err
	}
	decls := map[string]string{} // handle → name
	for _, r := range wrap(s).results() {
		decls[r.Handle] = attr(r, "decl")
	}
	by, err := e.hopsOfAnyDir(ctx, slices.Sorted(maps.Keys(decls)), "link", query.Backward)
	if err != nil {
		return nil, err
	}
	var reads []string
	for _, xs := range by {
		for _, x := range xs {
			if attr(x.node, "op") == "GlobalRead" {
				reads = append(reads, x.node.Handle)
			}
		}
	}
	slices.Sort(reads)
	uses, err := e.hopsOfAny(ctx, slices.Compact(reads), "operand")
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for d, xs := range by {
		for _, x := range xs {
			if attr(x.node, "op") != "GlobalRead" || slices.ContainsFunc(uses[x.node.Handle], func(u hopEdge) bool { return u.form != "RoleReceiver" }) {
				out[decls[d]] = append(out[decls[d]], place(x.node))
			}
		}
	}
	for n := range out {
		slices.Sort(out[n])
		out[n] = slices.Compact(out[n])
	}
	return out, nil
}

// secondsOf is the number of seconds of limit l, the value of node of, of which perSecond make one: null unless l is one constant.
func (e *Engine) secondsOf(ctx context.Context, l *obj, of *query.Node, perSecond float64) (any, error) {
	if is, _ := l.vals["is"].([]string); len(is) != 1 || is[0] != limitNumber && is[0] != limitZero {
		return nil, nil
	}
	s, err := e.originsOf(ctx, of.Handle)
	if err != nil {
		return nil, err
	}
	var v float64
	for i, r := range s.results() {
		c, ok := constantOf(r)
		if !ok || i > 0 && c != v {
			return nil, nil
		}
		v = c
	}
	return v / perSecond, nil
}

// loopsRound are the loops both n and the call by, which sets its limit, run in: each round has the limit anew.
func (e *Engine) loopsRound(ctx context.Context, n, by *query.Node) (any, error) {
	heads, err := e.loopHeads(ctx, n)
	if err != nil || len(heads) == 0 || by.Handle == n.Handle {
		return headRows(heads, e.loopRow), err
	}
	of, err := e.loopHeads(ctx, by)
	if err != nil {
		return nil, err
	}
	heads = slices.DeleteFunc(heads, func(h *query.Node) bool {
		return !slices.ContainsFunc(of, func(x *query.Node) bool { return x.Handle == h.Handle })
	})
	return headRows(heads, e.loopRow), nil
}

// The states of a call's wait (ops(wait:)). Every call known to leave the process, or to wait, is in exactly one.
const (
	waitLimited   = "Limited"
	waitPart      = "PartLimited"
	waitFree      = "Unlimited"
	waitUndecided = "Undecided"
)

// leavingEffects are the effects of a call that waits for something outside the program (model.LeavesProcess).
var leavingEffects = []string{"Network", "Store", "ProcExec", "Publish"}

// withRole is a call one of whose operands has one of roles.
func withRole(roles ...string) map[string]any {
	return map[string]any{"family": "effect-operand", "adj": "out", "edge": map[string]any{"aux": roles}}
}

// waiting are the calls ops(wait:) is about: those known to leave the process, by their effects, and those whose rule says
// how long they wait. Those of waitNothing are none of them.
func waiting() []when {
	return []when{{"labels": leavingEffects}, {"has": []any{withRole(waitRole, waitWithin, waitOwner, waitConnect, waitSilence)}},
		{"waits": []string{waitUnlimited, waitOwner, waitConnect, waitSilence, waitCandidate}}}
}

// waitingCalls is the recipe of the calls of the program in waiting, and of every other a state's condition may hold of (one
// with an operand of any role): a complete answer. A list of the repository's calls by their wait is asked of these, never of
// all its calls: what a list holds is given its place, and few calls wait.
func waitingCalls() (recipe, error) {
	var out recipe
	for _, w := range []when{{"labels": leavingEffects}, {"has": []any{withRole(append([]string{waitRole, waitOwner, waitConnect, waitSilence}, followedRoles...)...)}},
		{"waits": []string{waitUnlimited, waitOwner, waitConnect, waitSilence, waitCandidate, waitNothing, waitCopied}}} {
		f, err := findStep([]string{"value", "lib-passed"}, ofCall(w))
		if err != nil {
			return nil, err
		}
		if out == nil {
			out = recipe{f}
			continue
		}
		out = combined(query.AskUnion, out, recipe{f})
	}
	return out, nil
}

// waitStates is the recipe of ops(wait: states) over the operations r names. The calls are those known to leave the process, by
// their effects or as one a library function known to may run at, and those whose rule says how long they wait. Three
// states are proven, and Undecided is every call that is in none of them, so no call is in no state and none in two. A
// fixed number of questions, whatever the number of calls: each follow starts at the operands of one role of all of
// them, and groups them by where their ways end. What a call is itself is read of the calls r names, and an operand's role of
// the operands of any role, so the nodes of the whole program are gone through for the latter alone.
func (e *Engine) waitStates(ctx context.Context, r recipe, states []string) (recipe, error) {
	among, err := waitingCalls()
	if err != nil {
		return nil, err
	}
	p, of, err := e.statesOf(ctx, r, among)
	if err != nil {
		return nil, err
	}
	asked := make([]int, len(states))
	for i, x := range states {
		asked[i] = of[x]
	}
	// the answer is the last step
	p.do(query.AskUnion, p.union(asked...), asked[0])
	return p.steps, p.err
}

// statesOf is the recipe of the operations r names with, per state, the step that holds the calls in it. What a call is
// itself is read of the answer of among, complete and holding every call a condition may hold of (waitingCalls); nil: of r's
// own, where that is complete.
func (e *Engine) statesOf(ctx context.Context, r, among recipe) (*stateRecipe, map[string]int, error) {
	if among == nil {
		among = r
	}
	moved, err := e.defaultsMoved(ctx, r, among)
	if err != nil {
		return nil, nil, err
	}
	p := &stateRecipe{steps: joined(among, r), among: len(among) - 1}
	p.of = len(p.steps) - 1
	some, every := query.GroupCohortFocus+query.EndTarget, query.GroupCohortEvery+endLimited
	none := map[string]any{"ops": []string{"Literal"}, "litKind": []string{"Nil"}}
	zero := map[string]any{"ops": []string{"Literal"}, "lit": []any{"0", "0.0"}}
	unset := map[string]any{"ops": []string{"Zero"}} // a variable nothing is put into
	below := map[string]any{"belowZero": []string{"yes"}}
	noNone, noZero := numbered(nil, none), orUnset(numbered(zero, zero, unset))
	// above: only a number above zero is a limit
	above := orUnset(numbered(zero, zero, below, unset))
	above["ends+"].([]any)[0].(map[string]any)["when"].(map[string]any)["belowZero"] = []string{"no"}
	// noOther: nothing is put where what makes the call in the library's place would be
	noOther := orUnset(numbered(nil, none, unset))
	has := func(roles ...string) []any { return []any{withRole(roles...)} }

	all := p.calls(waiting()...)
	all = p.minus(all, p.calls(when{"waits": []string{waitNothing}}))
	// stated: the calls whose library limits a part of the wait itself; the default object it does that by may be another
	stated := p.calls(when{"waits": []string{waitConnect, waitSilence}})

	whole, program := p.programs(noZero, noOther)
	killed, asked, endless := p.stopped()
	// the whole call: limited on every way, by a context or by its own operand
	limited := p.union(
		p.reaching(waitWithin, wholeWait(), every, when{"hasNot": has(waitAfter)}), whole, killed,
		p.reaching(waitNoneRole, noNone, every, when{"has": has(waitRole), "hasNot": has(waitZeroRole)}),
		p.reaching(waitZeroRole, noZero, every, when{"has": has(waitRole), "hasNot": has(waitNoneRole, waitNegative)}),
		p.reaching(waitNegative, above, every, when{"has": has(waitRole)}),
		p.calls(when{"has": has(waitRole), "hasNot": has(waitNoneRole, waitZeroRole)}))

	// open: the calls whose rule says nothing limits the whole of them, and that are passed nothing that may
	open := when{"waits": []string{waitUnlimited}, "hasNot": has(waitWithin, waitRole, waitOwner)}
	// a part of it has a limit: the library's own, or an operand that is a number on every way
	// (a pair is one where each of the two is)
	pair := numbered(nil, none)
	pair["ends+"] = append(pair["ends+"].([]any), map[string]any{"name": endLimited, "when": map[string]any{"ops": []string{"ConstructCollection"}}})
	part := p.reaching(waitNoneRole, pair, every, open)
	if !moved {
		part = p.union(part, p.do(query.AskIntersect, p.calls(open), stated))
	}
	// nothing limits it on some way: a value with no limit arrives at the one thing that may limit it. Of a pair, one may
	// be none and the other a number, so a way through a pair is none of these.
	alone := numbered(nil, none)
	alone["narrow"] = map[string]any{"where": map[string]any{"notOps": []string{"ConstructCollection"}}}
	free := p.union(
		p.reaching(waitWithin, wholeWait(), some, when{"hasNot": has(waitOwner, waitRole)}),
		p.reaching(waitNoneRole, noNone, some, when{"has": has(waitRole), "hasNot": has(waitOwner, waitWithin)}),
		p.reaching(waitZeroRole, noZero, some, when{"has": has(waitRole), "hasNot": has(waitOwner, waitWithin)}),
		p.reaching(waitNoneRole, alone, some, open), endless,
		p.minus(p.calls(open), p.calls(when{"has": has(waitConnect, waitSilence)}), p.calls(when{"waits": []string{waitOwner}})))
	free = p.minus(free, limited, stated)
	if !moved {
		// the library's own object states no limit of the whole (http.DefaultClient), and what the call is handed has none
		unset := p.reaching(waitWithin, wholeWait(), some, when{"waits": []string{waitUnlimited}, "hasNot": has(waitRole)})
		part = p.union(part, p.clientParts(above, noOther), p.do(query.AskIntersect, unset, stated))
	}
	part = p.minus(p.union(part, program, asked), limited, free)

	of := map[string]int{waitLimited: limited, waitPart: part, waitFree: free}
	of[waitUndecided] = p.minus(all, limited, part, free)
	return p, of, p.err
}

// stateRecipe builds the one recipe of waitStates: each method adds steps and returns the position of the step holding
// its rows, so that a set used twice is asked once. of is the step of the operations asked about; err the first failure.
type stateRecipe struct {
	steps recipe
	of    int
	among int // the step the calls are read of (statesOf)
	err   error
	// passed is the step of the operands of every role of every call of the program, once hasPassed
	passed    int
	hasPassed bool
}

// programs are the calls that wait for a program and whose context has a limit on every way: whole, those that come back
// after it, and part, those that may go on for ever though the program has ended. After the limit the program is killed,
// where the library's own Cancel is in place; the call then waits for what copies the program's output, which goes on
// while a child of the program holds the pipe. A WaitDelay above zero ends both, whatever Cancel does.
func (p *stateRecipe) programs(noZero, noOther map[string]any) (whole, part int) {
	every, target := query.GroupCohortEvery+endLimited, query.GroupCohortEvery+query.EndTarget
	has := when{"has": []any{withRole(waitAfter)}}
	within := p.reaching(waitWithin, wholeWait(), every, has)
	kept := extended(noOther, map[string]any{"name": query.EndTarget, "entryLibrary": true, "when": map[string]any{"mem": []string{"Def", "Entry"}}})
	killed := p.do(query.AskIntersect, within, p.reaching(waitBy, kept, target, has))

	pointer := map[string]any{"of": "opType", "match": "regex", "text": `^\*`}
	file := map[string]any{"opType": []string{"*os.File"}}
	boxed := func(w map[string]any) map[string]any {
		return map[string]any{"ops": []string{"Convert"}, "has": []any{map[string]any{"family": "operand", "adj": "in",
			"edge": map[string]any{"aux": []string{"RoleFlow"}}, "to": w}}}
	}
	// what is put there is known where a pointer is made an interface's value: the follow goes no further
	pipe := extended(extended(noOther, map[string]any{"name": query.EndTarget, "when": boxed(file)}),
		map[string]any{"name": endLimited, "when": boxed(map[string]any{"name": pointer, "not": file})})
	const through = "operand of an operation that computes nothing" // the rule of wait-limits
	pipe["set"] = []any{map[string]any{"where": map[string]any{"via": through}, "drop": true}}
	pipe["rules+"] = []any{map[string]any{"via": through + ", but a pointer", "family": "operand", "adj": "in", "member": "enter",
		"from": map[string]any{"sources": []string{"Operands"}, "none": []string{"AwaitPromise"}, "notOps": []string{"Operator"}},
		"edge": map[string]any{"aux": []string{"RoleFlow"}}, "to": map[string]any{"not": map[string]any{"name": pointer}}}}
	copied := p.calls(when{"waits": []string{waitCopied}})
	mayCopy := p.union(copied, p.reachingBut(waitCopied, pipe, target))
	copies := p.union(copied, p.reaching(waitCopied, pipe, every, has))

	zero := map[string]any{"ops": []string{"Literal"}, "lit": []any{"0"}}
	noDelay := orUnset(numbered(nil, zero, map[string]any{"ops": []string{"Zero"}}))
	whole = p.union(p.do(query.AskIntersect, within, p.reaching(waitAfter, noZero, every, has)), p.minus(killed, mayCopy))
	part = p.do(query.AskIntersect, p.do(query.AskIntersect, killed, copies), p.reaching(waitAfter, noDelay, target, has))
	return whole, part
}

// stopped are the calls that wait for a program sent a signal at a limit of their own: whole, those with a limit on every way
// whose signal is always SIGKILL; part, those whose signal never is, which the program may ignore; endless, those with no
// limit on some way.
func (p *stateRecipe) stopped() (whole, part, endless int) {
	has := when{"has": []any{withRole(waitSignal)}}
	zero, unset := map[string]any{"ops": []string{"Literal"}, "lit": []any{"0", "0.0"}}, map[string]any{"ops": []string{"Zero"}}
	above := orUnset(numbered(zero, zero, unset, map[string]any{"ops": []string{"Literal"}, "litKind": absentKinds}))
	within := p.reaching(waitZeroRole, above, query.GroupCohortEvery+endLimited, has)
	kills, asks := p.signals()
	return p.do(query.AskIntersect, within, kills), p.do(query.AskIntersect, within, asks),
		p.reaching(waitZeroRole, above, query.GroupCohortFocus+query.EndTarget, has)
}

// absentKinds are the literals that are no value (null, undefined).
var absentKinds = []string{"Nil", "Undefined"}

// The signals as a program writes them, by name or number: those no program can ignore, and those it can. One written any
// other way is neither, so what it does is not known.
var (
	killSignals = []any{"SIGKILL", "sigkill", "9"}
	askSignals  = []any{"SIGTERM", "sigterm", "15", "SIGINT", "sigint", "2", "SIGHUP", "sighup", "1", "SIGQUIT", "sigquit", "3", "SIGABRT", "sigabrt", "6",
		"SIGUSR1", "sigusr1", "SIGUSR2", "sigusr2", "SIGPIPE", "sigpipe", "SIGALRM", "sigalrm"}
)

// signals are the calls whose signal (waitSignal) is SIGKILL on every way, and those whose signal is another on every way:
// one written there, or none, for which the library sends its own.
func (p *stateRecipe) signals() (kills, asks int) {
	kill := map[string]any{"ops": []string{"Literal"}, "lit": killSignals}
	other := map[string]any{"ops": []string{"Literal"}, "lit": askSignals}
	none := map[string]any{"ops": []string{"Literal"}, "litKind": absentKinds}
	q := orUnset(map[string]any{"ask": "follow", "extends": "wait-limits", "ends+": []any{map[string]any{"name": endLimited, "when": kill},
		map[string]any{"name": query.EndTarget, "when": other}, map[string]any{"name": query.EndTarget, "when": none},
		map[string]any{"name": query.EndTarget, "when": map[string]any{"ops": []string{"Zero"}}}}})
	return p.reaching(waitSignal, q, query.GroupCohortEvery+endLimited, when{}), p.reaching(waitSignal, q, query.GroupCohortEvery+query.EndTarget, when{})
}

// extended is follow q with one more end.
func extended(q, end map[string]any) map[string]any {
	q = maps.Clone(q)
	q["ends+"] = append(slices.Clone(q["ends+"].([]any)), end)
	return q
}

// waitsNotRecorded is the gap of a generation made before calls' waits were recorded: it knows no limit of any call,
// which says nothing of the calls.
const waitsNotRecorded = "the generation does not record how long its calls wait: every call is undecided until the repository is indexed again"

// wholeWait is the follow of a value whose limits end the call too, no further than a call that makes a limit.
func wholeWait() map[string]any {
	return map[string]any{"ask": "follow", "extends": "wait-unlimited"}
}

// numbered is the follow of an operand that is a limit back to what it is: limited at a number but one that means no
// limit (not; nil: every number is a limit), target at the values that mean none. An operation that computes the number
// is neither.
func numbered(not map[string]any, none ...map[string]any) map[string]any {
	number := map[string]any{"ops": []string{"Literal"}, "litKind": []string{"Int", "Float"}}
	if not != nil {
		number["not"] = not
	}
	ends := []any{map[string]any{"name": endLimited, "when": number}}
	for _, w := range none {
		ends = append(ends, map[string]any{"name": query.EndTarget, "when": w})
	}
	return map[string]any{"ask": "follow", "extends": "wait-limits", "ends+": ends}
}

// orUnset is q with the zero value a creation leaves a member at which nothing is put (the memory-ends) among the values
// that mean no limit.
func orUnset(q map[string]any) map[string]any {
	q["ends+"] = append(q["ends+"].([]any),
		map[string]any{"name": query.EndTarget, "memberZero": true, "when": map[string]any{"origins": []string{"OriginCreation"}}},
		map[string]any{"name": query.EndTarget, "entryMade": true, "when": map[string]any{"mem": []string{"Def", "Entry"}}},
		map[string]any{"name": query.EndTarget, "when": map[string]any{"mem": []string{"Def"}, "defOps": []string{"ConstructObject"}}})
	return q
}

func (p *stateRecipe) add(s step) int {
	p.steps = append(p.steps, s)
	return len(p.steps) - 1
}

func (p *stateRecipe) do(op query.Ask, a, b int) int {
	return p.add(step{Do: string(op), Args: []int{a, b}})
}

func (p *stateRecipe) union(xs ...int) int {
	out := xs[0]
	for _, x := range xs[1:] {
		out = p.do(query.AskUnion, out, x)
	}
	return out
}

// minus are the rows of a in none of bs.
func (p *stateRecipe) minus(a int, bs ...int) int {
	for _, b := range bs {
		a = p.do(query.AskMinus, a, b)
	}
	return a
}

// those are the nodes step rows holds, values and the cells library calls read, that w holds of; in names the earlier steps its
// in predicates read.
func (p *stateRecipe) those(rows int, w when, in map[string]int) int {
	f, err := findStep([]string{"value", "lib-passed"}, w)
	if err != nil && p.err == nil {
		p.err = err
	}
	f.Do, f.Args, f.In = doOn, []int{rows}, in
	return p.add(f)
}

// asked are the rows asked about that w holds of. w is read of the calls of among and not of the answer asked about: that
// one also holds the nodes its gaps are at (a call whose callee is open, of the calls of one function), which are no rows,
// and a step on it has all those gaps, at calls known to be in no state too.
func (p *stateRecipe) asked(w when, in map[string]int) int {
	return p.do(query.AskIntersect, p.of, p.those(p.among, w, in))
}

// calls are the calls asked about that some w holds of.
func (p *stateRecipe) calls(ws ...when) int {
	xs := make([]int, len(ws))
	for i, w := range ws {
		xs[i] = p.asked(ofCall(w), nil)
	}
	return p.union(xs...)
}

// clientParts are the calls of an object that makes them through the library's own (a client with no transport of its
// own), whose limits are then of a part alone, where nothing limits the whole on some way: neither the object nor a
// context, one of the two on no way at all, since which way of one meets which of the other is not told.
func (p *stateRecipe) clientParts(above, noOther map[string]any) int {
	some, every := query.GroupCohortFocus+query.EndTarget, query.GroupCohortEvery+query.EndTarget
	within := []any{withRole(waitWithin)}
	free := p.union(
		p.reaching(waitNegative, above, some, when{"hasNot": within}),
		p.do(query.AskIntersect, p.reaching(waitNegative, above, some, when{}), p.reaching(waitWithin, wholeWait(), every, when{})),
		p.do(query.AskIntersect, p.reaching(waitNegative, above, every, when{}), p.reaching(waitWithin, wholeWait(), some, when{})))
	return p.do(query.AskIntersect, free, p.reaching(waitBy, noOther, every, when{}))
}

func ofCall(w when) when {
	out := maps.Clone(w)
	out["repo"], out["ops"] = "yes", []string{"Call"}
	return out
}

// reaching are the calls asked about, that w holds of, whose operand of role is a start of follow q that by groups under
// its end.
func (p *stateRecipe) reaching(role string, q map[string]any, by string, w when) int {
	_, operands := p.operandsBy(role, q, by)
	return p.callsWith(role, operands, w)
}

// reachingBut are the calls asked about with an operand of role that by does not group under its end.
func (p *stateRecipe) reachingBut(role string, q map[string]any, by string) int {
	from, operands := p.operandsBy(role, q, by)
	return p.callsWith(role, p.minus(from, operands), when{})
}

// followedRoles are the roles whose operands the states follow (operandsBy).
var followedRoles = []string{waitWithin, waitNoneRole, waitZeroRole, waitNegative, waitBy, waitAfter, waitCopied, waitSignal}

// operandOf holds on an operand that has one of roles in a call.
func operandOf(roles ...string) when {
	return when{"repo": "yes", "has": []any{map[string]any{"family": "effect-operand", "adj": "in", "edge": map[string]any{"aux": roles}}}}
}

// operandsBy are the operands of role the calls asked about have (from), and those of them that are a start of follow q by
// groups under its end. The operands of other calls are not followed: what stops such a follow is no gap of this answer.
func (p *stateRecipe) operandsBy(role string, q map[string]any, by string) (from, operands int) {
	if !slices.Contains(followedRoles, role) && p.err == nil {
		p.err = defect("the operands of role %s are followed, and followedRoles does not name it", role)
	}
	if !p.hasPassed {
		f, err := findStep([]string{"value", "lib-passed"}, operandOf(followedRoles...))
		if err != nil && p.err == nil {
			p.err = err
		}
		p.passed, p.hasPassed = p.add(f), true
	}
	of := operandOf(role)
	of["has"].([]any)[0].(map[string]any)["to"] = map[string]any{"in": map[string]any{"answer": "asked"}}
	from = p.those(p.passed, of, map[string]int{"asked": p.do(query.AskIntersect, p.of, p.among)})
	q = maps.Clone(q)
	q["trajectories"] = by
	g, err := queryStep(wholeFlow(q, "ops(wait:) decides every call's state"), nil, false)
	if err != nil && p.err == nil {
		p.err = err
	}
	g.Do, g.Args, g.MembersOnly = doFrom, []int{from}, true
	end, _ := query.CohortKey(by)
	return from, p.add(step{Do: doMembers, Args: []int{p.add(g)}, Key: end, Optional: true})
}

// callsWith are the calls asked about, that w holds of, whose operand of role is a row of step operands.
func (p *stateRecipe) callsWith(role string, operands int, w when) int {
	w = ofCall(w)
	has, _ := w["has"].([]any)
	of := withRole(role)
	of["to"] = map[string]any{"in": map[string]any{"answer": "operands"}}
	w["has"] = append(slices.Clone(has), of)
	return p.asked(w, map[string]int{"operands": operands})
}

// defaultsMoved reports whether the program may put another object into a library variable that calls of r wait by
// (http.DefaultClient), or change it (changed): what the library states of its default is then not known of any call. The
// calls are read of among (statesOf).
func (e *Engine) defaultsMoved(ctx context.Context, r, among recipe) (bool, error) {
	f, err := findStep([]string{"value"}, ofCall(when{"waits": []string{waitOwner}}))
	if err != nil {
		return false, err
	}
	s, err := e.rn.run(ctx, combined(query.AskIntersect, r, askedOf(among, recipe{f})))
	if err != nil {
		return false, err
	}
	names := map[string]bool{}
	for _, n := range wrap(s).results() {
		for _, x := range attrs(n, "libWait") {
			if name, ok := strings.CutPrefix(x, waitOwner+" "); ok {
				names[name] = true
			}
		}
	}
	at, err := e.changed(ctx, slices.Sorted(maps.Keys(names)))
	return len(at) > 0, err
}

// ownTimers are the receives by which another function waits for the result of the one call n is in, each in a select
// that another case can end first: the function n is in sends on the channel or closes it (also in what it defers), and the function receiving
// starts it. A receive on a channel whose instance is not established is none.
func (e *Engine) ownTimers(ctx context.Context, n *query.Node) ([]*query.Node, error) {
	in, err := e.ownerNode(ctx, nil, n.Handle)
	if err != nil || in == nil {
		return nil, err
	}
	gives, err := e.eventObjects(ctx, in.Handle, "Send", "Close")
	if err != nil || len(gives) == 0 {
		return nil, err
	}
	taken, err := e.hopsOf(ctx, gives, "event", query.Backward)
	if err != nil {
		return nil, err
	}
	receives := map[string]*query.Node{}
	for _, xs := range taken {
		for _, x := range xs {
			if x.form == "Receive" {
				receives[x.node.Handle] = x.node
			}
		}
	}
	rs := slices.Sorted(maps.Keys(receives))
	before, err := e.hopsOfAnyDir(ctx, rs, "cflow", query.Backward)
	if err != nil {
		return nil, err
	}
	selects := map[string]string{} // receive → the head of the select it is a case of
	for r, xs := range before {
		for _, x := range xs {
			if slices.Contains(attrs(x.node, "region"), "Select") {
				selects[r] = x.node.Handle
			}
		}
	}
	arms, err := e.hopsOfAny(ctx, slices.Compact(slices.Sorted(maps.Values(selects))), "cflow")
	if err != nil {
		return nil, err
	}
	rs = slices.DeleteFunc(rs, func(r string) bool {
		return !slices.ContainsFunc(arms[selects[r]], func(x hopEdge) bool { return attr(x.node, "op") == "ChanRecv" && x.node.Handle != r })
	})
	starters, err := e.startersOf(ctx, in.Handle, rs)
	if err != nil {
		return nil, err
	}
	var out []*query.Node
	for _, r := range rs {
		if starters[r] {
			out = append(out, receives[r])
		}
	}
	return out, nil
}

// eventObjects are the objects the program makes that function h, or a function it defers, acts on by events of kinds, by
// handle.
func (e *Engine) eventObjects(ctx context.Context, h string, kinds ...string) ([]string, error) {
	st, err := ownedStep(h, []string{"value"}, when{"ops": []string{"Call"}, "callMode": []string{"Defer"}})
	if err != nil {
		return nil, err
	}
	s, err := e.rn.run(ctx, recipe{st})
	if err != nil {
		return nil, err
	}
	runs, err := e.hopsOfAny(ctx, handlesOf(wrap(s).results()), "link")
	if err != nil {
		return nil, err
	}
	by := []string{h}
	for _, xs := range runs {
		for _, x := range xs {
			if x.node.Kind == query.NodeCallable {
				by = append(by, x.node.Handle)
			}
		}
	}
	slices.Sort(by)
	owned, err := e.hopsOfAny(ctx, slices.Compact(by), "owns")
	if err != nil {
		return nil, err
	}
	var ops []string
	for _, xs := range owned {
		for _, x := range xs {
			if x.node.Kind == query.NodeValue {
				ops = append(ops, x.node.Handle)
			}
		}
	}
	slices.Sort(ops)
	of, err := e.hopsOfAny(ctx, ops, "event")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, xs := range of {
		for _, x := range xs {
			if slices.Contains(kinds, x.form) && x.node.Kind == query.NodeValue {
				out = append(out, x.node.Handle)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// startersOf says of each operation of ops whether its function starts function f on a goroutine of its own.
func (e *Engine) startersOf(ctx context.Context, f string, ops []string) (map[string]bool, error) {
	owners, err := e.hopsOfAnyDir(ctx, ops, "owns", query.Backward)
	if err != nil {
		return nil, err
	}
	st, err := ownedStep(f, []string{"value", "block"}, nil)
	if err != nil {
		return nil, err
	}
	s, err := e.rn.run(ctx, recipe{st})
	if err != nil {
		return nil, err
	}
	spawns, err := e.hopsOfAnyDir(ctx, handlesOf(wrap(s).results()), "spawn-entry", query.Backward)
	if err != nil {
		return nil, err
	}
	var by []string
	for _, xs := range spawns {
		for _, x := range xs {
			by = append(by, x.node.Handle)
		}
	}
	slices.Sort(by)
	in, err := e.hopsOfAnyDir(ctx, slices.Compact(by), "owns", query.Backward)
	if err != nil {
		return nil, err
	}
	starts := map[string]bool{}
	for _, xs := range in {
		for _, x := range xs {
			starts[x.node.Handle] = true
		}
	}
	out := map[string]bool{}
	for op, xs := range owners {
		out[op] = slices.ContainsFunc(xs, func(x hopEdge) bool { return starts[x.node.Handle] })
	}
	return out, nil
}

func handlesOf(ns []*query.Node) []string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = n.Handle
	}
	slices.Sort(out)
	return out
}
