package memgraph

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// ResFrontier is a fact outside the question's scope, left unexpanded, with the call context a continuation needs: the entries
// above its own and the sites that entered each (to the root).
type ResFrontier struct {
	At, Entry uint32
	EntryLane uint8
	EntryCell uint32 // the cell the entry was entered for (entryKey.cell)
	Lane      uint8
	Read      uint32 // the cell read whose other-code chain the fact is on (noRead: none)
	Inc       map[entryKey][]incoming
	// GateBasic is the run's type gate (run.gateBasic, decided by its starts): its continuation applies the same
	// gate, so the first answer and its continuations are the uncut answer
	GateBasic bool
}

// handle is what a frontier handle names: the generation, the question (its name and the hash of its text, so a
// user's query is named exactly: the continuing process is given the text again and keeps no state), whether it
// reads test code, the node and entry the fact is, and the call context above it (each entry's entering sites),
// all by stable node ids.
type handle struct {
	Generation string   `json:"g"`
	Question   string   `json:"q"`
	Hash       string   `json:"h"`
	TestCode   bool     `json:"t,omitempty"`
	Node       string   `json:"n"`
	Entry      string   `json:"e,omitempty"`
	EntryLane  uint8    `json:"el,omitempty"`
	EntryCell  string   `json:"ec,omitempty"`
	Lane       uint8    `json:"l,omitempty"`
	Read       string   `json:"r,omitempty"`
	Inc        []hentry `json:"i,omitempty"`
	// GateBasic is the first run's type gate (ResFrontier.GateBasic)
	GateBasic bool `json:"gb,omitempty"`
	// On is the hash of the earlier answer the question ran on (query.AnswerHash): the continuation runs on that
	// answer again, so it is given it (FromOn) and stays inside it
	On string `json:"o,omitempty"`
}

// hentry is one callee entry of the call context (its node and the lane it was entered in) and its entering sites.
type hentry struct {
	Entry string   `json:"e"`
	Lane  uint8    `json:"l,omitempty"`
	Cell  string   `json:"c,omitempty"`
	Sites []hsites `json:"s"`
}

type hsites struct {
	Entry string `json:"e,omitempty"`
	Lane  uint8  `json:"l,omitempty"`
	Cell  string `json:"c,omitempty"`
	Site  string `json:"s"`
}

func (gr *Graph) idOrRoot(n uint32) string {
	if n == root || n == noRead {
		return ""
	}
	if c, ok := gr.cellAt(n); ok {
		return gr.cellText(c)
	}
	return gr.NodeID(n)
}

func (gr *Graph) handleOf(d *Desc, f ResFrontier, testCode bool, on *onAnswer) (string, error) {
	h := handle{Generation: gr.g.Pointer.Manifest, Question: d.Name, Hash: d.Hash, TestCode: testCode, Node: gr.NodeID(f.At),
		Entry:     gr.idOrRoot(f.Entry),
		EntryLane: f.EntryLane, EntryCell: gr.entryCellText(f.EntryCell), Lane: f.Lane, Read: gr.idOrRoot(f.Read), GateBasic: f.GateBasic}
	for e, ins := range f.Inc {
		he := hentry{Entry: gr.NodeID(e.node), Lane: e.lane, Cell: gr.entryCellText(e.cell)}
		for _, in := range ins {
			he.Sites = append(he.Sites, hsites{Entry: gr.idOrRoot(in.entry.node), Lane: in.entry.lane, Cell: gr.entryCellText(in.entry.cell),
				Site: gr.NodeID(in.site)})
		}
		h.Inc = append(h.Inc, he)
	}
	if on != nil {
		var err error
		if h.On, err = on.name(); err != nil {
			return "", err
		}
	}
	// the entries in a stable order: a handle's text does not depend on map order
	sort.Slice(h.Inc, func(i, j int) bool {
		if h.Inc[i].Entry != h.Inc[j].Entry {
			return h.Inc[i].Entry < h.Inc[j].Entry
		}
		return h.Inc[i].Lane < h.Inc[j].Lane
	})
	b, err := json.Marshal(h)
	if err != nil {
		return "", fmt.Errorf("memgraph: encoding a handle: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Resume continues question d from a frontier handle: the run starts at the handle's fact with its call
// context and reads the code the first run read, so it reaches what the uncut run reaches from there. d must be the
// query the handle names (its name and the hash of its text). A handle of an answer run on an earlier answer
// continues only on that answer (ResumeOn).
func (gr *Graph) Resume(ctx context.Context, d *Desc, s string) (*Result, error) {
	return gr.observed(ctx, d, func(live *liveCounters) (*Result, error) { return gr.resume(ctx, d, s, nil, live) })
}

// ResumeOn continues question d, run on earlier answer earlier, from a frontier handle of its answer: the
// continuation runs on the same earlier answer (its mask), so the first answer and its continuations together are
// the uncut answer on it.
func (gr *Graph) ResumeOn(ctx context.Context, earlier *query.Section, d *Desc, s string) (*Result, error) {
	return gr.observed(ctx, d, func(live *liveCounters) (*Result, error) { return gr.resume(ctx, d, s, earlier, live) })
}

func (gr *Graph) resume(ctx context.Context, d *Desc, s string, earlier *query.Section, live *liveCounters) (*Result, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("frontier handle is no base64url: %w", err))
	}
	var h handle
	if err := json.Unmarshal(b, &h); err != nil {
		return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("frontier handle is no handle: %w", err))
	}
	if h.Generation != gr.g.Pointer.Manifest {
		return nil, fmt.Errorf("%w: frontier handle of generation %s, the one read is %s", query.ErrStale, h.Generation, gr.g.Pointer.Manifest)
	}
	if h.Question != d.Name || h.Hash != d.Hash {
		return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("frontier handle of query %q (%s), asked %q (%s)", h.Question,
			h.Hash, d.Name, d.Hash))
	}
	var on *onAnswer
	var byName []uint32
	if earlier != nil {
		if on, byName, err = gr.onAnswerOf(earlier); err != nil {
			return nil, err
		}
		if _, err = on.name(); err != nil {
			return nil, err
		}
	}
	switch {
	case on == nil && h.On != "":
		return nil, query.Refuse(query.InvalidArguments, errors.New("frontier handle of an answer run on an earlier answer: "+
			"it continues on that answer"))
	case on != nil && h.On != on.hash:
		return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("frontier handle of an answer run on answer %q, given answer %q",
			h.On, on.hash))
	}
	node := func(id string) (uint32, error) {
		if id == "" {
			return root, nil
		}
		if strings.HasPrefix(id, cellPrefix) {
			return gr.cellOfText(id)
		}
		n, err := gr.NodeOf(id)
		if err != nil {
			return 0, query.Refuse(query.UnknownSubject, err)
		}
		return n, nil
	}
	cellOrNone := func(id string) (uint32, error) {
		if id == "" {
			return 0, nil
		}
		return gr.cellOfText(id)
	}
	at, err := node(h.Node)
	if err != nil {
		return nil, err
	}
	en, err := node(h.Entry)
	if err != nil {
		return nil, err
	}
	rd, err := node(h.Read)
	if err != nil {
		return nil, err
	}
	if rd == root {
		rd = noRead
	}
	ec, err := cellOrNone(h.EntryCell)
	if err != nil {
		return nil, err
	}
	e := entryKey{node: en, lane: h.EntryLane, cell: ec}
	r := gr.newRun(d)
	r.live = live
	r.res.TestCode = h.TestCode
	r.gateBasic = h.GateBasic
	if on != nil {
		r.mask, r.res.on = on.mask, on
		for _, n := range byName {
			r.res.ByName[n] = true
		}
	}
	for _, he := range h.Inc {
		n, err := node(he.Entry)
		if err != nil {
			return nil, err
		}
		hc, err := cellOrNone(he.Cell)
		if err != nil {
			return nil, err
		}
		ek := entryKey{node: n, lane: he.Lane, cell: hc}
		for _, x := range he.Sites {
			pe, err := node(x.Entry)
			if err != nil {
				return nil, err
			}
			pc, err := cellOrNone(x.Cell)
			if err != nil {
				return nil, err
			}
			site, err := node(x.Site)
			if err != nil {
				return nil, err
			}
			r.inc[ek] = append(r.inc[ek], incoming{entry: entryKey{node: pe, lane: x.Lane, cell: pc}, site: site})
			r.incoming++
		}
	}
	r.res.Starts = []uint32{at}
	r.propagate(e, at, h.Lane, rd)
	res, err := r.loop(ctx)
	if err != nil {
		return nil, err
	}
	return r.finish(res), nil
}

// closure is the incoming sites of entry e and of every entry above it.
func (r *run) closure(e entryKey) map[entryKey][]incoming {
	out := map[entryKey][]incoming{}
	stack := []entryKey{e}
	for len(stack) > 0 {
		x := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if x == rootEntry {
			continue
		}
		if _, ok := out[x]; ok {
			continue
		}
		out[x] = r.inc[x]
		for _, in := range r.inc[x] {
			stack = append(stack, in.entry)
		}
	}
	return out
}

// frontier adds facts fs to the frontier, each with its call context as the run left it (the sites that entered
// its entry and every entry above, to the root).
func (r *run) frontier(fs []fact) {
	for _, f := range fs {
		r.res.Frontier = append(r.res.Frontier, ResFrontier{At: f.node, Entry: f.entry.node, EntryLane: f.entry.lane, EntryCell: f.entry.cell, Lane: f.lane,
			Read: f.read, Inc: r.closure(f.entry), GateBasic: r.gateBasic})
	}
}

// inScope reports whether node n may be entered: a node of a callable outside the scope may not.
func (r *run) inScope(n uint32) bool {
	sc := &r.d.Scope
	if len(sc.Packages)+len(sc.Files)+len(sc.Functions) == 0 {
		return true
	}
	c := r.gr.Owner[n]
	if c == model.NoIndex || !r.gr.Fn(c) {
		return true
	}
	if ok, done := r.scope[c]; done {
		return ok
	}
	pkg, file, name, err := r.gr.callableNames(r.ctx, c)
	if err != nil {
		r.err = err
		return false
	}
	ok := prefixed(sc.Packages, pkg) && prefixed(sc.Files, file) && prefixed(sc.Functions, name)
	r.scope[c] = ok
	return ok
}

func prefixed(ps []string, s string) bool {
	if len(ps) == 0 {
		return true
	}
	for _, p := range ps {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// entryCellText is an entry's cell in a handle ("": the entry was entered for none).
func (gr *Graph) entryCellText(cell uint32) string {
	if c, ok := gr.cellAt(cell); ok {
		return gr.cellText(c)
	}
	return ""
}

// cellPrefix starts a cell's text in a handle (cellText).
const cellPrefix = "cell:"

// cellText names cell c by stable values (a handle's): its callable's node id ("-": a member fact, which names its
// path alone), its set, its variable identity, its role, its read's node id, its segment's start node's id ("-":
// none), whether it is hidden (1) and over what its callee returns (2, both 3), the objects gone ("-": none), a library-written cell's library row (0: none), the
// callable whose row it is ("-": none), whether it is spent, whether it is away (2: through a package variable), and its member path ("-": none).
// A cell at a package variable names the variable's declaration for its callable and its way for the objects gone; a held cell its way after them.
func (gr *Graph) cellText(c cellKey) string {
	path := "-"
	if c.path != "" {
		path = hex.EncodeToString([]byte(c.path))
	}
	if c.role == cellMember {
		return fmt.Sprintf("%s-|0|0|%x|0|%d|-|-|0|-|0|-|0|0|%s", cellPrefix, c.v.Key[:], c.role, path)
	}
	at, hidden, gone, spent, away := "-", 0, "-", 0, 0
	if c.at != 0 {
		at = gr.NodeID(c.at - 1)
	}
	if c.hidden {
		hidden = 1
	}
	if c.left {
		hidden += 2
	}
	if c.gone != "" {
		gone = hex.EncodeToString([]byte(c.gone))
	}
	if c.way != "" {
		way := hex.EncodeToString([]byte(c.way))
		if c.role == cellHeld {
			way = gone + "~" + way
		}
		gone = way
	}
	libFn := "-"
	if c.lib != 0 && !noCell(c.lib) {
		libFn = gr.NodeID(c.libFn)
	}
	if c.spent {
		spent = 1
	}
	if c.away {
		away = 1
	}
	if c.held {
		away = 2
	}
	text := fmt.Sprintf("%s%s|%d|%d|%x|%d|%d|%s|%s|%d|%s|%d|%s|%d|%d|%s", cellPrefix, gr.NodeID(c.owner), c.set, c.v.Kind, c.v.Key[:], c.v.Flavor, c.role,
		gr.NodeID(c.read), at, hidden, gone, c.lib, libFn, spent, away, path)
	if c.via != 0 {
		// a caller's cell bound at a dispatch's receiver: the callee and the site (cellKey.via), a sixteenth field
		text += "|" + gr.NodeID(c.via-1) + "@" + gr.NodeID(c.viaSite-1)
	}
	return text
}

// memberOfText is the member fact a handle's cell text of fifteen fields names (cellText), or a refusal.
func (gr *Graph) memberOfText(text string, parts []string) (uint32, error) {
	path, err := hex.DecodeString(parts[14])
	var zero model.KeyHash
	if parts[14] == "-" || err != nil || strings.Join(parts[:14], "|") != fmt.Sprintf("-|0|0|%x|0|%d|-|-|0|-|0|-|0|0", zero[:], cellMember) {
		return 0, query.Refuse(query.UnknownSubject, fmt.Errorf("memgraph: cell %q: a malformed member fact", text))
	}
	if !pathValid(string(path)) {
		return 0, query.Refuse(query.UnknownSubject, fmt.Errorf("memgraph: cell %q: no member path", text))
	}
	return gr.memberFact(string(path)), nil
}

// cellOfText is the id of the cell text names (cellText).
func (gr *Graph) cellOfText(text string) (uint32, error) {
	bad := func(why string) (uint32, error) {
		return 0, query.Refuse(query.UnknownSubject, fmt.Errorf("memgraph: cell %q: %s", text, why))
	}
	parts := strings.Split(strings.TrimPrefix(text, cellPrefix), "|")
	if len(parts) != 15 && len(parts) != 16 {
		return bad("not fifteen or sixteen fields")
	}
	if parts[0] == "-" {
		return gr.memberOfText(text, parts)
	}
	owner, err := gr.NodeOf(parts[0])
	atVariable := parts[5] == strconv.Itoa(int(cellVariable))
	if err != nil || !atVariable && !gr.Fn(owner) || atVariable && gr.Kinds[owner] != KindDecl {
		return bad("no callable, or no package variable of a cell at one")
	}
	var c cellKey
	c.owner = owner
	set, err1 := strconv.ParseUint(parts[1], 10, 32)
	kind, err2 := strconv.ParseUint(parts[2], 10, 8)
	key, err3 := hex.DecodeString(parts[3])
	flavor, err4 := strconv.ParseUint(parts[4], 10, 8)
	role, err5 := strconv.ParseUint(parts[5], 10, 8)
	read, err6 := gr.NodeOf(parts[6])
	gone, err7 := []byte(nil), error(nil)
	held := parts[5] == strconv.Itoa(int(cellHeld))
	if held {
		lost, way, _ := strings.Cut(parts[9], "~")
		b, err := hex.DecodeString(way)
		if err != nil {
			return bad("a held cell's way is no hex text")
		}
		c.way, parts[9] = string(b), lost
	}
	if parts[9] != "-" {
		gone, err7 = hex.DecodeString(parts[9])
	}
	if atVariable {
		c.way, gone = string(gone), nil
	}
	lib, err8 := strconv.ParseUint(parts[10], 10, 32)
	if err := errors.Join(err1, err2, err3, err4, err5, err6, err7, err8); err != nil || len(key) != len(c.v.Key) || role > uint64(cellWritten) && !atVariable && !held ||
		(parts[8] != "0" && parts[8] != "1" && (parts[8] != "2" && parts[8] != "3" || role != uint64(cellEntered))) || (parts[12] != "0" && parts[12] != "1") || (parts[13] != "0" && parts[13] != "1" && parts[13] != "2") || len(gone)%4 != 0 {
		return bad("malformed")
	}
	c.gone, c.lib = string(gone), uint32(lib)
	switch {
	case noCell(c.lib) && parts[11] != "-":
		return bad("a library row writing no declared cell names a callable")
	case noCell(c.lib):
	case c.lib != 0:
		libFn, err := gr.NodeOf(parts[11])
		if err != nil || !gr.Fn(libFn) || gr.fns[libFn].absent || c.lib > uint32(len(gr.fns[libFn].x.Library.Call)) {
			return bad("no such library row")
		}
		c.libFn = libFn
	case parts[11] != "-":
		return bad("a library callable without a row")
	}
	if parts[7] != "-" {
		at, err := gr.NodeOf(parts[7])
		if err != nil || gr.Kinds[at] != KindMemory {
			return bad("no segment start")
		}
		c.at = at + 1
	}
	c.hidden, c.left, c.spent, c.away = parts[8] == "1" || parts[8] == "3", parts[8] >= "2", parts[12] == "1", parts[13] != "0"
	c.held = parts[13] == "2"
	if atVariable && (set != 0 || len(gone) != 0 || read != 0 || parts[7] != "-" || parts[8] != "0" || c.away || c.spent || len(c.way)%len(wayStep("", heldKey{})) != 0) {
		return bad("a cell at a package variable names more than the variable, the way and what was written")
	}
	if held && (newHoldTable().read(c.way) == nil || c.spent) {
		return bad("a held cell names no members")
	}
	if written := cellRole(role) == cellWritten || held; (c.away || c.spent) && !written || written && read != 0 {
		return bad("an away or spent cell that is no written cell, or a written cell naming a read")
	}
	if parts[14] != "-" {
		path, err := hex.DecodeString(parts[14])
		if r := cellRole(role); err != nil || !pathValid(string(path)) || r != cellWritten && r != cellOwn && r != cellCaller && r != cellEntered && !atVariable && !held || c.spent {
			return bad("a member path on no written, read's own, callee's or caller's cell, or a malformed one")
		}
		c.path = string(path)
	}
	if c.spent && (set != 0 || kind != 0 || flavor != 0 || len(gone) != 0 || lib != 0 || parts[7] != "-" || c.hidden || c.away) {
		return bad("a spent cell names more than its callable")
	}
	if !atVariable && int(set) >= len(gr.fns[owner].x.Sets.Root) {
		return bad("no such set")
	}
	if len(parts) == 16 {
		callee, site, ok := strings.Cut(parts[15], "@")
		t, err1 := gr.NodeOf(callee)
		s, err2 := gr.NodeOf(site)
		if !ok || err1 != nil || err2 != nil || !gr.Fn(t) || gr.Kinds[s] != KindValue || cellRole(role) != cellCaller {
			return bad("a dispatch binding on no caller's cell, or a malformed one")
		}
		c.via, c.viaSite = t+1, s+1
	}
	c.set, c.v.Kind, c.v.Flavor, c.role, c.read = model.SetID(set), model.PartitionKind(kind), model.PartitionFlavor(flavor), cellRole(role), read
	copy(c.v.Key[:], key)
	return gr.cellOf(c), nil
}
