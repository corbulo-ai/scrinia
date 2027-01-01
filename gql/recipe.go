package gql

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"weak"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// A step is one engine construct. A recipe is the steps that make one answer, in
// order; a step names the answers of earlier steps of its own recipe by position (Args). A recipe replays on the
// same generation in any later process, so an answer id is remade by the engine, never by filtering stored rows.
type step struct {
	Do       string               `json:"do"`
	Text     json.RawMessage      `json:"text,omitempty"`     // query: the written query
	Starts   []string             `json:"starts,omitempty"`   // query, neighbours: the start handles
	TestCode bool                 `json:"testCode,omitempty"` // query: test code is followed
	Family   string               `json:"family,omitempty"`   // neighbours
	Dir      query.Direction      `json:"dir,omitempty"`      // neighbours
	Path     string               `json:"path,omitempty"`     // at
	Line     uint32               `json:"line,omitempty"`     // at
	Lines    map[string][]uint32  `json:"lines,omitempty"`    // lines: by file
	Around   bool                 `json:"around,omitempty"`   // lines: the functions around them, not the operations on them
	Group    *query.GroupSpec     `json:"group,omitempty"`    // group
	Agg      *query.AggregateSpec `json:"agg,omitempty"`      // aggregate
	Cycles   *query.CycleSpec     `json:"cycles,omitempty"`   // cycles of an earlier aggregate (Args[0]); over imports, with the files' imports (Args[1])
	Key      string               `json:"key,omitempty"`      // members: the group's key
	Optional bool                 `json:"optional,omitempty"` // members: a group answer with no group of the key answers no rows
	Own      bool                 `json:"own,omitempty"`      // members: only the breaks and frontier at the group's own members (query.MembersIndex.Of)
	Args     []int                `json:"args,omitempty"`     // group, on, intersect, minus, union: earlier steps
	In       map[string]int       `json:"in,omitempty"`       // query, on: the earlier steps the query's in predicates name

	// query, from: the answer is read only by a members step (query.Written MembersOnly)
	MembersOnly bool `json:"membersOnly,omitempty"`
	// query: the answer is read for its groups alone (query.Written GroupsOnly)
	GroupsOnly bool `json:"groupsOnly,omitempty"`
	// query: of these groups only the starts and the ends (query.Written EndsOnly)
	EndsOnly bool `json:"endsOnly,omitempty"`
	// query, from: the answer is read only by the per-start in predicates of a later step from the same starts (query.Written
	// EachStart)
	EachStart bool `json:"eachStart,omitempty"`
	// query: the answer keeps how the question came to each row and gap (query.Written Routes): the path of one is asked for
	Routes bool `json:"routes,omitempty"`
	// query: the answer is read for its verdict and the way to the nearest end alone (query.Written NearestWay)
	NearestWay bool `json:"nearestWay,omitempty"`
}

// The step kinds.
const (
	doQuery      = "query"
	doNeighbours = "neighbours"
	doAt         = "at"
	doLines      = "lines" // what is on many lines (Lines, Around)
	doGroup      = "group"
	doOn         = "on"      // the written query run on an earlier answer (Args[0])
	doMembers    = "members" // the members of one group (Key) of a group answer (Args[0])
	doFrom       = "from"    // the written query run from every result of an earlier answer (Args[0]) as its starts
	doAggregate  = "aggregate"
	doCycles     = "cycles"
	doContract   = "contract" // a flow answer (Args[0]) reduced to the blocks of an answer (Args[1]) and those holding an op of it
	// doTestsKnown is an answer (Args[0]) decided by the tests' own calls (runner.knownByTests, tests_known.go)
	doTestsKnown = "tests-known"
	doTestOnly   = "test-only" // the functions only tests run (runner.testOnly, test_only.go)
)

type recipe []step

func queryStep(v any, starts []string, testCode bool) (step, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return step{}, fmt.Errorf("gql: writing a query: %w", err)
	}
	return step{Do: doQuery, Text: b, Starts: starts, TestCode: testCode}, nil
}

// ins are the earlier answers step s's in predicates name, by name.
func (s step) ins(earlier []*query.Section) (map[string]*query.Section, error) {
	if len(s.In) == 0 {
		return nil, nil
	}
	out := make(map[string]*query.Section, len(s.In))
	for name, k := range s.In {
		if k < 0 || k >= len(earlier) {
			return nil, fmt.Errorf("gql: step %s: in %s names no earlier step", s.Do, name)
		}
		out[name] = earlier[k]
	}
	return out, nil
}

// then is r followed by s, where s's Args name positions in r (the last step of r is len(r)-1).
func (r recipe) then(s ...step) recipe {
	out := make(recipe, 0, len(r)+len(s))
	return append(append(out, r...), s...)
}

// combined is a followed by b (its Args shifted past a), then op over the last steps of each.
func combined(op query.Ask, a, b recipe) recipe {
	out := joined(a, b)
	return append(out, step{Do: string(op), Args: []int{len(a) - 1, len(out) - 1}})
}

// joined is a followed by b, the earlier steps b's steps name shifted past a.
func joined(a, b recipe) recipe {
	out := append(recipe{}, a...)
	for _, s := range b {
		s.Args = shift(s.Args, len(a))
		if s.In != nil {
			in := make(map[string]int, len(s.In))
			for name, k := range s.In {
				in[name] = k + len(a)
			}
			s.In = in
		}
		out = append(out, s)
	}
	return out
}

func shift(args []int, k int) []int {
	if args == nil {
		return nil
	}
	out := make([]int, len(args))
	for i, a := range args {
		out[i] = a + k
	}
	return out
}

// runner runs recipes on the reader, each distinct prefix once while its answer is held. An answer from no start
// node (a find, an aggregate: the document's, shared by its rows) is held for the runner's life; an answer from
// start nodes (one row's walk, and what is made from it) is held while what asked for it holds it, so a document
// asking one walk per row holds the rows it is answering, not every row's answers at once.
type runner struct {
	rd      query.Reader
	held    map[string]*query.Section
	heldSet map[*query.Section]bool
	rows    map[string]weak.Pointer[query.Section]
	// operands are the held answers read as set-operation inputs, each once: a find shared by many rows'
	// intersections is hashed and indexed once, not once per row
	operands map[*query.Section]*query.Operand
	// hashes are the held answers' AnswerHash, each once: the members of every group of one group answer (a file
	// list's relations: one per file pair) name it, and hashing encodes the whole answer
	hashes map[*query.Section]string
	// members are the held group answers read for their groups' members, each once: a relations page asks the
	// members of every file pair it shows, and reading the whole answer per pair made a page quadratic
	members map[*query.Section]*query.MembersIndex
	// configs are the configuration ends of the held origins answers Origin.config read, each once
	configs map[*query.Section][]query.ConfigEnd
	// keys are the names by which the held origins answers took their value out of each input, each once
	keys map[*query.Section]map[string][]string
	// secrets are the variables whose value no answer shows (Engine.secretVariables), once; nil: not asked
	secrets *secretVariables
	// trails are the held answers' trail indexes the paths of their rows read (Origin.path, Op.path), each once
	trails map[*query.Section]*query.TrailIndex
	// wrapped are the held answers read as lists (section: their nodes by id, their results, their edges by node),
	// each once
	wrapped map[*query.Section]*section
	// store holds answers between documents (HeldAnswers; nil: none); paged are the keys of the held answers the
	// document paged with rows after its page, which it leaves to the store when it ends
	store HeldAnswers
	paged map[string]bool
	lists map[string]bool // the keys of the answers the document made into lists
}

func newRunner(rd query.Reader, store HeldAnswers) *runner {
	return &runner{rd: rd, held: map[string]*query.Section{}, heldSet: map[*query.Section]bool{},
		rows: map[string]weak.Pointer[query.Section]{}, operands: map[*query.Section]*query.Operand{},
		hashes: map[*query.Section]string{}, members: map[*query.Section]*query.MembersIndex{}, configs: map[*query.Section][]query.ConfigEnd{}, keys: map[*query.Section]map[string][]string{},
		trails: map[*query.Section]*query.TrailIndex{}, wrapped: map[*query.Section]*section{}, store: store,
		paged: map[string]bool{}, lists: map[string]bool{}}
}

// wrap is answer s read as a list: once for a held answer, each time for a row's.
func (rn *runner) wrap(s *query.Section) *section {
	if w, ok := rn.wrapped[s]; ok {
		return w
	}
	w := wrap(s)
	if rn.heldSet[s] {
		rn.wrapped[s] = w
	}
	return w
}

// list records that the document made the answer of recipe r into a list (Engine.answer).
func (rn *runner) list(r recipe) error {
	if rn.store == nil {
		return nil
	}
	key, err := recipeKey(r, len(r)-1)
	if err != nil {
		return err
	}
	rn.lists[key] = true
	return nil
}

// page marks the list of recipe r as paged with rows after the page shown, and so every list its recipe is made from
// (a nested list's parents: the files whose relations are paged): the document leaves their held answers to the store
// (HeldAnswers), and the next page's document takes them instead of making them again.
func (rn *runner) page(r recipe) error {
	if rn.store == nil {
		return nil
	}
	for i := range r {
		key, err := recipeKey(r, i)
		if err != nil {
			return err
		}
		if rn.lists[key] {
			rn.paged[key] = true
		}
	}
	return nil
}

// recipeKey is the key the answer of step i of r is held by: the steps it is made from (madeOf), so a set several
// recipes read, each at another place among its steps, and a step many rows' recipes share, is made once.
func recipeKey(r recipe, i int) (string, error) {
	k, err := json.Marshal(madeOf(r, i))
	if err != nil {
		return "", fmt.Errorf("gql: a recipe key: %w", err)
	}
	return string(k), nil
}

// madeOf is step i of r after the steps it is made from (Args, In, and theirs), in their order in r, and no other. A
// position that names no earlier step is -1: the step is refused.
func madeOf(r recipe, i int) recipe {
	reads := make([]bool, i+1)
	reads[i] = true
	for k := i; k >= 0; k-- {
		if !reads[k] {
			continue
		}
		for _, of := range r[k].Args {
			if of >= 0 && of < k {
				reads[of] = true
			}
		}
		for _, of := range r[k].In {
			if of >= 0 && of < k {
				reads[of] = true
			}
		}
	}
	at := make([]int, i+1) // the place of each step kept
	var out recipe
	for k, st := range r[:i+1] {
		if !reads[k] {
			continue
		}
		at[k] = len(out)
		place := func(of int) int {
			if of < 0 || of >= k {
				return -1
			}
			return at[of]
		}
		if st.Args != nil {
			args := make([]int, len(st.Args))
			for j, of := range st.Args {
				args[j] = place(of)
			}
			st.Args = args
		}
		if st.In != nil {
			in := make(map[string]int, len(st.In))
			for name, of := range st.In {
				in[name] = place(of)
			}
			st.In = in
		}
		out = append(out, st)
	}
	return out
}

// membersIndex is group answer s read for its groups' members: once for a held answer, each time for a row's. run:
// s is the whole answer of a written query run on the held graph (a query or from step), named by its query.
func (rn *runner) membersIndex(s *query.Section, run bool) (*query.MembersIndex, error) {
	if x, ok := rn.members[s]; ok {
		return x, nil
	}
	var h string
	var err error
	if run {
		// the members come in the answer's edge order (query.Order: by member id), however the answer is named
		query.Order(s)
		h, err = query.RunName(s.Query)
	} else {
		h, err = rn.answerHash(s)
	}
	if err != nil {
		return nil, err
	}
	x, err := fromEngine(query.NewMembersIndex(s, h)) // a refusal (no group answer) is the engine's
	if err != nil {
		return nil, err
	}
	if rn.heldSet[s] {
		rn.members[s] = x
	}
	return x, nil
}

// answerHash is answer s's AnswerHash: once for a held answer, each time for a row's.
func (rn *runner) answerHash(s *query.Section) (string, error) {
	if h, ok := rn.hashes[s]; ok {
		return h, nil
	}
	h, err := query.AnswerHash(s)
	if err != nil {
		return "", err
	}
	if rn.heldSet[s] {
		rn.hashes[s] = h
	}
	return h, nil
}

// operand is answer s of a step that does do read as a set operation's input: once for a held answer, each time for a row's. The
// answer of a run or of a set operation is named by its question: to name it by all it holds costs as much as making it.
func (rn *runner) operand(s *query.Section, do string) (*query.Operand, error) {
	if o, ok := rn.operands[s]; ok {
		return o, nil
	}
	read := query.NewOperand
	switch do {
	case doQuery, doFrom:
		if s.Query.Ask == query.AskFind || len(s.Query.Starts) > 0 { // else an answer of no rows that no question gave (emptyFrom)
			read = query.NewOperandNamed
		}
	case string(query.AskIntersect), string(query.AskMinus), string(query.AskUnion):
		read = query.NewOperandNamed
	}
	o, err := read(s)
	if err != nil {
		return nil, err
	}
	if rn.heldSet[s] {
		rn.operands[s] = o
	}
	return o, nil
}

// cached is the answer of recipe key, if it is still held.
func (rn *runner) cached(key string) (*query.Section, bool) {
	if s, ok := rn.held[key]; ok {
		return s, true
	}
	if p, ok := rn.rows[key]; ok {
		if s := p.Value(); s != nil {
			return s, true
		}
		delete(rn.rows, key)
	}
	return nil, false
}

// run answers the recipe's last step. A step is made only when it is not held and a later step reads it (Args, In):
// an answer held, made earlier in the document or left by an earlier one (HeldAnswers), stands for the steps it was
// made from, so a page of a nested list whose answer was left makes none of its parents' steps again.
func (rn *runner) run(ctx context.Context, r recipe) (*query.Section, error) {
	if len(r) == 0 {
		return nil, fmt.Errorf("gql: an empty recipe")
	}
	secs := make([]*query.Section, len(r))
	var need func(i int) error
	need = func(i int) error {
		if secs[i] != nil {
			return nil
		}
		key, err := recipeKey(r, i)
		if err != nil {
			return err
		}
		if s, ok := rn.cached(key); ok {
			secs[i] = s
			return nil
		}
		rows := startsIn(r, i)
		if !rows {
			if s := rn.take(key); s != nil {
				secs[i] = s
				return nil
			}
		}
		for _, k := range r[i].Args {
			if k >= 0 && k < i { // a step naming no earlier step is refused by step
				if err := need(k); err != nil {
					return err
				}
			}
		}
		for _, k := range r[i].In {
			if k >= 0 && k < i {
				if err := need(k); err != nil {
					return err
				}
			}
		}
		if err := ctx.Err(); err != nil {
			return err // every engine construct a resolver runs passes here: an ended context runs no more
		}
		s, err := rn.step(ctx, r[i], r[:i], secs[:i])
		if err != nil {
			return err
		}
		if rows {
			rn.rows[key] = weak.Make(s)
		} else {
			rn.held[key], rn.heldSet[s] = s, true
		}
		secs[i] = s
		return nil
	}
	if err := need(len(r) - 1); err != nil {
		return nil, err
	}
	return secs[len(r)-1], nil
}

// startsIn reports whether the answer of step i of r is made from start nodes (one row's): such an answer is held
// while what asked for it holds it, never for the runner's life nor between documents.
func startsIn(r recipe, i int) bool {
	return slices.ContainsFunc(madeOf(r, i), func(st step) bool { return len(st.Starts) > 0 })
}

// step answers s from the answers of the steps made before it (earlier, of steps made).
func (rn *runner) step(ctx context.Context, s step, made recipe, earlier []*query.Section) (*query.Section, error) {
	arg := func(k int) (*query.Section, error) {
		if k >= len(s.Args) || s.Args[k] < 0 || s.Args[k] >= len(earlier) {
			return nil, fmt.Errorf("gql: step %s names no earlier step", s.Do)
		}
		return earlier[s.Args[k]], nil
	}
	switch s.Do {
	case doQuery:
		in, err := s.ins(earlier)
		if err != nil {
			return nil, err
		}
		return fromEngine(rn.rd.Run(ctx, query.Written{Text: s.Text, Starts: s.Starts, TestCode: s.TestCode, In: in,
			MembersOnly: s.MembersOnly, GroupsOnly: s.GroupsOnly, EndsOnly: s.EndsOnly, EachStart: s.EachStart, Routes: s.Routes, NearestWay: s.NearestWay}))
	case doOn:
		e, err := arg(0)
		if err != nil {
			return nil, err
		}
		in, err := s.ins(earlier)
		if err != nil {
			return nil, err
		}
		return fromEngine(rn.rd.On(ctx, e, query.Written{Text: s.Text, Starts: s.Starts, TestCode: s.TestCode, In: in}))
	case doNeighbours:
		return fromEngine(rn.rd.Neighbours(ctx, s.Starts, []string{s.Family}, s.Dir))
	case doAt:
		return fromEngine(rn.rd.At(ctx, s.Path, s.Line))
	case doLines:
		return rn.onLines(ctx, s)
	case doAggregate:
		if s.Agg == nil {
			return nil, fmt.Errorf("gql: an aggregate step names no table")
		}
		return fromEngine(rn.rd.Aggregate(ctx, *s.Agg))
	case doCycles:
		e, err := arg(0)
		if err != nil {
			return nil, err
		}
		if s.Cycles == nil {
			return nil, fmt.Errorf("gql: a cycles step names no basis")
		}
		var files *query.Section
		if s.Cycles.Imports {
			if files, err = arg(1); err != nil {
				return nil, err
			}
		}
		return fromEngine(query.Cycles(e, files, *s.Cycles))
	case doContract:
		f, err := arg(0)
		if err != nil {
			return nil, err
		}
		k, err := arg(1)
		if err != nil {
			return nil, err
		}
		return fromEngine(query.Contract(f, k))
	case doTestOnly:
		return rn.testOnly(ctx)
	case doTestsKnown:
		a, err := arg(0)
		if err != nil {
			return nil, err
		}
		return rn.knownByTests(ctx, a)
	case doFrom:
		e, err := arg(0)
		if err != nil {
			return nil, err
		}
		starts := make([]string, 0, len(e.Result))
		w := wrap(e)
		for _, n := range w.results() {
			starts = append(starts, n.Handle)
		}
		if len(starts) == 0 {
			return emptyFrom(e, "from"), nil
		}
		in, err := s.ins(earlier)
		if err != nil {
			return nil, err
		}
		return fromEngine(rn.rd.Run(ctx, query.Written{Text: s.Text, Starts: starts, TestCode: s.TestCode, In: in,
			MembersOnly: s.MembersOnly, EachStart: s.EachStart}))
	case doMembers:
		e, err := arg(0)
		if err != nil {
			return nil, err
		}
		if s.Optional && !hasGroup(e, s.Key) {
			return emptyFrom(e, "members"), nil
		}
		by := made[s.Args[0]].Do // arg(0) checked the position
		x, err := rn.membersIndex(e, by == doQuery || by == doFrom)
		if err != nil {
			return nil, err
		}
		return fromEngine(x.Of(s.Key, s.Own))
	case doGroup:
		e, err := arg(0)
		if err != nil {
			return nil, err
		}
		return fromEngine(rn.rd.Group(ctx, e, *s.Group))
	case string(query.AskIntersect), string(query.AskMinus), string(query.AskUnion):
		a, err := arg(0)
		if err != nil {
			return nil, err
		}
		b, err := arg(1)
		if err != nil {
			return nil, err
		}
		oa, err := rn.operand(a, made[s.Args[0]].Do)
		if err != nil {
			return nil, err
		}
		ob, err := rn.operand(b, made[s.Args[1]].Do)
		if err != nil {
			return nil, err
		}
		return fromEngine(query.CombineOperands(query.Ask(s.Do), oa, ob))
	}
	return nil, fmt.Errorf("gql: unknown step %q", s.Do)
}

// emptyFrom is the answer of no rows a step makes from earlier answer e (a from over no starts, the members of a group
// the answer does not have): e's breaks and frontier, complete as e is.
func emptyFrom(e *query.Section, what string) *query.Section {
	return &query.Section{Query: query.Query{Ask: query.AskFollow, Name: what, Hash: what + "-of-no-rows" + e.Query.Hash,
		Starts: []string{}, Generation: e.Query.Generation}, Nodes: []query.Node{}, Edges: []query.Edge{},
		Result: []string{}, Breaks: e.Breaks, Frontier: e.Frontier, Complete: e.Complete}
}

// hasGroup reports whether group answer g has a group of key.
func hasGroup(g *query.Section, key string) bool {
	for _, n := range g.Nodes {
		if n.Kind == query.NodeGroup && slices.Contains(n.Attrs, query.Attr{Name: query.GroupAttrKey, Value: key}) {
			return true
		}
	}
	return false
}
