package memgraph

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// A follow's kept lane (Desc.KeptLane): what the follow does in that lane is the same whatever its starts, so the held
// graph keeps the facts of the lane from one question to the next, and each is expanded once for all of them. What runs
// after an operation is most of the program, and the same most of it for every operation: each of the 42 writes of
// CometBFT followed 280,000 facts of its own.
//
// The facts kept are those of the lane that no start decides: under the start's context (any caller), and under an
// entry made in the lane. A fact of the lane under an entry another lane made is the question's own, since its returns
// are to the sites that question entered by; so are the facts of the other lanes, whose predicates may name earlier
// answers of the question. The asking run follows its own facts, hands a step to a kept one over (intoKept), takes the
// returns of a kept entry through its own site (summaryOf), and at its end reads what the kept facts it came to reach
// (takeKept). Its answer is the one it gives with no lane kept.

// keptKey names what a kept lane depends on: the written query, the earlier answers its predicates in that lane name,
// the code read and the type gate.
type keptKey struct {
	written, in string
	code        Code
	gate        bool
}

// keptLanes are the kept lanes of a held graph, dropped with the adjacency they were read from (forgetKept).
type keptLanes struct {
	mu sync.Mutex
	at map[keptKey]*keptLane
}

// keptLane is one kept lane: the run that expands its facts and what each of them records.
type keptLane struct {
	turn chan struct{} // held by the one question reading or growing it
	r    *run
	dead bool // a question left it unfinished, or its facts are not the same for every question (errKeptPending)
	brk  map[uint32][]uint32
	// classBrk are the breaks recorded where a node is first reached, by the node (factGraph.nodeBrk)
	classBrk map[uint32][]uint32
	subs     []string // per break of the run, what tells it from others of its kind at its node (brkKey)
	left     map[uint32][]ResEdge
	bytes    int64
}

// keptUse is an asking run's use of a kept lane: the kept facts each of its own facts steps to.
type keptUse struct {
	of *keptLane
	at map[uint32][]uint32
}

// sourceEnds is what one start of a per-source follow with a kept lane reaches (perSourceAnswer).
type sourceEnds struct {
	sinks  []uint32
	broken bool
}

// errKeptPending: a fact of the lane is decided by the sites its entry was entered by, which differ by question.
var errKeptPending = errors.New("memgraph: a fact of the kept lane depends on the question")

// takeLane is the kept lane of question d, its turn taken; the caller gives it back (keptLane.leave).
func (gr *Graph) takeLane(ctx context.Context, d *Desc, code Code, gate bool) (*keptLane, error) {
	key := keptKey{written: d.written, in: keptIn(d), code: code, gate: gate}
	for {
		gr.kept.mu.Lock()
		l := gr.kept.at[key]
		if l == nil {
			l = &keptLane{turn: make(chan struct{}, 1), brk: map[uint32][]uint32{}, classBrk: map[uint32][]uint32{}, left: map[uint32][]ResEdge{}}
			l.r = gr.newRun(d)
			l.r.ctx, l.r.keeps, l.r.fg, l.r.gateBasic = ctx, l, newFactGraph(), gate
			l.r.res.TestCode = code == WithTestCode
			if gr.kept.at == nil {
				gr.kept.at = map[keptKey]*keptLane{}
			}
			gr.kept.at[key] = l
		}
		gr.kept.mu.Unlock()
		select {
		case l.turn <- struct{}{}:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if l.dead {
			<-l.turn
			gr.kept.mu.Lock()
			if gr.kept.at[key] == l {
				delete(gr.kept.at, key)
			}
			gr.kept.mu.Unlock()
			continue
		}
		return l, nil
	}
}

// leave gives the lane's turn back. One left unfinished (an ended context, an error) is dropped.
func (l *keptLane) leave() {
	if l.r.err != nil || len(l.r.queue) > 0 {
		l.drop()
	}
	<-l.turn
}

func (l *keptLane) drop() {
	if !l.dead {
		l.dead = true
		l.r.gr.lifeGrew(-l.bytes)
		l.bytes = 0
	}
}

// forgetKept drops the kept lanes: the adjacency they were read from changed.
func (gr *Graph) forgetKept() {
	gr.kept.mu.Lock()
	defer gr.kept.mu.Unlock()
	for _, l := range gr.kept.at {
		gr.lifeGrew(-l.bytes)
	}
	gr.kept.at = nil
}

// keptIn names the earlier answers the predicates of d's kept lane read.
func keptIn(d *Desc) string {
	var in []string
	for _, p := range lanePreds(d) {
		in = append(in, p.Answer+"="+d.In[p.Answer]+"\x00"+p.Over+"\x00"+p.Key)
	}
	slices.Sort(in)
	return strings.Join(slices.Compact(in), "\x00\x00")
}

// lanePreds are the in predicates of what holds in d's kept lane.
func lanePreds(d *Desc) []*InPred {
	of := Desc{OtherwiseWhen: d.OtherwiseWhen}
	for _, ru := range d.Rules {
		if in(ru.InLanes, d.KeptLane) {
			of.Rules = append(of.Rules, ru)
		}
	}
	for _, er := range d.Ends {
		if in(er.InLanes, d.KeptLane) {
			of.Ends = append(of.Ends, er)
		}
	}
	for _, br := range d.Breaks {
		if in(br.InLanes, d.KeptLane) {
			of.Breaks = append(of.Breaks, br)
		}
	}
	return inPreds(&of)
}

// keepable says why lane d.KeptLane of d cannot be kept; "" where it can: its facts then depend on nothing of the
// question but what keptKey names.
func keepable(d *Desc) string {
	_, perSource := query.PerSourceKey(d.Trajectories)
	switch {
	case d.Ask != query.AskFollow || !perSource || !d.ResultsOnly || !d.MatchSites:
		return "a follow that matches sites, per source, for its results only"
	case len(d.Scope.Packages)+len(d.Scope.Files)+len(d.Scope.Functions)+len(d.Narrow.Vias)+len(d.Narrow.Kinds) > 0 || d.Narrow.Where != nil || d.Barrier != nil || len(d.Sinks) > 0:
		return "a follow with no scope, narrowing, barrier or sinks"
	case len(d.StopUnlessEnds) > 0 || d.StopAtBreak || d.StopPastStarts || d.Claim != "":
		return "a follow that is not stopped early"
	}
	for i := range d.Rules {
		ru := &d.Rules[i]
		if !in(ru.InLanes, d.KeptLane) {
			continue
		}
		if ru.SetsLane && ru.Lane != d.KeptLane {
			return "a lane no rule leaves"
		}
		if ru.Carry || ru.Stop || ru.Object != ObjectNone {
			return "a lane whose rules carry no read and no object"
		}
	}
	for i := range d.Ends {
		if in(d.Ends[i].InLanes, d.KeptLane) && d.Ends[i].Past {
			return "a lane with no end stated past a start"
		}
	}
	return ""
}

// broke records break i of the lane's run (sub: brkKey's) for the fact being expanded.
func (l *keptLane) broke(i int, sub string) {
	if i == len(l.subs) {
		l.subs = append(l.subs, sub)
	}
	if fg := l.r.fg; fg.class {
		l.classBrk[fg.classAt] = append(l.classBrk[fg.classAt], uint32(i))
	} else {
		l.brk[fg.cur] = append(l.brk[fg.cur], uint32(i))
	}
}

// decides reports whether one of these breaks of the lane's run leaves open what a fact comes to (ResBreak.Said: it does not).
func (l *keptLane) decides(breaks []uint32) bool {
	return slices.ContainsFunc(breaks, func(i uint32) bool { return !l.r.res.Breaks[i].Said })
}

// intoKept hands the step to fact k over to the kept lane, where k is one of its facts: false where it is the run's own.
func (r *run) intoKept(k factKey) bool {
	u := r.kept
	if u == nil || k.lane != r.d.KeptLane || k.entry != rootEntry && k.entry.lane != r.d.KeptLane {
		return false
	}
	s := u.of.r
	if k.read != noRead || k.obj != noObj {
		r.fail(fmt.Errorf("memgraph: query %s: a fact of its kept lane carries a read or an object", r.d.Name))
		return true
	}
	id, known := s.fg.ids[k]
	if !known {
		expanded, scanned, facts := s.res.Expanded, s.res.Scanned, len(s.fg.node)
		s.ctx, s.fg.cur, s.carry = r.ctx, noFact, noObj
		s.reach(k.entry, k.node, k.lane, k.read, true)
		id = s.fg.ids[k]
		if _, err := s.loop(r.ctx); err != nil {
			r.fail(err)
			s.fail(err)
			return true
		}
		r.res.Expanded += s.res.Expanded - expanded
		r.res.Scanned += s.res.Scanned - scanned
		n := capacity.TabulationCost(int64(len(s.fg.node) - facts))
		u.of.bytes += n
		r.gr.lifeGrew(n)
		if len(s.fg.pend) > 0 {
			r.fail(errKeptPending)
			return true
		}
	}
	if !slices.Contains(u.at[r.fg.cur], id) {
		u.at[r.fg.cur] = append(u.at[r.fg.cur], id)
	}
	return true
}

// summaryOf are the returns out of entry e known now: all of them, where e is an entry of the kept lane.
func (r *run) summaryOf(e entryKey) []popAt {
	if r.kept != nil && e.lane == r.d.KeptLane {
		return r.kept.of.r.summary[e]
	}
	return r.summary[e]
}

// takeKept adds to the run's result what the kept facts it came to record, and states what each start reaches
// (Result.sources).
func (r *run) takeKept() error {
	u, s := r.kept, r.kept.of.r
	seen := make([]uint32, len(s.fg.node))
	stamp := uint32(0)
	from := func(roots []uint32) []uint32 {
		stamp++
		var facts []uint32
		add := func(ids []uint32) {
			for _, g := range ids {
				if seen[g] != stamp {
					seen[g] = stamp
					facts = append(facts, g)
				}
			}
		}
		add(roots)
		for k := 0; k < len(facts); k++ {
			add(s.fg.out[facts[k]])
		}
		return facts
	}
	var all []uint32
	for _, ids := range u.at {
		all = append(all, ids...)
	}
	slices.Sort(all)
	classed := map[uint32]bool{}
	own := r.fg // the breaks below are the kept facts' (sourceEnds), none of the run's own
	r.fg = nil
	record := func(at []uint32) {
		for _, i := range at {
			b := s.res.Breaks[i]
			b.Candidates = slices.Clone(b.Candidates)
			r.brkKey(u.of.subs[i], b)
		}
	}
	for k, f := range from(slices.Compact(all)) {
		if k&1023 == 0 {
			if err := r.ctx.Err(); err != nil {
				return err
			}
		}
		record(u.of.brk[f])
		if n := s.fg.node[f]; len(u.of.classBrk[n]) > 0 && !classed[n] && !r.classed[n] {
			classed[n] = true
			record(u.of.classBrk[n])
		}
		for _, en := range s.fg.ends[f] {
			r.res.Ends[en.node] = appendOnce(r.res.Ends[en.node], en.name)
		}
		for _, e := range u.of.left[f] {
			r.leaveOut(e)
		}
	}
	r.fg = own
	end, _ := query.PerSourceKey(r.d.Trajectories)
	r.res.sources = make([]*sourceEnds, len(own.starts))
	reached := make([]uint32, len(own.node)) // the start (1-based) that last reached a fact
	known := map[string]*sourceEnds{}        // what the kept facts reach from one set of them: the starts mostly share it
	for i, st := range own.starts {
		sinks, broken, ok := own.sinks(st, uint32(i+1), reached, end)
		if !ok {
			continue // its facts depend on the starts beside it: it is run alone
		}
		var roots []uint32
		for f, ids := range u.at {
			if reached[f] == uint32(i+1) {
				roots = append(roots, ids...)
			}
		}
		slices.Sort(roots)
		roots = slices.Compact(roots)
		key := fmt.Sprint(roots)
		if known[key] == nil {
			k := &sourceEnds{}
			for _, f := range from(roots) {
				for _, en := range s.fg.ends[f] {
					if en.name == end {
						k.sinks = append(k.sinks, en.node)
					}
				}
				k.broken = k.broken || u.of.decides(u.of.brk[f]) || u.of.decides(u.of.classBrk[s.fg.node[f]])
			}
			known[key] = k
		}
		r.res.sources[i] = &sourceEnds{sinks: slices.Concat(sinks, known[key].sinks), broken: broken || known[key].broken}
	}
	return nil
}

// keptMade is what readers made of the whole graph, by the reader's key (query.Reader Kept).
type keptMade struct {
	mu sync.Mutex
	at map[string]any
}

// Kept is what build made for key, once for the graph's life. Two askers at once may both make it: the first made is
// kept, and both make the same.
func (r *reader) Kept(key string, build func() (any, int64, error)) (any, error) {
	m := &r.gr.made
	m.mu.Lock()
	v, ok := m.at[key]
	m.mu.Unlock()
	if ok {
		return v, nil
	}
	v, bytes, err := build()
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if held, ok := m.at[key]; ok {
		return held, nil
	}
	if m.at == nil {
		m.at = map[string]any{}
	}
	m.at[key] = v
	r.gr.lifeGrew(bytes)
	return v, nil
}
