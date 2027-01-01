package function

import (
	"cmp"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/verification/model"
)

// run is what an actor does from the beginning of one procedure of the model until it comes to the position of a check. It has
// the blocks of that procedure and of each that leads on from it to the check, once each. What is called on the way is only in
// it where it was opened: else what it gives is not known, nor what the states hold that it may change.
type run struct {
	*Function
	Place Failure // the check: ID is "" where no way leads there
	from  *model.Procedure
	// reachNotKnown says that the application is not known to come to the first procedure.
	reachNotKnown bool
	shut          map[string]bool          // what is not opened in it
	more          map[string]string        // of that, what the model has to be asked for before it can be opened
	grew          *model.Procedure         // where it had no more room; the run is then not whole
	rounds        map[string]bool          // of its places by their ID, those that ask what a round of a loop leaves
	afterRound    map[string]bool          // of a rule: of Places those that ask whether a round of a loop leaves the mark
	byCall        map[string]model.Subject // of a rule: of Places the call that would have to fail
	begun         Failure                  // where it is begun
}

// begins is how a run begins.
type begins string

const (
	whatever begins = "with whatever it is given" // nothing is said of who calls it, and all of that can be opened
	atStart  begins = "as an entry of the application"
	again    begins = "by itself" // in a circle of calls, of which no run has more than one round
)

// theCallers is, of a value of a run, that those who call its first procedure say what it is.
const theCallers = "the callers"

// ofCallers says whether it is those who call the first procedure that would tell what is shut.
func ofCallers(shut string) bool { return strings.HasPrefix(shut, theCallers) }

// runs is what is known of a model for all runs to one check.
type runs struct {
	of      *model.Model
	check   model.Check
	room    int64                     // the bytes that a run may take, by its own count, which knows its values and blocks alone
	full    func() bool               // whether the memory of the program is used up, whatever was counted; nil: nobody says it
	into    [][]call                  // the calls of each procedure
	back    map[[2]int]bool           // the calls, by who calls whom, that close a circle
	rank    []int                     // of a procedure: one that leads to the check comes before those it calls, but by back
	writes  []map[int]bool            // the states that each procedure changes, or what it calls or starts; None: any may be changed
	later   []map[int]bool            // of these, those that may change after it came back too
	holds   []Domain                  // of each state what it may hold
	started map[int]bool              // the procedures that a step starts as another actor
	reached []bool                    // the application comes to it
	returns []returning               // of each procedure
	without map[[2]int]map[int]bool   // see writtenBy
	alone   map[int]bool              // the states that nothing changes but the steps of the run that has them (aloneIn)
	leads   map[int]bool              // the procedures whose callers are opened
	opened  map[string]bool           // the calls that are opened, by their frame and place in it
	ended   *ended                    // of a check that what is begun is ended; nil of any other
	about   []map[int]bool            // of such a check and each procedure, the values that are about what is begun (aboutIt); nil until asked
	steps   []map[model.Position]bool // likewise the steps that are about it
	parted  []map[bool][]bool         // likewise, by whether the procedure leads on to the check, of each block whether its ways part what matters (parts)
}

type call struct {
	from, block, step, run int
	starts                 bool
}

// returning is how control leaves a procedure, whatever it is given.
type returning struct {
	leaves  bool // it may come back
	raises  bool
	quits   bool
	refuses bool // whether it comes back is decided by what the model has
}

// within is the runs with what says that no more memory is to be had.
func (r *runs) within(full func() bool) *runs {
	r.full = full
	return r
}

func prepared(m *model.Model, c model.Check, room int64) *runs {
	n := len(m.Procedures)
	r := &runs{of: m, check: c, room: room, into: make([][]call, n), back: map[[2]int]bool{}, rank: make([]int, n), writes: make([]map[int]bool, n), later: make([]map[int]bool, n),
		holds: make([]Domain, len(m.State)), started: map[int]bool{}, reached: make([]bool, n), returns: make([]returning, n), without: map[[2]int]map[int]bool{}, leads: map[int]bool{}, opened: map[string]bool{}}
	for from, p := range m.Procedures {
		for b, block := range p.Blocks {
			for s, st := range block.Steps {
				for i, to := range st.Runs {
					if to.Procedure != model.None {
						r.into[to.Procedure] = append(r.into[to.Procedure], call{from: from, block: b, step: s, run: i, starts: st.Does == model.Start})
						r.started[to.Procedure] = r.started[to.Procedure] || st.Does == model.Start
					}
				}
			}
		}
	}
	r.alone = r.aloneIn()
	for i := range m.Procedures {
		r.writes[i], r.later[i] = r.writtenBy(i, model.None), r.changedLater(i)
	}
	r.whatStatesHold()
	r.comesTo()
	r.orders(c.At[0].Procedure)
	r.howTheyReturn()
	if c.Form == model.CheckEnded || c.Form == model.CheckApart {
		r.ended = asksEnded(m, c)
	}
	return r
}

// whatStatesHold fills holds: the one domain that every read of the state has, or that of anything.
func (r *runs) whatStatesHold() {
	read := map[int]bool{}
	for i, is := range r.of.State {
		r.holds[i] = is.Is
	}
	for _, p := range r.of.Procedures {
		for _, st := range steps(p) {
			if st.Does != model.Read || st.On == model.None || st.Value == model.None {
				continue
			}
			is := p.Values[st.Value].Is
			if read[st.On] && !r.holds[st.On].Same(is) {
				is = anything
			}
			r.holds[st.On], read[st.On] = is, true
		}
	}
}

// comesTo fills reached: what begins from outside, what the graph says is reached, and what these call.
func (r *runs) comesTo() {
	var next []int
	add := func(i int) {
		if !r.reached[i] {
			r.reached[i] = true
			next = append(next, i)
		}
	}
	for i, p := range r.of.Procedures {
		if p.Reached || r.enters(i) {
			add(i)
		}
	}
	for ; len(next) > 0; next = next[1:] {
		for _, st := range steps(r.of.Procedures[next[0]]) {
			for _, to := range st.Runs {
				if to.Procedure != model.None {
					add(to.Procedure)
				}
			}
		}
	}
}

// enters says whether the procedure is an entry of the application.
func (r *runs) enters(i int) bool {
	return slices.ContainsFunc(r.of.Procedures[i].Begins, func(b model.Begin) bool { return b.Open == model.None })
}

// others is, in Model.Open, who calls the procedure besides those of the model and gives it what is not known; None for nobody.
func (r *runs) others(i int) int {
	p := r.of.Procedures[i]
	for _, b := range p.Begins {
		if p.Callers == model.None && b.Open != model.None {
			return b.Open
		}
	}
	return p.Callers
}

func steps(p *model.Procedure) []model.Step {
	var out []model.Step
	for _, b := range p.Blocks {
		out = append(out, b.Steps...)
	}
	return out
}

// orders fills rank and back, from the procedure of the check up to all that lead to it.
func (r *runs) orders(at int) {
	type visit struct{ of, next int }
	const (
		open = iota + 1
		done
	)
	state, last := make([]int, len(r.into)), 0
	stack := []visit{{of: at}}
	state[at] = open
	for len(stack) > 0 {
		v := &stack[len(stack)-1]
		if v.next == len(r.into[v.of]) {
			state[v.of], r.rank[v.of] = done, last
			last++
			stack = stack[:len(stack)-1]
			continue
		}
		from := r.into[v.of][v.next].from
		v.next++
		switch state[from] {
		case open:
			r.back[[2]int{from, stack[len(stack)-1].of}] = true
		case done:
		default:
			state[from] = open
			stack = append(stack, visit{of: from})
		}
	}
}

// howTheyReturn fills returns: from nothing on, for one that only calls itself does not come back.
func (r *runs) howTheyReturn() {
	for more := true; more; {
		more = false
		for i, p := range r.of.Procedures {
			if is := r.returnsOf(p); is != r.returns[i] {
				r.returns[i], more = is, true
			}
		}
	}
}

func (r *runs) returnsOf(p *model.Procedure) (out returning) {
	seen := map[int]bool{0: true}
	for next := []int{0}; len(next) > 0; next = next[1:] {
		b := p.Blocks[next[0]]
		stops := len(b.Steps) // the step from which control does not go on
		for s, st := range b.Steps {
			if st.Does != model.Enter {
				continue
			}
			passes := false
			for _, to := range st.Runs {
				if to.Procedure == model.None || to.Open != model.None {
					passes = true
				}
				if to.Procedure != model.None {
					of := r.returns[to.Procedure]
					passes, out.refuses = passes || of.leaves, out.refuses || of.refuses || !of.leaves
				}
			}
			if !passes {
				stops = s
				break
			}
		}
		out.refuses = out.refuses || b.Ends != ""
		for _, w := range b.Ways {
			if w.At == model.None && stops < len(b.Steps) || w.At > stops {
				continue
			}
			out.refuses = out.refuses || (w.Kind == model.Raise || w.Kind == model.Quit) && (w.At == model.None || w.Sure)
			switch {
			case w.To != model.None && !seen[w.To]:
				seen[w.To] = true
				next = append(next, w.To)
			case w.To != model.None:
			case w.Kind == model.Raise:
				out.raises = true
			case w.Kind == model.Quit:
				out.quits = true
			default:
				out.leaves = true
			}
		}
	}
	return out
}

// writtenBy are the states that the procedure changes, or what it calls or starts, but for what is done in a run of the
// procedure without.
func (r *runs) writtenBy(i, without int) map[int]bool {
	if out, is := r.without[[2]int{i, without}]; is {
		return out
	}
	out := map[int]bool{}
	r.without[[2]int{i, without}] = out
	if i == without {
		return out
	}
	for _, p := range r.below(i, without) {
		for _, st := range steps(r.of.Procedures[p]) {
			if changes(st) && !r.alone[st.On] {
				out[st.On] = true
			}
			for _, to := range st.Runs {
				for _, s := range to.Changes {
					out[s] = true
				}
			}
		}
	}
	return out
}

// below are the procedure and all that it calls or starts, but without.
func (r *runs) below(i, without int) []int {
	seen, out := map[int]bool{i: true, without: true}, []int{i}
	for n := 0; n < len(out); n++ {
		for _, st := range steps(r.of.Procedures[out[n]]) {
			for _, to := range st.Runs {
				if to.Procedure != model.None && !seen[to.Procedure] {
					seen[to.Procedure] = true
					out = append(out, to.Procedure)
				}
			}
		}
	}
	return out
}

// changedLater are the states that may change after the procedure came back: what a call that is not followed starts, or a
// procedure that is started, changes them.
func (r *runs) changedLater(i int) map[int]bool {
	out := map[int]bool{}
	for _, p := range r.below(i, model.None) {
		for _, st := range steps(r.of.Procedures[p]) {
			for _, to := range st.Runs {
				maps.Copy(out, r.startedBy(st, to))
			}
		}
	}
	return out
}

// startedBy are the states that what the step starts changes, or may start and change where it is not followed.
func (r *runs) startedBy(st model.Step, to model.Run) map[int]bool {
	out := map[int]bool{}
	for _, s := range to.Changes {
		out[s] = true
	}
	if st.Does == model.Start && to.Procedure != model.None {
		maps.Copy(out, r.writtenBy(to.Procedure, model.None))
	}
	return out
}

// above are the procedure and all that lead to it.
func (r *runs) above(i int) []int {
	seen, out := map[int]bool{i: true}, []int{i}
	for n := 0; n < len(out); n++ {
		for _, c := range r.into[out[n]] {
			if !seen[c.from] {
				seen[c.from] = true
				out = append(out, c.from)
			}
		}
	}
	return out
}

// onTheWay are the procedures of a run from the first on that lead to the check, in the order in which it comes to them.
func (r *runs) onTheWay(first int) []int {
	out := []int{first}
	for n := 0; n < len(out); n++ {
		for _, st := range steps(r.of.Procedures[out[n]]) {
			for _, to := range st.Runs {
				if r.leadsOn(out[n], to.Procedure) && !slices.Contains(out, to.Procedure) {
					out = append(out, to.Procedure)
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b int) int { return r.rank[a] - r.rank[b] })
	return out
}

func (r *runs) leadsOn(from, to int) bool { return r.leads[to] && !r.back[[2]int{from, to}] }

// meanwhile are the states that may change at any time while a run goes on. Of those of shut that is so for all that the run
// knows: who called its first procedure may tell more. Those of beside do change so: who changes them is known to run then.
func (r *runs) meanwhile(first int, way []int, by begins) (always, shut, beside map[int]bool) {
	always, shut, beside = map[int]bool{}, map[int]bool{}, map[int]bool{}
	add := func(to map[int]bool, i int) {
		for s := range r.writes[i] {
			if s != model.None && r.of.State[s].Run {
				// A run of the function that declares the variable has another one.
				home := slices.IndexFunc(r.of.Procedures, func(p *model.Procedure) bool { return p.Of.Key == r.of.State[s].Of.Key })
				if slices.Contains(way, home) && !r.writtenBy(i, home)[s] || !slices.Contains(way, home) && r.writtenOnce(s) {
					continue
				}
			}
			to[s] = true
		}
	}
	for i, p := range r.of.Procedures {
		once := len(p.Begins) > 0
		if r.started[i] || slices.ContainsFunc(p.Begins, func(b model.Begin) bool { return b.Again && b.Open == model.None }) {
			add(beside, i)
		}
		switch {
		case r.started[i], p.Callers != model.None && r.unasked(i) == "", slices.ContainsFunc(p.Begins, func(b model.Begin) bool { return b.Again || b.Open != model.None }):
			add(always, i)
		case once && (i != first || by != atStart):
			add(shut, i)
		}
	}
	for _, p := range r.of.Procedures {
		for _, st := range steps(p) {
			for _, to := range st.Runs {
				if st.Does == model.Start {
					maps.Copy(always, r.startedBy(st, to))
					maps.Copy(beside, r.startedBy(st, to))
				} else if by != atStart { // it may be called before
					maps.Copy(shut, r.startedBy(st, to))
				}
			}
		}
	}
	// Who starts another goes on meanwhile, and so does who called that: in the runs that are on the way, so what these write from then
	// on of their own variables is written to those that the started one has.
	for _, i := range way {
		if slices.ContainsFunc(r.into[i], func(c call) bool { return c.starts && slices.Contains(way, c.from) }) {
			add(always, first)
			add(beside, first)
			for _, p := range r.above(i) {
				for _, c := range r.into[p] {
					if slices.Contains(way, p) && slices.Contains(way, c.from) {
						own := r.ownAfter(c)
						maps.Copy(always, own)
						maps.Copy(beside, own)
					}
				}
			}
			if by != atStart {
				for _, p := range r.above(first) {
					add(shut, p)
				}
			}
		}
	}
	if by != atStart {
		for _, i := range r.above(first) {
			if r.started[i] {
				for _, p := range r.above(i) {
					add(shut, p)
				}
			}
		}
	}
	if by == again { // that it is called by itself is all there is to know
		maps.Copy(always, shut)
	}
	// Of these it is only not asked yet who calls them.
	for i := range r.of.Procedures {
		if r.unasked(i) != "" {
			add(shut, i)
		}
	}
	return always, shut, beside
}

// ownAfter are the variables of the procedure that makes the call that may be written after it: by a later step, or by what one runs.
func (r *runs) ownAfter(c call) map[int]bool {
	p, out := r.of.Procedures[c.from], map[int]bool{}
	from := func(b, s int) {
		for _, st := range p.Blocks[b].Steps[s:] {
			if changes(st) {
				out[st.On] = true
			}
			for _, to := range st.Runs {
				maps.Copy(out, r.startedBy(st, to))
				if to.Procedure != model.None {
					maps.Copy(out, r.writes[to.Procedure])
				}
			}
		}
	}
	from(c.block, c.step+1)
	seen, next := map[int]bool{}, []int{c.block}
	for n := 0; n < len(next); n++ {
		for _, w := range p.Blocks[next[n]].Ways {
			if w.To != model.None && !seen[w.To] {
				seen[w.To], next = true, append(next, w.To)
				from(w.To, 0)
			}
		}
	}
	maps.DeleteFunc(out, func(s int, _ bool) bool {
		return s == model.None || !r.of.State[s].Run || r.of.State[s].Of.Key != p.Of.Key
	})
	return out
}

// unasked is what tells who calls the procedure where the model was not asked for that yet, "" where it was.
func (r *runs) unasked(i int) string {
	if who := r.of.Procedures[i].Callers; who != model.None {
		return r.of.Open[who].More
	}
	return ""
}

// aloneIn are the states that each run of a procedure has for itself, as whether a call is registered to run when it is left. Such
// a one begins with a value; a variable does not, and by a reference to it others may change it.
func (r *runs) aloneIn() map[int]bool {
	out := map[int]bool{}
	for s, of := range r.of.State {
		out[s] = of.Run && of.First != ""
	}
	return out
}

// writtenOnce says of a variable of a run of a function that it has one value for all who read it: one step gives it, in no
// loop, and before that it has none.
func (r *runs) writtenOnce(state int) bool {
	writes := 0
	for _, p := range r.of.Procedures {
		for _, b := range p.Blocks {
			for _, st := range b.Steps {
				if changes(st) && (st.On == state || st.On == model.None) {
					writes++
					if st.Does != model.Write || p.Of.Key != r.of.State[state].Of.Key || inLoop(p) {
						writes++
					}
				}
				for _, to := range st.Runs {
					if slices.Contains(to.Changes, state) || slices.Contains(to.Changes, model.None) {
						writes++
					}
				}
			}
		}
	}
	return writes == 1 && r.of.State[state].First == ""
}

// inLoop says whether the procedure has a loop.
func inLoop(p *model.Procedure) bool {
	return slices.ContainsFunc(p.Blocks, func(b model.Block) bool {
		return slices.ContainsFunc(b.Ways, func(w model.Way) bool { return w.Kind == model.Back })
	})
}

// changedBy are the states that what the call runs may change.
func (r *runs) changedBy(to model.Run) map[int]bool {
	out := map[int]bool{}
	for _, s := range to.Changes {
		out[s] = true
	}
	if to.Procedure != model.None {
		maps.Copy(out, r.writes[to.Procedure])
	}
	return out
}

func changes(st model.Step) bool {
	switch st.Does {
	case model.Read, model.Make, model.Use, model.Enter, model.Start, model.Wait:
		return false
	}
	return true
}

// cut cuts out the run that begins with the procedure.
func (r *runs) cut(first int, by begins) *run {
	p, way := r.of.Procedures[first], r.onTheWay(first)
	out := &running{runs: r, run: &run{Function: &Function{Name: p.Of.Name, Language: p.Language, Complete: true}, from: p, reachNotKnown: !r.reached[first], shut: map[string]bool{}, more: map[string]string{}, rounds: map[string]bool{}, afterRound: map[string]bool{}, byCall: map[string]model.Subject{}},
		by: by, first: first, held: map[held2]int{}, lengths: map[int]int{}, into: map[int][]arrival{}, equal: map[[2]int]int{}, nothing: none}
	out.always, out.apart, out.beside = r.meanwhile(first, way, by)
	from := arrival{Way: Way{From: Nowhere, When: Always}, memory: memory{alone: r.alone}}
	if r.ended != nil {
		from.memory.kept = out.notHeld()
	}
	for k, v := range p.Takes {
		of := p.Values[v]
		in := Value{Does: Parameter, Of: of.Is, Name: of.Of.Name, Source: "Param", Position: k, Places: placesOf(of.Of.Place), Entry: by == atStart}
		switch by {
		case whatever:
			in.Open, in.shut = open(of.Of, model.GivenFirst), theCallers
			if others := r.others(first); others != model.None {
				in.Open = &r.of.Open[others]
				out.tells(theCallers, in.Open.More)
			}
			out.shut[theCallers] = true
		case again:
			in.Does, in.Open = Unknown, open(of.Of, model.CalledAgain)
		case atStart:
			in.Open = open(of.Of, model.GivenNothing) // any other value may come from outside
		}
		from.takes = append(from.takes, out.add(in))
	}
	out.into[first] = []arrival{from}
	for _, i := range way {
		if from := out.into[i]; len(from) > 0 {
			f := &frame{running: out, p: r.of.Procedures[i], number: i, onTheWay: true, key: strconv.Itoa(i)}
			f.goes(from)
			if r.ended != nil && i == r.ended.level && out.grew == nil {
				f.out()
			}
		}
	}
	return out.run
}

// running is a run as it is cut out.
type running struct {
	*runs
	*run
	by      begins
	first   int
	always  map[int]bool      // the states that may change at any time, whatever is done here; None: any may
	apart   map[int]bool      // those of which that is so for all that this run knows
	beside  map[int]bool      // the states that something changes of which it is known that it runs meanwhile
	held    map[held2]int     // of each object the states when the run begins, those that were read
	lengths map[int]int       // of a collection that keeps its length, how many elements it has
	into    map[int][]arrival // into each procedure on the way
	size    int64
	looked  int64          // the size when it was last looked whether there is room
	equal   map[[2]int]int // whether two are one, by the two
	nothing int            // the constant that is no value, once it is used
}

func (r *running) add(v Value) int {
	r.Values = append(r.Values, v)
	r.takes(int64(reflect.TypeFor[Value]().Size()) + int64(len(v.Args))*int64(reflect.TypeFor[int]().Size()))
	return len(r.Values) - 1
}

// takes counts the bytes of the run; a run without room for more grows no further.
func (r *running) takes(bytes int64) { r.size += bytes }

// lookEach is after how many more bytes a run looks within a block whether there is room: one where many ways meet may take most of it.
const lookEach = 1 << 20

// ends says whether the run has no more room, by its own count or for the program: it then ends, in this procedure.
func (f *frame) ends() bool {
	f.looked = f.size
	if f.size <= f.room && (f.full == nil || !f.full()) {
		return false
	}
	if f.grew == nil {
		f.grew = f.p
	}
	return true
}

func open(of model.Subject, why model.Reason) *model.Open {
	return &model.Open{Form: model.AValue, About: []model.Subject{of}, Reason: why, Why: string(why)}
}

// memory is what is known of the states where control is.
type memory struct {
	is   map[held2]int  // of an object the value that a state of it holds
	lost map[int]loss   // of a state, or with None of all, what changed it last in a way that is not known
	ever map[int]string // the states that may change at any time from here on, with what is not opened that would tell more
	// read is of an object the value that a state of it was read to have where nothing was called, started or written since: what others
	// may change is the same as long as they do not change it just then.
	read map[held2]int
	// mine are the objects that were made in this run and that nobody else can have yet: nothing was called or started since, and no
	// value was put where another may find it. What such an object holds nobody else changes.
	mine  map[int]bool
	alone map[int]bool // see runs
	kept  kept         // of a check that what is begun is ended
}

type held2 struct{ state, object int }

// loss is why it is not known what a state holds, and what would tell it: "" where nothing in the model would.
type loss struct {
	why  model.Reason
	open *model.Open
	shut string
}

func (m memory) clone() memory {
	return memory{is: maps.Clone(m.is), lost: maps.Clone(m.lost), ever: maps.Clone(m.ever), read: maps.Clone(m.read), mine: maps.Clone(m.mine), alone: m.alone, kept: m.kept}
}

// forget gives the memory without what is known of the states, or with None among them of all.
func (m memory) forget(states map[int]bool, by loss) memory {
	if len(states) == 0 {
		return m
	}
	out := m.clone()
	maps.DeleteFunc(out.is, func(at held2, _ int) bool { return states[at.state] || states[model.None] && !m.alone[at.state] })
	if out.lost == nil || states[model.None] {
		out.lost = map[int]loss{}
	}
	for s := range states {
		if s == model.None || !states[model.None] {
			out.lost[s] = by
		}
	}
	return out
}

// mayChange gives the memory where the states may change at any time from here on; shut is what is not opened that would tell more.
func (m memory) mayChange(states map[int]bool, shut string) memory {
	if len(states) == 0 {
		return m
	}
	out := m.clone()
	if out.ever == nil {
		out.ever = map[int]string{}
	}
	for s := range states {
		if before, may := out.ever[s]; !may || before != "" {
			out.ever[s] = shut
		}
	}
	return out
}

// arrival is a way by which control comes to a block, with what the states hold then.
type arrival struct {
	Way
	memory memory
	number int   // of the way, among those into the block in the model
	takes  []int // where it comes to a procedure
	gives  []int // where it leaves one
	kind   model.WayKind
	fails  model.Subject // of a Raise, the call that fails, where it leaves straight from there
}

// frame is one run of a procedure within the run.
type frame struct {
	*running
	p        *model.Procedure
	number   int
	key      string // what tells it from the other frames, of this run and of the next
	above    *frame // who called it, where it is not on the way
	onTheWay bool   // it leads on to the check
	values   map[int]int
	leftOut  map[int]int  // the truths that decide a way and are not about what the check asks, each as the one that is not known
	apiece   map[int]bool // the values that each use has of its own, see differs
	takes    []int
	into     [][]arrival
	at       []int // of a block of the procedure that of the run; None where control is not there yet
	loops    []bool
	heads    map[int]kept // of a loop's head what is held there
	leaves   []arrival
}

func (f *frame) on(procedure int) bool {
	for ; f != nil; f = f.above {
		if f.number == procedure {
			return true
		}
	}
	return false
}

// goes follows the procedure from its entry. On the way to the check it ends there, for nothing matters after it.
func (f *frame) goes(from []arrival) {
	numbers := make([]int, len(f.p.Blocks))
	ways := make([][]model.Into, len(f.p.Blocks))
	number := map[[2]int]int{} // of a way of a block
	for b, block := range f.p.Blocks {
		for i, w := range block.Ways {
			if w.To != model.None {
				number[[2]int{b, i}] = numbers[w.To]
				numbers[w.To]++
				ways[w.To] = append(ways[w.To], model.Into{From: b, Edge: i, Raises: w.At != model.None})
			}
		}
	}
	order := model.Ordered(ways)
	if order.Tangled != model.None {
		f.Complete = false
		f.Gaps = append(f.Gaps, Gap{Reason: "a loop that control enters by more than one block", Place: f.p.Of.Place})
	}
	f.values, f.apiece, f.into, f.at, f.loops = map[int]int{}, map[int]bool{}, make([][]arrival, len(f.p.Blocks)), slices.Repeat([]int{none}, len(f.p.Blocks)), make([]bool, len(f.p.Blocks))
	f.heads = map[int]kept{}
	f.into[0] = from
	own := map[int]bool{} // each run of it has its own
	for s, of := range f.of.State {
		if of.Run && of.Of.Key == f.p.Of.Key {
			own[s] = true
		}
	}
	for i := range from {
		from[i].memory = from[i].memory.forget(own, loss{why: model.NoneGiven})
		for s := range own {
			if first := f.of.State[s].First; first != "" {
				if from[i].memory.is == nil {
					from[i].memory.is = map[held2]int{}
				}
				from[i].memory.is[held2{s, none}] = f.add(Value{Does: Constant, Of: f.of.State[s].Is, Constant: first})
			}
		}
		if f.ended != nil && f.onTheWay && f.number == f.ended.level {
			from[i].memory.kept = f.notHeld()
		}
	}
	for _, b := range order.Sequence() {
		if len(f.into[b]) == 0 {
			continue
		}
		if f.ends() {
			return
		}
		here := f.block(f.p.Blocks[b], f.into[b])
		f.at[b] = here
		if b == 0 {
			f.taken(here, from)
		}
		now := f.together(here, f.into[b])
		if loop := order.Loop(b); loop != nil {
			f.loops[b] = true
			now.read, now.mine = nil, nil
			now.kept = f.atHead(loop, now.kept)
			f.heads[b] = now.kept
			for in := range loop {
				for s, st := range f.p.Blocks[in].Steps {
					if changes(st) {
						now = now.forget(map[int]bool{st.On: true}, loss{why: model.LeftByLoop})
					}
					for n, to := range st.Runs {
						now = f.forget(now, f.changedBy(to), loss{why: model.LeftByLoop}).mayChange(f.mayStart(st, to), f.unopened(in, s, n, to))
					}
				}
			}
		}
		leave := func(i int, a arrival) {
			w := f.p.Blocks[b].Ways[i]
			if w.Kind == model.Raise && w.At != model.None {
				a.fails = f.p.Blocks[b].Steps[w.At].Of
			}
			switch a.kind = w.Kind; {
			case w.To == model.None:
				for _, v := range w.Gives {
					a.gives = append(a.gives, f.value(v))
				}
				f.leaves = append(f.leaves, a)
			case !slices.ContainsFunc(order.Back[w.To], func(back model.Into) bool { return back.From == b && back.Edge == i }):
				a.number = number[[2]int{b, i}]
				f.into[w.To] = append(f.into[w.To], a)
			default:
				f.round(a.From, w.To, a)
			}
		}
		goesOn := true
		for s := range f.p.Blocks[b].Steps {
			at := model.Position{Procedure: f.number, Block: b, Step: s}
			st := f.p.Blocks[b].Steps[s]
			if f.onTheWay && f.ended == nil && f.check.At[0] == at {
				f.stands(here, st)
				return
			}
			if f.onTheWay {
				f.leadOn(here, now, st)
			}
			if here, now, goesOn = f.does(b, s, here, now, leave); !goesOn {
				break
			}
		}
		if !goesOn {
			continue
		}
		for i, w := range f.p.Blocks[b].Ways {
			if w.At == model.None && (w.Kind != model.Back || f.ended != nil) {
				leave(i, arrival{Way: f.wayOf(b, here, w), memory: now})
			}
		}
	}
}

// taken makes the parameters: where several calls lead to the procedure, each is what the one passes by which control came.
func (f *frame) taken(here int, from []arrival) {
	for k, v := range f.p.Takes {
		of := f.p.Values[v]
		if len(from) == 1 {
			f.takes = append(f.takes, from[0].takes[k])
			continue
		}
		var each []int
		for _, a := range from {
			each = append(each, a.takes[k])
		}
		f.takes = append(f.takes, f.meet(here, each, of.Of, of.Is))
	}
}

// way is a way of the model that leaves from the block of the run.
func (f *frame) way(from int, w model.Way) Way {
	out := Way{From: from, When: Always, Is: w.Is, MayRaise: !w.Sure}
	if w.When != model.None {
		of := f.p.Values[w.When].Of
		out.When = f.as(f.value(w.When), of, truth)
	}
	return out
}

// wayOf is the way that leaves at the end of the block of the procedure. Of a check that what is begun is ended, the truth that decides
// it goes into the run only where it matters for that: it is about what was begun (aboutIt), or the ways that it parts differ in what
// is done with it (parts). Any other is left out, and control may take either way.
func (f *frame) wayOf(block, from int, w model.Way) Way {
	if w.When == model.None || f.ended == nil || f.aboutIt(f.number)[w.When] || f.parts(f.number, block, f.onTheWay) {
		return f.way(from, w)
	}
	return Way{From: from, When: f.besideIt(w.When), Is: w.Is, MayRaise: !w.Sure}
}

// whichWay is why a condition the run leaves out is not known. Other things are not looked at because no check depends on them (what a
// variable holds that others change): those are values, not ways, and a way that needs one of them is not thereby one control can take.
const whichWay = "which way control goes here: nothing that is checked depends on it"

// besideIt is the truth that decides a way where it does not matter for what the check asks: it is not computed. All the ways that
// one truth decides have the same, so that of two that it parts one is taken.
func (f *frame) besideIt(v int) int {
	at, is := f.leftOut[v]
	if !is {
		if f.leftOut == nil {
			f.leftOut = map[int]int{}
		}
		of := f.p.Values[v].Of
		is := open(of, model.NotNeeded)
		is.Why = whichWay
		at = f.unknown(of, truth, is)
		f.leftOut[v] = at
	}
	return at
}

// aboutIt are, of a check that what is begun is ended, the values of the procedure that are about it: what a step gives that begins or
// ends it or may, or that works on one of these or is handed one (the test of the failure that the opening call gives is such a one),
// what a call gives that leads to such a step, what the procedure is given where it may end what another began, and all that is
// computed from these. Only these go into the run as they are: a condition on anything else says
// nothing of whether what was begun is ended, and is left out (frame.besideIt).
func (r *runs) aboutIt(procedure int) map[int]bool {
	if r.about == nil {
		r.about, r.steps = make([]map[int]bool, len(r.of.Procedures)), make([]map[model.Position]bool, len(r.of.Procedures))
	}
	if r.about[procedure] != nil {
		return r.about[procedure]
	}
	e, p, out := r.ended, r.of.Procedures[procedure], map[int]bool{}
	add := func(values ...int) {
		for _, v := range values {
			if v != model.None && !out[v] {
				out[v] = true
			}
		}
	}
	if e.ends[procedure] {
		add(p.Takes...)
	}
	steps := map[model.Position]bool{} // those that are about it
	for more := true; more; {
		more = false
		for b, block := range p.Blocks {
			for n, st := range block.Steps {
				at := model.Position{Procedure: procedure, Block: b, Step: n}
				if steps[at] {
					continue
				}
				if at == e.at || e.about(st) || e.thing && isEnded(st.Does) || st.Open != model.None || out[st.Object] || out[st.Value] ||
					slices.ContainsFunc(st.Runs, func(to model.Run) bool {
						return e.acts(r.of, to) || to.Procedure != model.None && (e.touches[to.Procedure] || e.ends[to.Procedure]) ||
							slices.ContainsFunc(to.Passes, func(v int) bool { return v != model.None && out[v] })
					}) {
					steps[at], more = true, true
					add(st.Value, st.Object)
					for _, to := range st.Runs {
						add(to.Gives...)
						add(to.Raises)
					}
				}
			}
		}
		for v, is := range p.Values {
			if out[v] {
				continue
			}
			by := is.By != nil && steps[model.Position{Procedure: procedure, Block: is.By.Block, Step: is.By.Step}]
			if by || slices.ContainsFunc(is.Args, func(a int) bool { return out[a] }) {
				out[v], more = true, true
			}
		}
	}
	r.about[procedure], r.steps[procedure] = out, steps
	return out
}

// parts says of a block whether its ways part what matters for a check that what is begun is ended: it may be begun where control
// is, and before the ways meet again one of them comes to a step that is about it, or they do not meet before the procedure is left,
// so that one leaves it sooner than the other. Above says that the procedure leads on to the check: there nothing is begun before
// the first step that is about it. Any other procedure is called while it may be begun.
func (r *runs) parts(procedure, block int, above bool) bool {
	if r.parted == nil {
		r.parted = make([]map[bool][]bool, len(r.of.Procedures))
	}
	if r.parted[procedure] == nil {
		r.parted[procedure] = map[bool][]bool{}
	}
	if is := r.parted[procedure][above]; is != nil {
		return is[block]
	}
	p := r.of.Procedures[procedure]
	r.aboutIt(procedure)
	n := len(p.Blocks)
	out := n // where control is when it has left the procedure
	next, about := make([][]int, n+1), make([]bool, n)
	for b, block := range p.Blocks {
		for _, w := range block.Ways {
			to := w.To
			if to == model.None {
				to = out
			}
			if !slices.Contains(next[b], to) {
				next[b] = append(next[b], to)
			}
		}
		if (block.Ends != "" || len(block.Ways) == 0) && !slices.Contains(next[b], out) {
			next[b] = append(next[b], out)
		}
		for s := range block.Steps {
			about[b] = about[b] || r.steps[procedure][model.Position{Procedure: procedure, Block: b, Step: s}]
		}
	}
	reach := func(from []int, but int) []bool {
		seen := make([]bool, n+1)
		for at := slices.Clone(from); len(at) > 0; at = at[1:] {
			if b := at[0]; b != but && !seen[b] {
				seen[b] = true
				at = append(at, next[b]...)
			}
		}
		return seen
	}
	var begun []int
	for b := range p.Blocks {
		if about[b] || !above || r.ended.ends[procedure] {
			begun = append(begun, b)
		}
	}
	may := reach(begun, model.None)
	// after[b] are the blocks that control comes through on every way from b out of the procedure, b too.
	after := make([][]bool, n+1)
	for b := range after {
		after[b] = slices.Repeat([]bool{b != out}, n+1)
		after[b][b] = true
	}
	for more := true; more; {
		more = false
		for b := range n {
			for c := range n + 1 {
				if c == b || !after[b][c] {
					continue
				}
				if slices.ContainsFunc(next[b], func(to int) bool { return !after[to][c] }) {
					after[b][c], more = false, true
				}
			}
		}
	}
	is := make([]bool, n)
	for b := range n {
		if !may[b] || len(next[b]) < 2 {
			continue
		}
		// They meet again at the first block that every way from b comes through: the one from which control comes through all the others.
		meet := out
		for c := range n {
			if c != b && after[b][c] {
				first := true
				for d := range n {
					first = first && (d == b || d == c || !after[b][d] || after[c][d])
				}
				if first {
					meet = c
					break
				}
			}
		}
		if meet == out {
			is[b] = true
			continue
		}
		between := reach(next[b], meet)
		for c := range n {
			is[b] = is[b] || between[c] && about[c] && c != b
		}
		is[b] = is[b] || between[b] && about[b] // a loop back to it
	}
	r.parted[procedure][above] = is
	return is[block]
}

func (f *frame) block(of model.Block, in []arrival) int {
	b := Block{ID: of.ID, Of: f.p.Of.Name}
	if len(of.Steps) > 0 {
		b.Place = of.Steps[0].Of.Place
	}
	for _, a := range in {
		if a.From != Nowhere {
			b.In = append(b.In, a.Way)
		}
	}
	return f.addBlock(b)
}

// splits begins another block of the run where control goes on in one of the model.
func (f *frame) splits(place string, in ...Way) int {
	return f.addBlock(Block{Of: f.p.Of.Name, Place: place, In: in})
}

func (r *running) addBlock(b Block) int {
	r.Blocks = append(r.Blocks, b)
	r.takes(int64(reflect.TypeFor[Block]().Size()) + int64(len(b.In))*int64(reflect.TypeFor[Way]().Size()))
	return len(r.Blocks) - 1
}

// together is what the states hold where the ways come together in the block of the run.
func (f *frame) together(block int, in []arrival) memory {
	if len(in) == 1 {
		return in[0].memory.clone()
	}
	out := memory{is: map[held2]int{}, lost: map[int]loss{}, ever: map[int]string{}, alone: f.alone, kept: f.heldTogether(block, in)}
	out.read = maps.Clone(in[0].memory.read)
	maps.DeleteFunc(out.read, func(at held2, v int) bool {
		return slices.ContainsFunc(in, func(a arrival) bool { is, known := a.memory.read[at]; return !known || is != v })
	})
	out.mine = maps.Clone(in[0].memory.mine)
	maps.DeleteFunc(out.mine, func(at int, _ bool) bool {
		return slices.ContainsFunc(in, func(a arrival) bool { return !a.memory.mine[at] })
	})
	known := map[held2]bool{}
	for _, a := range in {
		for at := range a.memory.is {
			known[at] = true
		}
		for s, shut := range a.memory.ever {
			if before, may := out.ever[s]; !may || before != "" {
				out.ever[s] = shut
			}
		}
		for s, by := range a.memory.lost {
			if _, is := out.lost[s]; !is {
				out.lost[s] = by
			}
		}
	}
	for _, at := range slices.SortedFunc(maps.Keys(known), func(x, y held2) int { return cmp.Or(x.state-y.state, x.object-y.object) }) {
		if f.size-f.looked > lookEach && f.ends() {
			break // the run is not whole, and nothing is read from it
		}
		each, of := make([]int, len(in)), f.of.State[at.state]
		for i, a := range in {
			each[i] = f.holding(at, a.memory)
		}
		is := f.Values[each[0]].Of
		if slices.ContainsFunc(each, func(v int) bool { return !f.Values[v].Of.Same(is) }) {
			is = anything
		}
		out.is[at] = f.meet(block, each, of.Of, is)
	}
	return out
}

// holding is what the state of the object holds where nothing else changes it.
func (f *frame) holding(at held2, now memory) int {
	if v, known := now.is[at]; known {
		return v
	}
	of, is := f.of.State[at.state], f.holds[at.state]
	by, lost := now.lost[at.state]
	if !lost && !f.alone[at.state] {
		by, lost = now.lost[model.None]
	}
	if lost {
		why := by.open
		if why == nil {
			why = open(of.Of, by.why)
		}
		return f.lies(by.shut, f.unknown(of.Of, is, why))
	}
	v, known := f.held[at]
	if !known {
		v = f.lies(f.givenWith(at), f.unknown(of.Of, is, open(of.Of, model.FirstHeld)))
		f.held[at] = v
	}
	return v
}

// givenWith is what tells more of what the state of the object holds when the run begins, "" where nothing does. Who calls gives it together
// with the object. An object that the run itself comes upon, as an element or what a call gives, is known to nobody who calls: more of
// what it holds is told by what gives the object, and by nothing where that is not known.
func (r *running) givenWith(at held2) string {
	switch {
	case at.object != none:
	case r.of.State[at.state].Once: // the type itself has it, and is made ready before any of its functions runs: not by who calls them
		return ""
	default:
		return r.before(at.state)
	}
	shut, seen := "", map[int]bool{at.object: true}
	for next := []int{at.object}; len(next) > 0; next = next[1:] {
		v := r.Values[next[0]]
		if v.Does == Parameter || ofCallers(v.shut) {
			return r.before(at.state)
		}
		shut = cmp.Or(shut, v.shut)
		for _, a := range v.Args {
			if !seen[a] {
				seen[a] = true
				next = append(next, a)
			}
		}
	}
	return shut
}

// before is what tells more of what the state holds when the run begins, "" where nothing does.
func (r *running) before(state int) string {
	if r.by != whatever {
		return ""
	}
	if more := r.unasked(r.first); more != "" {
		r.tells(theCallers, more)
		return theCallers
	}
	name := model.Before(r.first, state)
	shut := theCallers + ": " + name
	if slices.Contains(r.from.Before, state) {
		r.tells(shut, name)
	}
	return shut
}

// apartFrom is what tells more of who changes the state while the run goes on, "" where nothing does.
func (r *running) apartFrom(state int) string {
	if r.by == whatever && r.unasked(r.first) != "" {
		return r.before(state)
	}
	for i := range r.of.Procedures {
		if more := r.unasked(i); more != "" && (r.writes[i][state] || r.writes[i][model.None]) {
			r.tells(more, more)
			return more
		}
	}
	return r.before(state)
}

// tells says what the model has to be asked for before what is shut can be opened, "" for nothing.
func (r *running) tells(shut, more string) {
	if more != "" {
		r.more[shut] = more
	}
}

// lies says of a value that it is not known because of what is not opened.
func (r *running) lies(shut string, v int) int {
	if r.Values[v].shut = shut; shut != "" {
		r.shut[shut] = true
	}
	return v
}

// meet is the value that has one for each way into the block of the run.
func (f *frame) meet(block int, each []int, of model.Subject, is Domain) int {
	if !slices.ContainsFunc(each, func(v int) bool { return v != each[0] }) {
		return each[0]
	}
	args := make([]int, len(each))
	for i, v := range each {
		args[i] = f.as(v, of, is)
	}
	return f.add(Value{Does: Meet, Of: is, Args: args, Block: block, Name: of.Name, Places: placesOf(of.Place)})
}

// as is the value as one of the domain; what it is then is not known where it is none.
func (f *frame) as(v int, of model.Subject, is Domain) int {
	j := joining{Function: f.Function}
	if as, ok := j.as(v, is); ok {
		return as
	}
	return f.unknown(of, is, open(of, model.NoneGiven))
}

func (f *frame) unknown(of model.Subject, is Domain, why *model.Open) int {
	f.running.takes(int64(reflect.TypeFor[model.Open]().Size() + reflect.TypeFor[model.Subject]().Size())) // most have a reason of their own
	return f.add(Value{Does: Unknown, Of: is, Name: of.Name, Source: of.Type, ID: of.ID, Places: placesOf(of.Place), Open: why})
}

// value is the value of the procedure in the run.
func (f *frame) value(v int) int {
	at, is := f.values[v]
	switch {
	case f.apiece[v] && is:
		return f.add(f.Values[at])
	case f.apiece[v]:
		of, several := f.p.Values[v], 0
		for _, a := range of.Args {
			if f.apiece[a] {
				several++
			}
		}
		if several > 1 { // each of them would be made once more at each use, and what is made of those again
			return f.unknown(of.Of, of.Is, open(of.Of, model.ReadAgain))
		}
		return f.made(v)
	case !is:
		at = f.made(v)
		f.values[v] = at
	}
	return at
}

// differs says that the value, which a step before gave too, is not the same now. The graph has one value for both reads, and
// does not say of a use which of them it is of: so each use has one of its own that is not known, and so has all that is made
// of it.
func (f *frame) differs(v, now int) {
	why := f.Values[now].Open
	if why == nil {
		why = open(f.p.Values[v].Of, model.ReadAgain)
	}
	rests := map[int]bool{v: true}
	for more := true; more; {
		more = false
		for w, of := range f.p.Values {
			if !rests[w] && slices.ContainsFunc(of.Args, func(a int) bool { return rests[a] }) {
				rests[w], more = true, true
			}
		}
	}
	for w := range rests {
		f.apiece[w] = true
		delete(f.values, w)
	}
	f.values[v] = f.lies(f.Values[now].shut, f.unknown(f.p.Values[v].Of, f.p.Values[v].Is, why))
}

func (f *frame) made(v int) int {
	of := f.p.Values[v]
	not := func(why model.Reason) int { return f.unknown(of.Of, of.Is, open(of.Of, why)) }
	switch of.Does {
	case model.Unknown:
		return f.unknown(of.Of, of.Is, &f.of.Open[of.Open])
	case model.Parameter:
		if i := slices.Index(f.p.Takes, v); i >= 0 {
			return f.as(f.takes[i], of.Of, of.Is)
		}
		return not(model.NoneGiven)
	case model.Default:
		return f.add(Value{Does: Default, Of: of.Is, Name: of.Of.Name, Source: of.Of.Type, ID: of.Of.ID, Places: placesOf(of.Of.Place)})
	case model.OfStep:
		return not(model.NoneGiven) // of a step that is not on this way
	case model.Constant:
		if of.Constant == model.Nothing && of.Is.Kind == Other {
			return f.noValue()
		}
		if of.Constant == model.Nothing && of.Is.Kind == NoNumber { // a text that reads so is something
			return not(model.NoneGiven)
		}
		return f.add(Value{Does: Constant, Of: of.Is, Constant: of.Constant})
	case model.Meet:
		in := f.into[of.Block]
		switch {
		case f.at[of.Block] == none:
			return not(model.NoneGiven)
		case f.loops[of.Block]:
			return f.leftByLoop(v)
		}
		var each []int
		for _, a := range in {
			each = append(each, f.value(of.Args[a.number]))
		}
		return f.meet(f.at[of.Block], each, of.Of, of.Is)
	case model.Cast:
		if of.Open == model.None {
			return f.as(f.value(of.Args[0]), of.Of, of.Is)
		}
		return f.unknown(of.Of, of.Is, &f.of.Open[of.Open])
	case model.KeyOf:
		if len(of.Args) == 1 {
			return not(model.NotInRun)
		}
		return f.add(Value{Does: KeyOf, Of: of.Is, Args: []int{f.value(of.Args[1]), f.value(of.Args[2])}, Name: of.Of.Name, Source: of.Of.Type, ID: of.Of.ID, Places: placesOf(of.Of.Place)})
	case model.Length:
		if of.Open == model.None {
			return f.length(f.value(of.Args[0]), of)
		}
	case model.Refer, model.Same:
		return not(model.NotInRun)
	}
	args := make([]int, 0, len(of.Args))
	for _, a := range of.Args {
		args = append(args, f.value(a))
	}
	if of.Does == model.Eq && slices.ContainsFunc(of.Args[1:], func(a int) bool { return f.p.Values[a].Constant == model.Nothing && f.p.Values[a].Is.Kind == Other }) {
		is := Value{Does: IsNothing, Of: of.Is, Args: args[:1], Name: of.Of.Name, Source: of.Of.Type, ID: of.Of.ID, Places: placesOf(of.Of.Place)}
		if f.ended != nil {
			return f.isNothing(is)
		}
		return f.add(is)
	}
	var why *model.Open
	if of.Open != model.None {
		why = &f.of.Open[of.Open]
	}
	return f.add(Value{Does: of.Does, Of: of.Is, Args: args, Open: why, Overflow: of.Overflow, Name: of.Of.Name, Source: of.Of.Type, ID: of.Of.ID, Places: placesOf(of.Of.Place)})
}

// stands puts the check where control is.
func (f *frame) stands(here int, st model.Step) {
	truth := f.p.Values[f.check.If]
	f.Place = Failure{ID: st.Of.ID, Place: st.Of.Place, Block: here, Past: len(f.Blocks[here].Runs), If: f.value(f.check.If)}
	args := make([]int, len(truth.Args))
	for i, a := range truth.Args {
		args[i] = f.value(a)
	}
	number := func(v int) bool { return f.Values[v].Of.Kind == Whole || f.Values[v].Of.Kind == Number }
	if f.Values[f.Place.If].Does != IsNothing && slices.ContainsFunc(args, number) { // what is compared with a number is taken for one
		for _, v := range args {
			if is := f.Values[v]; is.Of.Kind == NoNumber || is.Of.Kind == Other && is.Does != Constant {
				f.Place.Numbers, f.Place.ByNoNumber = append(f.Place.Numbers, v), is.Of.Kind == NoNumber
			}
		}
	}
	f.Places = []Failure{f.Place}
}

// leadOn goes on from the step in each procedure that it runs and that leads on to the check.
func (f *frame) leadOn(here int, now memory, st model.Step) {
	now.mine = nil // whoever is called may have it
	for _, to := range st.Runs {
		if to.Procedure == model.None || !f.leadsOn(f.number, to.Procedure) {
			continue
		}
		in := arrival{Way: Way{From: here, When: Always, Call: st.Of.Place, Unsure: len(st.Runs) > 1 || to.Open != model.None}, memory: now, takes: f.passes(to)}
		f.running.into[to.Procedure] = append(f.running.into[to.Procedure], in)
	}
}

// passes is what the call gives the procedure that it runs.
func (f *frame) passes(to model.Run) []int {
	p := f.of.Procedures[to.Procedure]
	var out []int
	for i, v := range to.Passes {
		of := p.Values[p.Takes[i]]
		if v == model.None {
			out = append(out, f.unknown(of.Of, of.Is, open(of.Of, model.NoneGiven)))
			continue
		}
		out = append(out, f.value(v))
	}
	return out
}

// does does the step in the block of the run, and says where control is then; false where it does not go on.
func (f *frame) does(b, s, here int, now memory, leave func(int, arrival)) (int, memory, bool) {
	block := f.p.Blocks[b]
	st := block.Steps[s]
	object := none
	if st.Object != model.None {
		object = f.value(st.Object)
	}
	if st.On != model.None && f.of.State[st.On].Mark != nil { // the program does nothing there: it is the rule that remembers it
		now.kept = f.step(model.Position{Procedure: f.number, Block: b, Step: s}, here, st, object, now.kept)
		return here, now, true
	}
	if len(st.Runs) > 0 || !slices.Contains([]model.Action{model.Read, model.Use, model.Make}, st.Does) {
		now.read = nil
	}
	now.kept = f.step(model.Position{Procedure: f.number, Block: b, Step: s}, here, st, object, now.kept)
	switch st.Does {
	case model.Read:
		if st.Value != model.None {
			if now.read == nil {
				now.read = map[held2]int{}
			}
			is := f.read(st, object, now)
			if before, given := f.values[st.Value]; given && before != is {
				f.differs(st.Value, is)
			} else {
				f.values[st.Value] = is
			}
		}
	case model.Enter:
		now.mine = nil
		return f.enter(b, s, here, now, leave)
	case model.Make:
		if st.Value != model.None {
			is := f.value(st.Value)
			now.mine = maps.Clone(now.mine)
			if now.mine == nil {
				now.mine = map[int]bool{}
			}
			now.mine[is] = true
		}
	default:
		if len(st.Runs) > 0 || changes(st) && !now.mine[object] && (st.Does != model.Write || st.Value == model.None || f.p.Values[st.Value].Is.Kind == Other && f.p.Values[st.Value].Does != model.Constant) {
			now.mine = nil
		}
		if changes(st) {
			now = f.set(now, st.On, object)
		}
		if st.Does == model.Write && st.Value != model.None && f.whose(st) {
			if now.is == nil {
				now.is = map[held2]int{}
			}
			now.is[held2{st.On, object}] = f.value(st.Value)
		}
		for _, to := range st.Runs { // it starts them
			now = now.mayChange(f.mayStart(st, to), "")
		}
	}
	for i, w := range block.Ways {
		if w.At != s {
			continue
		}
		if w.When != model.None && f.p.Values[w.When].Does == model.Exceeds {
			if v := f.value(f.p.Values[w.When].Args[0]); f.Values[v].Overflow == Stops || f.Values[v].Overflow == WrapsStops {
				f.Blocks[here].Runs = append(f.Blocks[here].Runs, v)
				leave(i, arrival{Way: Way{From: here, When: Always, MayRaise: true}, memory: now})
				continue
			}
		}
		raised := f.way(here, w)
		leave(i, arrival{Way: raised, memory: now})
		if w.Sure && raised.When != Always {
			here = f.splits(st.Of.Place, Way{From: here, When: raised.When, Is: !raised.Is, Past: true})
		}
	}
	return here, now, true
}

// read is what the state holds: what was written last in this run, where nothing else writes it.
func (f *frame) read(st model.Step, object int, now memory) int {
	of := f.p.Values[st.Value]
	if st.On == model.None {
		why := open(of.Of, model.NoneGiven)
		if st.Open != model.None {
			why = &f.of.Open[st.Open]
		}
		return f.unknown(of.Of, of.Is, why)
	}
	is := f.of.State[st.On]
	if v, known := now.is[held2{st.On, object}]; known && now.mine[object] && !is.Several {
		return f.as(v, of.Of, of.Is)
	}
	switch {
	case f.alone[st.On]:
	case is.Once && f.whose(st) && f.settled(held2{st.On, object}, now):
		return f.as(f.onceHeld(held2{st.On, object}, now), of.Of, of.Is)
	case is.Others != model.None:
		return f.changed(st, object, now, &f.of.Open[is.Others])
	case f.always[st.On] || f.always[model.None] || now.changes(st.On):
		return f.again(st, object, now, open(is.Of, model.WrittenApart))
	case f.apart[st.On] || f.apart[model.None]:
		return f.lies(f.apartFrom(st.On), f.unknown(of.Of, of.Is, open(is.Of, model.WrittenApart)))
	case !f.whose(st):
		return f.unknown(of.Of, of.Is, open(of.Of, model.WrittenByAny))
	}
	at := held2{st.On, object}
	v := f.holding(at, now)
	if _, known := now.is[at]; !known && now.is != nil {
		now.is[at] = v
	}
	return f.as(v, of.Of, of.Is)
}

// onceHeld is what a state of the object holds that is set once: what it was given in this run, else what who made the object gave it.
func (f *frame) onceHeld(at held2, now memory) int {
	if _, lost := now.lost[at.state]; lost {
		return f.holding(at, now) // what makes the object is on the way, and may have set it since
	}
	if v, known := now.is[at]; known {
		return v
	}
	if v, known := f.held[at]; known {
		if now.is != nil {
			now.is[at] = v
		}
		return v
	}
	of := f.of.State[at.state]
	why := open(of.Of, model.FirstHeld)
	if of.Others != model.None {
		why = &f.of.Open[of.Others]
	}
	shut := f.givenWith(at)
	if why.More != "" && why.Reason == model.NotOpened {
		shut = why.More
		f.tells(shut, shut)
	}
	v := f.lies(shut, f.unknown(of.Of, f.holds[at.state], why))
	f.held[at] = v
	if now.is != nil {
		now.is[at] = v
	}
	return v
}

// settled says whether what the state holds is what it holds from now on, as far as the procedure sees: it is known, or the procedure is
// not one that sets it.
func (f *frame) settled(at held2, now memory) bool {
	_, known := now.is[at]
	return known || !f.sets(at.state)
}

// set gives the memory without what is known of the state that a step changes. Of what is set once that says nothing of the objects that were
// there before the one that is made: a value that the run had before it is another object.
func (f *frame) set(now memory, state, object int) memory {
	out := now.forget(map[int]bool{state: true}, loss{why: model.WrittenByAny})
	for at, v := range now.is {
		if f.of.State[at.state].Once && (state == model.None || at.object < object) {
			out.is[at] = v
		}
	}
	f.stillLost(out, now, func(s int) bool { return state == model.None || state == s })
	if state != model.None && f.of.State[state].Once {
		maps.DeleteFunc(f.held, func(at held2, _ int) bool { return at.state == state && at.object >= object })
	}
	return out
}

// sets says whether the procedure itself gives the state its value: before that it holds another one.
func (f *frame) sets(state int) bool {
	return slices.ContainsFunc(steps(f.p), func(st model.Step) bool { return changes(st) && st.On == state })
}

// forget gives the memory without what is known of the states, but for what is set once and by no step of the procedure: what it calls
// does not change that.
func (f *frame) forget(now memory, states map[int]bool, by loss) memory {
	out := now.forget(states, by)
	f.stillLost(out, now, func(s int) bool { return (states[s] || states[model.None]) && !f.sets(s) })
	for at, v := range now.is {
		if f.of.State[at.state].Once && !f.sets(at.state) {
			out.is[at] = v
		}
	}
	return out
}

// stillLost leaves of what is set once only that lost that was lost before, among the states.
func (f *frame) stillLost(out, now memory, among func(state int) bool) {
	for s, is := range f.of.State {
		if !is.Once || !among(s) {
			continue
		}
		delete(out.lost, s)
		if before, lost := now.lost[s]; lost {
			out.lost[s] = before
		}
	}
}

// changed is what a state holds of which the model does not know all who change it, and what would tell more: who they are; and
// where they are known and not followed, that is of use only where the run knows what the state would hold but for them.
func (f *frame) changed(st model.Step, object int, now memory, why *model.Open) int {
	v := f.again(st, object, now, why)
	switch {
	case why.More == "" || !f.whose(st):
		return v
	case why.Reason == model.NotOpened:
		f.tells(why.More, why.More)
		return f.lies(why.More, v)
	}
	held := f.Values[f.holding(held2{st.On, object}, now)]
	switch {
	case held.shut != "":
		return f.lies(held.shut, v)
	case held.Does != Unknown:
		f.tells(why.More, why.More)
		return f.lies(why.More, v)
	}
	return v
}

// again is what a state that others may change holds: what it was read to hold before, where nothing is called, started or
// written between the two, and nothing that changes it is known to run then. That nothing else does either is what a result rests on that
// needs the two to be one: the value has the places of both.
func (f *frame) again(st model.Step, object int, now memory, why *model.Open) int {
	of, at := f.p.Values[st.Value], held2{st.On, object}
	is := f.of.State[st.On]
	// Others change a variable of one run only by a function that was made in it and handed on: that is known to run then.
	if !f.whose(st) || is.Several || is.Run || f.beside[st.On] || f.beside[model.None] || now.changes(st.On) {
		return f.lies(cmp.Or(now.ever[st.On], now.ever[model.None]), f.unknown(of.Of, of.Is, why))
	}
	v, known := now.read[at]
	switch {
	case known:
		f.lies(f.apartFrom(st.On), v) // who called it may have started one that changes it
		f.Values[v].twice = true
		if !slices.Contains(f.Values[v].Places, st.Of.Place) {
			f.Values[v].Places = append(slices.Clone(f.Values[v].Places), st.Of.Place)
		}
	default:
		v = f.unknown(of.Of, of.Is, why)
		now.read[at] = v
	}
	return f.as(v, of.Of, of.Is)
}

// whose says whether it is known whose state the step reads or writes.
func (r *runs) whose(st model.Step) bool {
	return st.On != model.None && (st.Object != model.None || r.of.State[st.On].One || r.of.State[st.On].Run)
}

// mayStart are the states that may change at any time once the call or the start was made.
func (r *runs) mayStart(st model.Step, to model.Run) map[int]bool {
	out := r.startedBy(st, to)
	if st.Does == model.Enter && to.Procedure != model.None {
		maps.Copy(out, r.later[to.Procedure])
	}
	return out
}

// call is what tells a call from the other ones, of this run and of the next.
func (f *frame) call(b, s, n int) string { return fmt.Sprintf("%s>%d.%d.%d", f.key, b, s, n) }

// unopened is the call where what it runs can be opened and is not, "" else.
func (f *frame) unopened(b, s, n int, to model.Run) string {
	key := f.call(b, s, n)
	switch {
	case to.Open != model.None && f.of.Open[to.Open].More != "":
		f.tells(key, f.of.Open[to.Open].More)
	case to.Procedure == model.None || f.on(to.Procedure) || f.opened[key]:
		return ""
	}
	return key
}

// changes says whether the state may change at any time from here on.
func (m memory) changes(state int) bool {
	_, this := m.ever[state]
	_, each := m.ever[model.None]
	return this || each
}

// enter goes past a call: through what it runs where that is opened, and goes on where that comes back.
func (f *frame) enter(b, s, here int, now memory, leave func(int, arrival)) (int, memory, bool) {
	block := f.p.Blocks[b]
	st := block.Steps[s]
	var back []arrival
	raises := func(kind model.WayKind, a arrival) {
		a.memory.read = nil
		for i, w := range block.Ways {
			if w.At == s && w.Kind == kind && w.When == model.None {
				leave(i, arrival{Way: a.Way, memory: a.memory})
			}
		}
	}
	for i, w := range block.Ways { // where the call itself fails, it runs nothing
		if w.At == s && w.When != model.None {
			fails := f.way(here, w)
			leave(i, arrival{Way: fails, memory: now})
			here = f.splits(st.Of.Place, Way{From: here, When: fails.When, Is: !fails.Is, Past: true})
		}
	}
	gives := map[int][]int{} // of each value that comes back, what it is by each way of back
	// past is that the call was made, and nothing is known of what it did but what the model says of it.
	past := func(to model.Run, in Way, is returning, by loss) {
		after := f.forget(now, f.changedBy(to), by).mayChange(f.mayStart(st, to), by.shut)
		after.kept = f.past(here, st, to, now.kept, by.shut)
		raised := after
		if to.Message {
			raised = now
		}
		if to.Procedure == model.None {
			raised.kept = f.failing(model.Position{Procedure: f.number, Block: b, Step: s}, here, raised.kept)
		}
		failed := in
		failed.MayRaise, failed.shut = true, by.shut
		if is.refuses && in.When == Always {
			in.When, in.Is = f.lies(by.shut, f.unknown(st.Of, truth, open(st.Of, model.ComesBack))), true
			failed.When, failed.Is = in.When, false
		}
		if is.raises {
			raises(model.Raise, arrival{Way: failed, memory: raised})
		}
		if is.quits {
			raises(model.Quit, arrival{Way: failed, memory: raised})
		}
		if !is.leaves {
			return
		}
		back = append(back, arrival{Way: in, memory: after})
		for _, v := range to.Gives {
			if v == model.None {
				continue
			}
			of, why := f.p.Values[v], by.open
			if why == nil {
				why = open(st.Of, by.why)
			}
			gives[v] = append(gives[v], f.lies(by.shut, f.unknown(of.Of, of.Is, why)))
		}
	}
	for n, to := range st.Runs {
		in := Way{From: here, When: Always}
		if len(st.Runs) > 1 || to.Procedure != model.None && to.Open != model.None {
			why := open(st.Of, model.WhichRuns)
			switch {
			case to.Open != model.None:
				why = &f.of.Open[to.Open]
			case to.Procedure != model.None:
				why.Why = "whether the call runs " + f.of.Procedures[to.Procedure].Of.Name
			}
			in.When, in.Is = f.unknown(st.Of, truth, why), true
		}
		key := f.call(b, s, n)
		switch {
		case to.Procedure == model.None:
		case f.on(to.Procedure):
			past(to, in, f.returns[to.Procedure], loss{why: model.CalledAgain})
		case !f.opened[key]:
			past(to, in, f.returns[to.Procedure], loss{why: model.NotOpened, shut: key})
		default:
			next := &frame{running: f.running, p: f.of.Procedures[to.Procedure], number: to.Procedure, key: key, above: f}
			next.goes([]arrival{{Way: in, memory: now, takes: f.passes(to)}})
			for _, a := range next.leaves {
				a.memory = a.memory.mayChange(f.mayStart(st, to), "")
				if a.kind != model.Leave {
					if to.Message {
						a.memory = now
					}
					raises(a.kind, a)
					continue
				}
				a.memory.read = nil
				back = append(back, arrival{Way: a.Way, memory: a.memory})
				for i, v := range to.Gives {
					if v != model.None {
						gives[v] = append(gives[v], a.gives[i])
					}
				}
			}
		}
		if to.Open != model.None {
			if to.Procedure != model.None {
				in.Is = false
			}
			of, by := &f.of.Open[to.Open], loss{open: &f.of.Open[to.Open]}
			if of.More != "" {
				by.shut = f.unopened(b, s, n, to)
			}
			past(to, in, returning{leaves: true, raises: true, quits: true, refuses: of.More != ""}, by)
		}
	}
	if len(back) == 0 {
		return here, now, false
	}
	if len(back) > 1 || back[0].Way != (Way{From: here, When: Always}) {
		in := make([]Way, 0, len(back))
		for _, a := range back {
			in = append(in, a.Way)
		}
		here = f.splits(st.Of.Place, in...)
	}
	for _, v := range slices.Sorted(maps.Keys(gives)) {
		of := f.p.Values[v]
		if len(gives[v]) == len(back) {
			f.values[v] = f.as(f.meet(here, gives[v], of.Of, of.Is), of.Of, of.Is)
		}
	}
	return here, f.together(here, back), true
}
