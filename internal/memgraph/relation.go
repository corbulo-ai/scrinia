package memgraph

import (
	"bufio"
	"cmp"
	"container/heap"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The relation runner: one question asked from every start of a set, each start's answer exactly the one the
// question asked alone from that start gives (ORACLE by construction: each start is its own demand run), written as
// sorted rows. The starts run concurrently through the capacity fan-out; rows are buffered up to a stated budget,
// sorted, spilled to the run's scratch as a run file when over it, and the runs merged k-way when read, so the
// relation is the same at every width, in every start order, and under every budget. The starts share one tabulation
// (relation_tab.go), so a callee's facts are expanded once for every start entering it; its partitions and their
// release and an order-independent subsumption are not part of it.

// RelationRow is one row of a relation: per start, an end its answer reaches (Node, Text: its end texts sorted and
// joined), a break (Break; Node, Text: the break kind, Reason) or a frontier fact (Frontier; Node: where a scoped
// question's run left its scope, which only a start asked alone has: a tabulated question has no scope,
// relationTabulates). A declaration the answer reaches is an end or a break at a declaration node.
type RelationRow struct {
	Start    uint32
	Break    bool
	Frontier bool
	// Path: a path row of a relation asked for its paths (RelationConfig.Paths): Node is a node a path of the start's
	// answer reaches, Sites the sites the path entered callees through (outermost first), Ord its place in the order
	// the answer's paths are read (ansEnds), so the rows of a start read back in that order
	Path   bool
	Ord    uint32
	Sites  []uint32
	Node   uint32
	Text   string
	Reason model.Reason
	// AnswerNode, AnswerEdge: an answer row of a relation asked for its answers (RelationConfig.Answers): Node a node
	// the start's answer reached, or Edge an edge it followed (Node its From), Ord its place in Result.Nodes or
	// Result.Edges; an edge taken through call sites (Result.Crossings: Crossed) has them in Sites, Pop its direction
	AnswerNode bool
	AnswerEdge bool
	Edge       ResEdge
	Crossed    bool
	Pop        bool
}

// rowKind is a row's kind as it is ordered and spilled: 0 an end, 1 a break, 2 a frontier fact, 3 a path row, 4 an
// answer node, 5 an answer edge.
func (r RelationRow) rowKind() byte {
	switch {
	case r.AnswerEdge:
		return 5
	case r.AnswerNode:
		return 4
	case r.Path:
		return 3
	case r.Frontier:
		return 2
	case r.Break:
		return 1
	}
	return 0
}

// compareRows orders rows by start, then ends before breaks before frontier facts before path rows, then a path row's
// order, then node, text, reason and sites.
func compareRows(a, b RelationRow) int {
	return cmp.Or(cmp.Compare(a.Start, b.Start), cmp.Compare(a.rowKind(), b.rowKind()), cmp.Compare(a.Ord, b.Ord),
		cmp.Compare(a.Node, b.Node), strings.Compare(a.Text, b.Text), cmp.Compare(a.Reason, b.Reason), slices.Compare(a.Sites, b.Sites))
}

// RelationConfig is where and how a relation keeps its rows: Scratch, the directory its spilled runs go to (required);
// RunBytes, the bytes of rows buffered before a sorted run is spilled (0: derived from the limits, relationRunBytes);
// Code, the code its question reads (RunCode: ProductionCode, the zero value, or WithTestCode).
type RelationConfig struct {
	Code     Code
	Scratch  string
	RunBytes int64
	// PartitionBytes is the cost at which a partition of the relation's tabulation is closed and released (0: derived
	// from the limits, relationPartitionBytes)
	PartitionBytes int64
	// Share holds the sub-query tabulations (a narrowing's callee query) the relation's partitions and its starts
	// asked alone read and add to: a sub-query's facts depend only on the sub-query (SubShare), so a run asking several
	// relations of one question passes one share and tabulates each sub-query once for all of them. Nil: the relation
	// holds a share of its own, dropped (its charge returned) when it returns.
	Share *SubShare
	// sink is the buffer the relation's rows go to (Relation: one for its partitions, its starts asked alone and the
	// rest); nil: relationOf makes its own
	sink *rowSink
	// Paths asks the relation for its answers' paths as well (opt-in; nil: ends, breaks and frontier facts only): per
	// start, a path row for every node a path of its answer reaches from it under each list of sites it entered
	// callees through (ansEnds), not going on past a node Paths.Stop names. A tabulation summarises a callee once for
	// every site entering it, so it states no site list: such a relation's starts are each asked by their own demand
	// run (counted, RelationRows.Alone).
	Paths *RelationPaths
	// Answers asks the relation for its answers' nodes and edges as well (opt-in; false: no answer rows): per start, a
	// row for every node its answer reached and every edge it followed, with the call sites the edge was taken
	// through, so a reader rebuilds the start's answer (relationAnswers) as its own question gives it. Like Paths, such
	// a relation's starts are each asked by their own demand run.
	Answers bool
}

// RelationPaths is what a relation asked for its paths reads (RelationConfig.Paths).
type RelationPaths struct {
	// Stop names the nodes a path is not followed past (the node itself is a row); nil: none.
	Stop func(n uint32) bool
}

// relationRunBytes is the row buffer of a relation run under lim: a quarter of the question memory's share of one unit
// of the width (QuestionMemory / UnitWidth / 4), so the buffer and the width's demand runs fit the question memory
// together.
func relationRunBytes(lim *capacity.Limits) int64 {
	return max(lim.Value(capacity.QuestionMemory)/max(lim.Value(capacity.UnitWidth), 1)/4, 1)
}

// RelationRows are a relation's rows: its spilled runs and its in-memory run, read merged in row order.
type RelationRows struct {
	runs       []string // spilled run files, each sorted
	mem        []RelationRow
	SpillBytes int64 // bytes written to spilled runs
	// Alone are the starts asked by their own demand run (the tabulation could not answer them as that run would),
	// Expanded the facts the relation's runs expanded (its tabulations' and those demand runs'), SubFacts the facts its
	// partitions' sub-query tabulations held (a narrowing's callee query), and Partitions the tabulation's partitions
	// (relationTab)
	Alone, Expanded, SubFacts, Partitions int64
	// Charged is the most one partition of its tabulation was charged to the unit (UseCharge), HeapPeak the live heap
	// at the most it was charged
	Charged, HeapPeak int64
}

// Relation asks question d from every start of starts and returns its rows: per start, the ends and breaks the
// question asked alone from that start answers (Run). The starts are first tabulated as one run (relationTab: a callee
// entered from many starts is expanded once), in one tabulation per kind of start the demand run tells apart (a
// composite value or not, typegate.go); a start the tabulation cannot answer as its own run (a question it refuses:
// relationTabulates, or a start reaching a tainted fact) is asked alone, counted (RelationRows.Alone). The partitions
// and the starts asked alone read one share of sub-query tabulations (cfg.Share); a question asking sub-queries asks
// its starts alone one after another over it. The rows are then collected through the capacity fan-out at the
// limits' width (UnitWidth; each a unit of the question memory, QuestionMemory, a demand run charging its own work),
// committed in input order. Every row, a partition's as it closes, a start asked alone's as it is answered, goes to one
// buffer (rowSink) whose rows over cfg's budget are spilled sorted to cfg.Scratch and merged when read (in row order,
// whatever order they were added in), so the rows held at once are at most that budget, never the whole program's.
func (gr *Graph) Relation(ctx context.Context, d *Desc, starts []uint32, lim *capacity.Limits, cfg RelationConfig) (_ *RelationRows, err error) {
	if cfg.Share == nil {
		cfg.Share = gr.share()
		defer func() { err = cmpErr(err, gr.dropShare(cfg.Share)) }()
	}
	sink, err := newRowSink(lim, cfg)
	if err != nil {
		return nil, err
	}
	// the rows held are the unit's while the relation makes them, returned as it returns: its caller reads them out
	// at once, into what it holds as its own (a run's prefetch)
	sink.charge = gr.newRunCharge()
	defer func() {
		err = cmpErr(err, sink.charge.release())
		if err != nil {
			err = errors.Join(err, sink.rr.Close()) // a failed relation leaves no run file
		}
	}()
	cfg.sink = sink
	answered := map[uint32]bool{} // the starts whose rows the sink holds
	var st relationStats
	if relationTabulates(d) && cfg.Paths == nil && !cfg.Answers {
		partBytes := cfg.PartitionBytes
		if partBytes <= 0 {
			partBytes = relationPartitionBytes(lim)
		}
		groups := map[bool][]uint32{}
		for _, s := range gr.condensationOrder(starts) {
			c := int(s) < len(gr.Kinds) && gr.composite([]uint32{s})
			groups[c] = append(groups[c], s)
		}
		for _, c := range []bool{false, true} {
			if len(groups[c]) == 0 {
				continue
			}
			if err := gr.relationTab(ctx, d, groups[c], c, cfg.Code, partBytes, cfg.Share, &st, answered, sink); err != nil {
				return nil, err
			}
		}
	}
	var alone, aloneExpanded atomic.Int64
	if descAsksSub(d) {
		// the starts the tabulation could not answer, asked one after another over the share (not for concurrent
		// questions), in condensation order: each sub-query's facts expanded once for all of them, where each start
		// asked concurrently tabulated its own
		base := cfg.Share.facts()
		for _, s := range gr.condensationOrder(starts) {
			if answered[s] {
				continue
			}
			res, err := gr.runRec(ctx, d, []uint32{s}, cfg.Code, nil, 0, cfg.Share)
			if err != nil {
				return nil, err
			}
			alone.Add(1)
			aloneExpanded.Add(int64(res.Expanded))
			answered[s] = true
			if err := sink.add(cfg.rowsOf(s, res)); err != nil {
				return nil, err
			}
		}
		st.subFacts += cfg.Share.facts() - base
	}
	rr, err := relationOf(ctx, lim, starts, cfg, func(ctx context.Context, s uint32) ([]RelationRow, error) {
		if answered[s] {
			return nil, nil // its rows are in the sink already
		}
		res, err := gr.RunCode(ctx, d, []uint32{s}, cfg.Code)
		if err != nil {
			return nil, err
		}
		alone.Add(1)
		aloneExpanded.Add(int64(res.Expanded))
		return cfg.rowsOf(s, res), nil
	})
	if err != nil {
		return nil, err
	}
	rr.Alone, rr.Expanded, rr.SubFacts, rr.Partitions = alone.Load(), st.expanded+aloneExpanded.Load(), st.subFacts, st.partitions
	rr.Charged, rr.HeapPeak = st.charged, st.heapPeak
	gr.prof.Count("relation starts asked alone", rr.Alone)
	gr.prof.Count("relation partitions", rr.Partitions)
	return rr, nil
}

// relationPartitionBytes is the bytes one partition of a relation's tabulation may hold under lim: half the question
// memory's share of one unit of the width (QuestionMemory / UnitWidth / 2), beside the quarter its row buffer takes
// (relationRunBytes) and the quarter left to the starts asked alone.
func relationPartitionBytes(lim *capacity.Limits) int64 {
	return max(lim.Value(capacity.QuestionMemory)/max(lim.Value(capacity.UnitWidth), 1)/2, 1)
}

// condensationOrder is starts ordered by the call-layer component of the callable owning each (bottom-up: a
// component's number is above every component it calls, condensation), then by node: the starts of one component,
// and of components calling each other, are neighbours, so a partition taking consecutive starts shares their callees.
// A start no callable owns comes last.
func (gr *Graph) condensationOrder(starts []uint32) []uint32 {
	cond := gr.condensation()
	key := func(s uint32) uint32 {
		if int(s) < len(gr.Owner) {
			if o := gr.Owner[s]; o != model.NoIndex && int(o) < len(cond.comp) {
				return cond.comp[o]
			}
		}
		return ^uint32(0)
	}
	out := slices.Clone(starts)
	slices.SortStableFunc(out, func(a, b uint32) int { return cmp.Or(cmp.Compare(key(a), key(b)), cmp.Compare(a, b)) })
	return out
}

// resultRows are answer res of start s as relation rows.
func resultRows(s uint32, res *Result) []RelationRow {
	var out []RelationRow
	for n, texts := range res.Ends {
		ts := slices.Clone(texts)
		slices.Sort(ts)
		out = append(out, RelationRow{Start: s, Node: n, Text: strings.Join(ts, "; ")})
	}
	for _, b := range res.Breaks {
		out = append(out, RelationRow{Start: s, Break: true, Node: b.At, Text: b.Kind, Reason: b.Reason})
	}
	for _, f := range res.Frontier {
		out = append(out, RelationRow{Start: s, Frontier: true, Node: f.At})
	}
	slices.SortFunc(out, compareRows)
	return slices.CompactFunc(out, func(a, b RelationRow) bool { return compareRows(a, b) == 0 })
}

// rowsOf are answer res of start s as the relation's rows: its ends, breaks and frontier facts, and with Paths its path
// rows.
func (cfg RelationConfig) rowsOf(s uint32, res *Result) []RelationRow {
	out := resultRows(s, res)
	if cfg.Paths != nil {
		for i, e := range ansEnds(res, s, cfg.Paths.Stop) {
			out = append(out, RelationRow{Start: s, Path: true, Ord: uint32(i), Node: e.node, Sites: slices.Clone(e.stack)})
		}
	}
	if cfg.Answers {
		for i, n := range res.Nodes {
			out = append(out, RelationRow{Start: s, AnswerNode: true, Ord: uint32(i), Node: n})
		}
		for i, e := range res.Edges {
			r := RelationRow{Start: s, AnswerEdge: true, Ord: uint32(i), Node: e.From, Edge: e}
			if c := res.Crossings[e]; c != nil {
				r.Crossed, r.Pop, r.Sites = true, c.Pop, slices.Clone(c.Sites)
			}
			out = append(out, r)
		}
	}
	return out
}

// relationOf runs ask from every start (the fan-out) and collects its rows: the relation runner over any per-start
// answer.
func relationOf(ctx context.Context, lim *capacity.Limits, starts []uint32, cfg RelationConfig,
	ask func(ctx context.Context, s uint32) ([]RelationRow, error)) (rr *RelationRows, err error) {
	sink := cfg.sink
	if sink == nil {
		if sink, err = newRowSink(lim, cfg); err != nil {
			return nil, err
		}
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, sink.rr.Close()) // a failed relation leaves no run file
			rr = nil
		}
	}()
	units := make([]capacity.Unit, len(starts))
	for i, s := range starts {
		units[i] = capacity.Unit{Name: fmt.Sprintf("relation start %d", s)}
	}
	err = capacity.Ordered(ctx, lim, capacity.QuestionMemory, "memgraph-relation", units, nil,
		func(ctx context.Context, i int) ([]RelationRow, error) { return ask(ctx, starts[i]) },
		func(_ int, rows []RelationRow) error { return sink.add(rows) })
	if err != nil {
		return nil, fmt.Errorf("memgraph: relation: %w", err)
	}
	slices.SortFunc(sink.rr.mem, compareRows)
	return sink.rr, nil
}

// rowSink is a relation's rows as they are made: held in memory (RelationRows.mem) until they pass the budget
// (RelationConfig.RunBytes, else relationRunBytes: a quarter of a unit's share of the question memory), then spilled
// sorted to the scratch directory as a run; RelationRows reads the runs and the rows held merged in row order.
type rowSink struct {
	rr      *RelationRows
	held    int64 // the bytes of the rows held (rowBytes)
	budget  int64
	scratch string
	charge  *runCharge // what the rows held are charged to (nil: nothing)
}

func newRowSink(lim *capacity.Limits, cfg RelationConfig) (*rowSink, error) {
	if cfg.Scratch == "" {
		return nil, errors.New("memgraph: a relation needs a scratch directory for its spilled runs")
	}
	budget := cfg.RunBytes
	if budget <= 0 {
		budget = relationRunBytes(lim)
	}
	return &rowSink{rr: &RelationRows{}, budget: budget, scratch: cfg.Scratch}, nil
}

// add adds rows, spilling the rows held once they pass the budget, and charges what is held (the rows and the
// buffer's spare capacity).
func (k *rowSink) add(rows []RelationRow) error {
	for _, r := range rows {
		k.rr.mem = append(k.rr.mem, r)
		k.held += rowBytes(r)
	}
	if k.held > k.budget {
		k.held = 0
		if err := k.rr.spill(k.scratch); err != nil {
			return err
		}
	}
	return k.charge.set(k.held + int64(cap(k.rr.mem)-len(k.rr.mem))*relationRowSize)
}

// rowBytes is the bytes row r takes buffered: its record (relationRowSize, its answer edge among it), its text, its
// sites and its edge's strings.
func rowBytes(r RelationRow) int64 {
	return relationRowSize + int64(len(r.Text)+4*cap(r.Sites)+len(r.Edge.Via)+len(r.Edge.Form))
}

// relationRowSize is a RelationRow's record, without what its text, sites and edge strings point to.
var relationRowSize = capacity.SizeOf[RelationRow]()

// appendEdge appends answer edge row r's edge and crossing to p, as it is spilled: its far node, family and kind,
// its flags (one bit each, in the order listed), slot, part, via and form.
func appendEdge(p []byte, r RelationRow) []byte {
	e := &r.Edge
	var flags uint64
	for i, b := range []bool{e.Against, e.Candidate, e.Made, e.HasSlot, e.HasPart, e.Template, e.Creation, r.Crossed, r.Pop} {
		if b {
			flags |= 1 << i
		}
	}
	p = binary.LittleEndian.AppendUint32(p, e.To)
	p = append(p, byte(e.Fam), byte(e.Kind))
	p = binary.AppendUvarint(p, flags)
	p = binary.AppendUvarint(p, uint64(e.Slot))
	p = binary.AppendUvarint(p, uint64(e.Part))
	p = binary.AppendUvarint(p, uint64(len(e.Via)))
	p = append(p, e.Via...)
	p = binary.AppendUvarint(p, uint64(len(e.Form)))
	return append(p, e.Form...)
}

// readEdge reads answer edge row r's edge and crossing as appendEdge spilled them (its sites read after).
func readEdge(rd *bufio.Reader, r *RelationRow) error {
	var b [6]byte
	if _, err := io.ReadFull(rd, b[:]); err != nil {
		return err
	}
	e := &r.Edge
	e.From, e.To, e.Fam, e.Kind = r.Node, binary.LittleEndian.Uint32(b[0:]), graphaccess.Family(b[4]), model.EdgeKind(b[5])
	var u [3]uint64
	for i := range u {
		x, err := binary.ReadUvarint(rd)
		if err != nil {
			return err
		}
		u[i] = x
	}
	flags := u[0]
	e.Slot, e.Part = uint32(u[1]), uint32(u[2])
	for i, b := range []*bool{&e.Against, &e.Candidate, &e.Made, &e.HasSlot, &e.HasPart, &e.Template, &e.Creation, &r.Crossed, &r.Pop} {
		*b = flags&(1<<i) != 0
	}
	for _, s := range []*string{&e.Via, &e.Form} {
		n, err := binary.ReadUvarint(rd)
		if err != nil {
			return err
		}
		t := make([]byte, n)
		if _, err := io.ReadFull(rd, t); err != nil {
			return err
		}
		*s = string(t)
	}
	return nil
}

// spill writes the in-memory rows sorted as a run file in dir and empties them.
func (rr *RelationRows) spill(dir string) error {
	slices.SortFunc(rr.mem, compareRows)
	f, err := os.CreateTemp(dir, "relation-run-*")
	if err != nil {
		return fmt.Errorf("spilling a relation run: %w", err)
	}
	rr.runs = append(rr.runs, f.Name())
	w := bufio.NewWriter(f)
	var n int64
	for _, r := range rr.mem {
		var b [4 + 1 + 4 + 1 + binary.MaxVarintLen64]byte
		binary.LittleEndian.PutUint32(b[0:], r.Start)
		b[4] = r.rowKind()
		binary.LittleEndian.PutUint32(b[5:], r.Node)
		b[9] = byte(r.Reason)
		k := binary.PutUvarint(b[10:], uint64(len(r.Text)))
		if _, err := w.Write(b[:10+k]); err != nil {
			return errors.Join(fmt.Errorf("spilling a relation run: %w", err), f.Close())
		}
		if _, err := w.WriteString(r.Text); err != nil {
			return errors.Join(fmt.Errorf("spilling a relation run: %w", err), f.Close())
		}
		n += int64(10 + k + len(r.Text))
		if r.Path || r.AnswerNode || r.AnswerEdge { // a path or answer row's order (an edge's own fields) and sites follow its text
			p := binary.AppendUvarint(nil, uint64(r.Ord))
			if r.AnswerEdge {
				p = appendEdge(p, r)
			}
			p = binary.AppendUvarint(p, uint64(len(r.Sites)))
			for _, s := range r.Sites {
				p = binary.LittleEndian.AppendUint32(p, s)
			}
			if _, err := w.Write(p); err != nil {
				return errors.Join(fmt.Errorf("spilling a relation run: %w", err), f.Close())
			}
			n += int64(len(p))
		}
	}
	if err := errors.Join(w.Flush(), f.Close()); err != nil {
		return fmt.Errorf("spilling a relation run: %w", err)
	}
	rr.SpillBytes += n
	rr.mem = nil // let go: re-sliced to zero, its array held the spilled rows' texts and sites past its length
	return nil
}

// runReader reads one spilled run's rows in order.
type runReader struct {
	f   *os.File
	r   *bufio.Reader
	cur RelationRow
}

// next reads the run's next row; false at its end.
func (rd *runReader) next() (bool, error) {
	var b [10]byte
	if _, err := io.ReadFull(rd.r, b[:]); err != nil {
		if errors.Is(err, io.EOF) {
			return false, nil
		}
		return false, fmt.Errorf("reading a relation run: %w", err)
	}
	n, err := binary.ReadUvarint(rd.r)
	if err != nil {
		return false, fmt.Errorf("reading a relation run: %w", err)
	}
	text := make([]byte, n)
	if _, err := io.ReadFull(rd.r, text); err != nil {
		return false, fmt.Errorf("reading a relation run: %w", err)
	}
	rd.cur = RelationRow{Start: binary.LittleEndian.Uint32(b[0:]), Break: b[4] == 1, Frontier: b[4] == 2, Path: b[4] == 3,
		AnswerNode: b[4] == 4, AnswerEdge: b[4] == 5, Node: binary.LittleEndian.Uint32(b[5:]), Reason: model.Reason(b[9]), Text: string(text)}
	if rd.cur.Path || rd.cur.AnswerNode || rd.cur.AnswerEdge {
		ord, err := binary.ReadUvarint(rd.r)
		if err != nil {
			return false, fmt.Errorf("reading a relation run: %w", err)
		}
		if rd.cur.AnswerEdge {
			if err := readEdge(rd.r, &rd.cur); err != nil {
				return false, fmt.Errorf("reading a relation run: %w", err)
			}
		}
		ns, err := binary.ReadUvarint(rd.r)
		if err != nil {
			return false, fmt.Errorf("reading a relation run: %w", err)
		}
		rd.cur.Ord = uint32(ord)
		if ns > 0 {
			sites := make([]byte, 4*ns)
			if _, err := io.ReadFull(rd.r, sites); err != nil {
				return false, fmt.Errorf("reading a relation run: %w", err)
			}
			rd.cur.Sites = make([]uint32, ns)
			for i := range rd.cur.Sites {
				rd.cur.Sites[i] = binary.LittleEndian.Uint32(sites[4*i:])
			}
		}
	}
	return true, nil
}

// mergeHeap orders the heads of the runs being merged.
type mergeHeap []*runReader

func (h mergeHeap) Len() int           { return len(h) }
func (h mergeHeap) Less(i, j int) bool { return compareRows(h[i].cur, h[j].cur) < 0 }
func (h mergeHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *mergeHeap) Push(x any)        { *h = append(*h, x.(*runReader)) }
func (h *mergeHeap) Pop() any {
	old := *h
	x := old[len(old)-1]
	*h = old[:len(old)-1]
	return x
}

// Each calls visit with every row in row order (the spilled runs and the in-memory run merged k-way), each distinct
// row once; visit's error stops it.
func (rr *RelationRows) Each(visit func(RelationRow) error) (err error) {
	var readers []*runReader
	defer func() {
		for _, rd := range readers {
			err = errors.Join(err, rd.f.Close())
		}
	}()
	h := &mergeHeap{}
	for _, p := range rr.runs {
		f, err := os.Open(p)
		if err != nil {
			return fmt.Errorf("reading a relation run: %w", err)
		}
		rd := &runReader{f: f, r: bufio.NewReader(f)}
		readers = append(readers, rd)
		ok, err := rd.next()
		if err != nil {
			return err
		}
		if ok {
			heap.Push(h, rd)
		}
	}
	mem := 0
	var last *RelationRow
	emit := func(r RelationRow) error {
		if last != nil && compareRows(*last, r) == 0 {
			return nil
		}
		last = &r
		return visit(r)
	}
	for h.Len() > 0 || mem < len(rr.mem) {
		if h.Len() == 0 || mem < len(rr.mem) && compareRows(rr.mem[mem], (*h)[0].cur) <= 0 {
			if err := emit(rr.mem[mem]); err != nil {
				return err
			}
			mem++
			continue
		}
		rd := (*h)[0]
		if err := emit(rd.cur); err != nil {
			return err
		}
		ok, err := rd.next()
		if err != nil {
			return err
		}
		if ok {
			heap.Fix(h, 0)
		} else {
			heap.Pop(h)
		}
	}
	return nil
}

// Close removes the relation's spilled runs.
func (rr *RelationRows) Close() error {
	var err error
	for _, p := range rr.runs {
		if e := os.Remove(p); e != nil && !errors.Is(e, os.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("removing a relation run: %w", e))
		}
	}
	rr.runs = nil
	return err
}

// CalleeOperands are the values callee-query (common.json) asks callee-values from: per call op, its callee operand
// (slot 0, unless a FuncRef: then the call is direct) and its slot-1 operand, sorted, each once.
func (gr *Graph) CalleeOperands() []uint32 {
	var out []uint32
	for n, k := range gr.Kinds {
		if k != KindValue || gr.Op[n] != model.OpCall {
			continue
		}
		gr.Rev.Edges(uint32(n), graphaccess.FamOperand, func(e uint32) {
			switch v := gr.Rev.To[e]; gr.Rev.Slot[e] {
			case 0:
				if gr.Op[v] != model.OpFuncRef {
					out = append(out, v)
				}
			case 1:
				out = append(out, v)
			}
		})
	}
	slices.Sort(out)
	return slices.Compact(out)
}
