package memgraph

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// reader is the held graph behind the one way in (query.Reader).
type reader struct {
	gr *Graph
	// claimsSince is, by the name of a language, the first model version that records its claims (NewReaderOf)
	claimsSince map[string]int
	// share, on a view (Shared), holds the sub-query tabulations of every question the view runs
	share *SubShare
}

// Shared is a view of the reader whose questions share their sub-query tabulations (query.Sharer); its questions may
// run at once, from one asker or several (viewshare.go). Under a unit meter (capacity.WithMeter on the question's
// context) a tabulation is charged to it as it grows (capacity.TabulationCost of its facts), and the charges end
// when the tabulation is collected (with the view, or once dropped from it), beside the answers the same meters are
// charged for. Uncharged, a detector run's views held the run's largest working memory beside it unseen by admission
// (the graph service, a large project: more detectors running than the run's slots, each holding its tabulations, past the
// service's memory limit).
func (r *reader) Shared(context.Context) query.Reader {
	return &reader{gr: r.gr, claimsSince: r.claimsSince, share: newViewShare()}
}

// NewReader is the one way into held graph gr: the command or worker that holds a generation wires it
// once and every question goes through it.
func NewReader(gr *Graph) query.Reader { return &reader{gr: gr} }

// NewReaderOf is NewReader for a graph an earlier version of the code may have made: claimsSince is what the languages'
// packages state of it (registry.ClaimsSince).
func NewReaderOf(gr *Graph, claimsSince map[string]int) query.Reader {
	return &reader{gr: gr, claimsSince: claimsSince}
}

// Run decodes w (a written query of the tree by name, or a user's query), checks it, and runs it from its starts.
func (r *reader) Run(ctx context.Context, w query.Written) (*query.Section, error) {
	d, starts, short, err := r.prepare(ctx, w)
	if err != nil {
		return nil, err
	}
	if w.Routes {
		if d.Trajectories != "" && d.Claim == "" || d.Trajectories == query.GroupVerdict || d.Group != nil || d.Ask == query.AskFind || w.MembersOnly || w.GroupsOnly || w.CompleteOnly {
			return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("query %s: only a follow whose answer is not grouped keeps its routes", d.Name))
		}
		d = d.plain()
	}
	if w.NearestWay && (d.Claim != query.ClaimSomePath || d.MatchSites || len(starts) != 1 || len(short) > 0 || w.Routes || w.CompleteOnly) {
		return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("query %s: the nearest way is that of a follow from one start, which claims that some path holds and matches no call sites", d.Name))
	}
	if w.CompleteOnly {
		return r.completeOnly(ctx, w, d, starts, short)
	}
	if w.EachStart && len(w.Starts) > 1 {
		return r.eachStart(w, d, starts, short)
	}
	if len(short) > 0 {
		return r.withShort(ctx, w, d, short)
	}
	names := perStartNames(d)
	_, cohort := query.CohortKey(d.Trajectories)
	switch {
	case d.Trajectories == query.GroupVerdict:
		if len(starts) == 0 {
			// the question states its own starts (StartKinds, StartWhen): every node they hold at is decided alone
			if starts, err = r.gr.ownStarts(ctx, d, codeOf(w)); err != nil {
				return nil, err
			}
		}
		alone := r.gr.oneStart(d, starts, codeOf(w))
		if len(names) > 0 {
			if alone, err = r.perStart(w, d.Name, names, query.GroupEnd); err != nil {
				return nil, err
			}
		}
		return r.gr.verdictGroups(ctx, d, starts, alone)
	case len(names) > 0 && !cohort && len(w.Starts) == 1:
		// one start: its per-start answer is the whole answer, and the question's own answer (its verdict, breaks
		// and witness) is the answer from that start
		alone, err := r.perStart(w, d.Name, names, "")
		if err != nil {
			return nil, err
		}
		res, err := alone(ctx, 0)
		if err != nil {
			return nil, err
		}
		return r.gr.answer(ctx, res, true)
	case len(names) > 0:
		return r.perStartCohorts(ctx, w, d, names)
	}
	if w.NearestWay {
		if s, err := r.gr.nearestWay(ctx, d, starts, codeOf(w)); err != nil || s != nil {
			return s, err
		}
	}
	var record recording
	if w.Routes {
		record = recordRoutes
	}
	res, err := r.walk(ctx, d, starts, codeOf(w), record)
	if err != nil {
		return nil, err
	}
	if d.Group != nil {
		return r.gr.findGroups(ctx, res)
	}
	keepEnds(d, res)
	if w.GroupsOnly && d.Claim == "" && len(d.ins) == 0 && res.facts != nil {
		if end, ok := query.NearestKey(d.Trajectories); ok {
			return r.gr.nearestGroups(ctx, res, end, codeOf(w), w.EndsOnly)
		}
		if cohort {
			s, err := r.gr.groupsSection(ctx, res, nil)
			if err != nil {
				return nil, err
			}
			return r.gr.pathAnswer(ctx, res, s, true, true)
		}
	}
	section := r.gr.Section
	if w.MembersOnly && cohort && d.Claim == "" && len(d.ins) == 0 && res.facts != nil {
		// the starts are keyed by their own walks' recorded facts (aloneSigs), never by a reach over the answer's
		// paths, so the groups need none of them
		section = r.gr.membersSection
	}
	s, err := section(ctx, res)
	if err != nil {
		return nil, err
	}
	return r.gr.pathAnswer(ctx, res, s, true, true)
}

// walk runs d from starts on the whole graph, the reader's share holding its tabulations.
func (r *reader) walk(ctx context.Context, d *Desc, starts []uint32, code Code, record recording) (*Result, error) {
	res, err := r.gr.runRec(ctx, d, starts, code, nil, record, r.share)
	for errors.Is(err, errTabulationDropped) { // another asker's question left a shared tabulation it read unfinished
		res, err = r.gr.runRec(ctx, d, starts, code, nil, record, r.share)
	}
	return res, err
}

// plain is follow d as it goes and stops, without what it makes of that: no claim decided, no trajectories grouped, its
// paths in the answer. It reads what d reads and stops where d stops.
func (d *Desc) plain() *Desc {
	p := *d
	p.Claim, p.Trajectories, p.ResultsOnly, p.FirstBreaks, p.KeptLane = "", "", false, false, 0
	return &p
}

// completeOnly runs d, a plain find or follow, for its completeness alone (query.Written CompleteOnly): its answer is
// completeSection's. A question whose answer is more than its walk (trajectories, groups, a claim, in predicates, a
// start with no such argument) is refused: its completeness is decided past the walk.
func (r *reader) completeOnly(ctx context.Context, w query.Written, d *Desc, starts []uint32, short []shortCall) (*query.Section, error) {
	if len(short) > 0 || d.Trajectories != "" || d.Group != nil || d.Claim != "" || len(d.ins) > 0 || w.MembersOnly || w.GroupsOnly {
		return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("query %s: read for its completeness alone, a question is a plain find or follow", d.Name))
	}
	res, err := r.walk(ctx, d, starts, codeOf(w), 0)
	if err != nil {
		return nil, err
	}
	return r.gr.completeSection(ctx, res)
}

// keepEnds drops from res's results the ends naming none of d.KeepEnds (Desc.KeepEnds).
func keepEnds(d *Desc, res *Result) {
	if len(d.KeepEnds) == 0 {
		return
	}
	for n, names := range res.Ends {
		if !slices.ContainsFunc(names, func(e string) bool { return slices.Contains(d.KeepEnds, e) }) {
			delete(res.Ends, n)
		}
	}
}

// From continues an answer of w from a frontier handle of it.
func (r *reader) From(ctx context.Context, w query.Written, frontier string) (*query.Section, error) {
	if w.Routes {
		return nil, query.Refuse(query.InvalidArguments, errors.New("a continuation keeps no routes: ask them of the whole question"))
	}
	if len(w.Starts) > 0 || w.TestCode {
		return nil, query.Refuse(query.InvalidArguments, errors.New("a continuation starts at its handle and reads the code it names"))
	}
	d, err := r.descOf(ctx, w)
	if err != nil {
		return nil, err
	}
	if d.Group != nil {
		return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("query %s: a find's group has no frontier to continue", d.Name))
	}
	res, err := r.gr.Resume(ctx, d, frontier)
	if err != nil {
		return nil, err
	}
	return r.gr.answer(ctx, res, false)
}

// FromOn continues an answer of w run on the earlier answer from a frontier handle of it, on the same answer.
func (r *reader) FromOn(ctx context.Context, earlier *query.Section, w query.Written, frontier string) (*query.Section, error) {
	if w.Routes {
		return nil, query.Refuse(query.InvalidArguments, errors.New("a continuation keeps no routes: ask them of the whole question"))
	}
	earlier, err := query.Materialized(earlier) // a question on an answer reads its groups' members
	if err != nil {
		return nil, err
	}
	if len(w.Starts) > 0 || w.TestCode {
		return nil, query.Refuse(query.InvalidArguments, errors.New("a continuation starts at its handle and reads the code it names"))
	}
	d, err := r.descOf(ctx, w)
	if err != nil {
		return nil, err
	}
	if d.Group != nil {
		return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("query %s: a find's group has no frontier to continue", d.Name))
	}
	res, err := r.gr.ResumeOn(ctx, earlier, d, frontier)
	if err != nil {
		return nil, err
	}
	return r.gr.answer(ctx, res, false)
}

// On runs w on the earlier answer: the earlier answer's node and edge sets are a mask the traversal tests at every
// step.
func (r *reader) On(ctx context.Context, earlier *query.Section, w query.Written) (*query.Section, error) {
	if w.Routes {
		return nil, query.Refuse(query.InvalidArguments, errors.New("a question on an earlier answer keeps no routes: ask them of the whole question"))
	}
	earlier, err := query.Materialized(earlier) // a question on an answer reads its groups' members
	if err != nil {
		return nil, err
	}
	d, starts, short, err := r.prepare(ctx, w)
	if err != nil {
		return nil, err
	}
	if len(short) > 0 {
		return nil, short[0].refusal()
	}
	if groups, err := groupKinds(d); err != nil {
		return nil, err
	} else if groups {
		return r.gr.onGroups(earlier, d)
	}
	if d.Group != nil {
		return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("query %s: a find's group groups the generation's matches: "+
			"group an earlier answer with Reader.Group", d.Name))
	}
	res, err := r.gr.on(ctx, earlier, d, starts, codeOf(w))
	if err != nil {
		return nil, err
	}
	return r.gr.answer(ctx, res, true)
}

// prepare is w's query and start nodes (handles); a query that does not decode or check, or is asked wrongly, is
// refused. A start, a call, whose argument the query asks (Desc.StartArgument) and which passes fewer arguments is
// no start: it is among short, answered by a gap of its own (withShort).
func (r *reader) prepare(ctx context.Context, w query.Written) (d *Desc, starts []uint32, short []shortCall, err error) {
	d, err = r.descOf(ctx, w)
	if err != nil {
		return nil, nil, nil, err
	}
	if d.Ask == query.AskFind && len(w.Starts) > 0 {
		return nil, nil, nil, query.Refuse(query.InvalidArguments, fmt.Errorf("find %s takes no start node", d.Name))
	}
	if len(w.Starts) == 0 && len(d.StartKinds) == 0 {
		return nil, nil, nil, query.Refuse(query.InvalidArguments, fmt.Errorf("query %s names no start: give its starts", d.Name))
	}
	if len(w.Starts) == 0 && (d.StartEntry || d.StartSubject || d.StartFailing || d.StartArgument != nil || d.StartOperand != nil) {
		// each names the node a start handle stands for; a node the query's own start matches stands for itself, so the
		// question would begin where nothing leads and answer nothing, complete
		return nil, nil, nil, query.Refuse(query.InvalidArguments, fmt.Errorf("query %s: startEntry, startSubject, startFailing, startArgument and "+
			"startOperand are read of the starts given: find them first, then ask this query from that answer", d.Name))
	}
	starts = make([]uint32, 0, len(w.Starts))
	for i, h := range w.Starts {
		n, err := r.gr.nodeOfHandle(h)
		if err != nil {
			return nil, nil, nil, err
		}
		// a query that states its start kinds is asked of nodes of those kinds only:
		// another kind answers nothing, which is no answer
		if len(d.StartKinds) > 0 && !in(d.StartKinds, r.gr.Kinds[n]) {
			return nil, nil, nil, query.Refuse(query.WrongSubjectKind, fmt.Errorf("query %s starts at a node of kind %v, handle %s names a %s",
				d.Name, d.StartKinds, h, r.gr.Kinds[n]))
		}
		if d.StartArgument != nil {
			call := n
			if n, err = r.gr.argumentOf(n, *d.StartArgument); err != nil {
				var none *noSuchArgument
				if errors.As(err, &none) {
					short = append(short, shortCall{start: i, handle: h, call: call, missing: none})
					continue
				}
				return nil, nil, nil, query.Refuse(query.WrongSubjectKind, fmt.Errorf("handle %s: %w", h, err))
			}
			if d.Direction == query.Backward {
				starts = append(starts, r.gr.pointedArgument(call, *d.StartArgument)...)
			}
		}
		if d.StartEntry {
			if r.gr.Kinds[n] != KindCallable || !r.gr.Fn(n) {
				return nil, nil, nil, query.Refuse(query.WrongSubjectKind, fmt.Errorf("handle %s: startEntry: the node is no callable with a body", h))
			}
			n = r.gr.fns[n].blockStart(0)
		}
		if d.StartSubject {
			if n, err = r.gr.subjectOf(n); err != nil {
				return nil, nil, nil, query.Refuse(query.WrongSubjectKind, fmt.Errorf("handle %s: %w", h, err))
			}
		}
		if d.StartFailing {
			op := n
			if _, _, ok := r.gr.opOf(op); !ok {
				return nil, nil, nil, query.Refuse(query.WrongSubjectKind, fmt.Errorf("handle %s: startFailing: the node is no operation", h))
			}
			if n, ok := r.gr.failingOf(op); ok {
				starts = append(starts, n)
			} else {
				short = append(short, shortCall{start: i, handle: h, call: op, missing: errNoFailing})
			}
			continue
		}
		if d.StartOperand != nil {
			if n, err = r.gr.operandOf(n, uint32(*d.StartOperand)); err != nil {
				return nil, nil, nil, query.Refuse(query.WrongSubjectKind, fmt.Errorf("handle %s: %w", h, err))
			}
		}
		starts = append(starts, n)
	}
	return d, starts, short, nil
}

// A shortCall is a start of a question asking a value of it that it does not have: argument i of a call that passes fewer
// (Desc.StartArgument), or the value an operation fails on where none is stored (Desc.StartFailing): the start's position in
// the question's starts, its handle, the operation and what it lacks.
type shortCall struct {
	start   int
	handle  string
	call    uint32
	missing error
}

// refusal is the refusal of a question that cannot answer short call c by a gap of its own (a question asked on an
// earlier answer, one asked start by start, one naming its trajectories or a claim).
func (c shortCall) refusal() error {
	return query.Refuse(query.WrongSubjectKind, fmt.Errorf("handle %s: %w", c.handle, c.missing))
}

// NoSuchArgumentBreak is the break kind of a call a question asks an argument of that the call does not pass
// (Desc.StartArgument): the source states no argument there, so no value at that position has an origin, a reach or a
// guard. The call's own answer names it, beside the answers of the question's other starts (the
// answer carries on around it and is not complete).
const NoSuchArgumentBreak = "no_such_argument"

// withShort answers question w whose starts short pass no argument where d asks one: each a break of kind
// NoSuchArgumentBreak at its call, with the answer from the question's other starts beside them (their union).
func (r *reader) withShort(ctx context.Context, w query.Written, d *Desc, short []shortCall) (*query.Section, error) {
	if d.Trajectories != "" || d.Claim != "" || len(perStartNames(d)) > 0 {
		return nil, short[0].refusal()
	}
	calls := make([]uint32, len(short))
	res := &Result{Desc: d, Ends: map[uint32][]string{}}
	for i, c := range short {
		calls[i] = c.call
		b := ResBreak{At: c.call, Kind: NoSuchArgumentBreak, Reason: model.ReasonLanguageStatesNone,
			Detail: c.missing.Error(), Paths: 1, Far: c.call, NoneStored: true}
		if errors.Is(c.missing, errNoFailing) {
			b.Kind, b.Reason = "not_modelled", model.ReasonNotBuilt
		}
		res.Breaks = append(res.Breaks, b)
	}
	res.Starts, res.Nodes = calls, slices.Clone(calls)
	gaps, err := r.gr.Section(ctx, res)
	if err != nil {
		return nil, err
	}
	if len(short) == len(w.Starts) {
		return gaps, nil
	}
	rest := w
	rest.Starts = make([]string, 0, len(w.Starts)-len(short))
	for i, h := range w.Starts {
		if !slices.ContainsFunc(short, func(c shortCall) bool { return c.start == i }) {
			rest.Starts = append(rest.Starts, h)
		}
	}
	others, err := r.Run(ctx, rest)
	if err != nil {
		return nil, err
	}
	return query.Combine(query.AskUnion, others, gaps)
}

// subjectOf is the value operation node v acts on: its one operand of role RoleBase or RoleReceiver; an error names
// a node with none, or with several.
func (gr *Graph) subjectOf(v uint32) (uint32, error) {
	if _, _, ok := gr.opOf(v); !ok {
		return 0, fmt.Errorf("subject: the node is no operation")
	}
	var found []uint32
	gr.Rev.Edges(v, graphaccess.FamOperand, func(k uint32) {
		if r := model.OperandRole(gr.Rev.Aux[k]); r == model.RoleBase || r == model.RoleReceiver {
			found = append(found, gr.Rev.To[k])
		}
	})
	if len(found) != 1 {
		return 0, fmt.Errorf("subject: the operation has %d operands of role base or receiver, not one", len(found))
	}
	return found[0], nil
}

// errNoFailing says that what an operation fails on is not stored.
var errNoFailing = errors.New("the value that decides whether this operation fails is not stored: whether something checks it is not known")

// failingOf is the value that decides whether operation node v, which may fail, does: the size a collection or a channel is
// made with (the capacity where the length is a literal, which no condition is about), the value a method is taken of
// (model.RoleBound) or called on, else the value at operand slot 0, as a list indexed or what is dereferenced. False: it is not stored.
func (gr *Graph) failingOf(v uint32) (uint32, bool) {
	var first, bound, receiver, size uint32
	var hasFirst, hasBound, hasReceiver, hasSize bool
	gr.Rev.Edges(v, graphaccess.FamOperand, func(k uint32) {
		to, role := gr.Rev.To[k], model.OperandRole(gr.Rev.Aux[k])
		switch {
		case gr.Rev.Slot[k] == 0:
			first, hasFirst = to, true
		case role == model.RoleBound:
			bound, hasBound = to, true
		case role == model.RoleReceiver:
			receiver, hasReceiver = to, true
		case role == model.RoleSize:
			size, hasSize = to, true
		}
	})
	kind := model.OpInvalid // of the operation that makes the first value
	if f, i, ok := gr.opOf(first); hasFirst && ok {
		kind = f.b.Ops.Kind[i]
	}
	switch {
	case hasBound && !hasFirst:
		return bound, true
	case hasReceiver && kind == model.OpFuncRef:
		return receiver, true
	case hasSize && kind == model.OpLiteral:
		return size, true
	}
	return first, hasFirst
}

// operandOf is the value operation node v uses at operand slot s; an error names a node with no operand there.
func (gr *Graph) operandOf(v, s uint32) (uint32, error) {
	if _, _, ok := gr.opOf(v); !ok {
		return 0, fmt.Errorf("operand %d: the node is no operation", s)
	}
	found, ok := uint32(0), false
	gr.Rev.Edges(v, graphaccess.FamOperand, func(k uint32) {
		if gr.Rev.Slot[k] == s && !ok {
			found, ok = gr.Rev.To[k], true
		}
	})
	if !ok {
		return 0, fmt.Errorf("operand %d: the operation has none there", s)
	}
	return found, nil
}

// noSuchArgument is the error of a call asked for argument i that passes args arguments.
type noSuchArgument struct{ i, args int }

func (e *noSuchArgument) Error() string {
	return fmt.Sprintf("argument %d: the call has %d argument(s)", e.i, e.args)
}

// argumentOf is the value call node c passes as argument i: its operand at slot 3+i (slot 0 is the callee, 1 and 2
// a receiver). A node that is no call is an error naming what it is; a call with fewer arguments is a
// *noSuchArgument.
func (gr *Graph) argumentOf(c uint32, i int) (uint32, error) {
	f, op, ok := gr.opOf(c)
	if !ok || (f.b.Ops.Kind[op] != model.OpCall && f.b.Ops.Kind[op] != model.OpOpaqueCall) {
		return 0, fmt.Errorf("argument %d: the node is no call", i)
	}
	found, args := uint32(0), 0
	ok = false
	gr.Rev.Edges(c, graphaccess.FamOperand, func(k uint32) {
		if s := gr.Rev.Slot[k]; s >= 3 {
			args = max(args, int(s)-2)
			if int(s)-3 == i {
				found, ok = gr.Rev.To[k], true
			}
		}
	})
	if !ok {
		return 0, &noSuchArgument{i: i, args: args}
	}
	return found, nil
}

// pointedArgument is what call node c reads of what its argument i points at, where a role of its callee's rule is of that
// (catalog.OperandRole.Pointed): the text of a path that C passes by its address. A question where the argument comes from
// is of that text too.
func (gr *Graph) pointedArgument(c uint32, i int) (reads []uint32) {
	f, op, ok := gr.opOf(c)
	if !ok {
		return nil
	}
	l, from := &f.x.Library, uint32(i)+3
	lo, hi := cellbind.LibRows(f.x, op)
	for n := lo; n < hi; n++ {
		if l.End[n] != model.EndRead || l.From[n] != from || l.Field[n] != (model.KeyHash{}) {
			continue
		}
		if at, ok := f.passedNode(op, from, l.Pass[n], n); ok {
			reads = append(reads, at)
		}
	}
	return reads
}

// descOf is w's decoded and checked query, its in predicates bound to w's In answers; a query that does not decode
// or check is refused.
func (r *reader) descOf(ctx context.Context, w query.Written) (*Desc, error) {
	var d *Desc
	var err error
	switch {
	case w.Name != "" && len(w.Text) > 0:
		err = errors.New("memgraph: a written query is named or written, not both")
	case w.Name != "":
		d, err = Query(w.Name)
	case len(w.Text) > 0:
		d, err = UserQuery(w.Text)
	default:
		err = errors.New("memgraph: no query: name a written query or write one")
	}
	if err != nil {
		return nil, query.Refuse(query.InvalidArguments, err)
	}
	if w.Name != "" {
		if len(w.In) > 0 {
			return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("query %s is a written query of the tree: it names no answer", w.Name))
		}
		return r.flowOf(d, w) // shared by every question: never bound, a question's sinks bound on a copy
	}
	if err := r.gr.bindIn(ctx, d, w.In); err != nil {
		return nil, err
	}
	r.gr.bindOpen(d)
	return r.flowOf(d, w)
}

// flowOf is d asked with w's flow (query.Flow): an origins or reach question states its sinks or the whole answer
// (All) here, unless its file states its own flow (a barrier, sinks by end name or All: Desc.statesFlow), which is
// then not asked whole; one stating none is refused with what to state (query.FlowRequired). Sinks are bound on a
// copy of d, an exists question. A question of another ask takes no flow.
func (r *reader) flowOf(d *Desc, w query.Written) (*Desc, error) {
	f := w.Flow
	if !d.flowQuestion() {
		if f.Stated() || f.Exists {
			return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("query %s asks %s: only an origins or reach question takes a flow", d.Name, d.Ask))
		}
		return d, nil
	}
	switch {
	case len(f.Sinks) > 0 && f.All != "":
		return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("query %s: a flow states its sinks or the whole answer (all), not both", d.Name))
	case len(f.Sinks) > 0 && !f.Exists:
		return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("query %s: sinks are asked with exists (Flow.Exists); forall is a written query's, over end names", d.Name))
	case f.Exists && len(f.Sinks) == 0:
		return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("query %s: exists states no sink", d.Name))
	case f.All != "" && d.statesFlow():
		return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("query %s states its own flow (a barrier, sinks or all): it is not asked whole", d.Name))
	case len(f.Sinks) > 0 && (len(d.StopUnlessEnds) > 0 || d.StopAtBreak || d.StopPastStarts || d.All != ""):
		return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("query %s states its sinks by end name or all: it takes no sink nodes", d.Name))
	case !f.Stated() && !d.statesFlow():
		return nil, query.FlowRequired(d.Name, len(w.Starts))
	case len(f.Sinks) == 0:
		return d, nil
	}
	bound := *d
	// the answer's results are the sinks arrived at: the question's other ends name its nodes no longer
	bound.KeepEnds = []string{sinkEnd.Name}
	bound.Sinks, bound.sink = make([]uint32, 0, len(f.Sinks)), make(map[uint32]bool, len(f.Sinks))
	for _, h := range f.Sinks {
		n, err := r.gr.nodeOfHandle(h)
		if err != nil {
			return nil, err
		}
		if !bound.sink[n] {
			bound.sink[n] = true
			bound.Sinks = append(bound.Sinks, n)
		}
	}
	return &bound, nil
}

func codeOf(w query.Written) Code {
	if w.TestCode {
		return WithTestCode
	}
	return ProductionCode
}
