package memgraph

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// The stored primitives of the one way in: reads that need no traversal, answered from the held
// generation's own tables and adjacency (lookup.go, the held graph).

// File answers file(path): a path that is not relative to the repository root, or that no file has, is refused. The
// absent facts of the units owning the file are its breaks.
func (r *reader) File(ctx context.Context, p string) (*query.FileAnswer, error) {
	p, rows, err := r.filePath(p)
	if err != nil {
		return nil, err
	}
	var out *query.FileAnswer
	// reported as the stored primitive it is: its callables and breaks
	_, err = r.gr.observed(ctx, &Desc{Name: "file"}, func(*liveCounters) (*Result, error) {
		frows, err := r.gr.File(p)
		if err != nil {
			return nil, err
		}
		cs, err := r.gr.FileCallables(ctx, p)
		if err != nil {
			return nil, err
		}
		out = &query.FileAnswer{Rows: frows, Callables: make([]query.Node, 0, len(cs)), Breaks: []query.Break{}}
		for _, c := range cs {
			nd, err := r.gr.place(ctx, c)
			if err != nil {
				return nil, err
			}
			out.Callables = append(out.Callables, nd)
		}
		breaks := r.gr.absentBreaks(wholeOnly(r.gr.absentFor(rows))) // its unparsed places: declsOpen
		if len(breaks) == 0 {
			// a unit's facts of the file are held: its file-level records that leave declarations open
			ob, err := r.gr.declsOpen(ctx, p, r.gr.fileBase+rows[0])
			if err != nil {
				return nil, err
			}
			breaks = ob
		}
		for _, b := range breaks {
			out.Breaks = append(out.Breaks, r.gr.sectionBreak(b))
		}
		out.Complete = len(out.Breaks) == 0
		return &Result{Nodes: cs, Breaks: breaks}, nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Get answers get(handles).
func (r *reader) Get(ctx context.Context, handles []string) ([]query.Node, error) {
	nodes, err := r.nodes(handles)
	if err != nil {
		return nil, err
	}
	out := make([]query.Node, 0, len(nodes))
	_, err = r.gr.observed(ctx, &Desc{Name: "get"}, func(*liveCounters) (*Result, error) {
		for _, n := range nodes {
			nd, err := r.gr.place(ctx, n)
			if err != nil {
				return nil, err
			}
			nd.Attrs = r.gr.sortedAttrs(nd.Attrs)
			out = append(out, nd)
		}
		return &Result{Nodes: nodes}, nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Neighbours answers neighbours(handles, families, direction) as a Section: the nodes asked, each stored edge of
// the families at them in the direction (its kind the family's name, candidate where the stored row is), and the
// nodes the edges reach. Guard-of's edges are read from the stored guard table (guard_view.go). An absent unit that
// may hold an edge of the hop is a break (absentForHop: any absent unit for a family that crosses units, the starts'
// own for one that stays in a callable's body), so the answer is complete only when none may.
func (r *reader) Neighbours(ctx context.Context, handles, families []string, dir query.Direction) (*query.Section, error) {
	starts, err := r.nodes(handles)
	if err != nil {
		return nil, err
	}
	breaks := r.gr.absentBreaks(wholeOnly(r.gr.absentForHop(starts, families)))
	adj := Out
	if dir == query.Backward {
		adj = In
	}
	breaks = append(breaks, r.gr.unparsedForHop(starts, families, adj)...)
	reads := readSet{fams: famSet{}}
	for _, f := range families {
		if fam, ok := familyVocab()[f]; ok {
			reads.fams[fam] = true
		}
	}
	return r.neighbours(ctx, query.AskNeighbours, starts, families, dir, append(breaks, r.gr.runBreaks(reads)...))
}

// absentForHop is which absent units a hop over families from starts can be incomplete for: over families that are
// all UnitLocal, the units of the starts' callables only (a hop from an operation to its owner is never incomplete
// for another unit's absence: on Lido every owner read carried the generation's 566 absent units); otherwise every
// one (nil), since an absent unit may hold an edge at any node.
func (gr *Graph) absentForHop(starts []uint32, families []string) func(unitAbsence) bool {
	if len(families) == 0 {
		return nil
	}
	voc := familyVocab()
	local, code := true, true
	for _, f := range families {
		fam, ok := voc[f]
		if !ok {
			return nil
		}
		d := familyDecl(fam)
		local = local && d.UnitLocal
		code = code && codeFamily(d)
	}
	if !local {
		// a hop that crosses units may meet any absent unit, except over code families a data format's (it holds
		// no code: dataOnly)
		if code {
			return gr.codeOnly(nil)
		}
		return nil
	}
	units := map[uint32]bool{}
	for _, n := range starts {
		c := n
		if gr.Kinds[n] != KindCallable {
			c = gr.Owner[n]
		}
		if c == model.NoIndex || int(c) >= len(gr.cl.Nodes.Unit) || gr.cl.Nodes.Unit[c] == model.NoIndex {
			return nil // a start of no callable's body: no unit narrows its hop
		}
		units[gr.unitBase+gr.cl.Nodes.Unit[c]] = true
	}
	return func(a unitAbsence) bool { return units[a.node] }
}

// neighbours is one hop of each stored edge of the families at the starts in direction dir, with breaks.
// It is reported as ask (neighbours, or inside: neighbours over owns).
func (r *reader) neighbours(ctx context.Context, ask query.Ask, starts []uint32, families []string, dir query.Direction, breaks []ResBreak) (*query.Section, error) {
	gr := r.gr
	var adj Adjacency
	switch dir {
	case query.Forward:
		adj = Out
	case query.Backward:
		adj = In
	default:
		return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("direction %q is not forward or backward", dir))
	}
	fams := Families
	if len(families) > 0 {
		voc := familyVocab()
		fams = make([]graphaccess.Family, 0, len(families))
		for _, f := range families {
			fam, ok := voc[f]
			if !ok {
				return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("%q is no edge family", f))
			}
			fams = append(fams, fam)
		}
	}
	if dir == query.Forward && slices.Contains(fams, graphaccess.FamCall) {
		breaks = slices.Clone(breaks)
		for _, n := range starts {
			breaks = append(breaks, gr.calleeOpenBreaks(n)...)
		}
	}
	d := &Desc{Name: string(ask), Ask: ask, Direction: dir}
	res, err := gr.observed(ctx, d, func(*liveCounters) (*Result, error) {
		res := &Result{Desc: d, Starts: starts, Nodes: append([]uint32{}, starts...), Ends: map[uint32][]string{}, Breaks: breaks}
		seen := map[ResEdge]bool{}
		for _, n := range starts {
			for _, f := range fams {
				if f == FamDeclRead {
					continue // edges a question takes where a read's objects do not say what its cell holds: no stored edge
				}
				code := gr.codeAt(n) // a hop from a start runs the candidates the start's code runs
				gr.EachEdge(adj, n, f, func(a *Adj, k uint32) {
					if !candidateRuns(a, k, code) {
						res.TestCodeLeftOut++
						return
					}
					e := ResEdge{From: n, To: a.To[k], Via: FamilyName(f), Fam: f, Kind: a.Kind[k], Against: adj == In,
						Candidate: a.candidate(k)}.stored(a, k)
					if !seen[e] {
						seen[e] = true
						res.Edges = append(res.Edges, e)
						res.Nodes = append(res.Nodes, e.To)
					}
				})
			}
		}
		return res, nil
	})
	if err != nil {
		return nil, err
	}
	s, err := gr.Section(ctx, res)
	if err != nil {
		return nil, err
	}
	for _, f := range fams {
		s.Query.Filters.EdgeKinds = append(s.Query.Filters.EdgeKinds, FamilyName(f))
	}
	return s, nil
}

// Select answers select(kind | label) as the find it is: every node of the kind (a label: of kind value) whose
// labels and name predicates hold it.
func (r *reader) Select(ctx context.Context, sel query.Selection) (*query.Section, error) {
	if sel.Kind == "" && sel.Label == "" {
		return nil, query.Refuse(query.InvalidArguments, errors.New("select names a kind or a label"))
	}
	type when struct {
		Labels []string          `json:"labels,omitempty"`
		Name   []query.NameMatch `json:"name,omitempty"`
	}
	type start struct {
		Kinds []string `json:"kinds"`
		When  when     `json:"when"`
	}
	find := struct {
		Name  string `json:"name"`
		Ask   string `json:"ask"`
		Start start  `json:"start"`
	}{Name: "select", Ask: string(query.AskFind), Start: start{Kinds: []string{sel.Kind}}}
	if sel.Kind == "" {
		find.Start.Kinds = []string{KindValue.String()}
	}
	if sel.Label != "" {
		find.Start.When.Labels = []string{sel.Label}
	}
	find.Start.When.Name = sel.Names
	text, err := json.Marshal(find)
	if err != nil {
		return nil, fmt.Errorf("memgraph: writing select as a find: %w", err)
	}
	return r.Run(ctx, query.Written{Text: text})
}

// nodes are the nodes handles name, in order.
func (r *reader) nodes(handles []string) ([]uint32, error) {
	if len(handles) == 0 {
		return nil, query.Refuse(query.InvalidArguments, errors.New("no handle given"))
	}
	out := make([]uint32, 0, len(handles))
	for _, h := range handles {
		n, err := r.gr.nodeOfHandle(h)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

// sortAttrs sorts as by name, then value, in place; a sorted list is only read.
func sortAttrs(as []query.Attr) {
	cmpAttr := func(a, b query.Attr) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.Value, b.Value))
	}
	if slices.IsSortedFunc(as, cmpAttr) {
		return
	}
	slices.SortFunc(as, cmpAttr)
}

// Failures are the generation's failure table (store.FailureTable), each unit it names by its unit node's handle.
func (r *reader) Failures(context.Context) ([]query.FailedUnit, error) {
	rows, err := r.gr.g.Failures()
	if err != nil {
		return nil, fmt.Errorf("memgraph: %w", err)
	}
	out := make([]query.FailedUnit, len(rows))
	for i, f := range rows {
		u := query.FailedUnit{Step: strings.ToLower(f.Stage.String()), Class: f.Class.String(), Reason: f.Reason.String(),
			Unit: f.Unit, Message: f.Message, Files: append([]string{}, f.Files...), Units: make([]string, len(f.Units))}
		for k, x := range f.Units {
			u.Units[k] = r.gr.handle(r.gr.unitBase + x).String()
		}
		u.DataOnly = r.gr.failedDataOnly(f)
		out[i] = u
	}
	return out, nil
}

// declsOpen are the breaks of file path's file-level not-modelled records that leave its declarations open (a part
// no unit translated: an unread header, a preprocessor arm no unit selects): the file's declarations may be more
// than the callables it lists. Each is a not_modelled break at the file's node at.
func (gr *Graph) declsOpen(ctx context.Context, path string, at uint32) ([]ResBreak, error) {
	rows, err := gr.g.Files(ctx, path)
	if err != nil {
		return nil, err
	}
	var out []ResBreak
	for _, row := range rows {
		frag, err := gr.g.Fragment(ctx, row)
		if err != nil {
			return nil, fmt.Errorf("memgraph: the declarations of %s: %w", path, err)
		}
		o := &frag.Opaques
		for i := range o.Kind {
			if o.Op[i] == model.NoOp && o.Open[i]&model.LayerDecl != 0 {
				out = append(out, ResBreak{At: at, Kind: "not_modelled", Reason: o.Reason[i], Paths: 1,
					Detail: "a part of the file the index did not translate: its declarations may be missing"})
			}
		}
	}
	return out, nil
}
