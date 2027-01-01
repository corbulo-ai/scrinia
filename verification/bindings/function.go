package bindings

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/verification/model"
)

// function is one function of the graph in the model's form, made once, whatever checks and chains it then stands in. Its
// indexes of states and open parts are its own; joining gives them those of a model (chain.go). It has a step for each of its
// operations, so that a row can start at any of them; those that nothing asks for are left out where it is joined.
type function struct {
	row       *functionRow
	is        *model.Procedure
	states    []state
	open      []model.Open
	calls     map[at]*call
	steps     map[string]at   // of an operation: its first step
	runsAt    map[string][]at // of an operation: the first of its steps wherever it runs; of a deferred call these are where the function is left
	valueAt   map[string]int  // of an operation: its value
	checks    []check
	guards    []int               // the truths that decide a way
	lacking   []int               // of open: what of the function is not in the model at all
	functions map[string]*handing // of an operation that is a function as a value
	later     bool                // its body does not run, or not to its end, when it is called
	quits     int                 // the block that a function is left by where the actor ends in a call: None where nothing is deferred
	quitsFrom map[int]int         // likewise, of a block that runs a deferred call
	kept      int                 // how many of the blocks are there also where the actor ends in none of the calls
	undoes    bool                // it writes a state, and it is not known whether a failure undoes that
	messages  bool                // it begins as a message where nothing in the application calls it
	plain     map[int]bool        // the positions in Takes of the parameters that get the one argument at their own position
	shared    []*variable         // those that functions made in it, or the one around it, have too
	own       bool                // whether the first of its parameters is the object that it works on
	reading   sync.Once
	byID      map[string]*placed // see operations
}

// at is a step: its block and its place in it.
type at struct{ block, step int }

// handing are the functions that a value may be, and whether these are all.
type handing struct {
	of  []named
	all bool
}

// state is a state of the function and what the graph calls it by: two functions have one state exactly where the key is the
// same. It is "" for one that is of a run of the function alone.
type state struct {
	model.State
	key string
	own bool // no other function comes by it
	// made says that it is of what a call of the function gives: only a call that ends it shows that the graph knows which do.
	made bool
}

// call is what a step may run.
type call struct {
	of       *placed
	callees  []named
	inside   []bool // whether the callee is code of the application
	whole    bool   // whether these are all
	gaps     []gap
	args     map[int]*placed // by the position of the parameter
	receiver *placed
	passes   map[int]int // the values of args
	inOrder  []*placed   // the arguments, where the graph binds none and each stands at its own position
	ordered  []int       // the values of inOrder
	on       int         // that of receiver; None where there is none
	gives    []int       // the values of its results, by position; one for a call whose value is used as a whole
	parts    bool        // gives are the parts of a result with several
	begun    bool        // another actor runs it
	message  bool        // it runs as a message of its own
	apart    string      // why it is not known whether it does; "" where it is
	given    int         // the value that is the function it calls; None where the code names the function
}

// check is what should hold at a step.
type check struct {
	form   model.CheckForm
	at     at
	of     *placed
	truth  int          // of CheckNever
	values []int        // what it asks of
	state  int          // of the function's states; None for none
	by     string       // the entry that says it
	open   []int        // of the function's open parts
	passed []int        // the positions of the values among what the operation is passed
	starts []model.Open // what is not known of how control comes to the function at all
}

// placed is an operation with where it stands.
type placed struct {
	*operation
	block, at int
	number    string // its own in the function
}

type builder struct {
	*function
	facts    facts
	binds    bool // the types the code declares hold: a language that counts without bound or by floating numbers does not say so
	failed   map[string]bool
	order    *model.Order
	acts     map[at]act // what each step is made of
	ops      map[string]*placed
	blocks   [][]*placed
	ways     [][]way
	members  map[string][]*placed // by value identity
	made     map[string]int       // the values already made, by what they are
	values   map[string]int       // of an operation
	joins    map[string]*join     // by their identity
	loose    map[string]bool      // the locals that others may write at any time (anytime)
	returned [][]object           // of each block of the graph: the operations whose values it returns, by the position of the result
	tries    []*region            // of each block of the graph: the region whose handler catches what is raised in it, or nil
	unnamed  bool                 // the graph says of an operation that its value is returned, and of no block that it returns it
	truths   map[string]int       // of a condition where control leaves a block
	users    map[string][]*placed // the operators that use an operation
	opened   map[string]int       // the open parts already made
	stateAt  map[string]int
	runs     map[string]*call                 // of a call operation
	deferred map[string]int                   // of a deferred call: the state that says whether it is registered
	ran      []ran                            // the blocks that run a deferred call
	past     map[model.WayKind]map[string]int // of a deferred call: the block after it, where the function is left in that way
	stays    map[int]bool                     // the blocks that the graph says control does not leave
	empty    map[string]bool                  // the constants that are a text without a character
}

type ran struct {
	block int
	of    *placed
}

// way is a way out of a block before its truth is made.
type way struct {
	to     int // a block, None where it leaves the function
	kind   model.WayKind
	edge   *edge
	at     int // of a failure the operation in the block, else None
	sure   bool
	gives  bool
	by     int  // of a way that gives the results: the block of the graph that returns them
	alone  bool // no other way leaves the end of the block
	when   func() (int, bool)
	unsaid bool // the graph does not say that the operation fails, and something leads there
}

// build makes the function. failed are the identities of the values by which its calls say that they failed.
func build(row *functionRow, says facts, failed, empty map[string]bool, outer map[string]*variable) (*function, error) {
	b := &builder{function: &function{row: row, is: &model.Procedure{Of: row.subject(), Language: row.Language, Callers: model.None}, calls: map[at]*call{}, steps: map[string]at{}, runsAt: map[string][]at{}, functions: map[string]*handing{}, quitsFrom: map[int]int{}},
		facts: says, failed: failed, empty: empty, ops: map[string]*placed{}, members: map[string][]*placed{}, made: map[string]int{}, values: map[string]int{},
		joins: map[string]*join{}, truths: map[string]int{}, users: map[string][]*placed{}, opened: map[string]int{},
		acts: map[at]act{}, stateAt: map[string]int{}, runs: map[string]*call{}, deferred: map[string]int{}, stays: map[int]bool{}, past: map[model.WayKind]map[string]int{model.Raise: {}, model.Quit: {}}}
	b.binds = says.all(WholeNumbers, TypesHold)
	if row.Flow == nil || len(row.Flow.Blocks.Rows) == 0 {
		return nil, errNoFlow
	}
	if err := b.place(row.Flow, b.last(row.Flow)); err != nil {
		return nil, err
	}
	for _, g := range row.Flow.Gaps {
		why, read := whyOf(g)
		b.lacks(why, cmp.Or(g.At, g.Place), read)
	}
	if whole := row.Flow.Blocks.Complete && row.Flow.Edges.Complete && row.Returned.Complete; row.Flow.Complete && !whole || !row.Flow.Complete && len(row.Flow.Gaps) == 0 {
		b.lacks(because{model.NotAllSteps, "what else this function does: not all of its steps are known here"}, "", "")
	}
	b.notWorkedOut()
	b.messages = len(says[FailuresTravel]) > 0 && !slices.ContainsFunc(says[FailuresTravel], func(e string) bool { line, _ := Of(FailuresTravel, e); return !line.Message })
	if err := b.lead(row.Flow.Edges.Rows); err != nil {
		return nil, err
	}
	b.loose = b.anytime()
	b.share(outer)
	for i, ops := range b.blocks {
		for _, o := range ops {
			if err := b.lay(i, o); err != nil {
				return nil, err
			}
		}
	}
	for _, r := range b.ran {
		acts, err := b.actsOf(r.of)
		if err != nil {
			return nil, err
		}
		b.runsAt[r.of.ID] = append(b.runsAt[r.of.ID], at{r.block, len(b.is.Blocks[r.block].Steps)})
		for _, a := range acts {
			b.step(r.block, a)
		}
	}
	b.takes()
	for i := range b.is.Blocks {
		b.fill(i)
	}
	for i, ws := range b.ways {
		for _, w := range ws {
			if own, fails := b.before(i, w); fails {
				b.is.Blocks[i].Ways = append(b.is.Blocks[i].Ways, own)
			}
			b.is.Blocks[i].Ways = append(b.is.Blocks[i].Ways, b.leads(i, w))
		}
	}
	b.evenResults()
	for _, a := range b.acts {
		if slices.Contains(b.facts[FailuresTravel], "") && (a.does == model.Write || a.does == model.Forget) {
			b.undoes = true
			break
		}
	}
	b.later = row.Async != nil && *row.Async
	for _, ops := range b.blocks {
		for _, o := range ops {
			b.later = b.later || o.Op == "Yield"
			if err := b.check(o); err != nil {
				return nil, err
			}
		}
	}
	b.valueAt = b.values
	return b.function, nil
}

// last are the calls that do not come back, by their identity.
func (b *builder) last(of *flow) map[string]bool {
	out := map[string]bool{}
	for _, r := range of.Blocks.Rows {
		for _, o := range r.Ops {
			line, _ := Of(NoReturns, o.NoReturn)
			out[o.ID] = line.Final || line.Way != ""
		}
	}
	return out
}

// place numbers the blocks, the entry first, and their operations. The block that every return leads to holds nothing and is
// no block of the model: its ways in leave the function. What stands in a block after a call that does not come back is a
// block of its own that nothing leads to; what stands behind the deferred calls that run where the function returns is one too, for
// it reads what they have written.
func (b *builder) place(of *flow, last map[string]bool) error {
	var rows, after []block
	for _, r := range of.Blocks.Rows {
		if isExit(r.ID) {
			continue
		}
		if n := slices.IndexFunc(r.Ops, func(o operation) bool { return last[o.ID] }); n >= 0 && n < len(r.Ops)-1 {
			after = append(after, block{ID: r.ID + " after", Ops: r.Ops[n+1:], Try: r.Try})
			r.Ops = r.Ops[:n+1]
		} else if n := slices.IndexFunc(r.Ops, func(o operation) bool { return o.Op == "Cleanup" }); n >= 0 && n < len(r.Ops)-1 {
			after = append(after, block{ID: r.ID + cleanedUp, Ops: r.Ops[n+1:], Try: r.Try})
			r.Ops = r.Ops[:n+1]
		}
		rows = append(rows, r)
	}
	rows = append(rows, after...)
	if of.Entry == nil {
		b.lacks(because{model.NotAllSteps, "where this function begins"}, "", "")
	} else if i := slices.IndexFunc(rows, func(r block) bool { return r.ID == of.Entry.ID }); i < 0 {
		return fmt.Errorf("its entry %s is no block of it", of.Entry.ID)
	} else {
		first := rows[i]
		rows = slices.Insert(slices.Delete(rows, i, i+1), 0, first)
	}
	if slices.ContainsFunc(of.Edges.Rows, func(e edge) bool { return e.To != nil && e.To.ID == rows[0].ID }) {
		rows = slices.Insert(rows, 0, block{ID: "start"}) // what a parameter has where the function begins comes by a way of its own
	}
	for i, r := range rows {
		var ops []*placed
		for n := range r.Joins {
			r.Joins[n].block = i
			b.joins[r.Joins[n].ID] = &r.Joins[n]
		}
		for n := range r.Ops {
			o := &placed{operation: &r.Ops[n], block: i, at: n}
			o.number = o.ID[strings.LastIndexByte(o.ID, ':')+1:]
			if b.ops[o.ID] != nil {
				return fmt.Errorf("the operation %s is in it twice", o.ID)
			}
			if _, ok := Of(Operations, o.Op); !ok {
				return unknownWord(Operations, o.Op, o.Place)
			}
			b.ops[o.ID] = o
			if !o.isCall() && len(o.Callee) > 0 {
				b.functions[o.ID] = &handing{o.Callee, o.CalleeComplete}
			}
			if o.ValueIdentity != "" {
				b.members[o.ValueIdentity] = append(b.members[o.ValueIdentity], o)
			}
			if o.Op == "Operator" {
				for _, x := range o.Operands {
					b.users[x.Op.ID] = append(b.users[x.Op.ID], o)
				}
			}
			ops = append(ops, o)
		}
		b.stays[b.addBlock(r.ID, ops)] = r.Exit == "NoReturn"
		b.returned, b.tries = append(b.returned, r.Returned), append(b.tries, r.Try)
	}
	b.unnamed = slices.ContainsFunc(b.row.Returned.Rows, func(o object) bool {
		return !slices.ContainsFunc(b.returned, func(by []object) bool { return slices.ContainsFunc(by, func(x object) bool { return x.ID == o.ID }) })
	})
	return nil
}

// notWorkedOut says where the graph does not state what an operation does outside the program, when it can fail, or whether a
// call comes back: a list of it that is empty would say that it does nothing.
func (b *builder) notWorkedOut() {
	if b.row.FileClass == "" {
		b.lacks(because{model.NotAllSteps, "whether it is code of the application, or of a test or a tool"}, "", "")
	}
	said := false
	for _, ops := range b.blocks {
		for _, o := range ops {
			if (o.Effect == nil || o.MayPanic == nil) && !said {
				said = true
				b.lacks(because{model.WhetherFails, "what its operations do outside the program, and which of them can fail"}, "", "")
			}
			if o.NoReturnOpen != "" {
				b.lacks(because{model.WhichWay, "whether this call comes back"}, o.Place, "")
			}
		}
	}
}

func (b *builder) addBlock(id string, ops []*placed) int {
	b.is.Blocks = append(b.is.Blocks, model.Block{ID: id})
	b.blocks, b.ways = append(b.blocks, ops), append(b.ways, nil)
	return len(b.blocks) - 1
}

// used says whether the operation gives something that another one takes, decides a way, or is no value but a deed.
func (f *function) used(id string) bool {
	if !slices.ContainsFunc(f.row.Flow.Blocks.Rows, func(b block) bool {
		return slices.ContainsFunc(b.Ops, func(o operation) bool {
			return o.ID == id && (o.Effect == nil || len(o.Effect) > 0) || slices.ContainsFunc(o.Operands, func(x operand) bool { return x.Op.ID == id })
		})
	}) {
		return slices.ContainsFunc(f.row.Returned.Rows, func(r object) bool { return r.ID == id })
	}
	return true
}

// isExit says whether the block is the one that every return leads to.
func isExit(id string) bool { return id[strings.LastIndexByte(id, ':')+1:] == "exit" }

// assigns says whether the operation gives a local a value.
func (o *placed) assigns() bool {
	return slices.Contains([]string{"Param", "CaptureIn", "Define", "Assign"}, o.Op) && o.Local != ""
}

// subject is the operation as an object of the graph.
func (o *placed) subject() model.Subject {
	return model.Subject{Type: "Op", ID: o.ID, Name: strings.TrimSpace(o.Op + " " + cmp.Or(o.what(), o.Sub)), Place: o.Place}
}

// what is the variable, the field or the function that the operation names.
func (o *placed) what() string {
	switch {
	case o.Field != nil:
		return o.Field.Name
	case len(o.Callee) > 0:
		return o.Callee[0].Name
	}
	return o.Local
}

// isCall says whether the operation runs a function.
func (o *placed) isCall() bool { return o.Op == "Call" || o.Op == "OpaqueCall" }

// mayFail says whether control may leave the function's steps at the operation. Of one that runs code of the application it
// is for that code to say; one of a library in which the program or the actor ends does not fail.
func (b *builder) mayFail(o *placed) bool {
	if mode, _ := Of(CallModes, o.Mode); mode.Later || mode.Acts == model.Start {
		return false
	}
	if line, _ := Of(NoReturns, o.NoReturn); (line.Final && line.Open == "" || line.Way == model.Quit) && !b.callOf(o).mayStop() {
		return false
	}
	return o.MayPanic == nil || len(o.MayPanic) > 0 || o.isCall()
}

// lead makes the ways between the blocks, and orders the blocks by them.
func (b *builder) lead(edges []edge) error {
	number := map[string]int{}
	for i, is := range b.is.Blocks {
		number[is.ID] = i
	}
	if b.is.Blocks[0].ID == "start" {
		b.ways[0] = []way{{to: 1, kind: model.Next, at: model.None, sure: true, alone: true}}
	}
	cleanups := map[int][]*edge{}
	exact := make([]int, len(b.blocks)) // the ways that leave each at its end
	handled := make([]bool, len(b.blocks))
	entered, left := make([]bool, len(b.blocks)), make([]bool, len(b.blocks))
	stops := map[int]*edge{}
	for i := range edges {
		e := &edges[i]
		line, ok := Of(Ways, e.Kind)
		if !ok {
			return unknownWord(Ways, e.Kind, "")
		}
		from, ok := number[e.From.ID]
		if !ok {
			b.lacks(because{model.NotAllSteps, "from where else control comes in this function"}, "", "")
			continue
		}
		switch {
		case line.Way == model.Cleanup:
			if e.Order == nil {
				b.lacks(because{model.WhichWay, "in which order the deferred calls run"}, b.placeOf(from), "")
			}
			cleanups[from] = append(cleanups[from], e)
		case line.Past:
			stops[from] = e
		case line.Within:
			handled[from] = true
		default:
			left[from] = true
		}
		if e.To != nil && !isExit(e.To.ID) {
			if to, ok := number[e.To.ID]; ok {
				entered[to] = true
			}
		}
		if e.Exact && line.Way != "" && line.Way != model.Cleanup {
			exact[from]++
		}
	}
	// A block that nothing leads to is where control goes on once a deferred call has stopped a failure. The graph gives it no way
	// on where none of the deferred calls can stop one.
	var resumed []int
	for i, ops := range b.blocks {
		if i > 0 && !entered[i] && left[i] && len(ops) > 0 && ops[0].Op == "Cleanup" {
			resumed = append(resumed, i)
		}
	}
	// Code that catches what is raised is reached, or nobody would have written it. Where the graph gives no way to it, each operation of
	// what it stands for may be the one that leads there.
	for i, ops := range b.blocks {
		if b.tries[i] == nil {
			continue
		}
		if to, ok := number[b.tries[i].Catcher.ID]; ok && !entered[to] {
			for n := range ops {
				b.ways[i] = append(b.ways[i], way{to: to, kind: model.Raise, at: n, unsaid: true})
			}
		}
	}
	fails := b.failing(cleanups, resumed, model.Raise)
	for i := range edges {
		e := &edges[i]
		from, ok := number[e.From.ID]
		line, _ := Of(Ways, e.Kind)
		if !ok || line.Way == "" || line.Way == model.Cleanup {
			continue
		}
		w := way{to: model.None, kind: line.Way, edge: e, at: model.None, sure: e.Exact, alone: exact[from] < 2}
		if e.To != nil && !isExit(e.To.ID) {
			if w.to, ok = number[e.To.ID]; !ok {
				b.lacks(because{model.NotAllSteps, "what this function does further on: some steps are not known here"}, "", "")
				continue
			}
		}
		switch {
		case line.Within:
			for n, o := range b.blocks[from] {
				if b.mayFail(o) {
					w.at = n
					b.ways[from] = append(b.ways[from], w)
				}
			}
			if w.at == model.None {
				b.ways[from] = append(b.ways[from], w)
			}
			continue
		case w.to == model.None && w.kind == model.Raise:
			w.to = fails
		case w.to == model.None && w.kind == model.Leave && !slices.Contains(resumed, from):
			w = b.cleaned(from, b.returns(from, w, number), cleanups[from], fails)
		case w.to == model.None && w.kind == model.Leave:
			w = b.returns(from, w, number)
		case w.to == model.None:
			w.kind = model.Leave
		}
		b.ways[from] = append(b.ways[from], w)
	}
	quit := false
	for i, ops := range b.blocks {
		if e := stops[i]; e != nil {
			quit = b.stop(i, e, fails) || quit
		}
		if i < len(handled) && handled[i] {
			continue
		}
		for n, o := range ops {
			if b.mayFail(o) {
				b.ways[i] = append(b.ways[i], way{to: fails, kind: model.Raise, at: n})
			}
		}
	}
	b.kept = len(b.blocks)
	b.quits = b.failing(cleanups, nil, model.Quit)
	for _, r := range b.ran {
		b.quitsFrom[r.block] = b.past[model.Quit][r.of.ID]
	}
	if quit {
		b.kept = len(b.blocks)
		for _, ws := range b.ways {
			for i := range ws {
				if ws[i].kind == model.Quit && ws[i].to == toQuit {
					ws[i].to = b.quits
				}
			}
		}
	}
	b.end()
	in := make([][]model.Into, len(b.blocks))
	for from, ws := range b.ways {
		for n, w := range ws {
			if w.to != model.None {
				in[w.to] = append(in[w.to], model.Into{From: from, Edge: n, Raises: w.at != model.None})
			}
		}
	}
	b.order = model.Ordered(in)
	return nil
}

// cleanedUp ends the name of the block for what stands behind the deferred calls.
const cleanedUp = " cleaned"

// returns is the way w by which the block returns, with the results; where something stands behind the deferred calls, it
// leads there, and the function is left from there.
func (b *builder) returns(from int, w way, number map[string]int) way {
	w.gives, w.by = true, from
	behind, is := number[b.is.Blocks[from].ID+cleanedUp]
	if !is {
		return w
	}
	b.ways[behind] = []way{w}
	return way{to: behind, kind: model.Next, at: model.None, sure: true, alone: true}
}

// toQuit is, while the ways are made, the block that the actor ends by.
const toQuit = -2

// end marks the blocks that control does not leave. That one is left by no way must be a fact of the graph.
func (b *builder) end() {
	reached := map[int]bool{0: true}
	for next := []int{0}; len(next) > 0; next = next[1:] {
		i, past := next[0], false
		for _, w := range b.ways[i] {
			past = past || w.at == model.None
			if w.to != model.None && !reached[w.to] {
				reached[w.to] = true
				next = append(next, w.to)
			}
		}
		if past || b.is.Blocks[i].Ends != "" {
			continue
		}
		b.is.Blocks[i].Ends = model.EndWait
		if !b.stays[i] {
			b.is.Blocks[i].Ends = model.EndUnknown
			b.lacks(because{model.WhichWay, "where control goes from here"}, b.placeOf(i), "")
		}
	}
}

// stop takes from the block the ways past a call that does not come back, and says whether the actor may end in it.
func (b *builder) stop(block int, e *edge, fails int) bool {
	var line Binding
	failing := slices.DeleteFunc(slices.Clone(b.ways[block]), func(w way) bool { return w.at == model.None })
	if o := b.ops[e.Call.id()]; o != nil {
		line, _ = Of(NoReturns, o.NoReturn)
	} else {
		b.lacks(because{model.WhichWay, "which call it is that does not come back here"}, b.placeOf(block), "")
	}
	raise := way{to: fails, kind: model.Raise, at: model.None, sure: true, alone: true}
	quit := way{to: toQuit, kind: model.Quit, at: model.None, sure: true, alone: true}
	switch {
	case line.Final && line.Open != "": // in one of these ways
		raise.sure, quit.sure = false, false
		b.ways[block], b.is.Blocks[block].Ends = append(failing, raise, quit), model.EndProgram
		return true
	case line.Final:
		b.ways[block], b.is.Blocks[block].Ends = failing, model.EndProgram
	case line.Way == model.Quit:
		b.ways[block] = append(failing, quit)
		return true
	case line.Way == model.Raise:
		b.ways[block] = append(failing, raise)
	default:
		for i := range b.ways[block] {
			b.ways[block][i].sure = false
		}
	}
	return false
}

func (o *object) id() string {
	if o == nil {
		return ""
	}
	return o.ID
}

// place is that of a deferred call among those of its exit, the first where it is not known (which edges says).
func (e *edge) place() int {
	if e.Order == nil {
		return 0
	}
	return *e.Order
}

// cleaned leads a return through the deferred calls that run before it.
func (b *builder) cleaned(from int, w way, calls []*edge, fails int) way {
	calls = slices.Clone(calls)
	slices.SortStableFunc(calls, func(x, y *edge) int { return cmp.Compare(x.place(), y.place()) })
	next := model.None
	for i := len(calls) - 1; i >= 0; i-- {
		o := b.ops[calls[i].Call.id()]
		if o == nil {
			b.lacks(because{model.WhichWay, "which call runs here when the function is left"}, b.placeOf(from), "")
			continue
		}
		on := way{to: next, kind: model.Cleanup, at: model.None, sure: true, alone: true}
		if next == model.None {
			on = w
		}
		failed, ok := b.past[model.Raise][o.ID] // those that have run do not run again
		if !ok {
			failed = fails
		}
		next = b.cleanup(fmt.Sprintf("%s cleanup %d", b.is.Blocks[from].ID, i), o, on, failed, !calls[i].Exact)
	}
	if next == model.None {
		return w
	}
	return way{to: next, kind: model.Cleanup, edge: w.edge, at: model.None, sure: w.sure, alone: w.alone}
}

// cleanup is a block that runs the deferred call and goes on; asked says that it runs only if it has been registered.
func (b *builder) cleanup(id string, o *placed, on way, fails int, asked bool) int {
	run := b.addBlock(id, nil)
	b.ran = append(b.ran, ran{run, o})
	b.ways[run] = []way{on, {to: fails, kind: model.Raise, at: 0}}
	if !asked {
		return run
	}
	is := b.registered(o)
	test := b.addBlock(id+" if registered", nil)
	found := b.add(model.Value{Of: o.subject(), Does: model.OfStep, Is: model.Domain{Kind: model.Truth}, By: &model.Position{Block: test, Step: 0}, Open: model.None}, "registered "+id)
	b.is.Blocks[test].Steps = []model.Step{{Of: o.subject(), Does: model.Read, On: is, Object: model.None, Value: found, Open: model.None}}
	past := on
	past.alone, past.when = false, func() (int, bool) { return found, false }
	b.ways[test] = []way{{to: run, kind: model.Cleanup, at: model.None, sure: true, when: func() (int, bool) { return found, true }}, past}
	return test
}

// registered is the state that says whether control has come past where the call was deferred.
func (b *builder) registered(o *placed) int {
	s, ok := b.deferred[o.ID]
	if !ok {
		of := o.subject()
		of.Key = b.is.Of.Key
		s = b.stateOf("", model.State{Of: of, Is: model.Domain{Kind: model.Truth}, First: "false", Run: true}, "deferred "+o.ID)
		b.states[s].own = true
		b.deferred[o.ID] = s
	}
	return s
}

// failing is the block by which a failure or the end of the actor leaves the function, past the deferred calls that are
// registered by then; None where it leaves at once.
func (b *builder) failing(cleanups map[int][]*edge, resumed []int, as model.WayKind) int {
	var calls []*placed
	for _, es := range cleanups {
		for _, e := range es {
			if o := b.ops[e.Call.id()]; o != nil && !slices.Contains(calls, o) {
				calls = append(calls, o)
			}
		}
	}
	if len(calls) == 0 {
		return model.None
	}
	slices.SortFunc(calls, comparePlaces) // the first deferred is the last to run
	next := model.None
	if slices.ContainsFunc(calls, func(o *placed) bool { return b.callOf(o).mayStop() }) && len(resumed) > 0 {
		next = b.addBlock("failed", nil)
		var ways []way
		for i, r := range resumed {
			stopped := func() (int, bool) {
				return b.unknown(calls[0].subject(), model.Domain{Kind: model.Truth}, model.ACall, because{model.WhichWay, "whether one of the calls that run when the function is left stops the failure"}, fmt.Sprintf("stopped %d", i)), true
			}
			ways = append(ways, way{to: r, kind: model.Next, at: model.None, sure: i == 0, when: stopped})
		}
		ways = append(ways, way{to: model.None, kind: model.Raise, at: model.None, sure: true, when: func() (int, bool) { v, _ := ways[0].when(); return v, false }})
		b.ways[next] = ways
	}
	for i, o := range calls {
		on := way{to: next, kind: model.Cleanup, at: model.None, sure: true, alone: true}
		if next == model.None {
			on.kind = as
		}
		b.past[as][o.ID] = next
		next = b.cleanup(fmt.Sprintf("%s cleanup %d", as, len(calls)-1-i), o, on, next, true)
	}
	return next
}

// mayStop says whether the call may run code that stops a failure: code of the application, or code that is not known.
func (c *call) mayStop() bool { return !c.whole || slices.Contains(c.inside, true) }

func comparePlaces(x, y *placed) int {
	if x.block != y.block {
		return x.block - y.block
	}
	return x.at - y.at
}

// leads is the way in the model's form.
func (b *builder) leads(from int, w way) model.Way {
	out := model.Way{To: w.to, Kind: w.kind, When: model.None, At: model.None, Sure: w.sure}
	if w.at != model.None && len(b.blocks[from]) == 0 {
		out.At = w.at // of a block that runs a deferred call
		return out
	}
	if w.at != model.None {
		o := b.blocks[from][w.at]
		out.At = b.steps[o.ID].step
		if v, exactly := b.failure(o); exactly && !w.unsaid {
			out.When, out.Is, out.Sure = v, true, true
		}
		return out
	}
	if w.when != nil {
		out.When, out.Is = w.when()
	} else if w.edge != nil && !w.alone && w.sure {
		out.When, out.Is = b.decides(w.edge, from)
	}
	if out.When != model.None {
		b.guards = append(b.guards, out.When)
	}
	if w.gives {
		out.Gives = b.gives(w.by)
	}
	return out
}

// before is the way of a call that fails before it runs anything, where the graph says exactly when it does: what is called on nothing
// fails for whoever is called. What fails in the one that is called takes the way w.
func (b *builder) before(from int, w way) (model.Way, bool) {
	if w.at == model.None || w.unsaid || w.kind != model.Raise || w.at >= len(b.blocks[from]) || !b.blocks[from][w.at].isCall() {
		return model.Way{}, false
	}
	o := b.blocks[from][w.at]
	v, _ := b.failure(o)
	return model.Way{To: w.to, Kind: w.kind, When: v, Is: true, At: b.steps[o.ID].step, Sure: true}, v != model.None
}

// failures are the truths by which operations of the function fail themselves, where the graph says exactly when they do.
func (f *function) failures() []int {
	var out []int
	for _, b := range f.is.Blocks {
		for _, w := range b.Ways {
			if w.At != model.None && w.When != model.None {
				out = append(out, w.When)
			}
		}
	}
	return out
}

// decides is the truth that decides the way beside others, and on which side of it.
func (b *builder) decides(e *edge, from int) (when int, is bool) {
	if line, _ := Of(Ways, e.Kind); e.Condition != nil && line.Side != "" {
		return b.truthOf(e.Condition, from), line.Side == "true"
	}
	return b.unknown(model.Subject{Type: "Block", ID: e.From.ID, Name: e.Kind, Place: b.placeOf(from)}, model.Domain{Kind: model.Truth}, model.AValue,
		because{model.WhichWay, "which of the ways from here is taken"}, "way "+strconv.Itoa(from)+" "+e.To.id()+" "+e.Kind), true
}

// gives are the results of the function where the block returns, by position; none where it returns nothing, or what is not known.
func (b *builder) gives(block int) []int {
	var out []int
	for n, r := range b.returned[block] {
		if o := b.ops[r.ID]; o != nil {
			out = append(out, b.value(o))
		} else {
			out = append(out, b.unknown(b.is.Of, anything, model.AValue, notReturned, fmt.Sprintf("result %d %d", block, n)))
		}
	}
	return out
}

// evenResults gives each way out as many results as the one with most: what is given where the code gives nothing is nothing,
// or is not known. Of a block without results the code gives nothing only where the graph names no other value that is returned.
func (b *builder) evenResults() {
	most := 0
	each := func(do func(w *model.Way, said bool)) {
		for i := range b.is.Blocks {
			for n := range b.is.Blocks[i].Ways {
				if w := &b.is.Blocks[i].Ways[n]; w.To == model.None && w.Kind == model.Leave {
					by := b.ways[i][n]
					do(w, by.gives && b.returned[by.by] != nil && !b.unnamed)
				}
			}
		}
	}
	each(func(w *model.Way, said bool) {
		if most = max(most, len(w.Gives)); !said {
			most = max(most, 1)
		}
	})
	each(func(w *model.Way, said bool) {
		for len(w.Gives) < most {
			v := b.nothing()
			if !said {
				v = b.unknown(b.is.Of, anything, model.AValue, notReturned, "not returned")
			} else if !b.facts.all(WithoutResult, EndsWithNothing) {
				v = b.unknown(b.is.Of, anything, model.AValue, because{model.WhichValue, "what the function gives where a call that runs when it is left has stopped a failure"}, "no result")
			}
			w.Gives = append(w.Gives, v)
		}
	})
}

// whyOf is what is not known because of the gap, and what the graph says of it itself.
func whyOf(g gap) (why because, read string) {
	line, _ := Of(Gaps, g.Kind)
	return because{model.OfEntry, cmp.Or(line.Open, g.Kind)}, cmp.Or(g.Read, g.Reason)
}

// takes makes the parameters: first the object that the function works on, where it has one, then the others by position.
func (b *builder) takes() {
	b.plain = map[int]bool{}
	first := 0
	for _, own := range []bool{true, false} {
		for _, ops := range b.blocks {
			for _, o := range ops {
				if o.Op != "Param" || !o.takesPart() || (o.Parameter.Position == nil) != own {
					continue
				}
				n := first
				if !own {
					n += *o.Parameter.Position
				}
				for len(b.is.Takes) <= n {
					b.is.Takes = append(b.is.Takes, model.None)
				}
				b.is.Takes[n] = b.value(o)
				if o.Parameter.Kind == "Positional" || o.Parameter.Kind == "Optional" {
					b.plain[n] = true
				}
			}
		}
		if own {
			b.own, first = len(b.is.Takes) > 0, len(b.is.Takes)
		}
	}
}

// takesPart says whether it is known which of the parameters the operation is.
func (o *placed) takesPart() bool {
	return o.Parameter != nil && (o.Parameter.Position != nil || o.Parameter.Kind == "Receiver")
}

// placeOf is the place of the first operation of the block, "" where it has none.
func (b *builder) placeOf(block int) string {
	if ops := b.blocks[block]; len(ops) > 0 {
		return ops[0].Place
	}
	return ""
}

// lacks says that something of the function is not in the model.
func (b *builder) lacks(why because, place, read string) {
	of := b.is.Of
	if place != "" {
		of.Place = place
	}
	o := why.open(model.ACall, of)
	o.Read = read
	b.lacking = append(b.lacking, b.openAt(o, "lacks "+why.text+place))
}

// openAt is the open part, one with any other of the same key.
func (b *builder) openAt(o model.Open, key string) int {
	if at, ok := b.opened[key]; ok {
		return at
	}
	if o.Said == "" {
		o.Said = b.words(o.About[0])
	}
	b.open = append(b.open, o)
	b.opened[key] = len(b.open) - 1
	return len(b.open) - 1
}

// stateOf is the state, one with any other of the same key in the function.
func (b *builder) stateOf(key string, s model.State, name string) int {
	if at, ok := b.stateAt[name]; ok {
		return at
	}
	b.states = append(b.states, state{State: s, key: key})
	b.stateAt[name] = len(b.states) - 1
	return len(b.states) - 1
}

// words is how a person who has the code before him names the object.
func (b *builder) words(of model.Subject) string {
	switch o := b.ops[of.ID]; {
	case o != nil:
		return b.said(o)
	case of.Type == "Condition":
		return "the condition"
	case of.Type == "Block" && of.Name != "" && !strings.HasPrefix(of.Name, "C"):
		return "the variable " + of.Name
	case of.Type == "Block":
		return "the place where the ways part"
	}
	return ""
}

func (b *builder) said(o *placed) string {
	line := o.line()
	if line.Said == "" {
		line, _ = Of(Operations, o.Op)
	}
	of := make([]any, strings.Count(line.Said, "%s"))
	n := 0
	for i := range of {
		of[i] = "it"
		if i == 0 && o.what() != "" {
			of[i] = o.what()
			continue
		}
		if o.Op == "Literal" && o.Literal != nil {
			of[i] = *o.Literal
		}
		for ; n < len(o.Operands); n++ {
			if p := b.ops[o.Operands[n].Op.ID]; p != nil && o.Operands[n].Role != callee {
				n++
				of[i] = b.said(p)
				break
			}
		}
	}
	return fmt.Sprintf(line.Said, of...)
}
