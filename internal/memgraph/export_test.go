package memgraph

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// NotUnwindingMismatches is the ORACLE of derive across's stored NoUnwind rows: per callable with facts, the callees
// notUnwinding reads from the stored rows against computedNotUnwinding, the computation it replaced (kept here, test
// code only, as the oracle). It returns each disagreement and how many callables had a non-empty set.
func NotUnwindingMismatches(gr *Graph) (mismatches []string, nonEmpty int) {
	for c, f := range gr.fns {
		if f == nil || f.absent || f.b == nil {
			continue
		}
		stored, computed := gr.notUnwinding(f), gr.computedNotUnwinding(f)
		if len(stored) > 0 {
			nonEmpty++
		}
		if !maps.Equal(stored, computed) {
			mismatches = append(mismatches, fmt.Sprintf("callable %d: stored %v, computed %v", c, stored, computed))
		}
	}
	return mismatches, nonEmpty
}

// computedNotUnwinding are the call-layer nodes no call of callable f into which lets their raise unwind into f: a
// spawn, and a function value or method a library call invokes whose raise its rule does not let leave the call (no
// unwind row of its operand, unwindRow: it runs after the call returns, the library stops it — catalog's
// Entry.Catches —, or it goes into a declared cell), a function value only when every use of it is such an operand.
// A function value used anywhere else may be called while f runs, its raise unwinding through that call.
func (gr *Graph) computedNotUnwinding(f *fnInfo) map[uint32]bool {
	var invoked, unwinds map[[2]uint32]bool // per (library call op, operand slot)
	if f.x != nil {
		invoked, unwinds = computedInvokedOperands(&f.x.Library)
	}
	caught := func(u [2]uint32) bool { return invoked[u] && !unwinds[u] }
	var uses map[uint32][][2]uint32
	not, does := map[uint32]bool{}, map[uint32]bool{}
	for i := range f.b.Ops.Kind {
		gr.Fwd.Edges(f.value(uint32(i)), graphaccess.FamLink, func(k uint32) {
			t, kind := gr.Fwd.To[k], gr.Fwd.Kind[k]
			if !callKinds[kind] || gr.Kinds[t] != KindCallable {
				return
			}
			aux, stays := callFlags(kind, gr.Fwd.Aux[k]), false
			switch {
			case aux&model.AuxSpawn != 0:
				stays = true
			case kind == model.EdgeKCallback:
				stays = caught([2]uint32{uint32(i), gr.Fwd.Aux[k]})
			case aux&model.AuxCreation != 0 && len(invoked) > 0:
				if uses == nil {
					uses = operandUses(f)
				}
				us := uses[uint32(i)]
				stays = len(us) > 0
				for _, u := range us {
					stays = stays && caught(u)
				}
			}
			if stays {
				not[t] = true
			} else {
				does[t] = true
			}
		})
	}
	for t := range does {
		delete(not, t)
	}
	return not
}

// computedInvokedOperands are the (call op, operand slot) pairs of l's rows invoking a function value or method of an operand
// (EndCallback, EndMethod; a member's function is not the operand's value), and those whose raise leaves the call
// (unwindRow).
func computedInvokedOperands(l *model.AcrossLibrary) (invoked, unwinds map[[2]uint32]bool) {
	invoked, unwinds = map[[2]uint32]bool{}, map[[2]uint32]bool{}
	for n := range l.Call {
		if l.InvokesMember(n) {
			continue
		}
		switch {
		case l.End[n] == model.EndCallback || l.End[n] == model.EndMethod:
			invoked[[2]uint32{uint32(l.Call[n]), l.To[n]}] = true
		case unwindRow(l, n):
			unwinds[[2]uint32{uint32(l.Call[n]), l.From[n]}] = true
		}
	}
	return invoked, unwinds
}

// HeldAttrMismatches is the oracle of the held attributes read through attrRows, the roles map and the type-key column: per node, the values each visits equal those of the table scans they replaced (kept here, test code only).
// It returns each disagreement and how many nodes held a value of any of them.
func HeldAttrMismatches(gr *Graph) (mismatches []string, holding int) {
	gr.rolesOnce.Do(gr.holdRoles)
	scans := map[string]func(n uint32) []string{
		"returnOrigin": func(n uint32) []string {
			return scanBlock(gr, n, func(f *fnInfo, blk model.BlockIx, out *[]string) {
				for r, e := range f.d.Returns.Exit {
					if e == blk {
						*out = append(*out, fmt.Sprint(uint32(f.d.Returns.Origin[r])))
					}
				}
			})
		},
		"induction": func(n uint32) []string {
			return scanBlock(gr, n, func(f *fnInfo, blk model.BlockIx, out *[]string) {
				for r, h := range f.d.Loops.Head {
					if h == blk {
						*out = append(*out, fmt.Sprint(uint32(f.d.Loops.Dir[r])))
					}
				}
			})
		},
		"region": func(n uint32) []string {
			return scanBlock(gr, n, func(f *fnInfo, blk model.BlockIx, out *[]string) {
				for r, h := range f.b.Regions.Head {
					if h == blk {
						*out = append(*out, fmt.Sprint(uint32(f.b.Regions.Kind[r])))
					}
				}
			})
		},
		"regionFlags": func(n uint32) []string {
			return scanBlock(gr, n, func(f *fnInfo, blk model.BlockIx, out *[]string) {
				for r, h := range f.b.Regions.Head {
					if h == blk {
						*out = append(*out, fmt.Sprint(uint32(f.b.Regions.Flags[r])))
					}
				}
			})
		},
		"noReturn": func(n uint32) []string {
			f, i, ok := gr.opOf(n)
			if !ok {
				return nil
			}
			var out []string
			for r, op := range f.d.Cuts.Op {
				if uint32(op) == i {
					out = append(out, fmt.Sprint(uint32(f.d.Cuts.Kind[r])))
				}
			}
			return out
		},
		"callableRole": func(n uint32) []string {
			if gr.Kinds[n] != KindCallable || !gr.Fn(n) {
				return nil
			}
			u := gr.cl.Nodes.Unit[n]
			if int(u) >= len(gr.aggs) || gr.aggs[u] == nil {
				return nil
			}
			var out []model.CallableRole
			ts := &gr.aggs[u].Tests
			for r, c := range ts.Callable {
				if c == gr.cl.Nodes.Row[n] && ts.Role[r] != model.RoleNone {
					out = append(out, ts.Role[r])
				}
			}
			for _, role := range gr.entryRoles[gr.cl.Nodes.Key[n]] {
				if !slices.Contains(out, role) {
					out = append(out, role)
				}
			}
			s := make([]string, len(out))
			for i, r := range out {
				s[i] = fmt.Sprint(uint32(r))
			}
			return s
		},
		"opType": func(n uint32) []string {
			f, i, ok := gr.opOf(n)
			if !ok || i >= uint32(len(f.b.Ops.Type)) {
				return nil
			}
			if k, ok := scanTypeKey(f.b, f.b.Ops.Type[i]); ok {
				return []string{k}
			}
			return nil
		},
	}
	read := map[string]func(n uint32) []string{}
	for name := range scans {
		h := heldAttrs[name]
		read[name] = func(n uint32) []string {
			var out []string
			if h.Keys != nil {
				h.Keys(gr, n, func(k string) { out = append(out, k) })
				return out
			}
			h.Each(gr, n, func(v uint32) { out = append(out, fmt.Sprint(v)) })
			return out
		}
	}
	// pred, predSubject and predCovers read the rows predRows visits
	scans["predRows"] = func(n uint32) []string { return scanPreds(gr, n) }
	read["predRows"] = func(n uint32) []string {
		var out []string
		gr.predRows(n, func(_ *model.PredTable, r uint32) { out = append(out, fmt.Sprint(r)) })
		return out
	}
	for n := range gr.Kinds {
		held := false
		for _, name := range slices.Sorted(maps.Keys(scans)) {
			want, got := scans[name](uint32(n)), read[name](uint32(n))
			held = held || len(want) > 0
			if !slices.Equal(want, got) {
				mismatches = append(mismatches, fmt.Sprintf("node %d (%s) %s: scan %v, read %v", n, gr.Kinds[n], name, want, got))
			}
		}
		if held {
			holding++
		}
	}
	return mismatches, holding
}

// scanBlock is what scan appends for block node n (none for another node).
func scanBlock(gr *Graph, n uint32, scan func(f *fnInfo, blk model.BlockIx, out *[]string)) []string {
	f, blk, ok := gr.blockOf(n)
	if !ok {
		return nil
	}
	var out []string
	scan(f, blk, &out)
	return out
}

// scanPreds is the recursive walk of block n's predicate tree predRows replaced (a predicate node: its own row).
func scanPreds(gr *Graph, n uint32) []string {
	if _, r, ok := gr.predRow(n); ok {
		return []string{fmt.Sprint(r)}
	}
	f, blk, ok := gr.blockOf(n)
	if !ok {
		return nil
	}
	pt := &f.d.Preds
	if int(blk) >= len(pt.Root) || pt.Root[blk] == model.NoIndex {
		return nil
	}
	var out []string
	seen := map[uint32]bool{}
	var walk func(r uint32)
	walk = func(r uint32) {
		if r >= uint32(len(pt.Kind)) || seen[r] {
			return
		}
		seen[r] = true
		out = append(out, fmt.Sprint(r))
		sp := pt.Children[r]
		for k := sp.Off; k < sp.Off+sp.N; k++ {
			walk(pt.Child[k])
		}
	}
	walk(pt.Root[blk])
	return out
}

// scanTypeKey is the per-read key typeKeys replaced: a named type's symbol key, a pointer's "*" and its element's.
func scanTypeKey(b *model.Body, t model.TypeIx) (string, bool) {
	if int(t) >= len(b.Types.Kind) {
		return "", false
	}
	if k := b.Types.Kind[t]; k == model.TypeNamed {
		if s := b.Types.Sym[t]; int(s) < len(b.Syms.Name) {
			return symKey(b, s)
		}
	} else if k == model.TypePointer {
		if k, ok := scanTypeKey(b, b.Types.Elem[t]); ok {
			return "*" + k, true
		}
	}
	return "", false
}

// RelationPathMismatches is the ORACLE of a relation asked for its paths (RelationConfig.Paths): over every repository
// value of gr, asked from all of them as one relation of question name (at width 8, its rows spilled at every row,
// starts listed in reverse), each start's ends and paths read back from the rows (relationPaths) equal what the
// network run reads from that start's own answer (Run, ansEnds), stopping at makesRequest when stop is set. It returns
// each disagreement and how many path rows the starts had.
func RelationPathMismatches(ctx context.Context, gr *Graph, name string, stop bool, lim *capacity.Limits, scratch string) (mismatches []string, rows int, err error) {
	d, err := Query(name)
	if err != nil {
		return nil, 0, err
	}
	var starts []uint32
	for n, k := range gr.Kinds {
		if k == KindValue && gr.Owner[n] != model.NoIndex {
			starts = append(starts, uint32(n))
		}
	}
	slices.Reverse(starts)
	paths := &RelationPaths{}
	if stop {
		paths.Stop = gr.makesRequest
	}
	rr, err := gr.Relation(ctx, d, starts, lim, RelationConfig{Scratch: scratch, RunBytes: 1, Paths: paths})
	if err != nil {
		return nil, 0, err
	}
	defer func() { err = errors.Join(err, rr.Close()) }()
	got, err := relationPaths(rr)
	if err != nil {
		return nil, 0, err
	}
	for _, s := range starts {
		res, err := gr.Run(ctx, d, []uint32{s})
		if err != nil {
			return nil, 0, err
		}
		want := ansEnds(res, s, paths.Stop)
		sp := got[s]
		if sp == nil {
			sp = &startPaths{}
		}
		rows += len(sp.paths)
		if !slices.EqualFunc(want, sp.paths, func(a, b ansEnd) bool { return a.node == b.node && slices.Equal(a.stack, b.stack) }) {
			mismatches = append(mismatches, fmt.Sprintf("start %d: answer paths %v, relation %v", s, want, sp.paths))
		}
		for n, texts := range res.Ends {
			ts := slices.Sorted(slices.Values(texts))
			if got, ok := sp.ends[n]; !ok || !slices.Equal(ts, got) {
				mismatches = append(mismatches, fmt.Sprintf("start %d end %d: answer %v, relation %v", s, n, ts, sp.ends[n]))
			}
		}
		if len(res.Ends) != len(sp.ends) {
			mismatches = append(mismatches, fmt.Sprintf("start %d: answer %d ends, relation %d", s, len(res.Ends), len(sp.ends)))
		}
	}
	return mismatches, rows, nil
}

// RelationAnswerMismatches asks question name from every repository value of gr as one relation for its answers
// (width of lim, every row spilled, starts reversed) and compares each start's answer read back (relationAnswers)
// with the start's own answer (Run): its nodes and edges in order, each edge's crossing, its ends (texts sorted) and
// its breaks (one per node, kind and reason). It returns the mismatches and the answer rows read.
func RelationAnswerMismatches(ctx context.Context, gr *Graph, name string, lim *capacity.Limits, scratch string) (mismatches []string, rows int, err error) {
	d, err := Query(name)
	if err != nil {
		return nil, 0, err
	}
	var starts []uint32
	for n, k := range gr.Kinds {
		if k == KindValue && gr.Owner[n] != model.NoIndex {
			starts = append(starts, uint32(n))
		}
	}
	slices.Reverse(starts)
	rr, err := gr.Relation(ctx, d, starts, lim, RelationConfig{Scratch: scratch, RunBytes: 1, Answers: true})
	if err != nil {
		return nil, 0, err
	}
	defer func() { err = errors.Join(err, rr.Close()) }()
	got, err := relationAnswers(rr)
	if err != nil {
		return nil, 0, err
	}
	type brk struct {
		at     uint32
		kind   string
		reason model.Reason
	}
	breaks := func(res *Result) []brk {
		var out []brk
		for _, b := range res.Breaks {
			out = append(out, brk{b.At, b.Kind, b.Reason})
		}
		slices.SortFunc(out, func(a, b brk) int {
			return cmp.Or(cmp.Compare(a.at, b.at), strings.Compare(a.kind, b.kind), cmp.Compare(a.reason, b.reason))
		})
		return slices.Compact(out)
	}
	for _, s := range starts {
		want, err := gr.Run(ctx, d, []uint32{s})
		if err != nil {
			return nil, 0, err
		}
		res := got[s]
		if res == nil {
			res = &Result{}
		}
		rows += len(res.Nodes) + len(res.Edges)
		if !slices.Equal(want.Nodes, res.Nodes) {
			mismatches = append(mismatches, fmt.Sprintf("start %d: answer nodes %v, relation %v", s, want.Nodes, res.Nodes))
		}
		if !slices.Equal(want.Edges, res.Edges) {
			mismatches = append(mismatches, fmt.Sprintf("start %d: answer edges %v, relation %v", s, want.Edges, res.Edges))
		}
		if len(want.Crossings) != len(res.Crossings) {
			mismatches = append(mismatches, fmt.Sprintf("start %d: answer %d crossings, relation %d", s, len(want.Crossings), len(res.Crossings)))
		}
		for e, c := range want.Crossings {
			if g := res.Crossings[e]; g == nil || g.Pop != c.Pop || !slices.Equal(g.Sites, c.Sites) {
				mismatches = append(mismatches, fmt.Sprintf("start %d edge %v: answer crossing %v, relation %v", s, e, c, g))
			}
		}
		for n, texts := range want.Ends {
			ts := slices.Sorted(slices.Values(texts))
			if g, ok := res.Ends[n]; !ok || !slices.Equal(ts, g) {
				mismatches = append(mismatches, fmt.Sprintf("start %d end %d: answer %v, relation %v", s, n, ts, res.Ends[n]))
			}
		}
		if len(want.Ends) != len(res.Ends) {
			mismatches = append(mismatches, fmt.Sprintf("start %d: answer %d ends, relation %d", s, len(want.Ends), len(res.Ends)))
		}
		if wb, gb := breaks(want), breaks(res); !slices.Equal(wb, gb) {
			mismatches = append(mismatches, fmt.Sprintf("start %d: answer breaks %v, relation %v", s, wb, gb))
		}
	}
	return mismatches, rows, nil
}

// DispatchRowMismatches is the ORACLE of the dispatch hubs (dispatch_hub.go): the FamArg and FamRet rows eachEdge
// gives at every node beyond its held rows, forward and reverse, against heldDispatchRows, the per-site, per-candidate
// rows callFlowRows held before the hubs (kept here, test code only, as the oracle). It returns each disagreement and
// how many rows the oracle has.
func DispatchRowMismatches(gr *Graph) (mismatches []string, rows int) {
	want := heldDispatchRows(gr)
	key := func(from, to uint32, a *Adj, k uint32) string {
		return fmt.Sprintf("%s %d→%d slot %d kind %d compl %d reason %d flag %d aux %#x", familyNames[a.Fam[k]], from, to, a.Slot[k], a.Kind[k],
			a.Compl[k], a.Reason[k], a.Flag[k], a.Aux[k])
	}
	wantFwd, wantRev := map[uint32][]string{}, map[uint32][]string{}
	for _, r := range want {
		t := Adj{Fam: []graphaccess.Family{r.fam}, Kind: []model.EdgeKind{r.kind}, Compl: []model.Completeness{r.compl},
			Reason: []model.Reason{r.reason}, Flag: []uint8{r.flag}, Slot: []uint32{r.slot}, Aux: []uint32{r.aux}}
		k := key(r.from, r.to, &t, 0)
		wantFwd[r.from] = append(wantFwd[r.from], k)
		wantRev[r.to] = append(wantRev[r.to], k)
	}
	for n := range gr.Kinds {
		for _, fam := range []graphaccess.Family{FamArg, FamRet} {
			for _, dir := range []*Adj{&gr.Fwd, &gr.Rev} {
				var got []string
				gr.dispatchEdges(dir == &gr.Rev, uint32(n), fam, func(a *Adj, k uint32) {
					from, to := uint32(n), a.To[k]
					if a.rev {
						from, to = to, from
					}
					got = append(got, key(from, to, a, k))
				})
				exp := wantFwd[uint32(n)]
				if dir == &gr.Rev {
					exp = wantRev[uint32(n)]
				}
				var mine []string
				for _, e := range exp {
					if strings.HasPrefix(e, familyNames[fam]+" ") {
						mine = append(mine, e)
					}
				}
				slices.Sort(got)
				slices.Sort(mine)
				if !slices.Equal(got, mine) {
					mismatches = append(mismatches, fmt.Sprintf("node %s %s rev=%v: view %v, held %v", gr.NodeID(uint32(n)), familyNames[fam],
						dir == &gr.Rev, got, mine))
				}
			}
		}
	}
	return mismatches, len(want)
}

// heldDispatchRows are the FamRet and FamArg rows callFlowRows held per dispatch site and candidate before the hubs
// kept here, made by that code.
func heldDispatchRows(gr *Graph) []row {
	var out []row
	for _, f := range gr.fns {
		if f == nil || f.absent {
			continue
		}
		b := f.b
		o := &b.Ops
		nops := uint32(len(o.Kind))
		consumers := resultConsumers(f)
		operand := func(op, s uint32) (uint32, bool) {
			v, ok := b.CallOperand(model.OpIx(op), s)
			if !ok || uint32(v) >= nops {
				return 0, false
			}
			return f.value(uint32(v)), true
		}
		for i := uint32(0); i < nops; i++ {
			v := f.value(i)
			implicit := gr.implicitCall(v)
			if o.Kind[i] != model.OpCall && !implicit {
				continue
			}
			s := shapeOf(b, i, implicit)
			sh := &s
			gr.dispatchCandidates(v, func(tf *fnInfo, kind model.EdgeKind, compl model.Completeness, reason, openRow model.Reason, reach uint8, back uint32) {
				bit, argCompl, argReason := uint32(0), compl, reason
				if back != noSlot { // a library calls the method on its operand back: that operand alone is bound, as the receiver
					if openRow != model.ReasonInvalid {
						bit, argCompl, argReason = AuxOpenRow, model.CompletenessOpen, openRow
					}
					if a, ok := operand(i, back); ok && tf.recv != model.NoIndex {
						out = append(out, row{from: a, to: tf.value(tf.recv), fam: FamArg, slot: v, kind: model.EdgeKCallback, aux: bit,
							compl: argCompl, reason: argReason, flag: reach})
					}
					return
				}
				if openRow != model.ReasonInvalid {
					bit, argCompl, argReason = AuxOpenRow, model.CompletenessOpen, openRow
				}
				for j := uint32(0); j < tf.n[7]; j++ {
					for _, c := range consumers(i, j) {
						out = append(out, row{from: tf.off[7] + j, to: c, fam: FamRet, slot: v, kind: kind, aux: bit, compl: argCompl, reason: argReason,
							flag: reach})
					}
				}
				positionalBindings(sh, tf, 0, func(pos, slot, elem uint32, candidate bool) {
					if a, ok := operand(i, slot); ok {
						out = append(out, row{from: a, to: tf.value(tf.params[pos]), fam: FamArg, slot: v, kind: kind, aux: elem | bit,
							compl: candidateCompl(argCompl, candidate), reason: argReason, flag: reach})
					}
				})
				if tf.recv != model.NoIndex && sh.recv != noSlot {
					if a, ok := operand(i, sh.recv); ok {
						out = append(out, row{from: a, to: tf.value(tf.recv), fam: FamArg, slot: v, kind: kind, aux: bit, compl: argCompl, reason: argReason,
							flag: reach})
					}
				}
			})
		}
	}
	return out
}

// CarryEarlier is carryEarlier: what a question on the answer earlier carries into its Section s.
func CarryEarlier(gr *Graph, s, earlier *query.Section) error {
	return gr.carryEarlier(s, earlier, func(uint32) (string, error) { return "", nil })
}

// CountAnswerNames counts the answers a question run on an earlier answer names (onAnswerOf), until restore.
func CountAnswerNames() (count func() int, restore func()) {
	n, was := 0, nameAnswer
	nameAnswer = func(s *query.Section) (string, error) { n++; return was(s) }
	return func() int { return n }, func() { nameAnswer = was }
}

// TabulationsMade is how many sub-query tabulations view rd (a reader's Shared view) has made.
func TabulationsMade(rd query.Reader) int {
	sh := rd.(*reader).share
	sh.mu.Lock()
	defer sh.mu.Unlock()
	return sh.made
}

// TabulatedFacts is how many facts the tabulations view rd holds.
func TabulatedFacts(rd query.Reader) int64 {
	sh := rd.(*reader).share
	sh.mu.Lock()
	defer sh.mu.Unlock()
	return sh.facts()
}

// PanicHoldingTurns panics in a question holding the turn of every tabulation view rd has made (a panic through the
// engine while it reads or grows one), recovering each panic: the view's state after it is the test's subject.
func PanicHoldingTurns(rd query.Reader) {
	sh := rd.(*reader).share
	sh.mu.Lock()
	tabs := slices.Collect(maps.Values(sh.tabs))
	sh.mu.Unlock()
	for _, s := range tabs {
		func() {
			defer func() { _ = recover() }()
			h, err := s.take(context.Background())
			if err != nil {
				panic(err)
			}
			defer h.leave()
			panic("a question's step panics holding the tabulation")
		}()
	}
}

// HoldTurns takes the turn of every tabulation view rd has made, as a question reading them would, and returns
// their release.
func HoldTurns(rd query.Reader) func() {
	sh := rd.(*reader).share
	sh.mu.Lock()
	tabs := slices.Collect(maps.Values(sh.tabs))
	sh.mu.Unlock()
	var hs []hold
	for _, s := range tabs {
		h, err := s.take(context.Background())
		if err != nil {
			panic(err)
		}
		h.ended = true
		hs = append(hs, h)
	}
	return func() {
		for i := range hs {
			hs[i].leave()
		}
	}
}

// TurnWaiters is how many questions wait now for the turn of a tabulation of view rd.
func TurnWaiters(rd query.Reader) int {
	sh := rd.(*reader).share
	sh.mu.Lock()
	defer sh.mu.Unlock()
	n := 0
	for _, s := range sh.tabs {
		n += int(s.waiting.Load())
	}
	return n
}

// DropTabulations drops every tabulation view rd holds, as a question leaving each unfinished does (subRun.drop).
func DropTabulations(rd query.Reader) {
	sh := rd.(*reader).share
	sh.mu.Lock()
	tabs := slices.Collect(maps.Values(sh.tabs))
	sh.mu.Unlock()
	for _, s := range tabs {
		s.drop()
	}
}

// ScanEveryStart makes a question with no starts test its start predicate at every node (no keyed candidates,
// start_keys.go), until restore.
func ScanEveryStart() (restore func()) {
	was := keyedStarts
	keyedStarts = false
	return func() { keyedStarts = was }
}

// operandUses are, per op of f, the (op, operand slot) pairs using its value (computedNotUnwinding's reading).
func operandUses(f *fnInfo) map[uint32][][2]uint32 {
	out := map[uint32][][2]uint32{}
	for i := range f.b.Ops.Kind {
		model.ValueOperands(f.b, i, func(o model.OpIx, slot uint32) {
			out[uint32(o)] = append(out[uint32(o)], [2]uint32{uint32(i), slot})
		})
	}
	return out
}

// HeldKeysText is what holdKeys holds of gr, one line per entry in node order: each node's identity key, its file
// class, its declaration place and field name, then the memberOf rows in their held order.
func HeldKeysText(gr *Graph) string {
	var b strings.Builder
	for _, n := range slices.Sorted(maps.Keys(gr.keys)) {
		fmt.Fprintf(&b, "key %d %s\n", n, gr.keys[n])
	}
	for _, n := range slices.Sorted(maps.Keys(gr.classOf)) {
		fmt.Fprintf(&b, "class %d %v\n", n, gr.classOf[n])
	}
	for _, n := range slices.Sorted(maps.Keys(gr.declPlaces)) {
		p := gr.declPlaces[n]
		fmt.Fprintf(&b, "place %d %v %s:%d\n", n, p.kind, p.file, p.line)
	}
	for _, n := range slices.Sorted(maps.Keys(gr.fieldNames)) {
		fmt.Fprintf(&b, "field %d %s\n", n, gr.fieldNames[n])
	}
	for _, r := range gr.memberOf {
		fmt.Fprintf(&b, "memberOf %d %d\n", r.from, r.to)
	}
	return b.String()
}

// Reload holds gr's generation again under limits of the given width, as a load does.
func Reload(ctx context.Context, gr *Graph, width int) (*Graph, error) {
	lim, err := capacity.Effective(capacity.MinClaimBytes(), width)
	if err != nil {
		return nil, err
	}
	out, _, err := Profile(ctx, gr.g, lim, nil, nil)
	return out, err
}

// TabulationMismatches is the ORACLE of a question's shared tabulations: question name asked from every repository
// value of gr at once answers each start as the question asked from it alone does (Run). Two tabulations are read: a
// whole question's (wholeTab, every break a rule break: the nodes the start's breaks stand at) and a relation's (its
// ends with their texts, and its breaks with their kind and reason), each where it takes the question. It returns each
// disagreement and how many rows the starts' own answers have.
func TabulationMismatches(ctx context.Context, gr *Graph, name string, lim *capacity.Limits, scratch string) (mismatches []string, rows int, err error) {
	d, err := Query(name)
	if err != nil {
		return nil, 0, err
	}
	groups := map[bool][]uint32{} // a run follows composite values only by its starts (typegate.go)
	var starts []uint32
	for n, k := range gr.Kinds {
		if s := uint32(n); k == KindValue && gr.Owner[n] != model.NoIndex {
			starts = append(starts, s)
			c := gr.composite([]uint32{s})
			groups[c] = append(groups[c], s)
		}
	}
	alone := map[uint32][]string{}
	at := map[uint32]map[uint32]bool{}
	for _, s := range starts {
		res, err := gr.Run(ctx, d, []uint32{s})
		if err != nil {
			return nil, 0, err
		}
		var rs []string
		for n, texts := range res.Ends {
			rs = append(rs, fmt.Sprintf("end %s %s", gr.NodeID(n), strings.Join(slices.Sorted(slices.Values(texts)), "; ")))
		}
		at[s] = map[uint32]bool{}
		for _, b := range res.Breaks {
			at[s][b.At] = true
			rs = append(rs, fmt.Sprintf("break %s %s %v", gr.NodeID(b.At), b.Kind, b.Reason))
		}
		slices.Sort(rs)
		alone[s] = slices.Compact(rs)
		rows += len(alone[s])
	}
	differ := func(tab string, s uint32, want, got []string) {
		if !slices.Equal(want, got) {
			mismatches = append(mismatches, fmt.Sprintf("%s, %s from %s:\nalone:\n%s\ntabulated:\n%s", name, tab, gr.NodeID(s),
				strings.Join(want, "\n"), strings.Join(got, "\n")))
		}
	}
	for _, group := range groups {
		sets := make([][]uint32, len(group))
		for i, s := range group {
			sets[i] = []uint32{s}
		}
		answers, _, _, err := gr.wholeTab(ctx, d, sets, func(ResBreak) bool { return true }, nil)
		if err != nil {
			return nil, 0, err
		}
		names := func(m map[uint32]bool) []string {
			var out []string
			for n := range m {
				out = append(out, gr.NodeID(n))
			}
			slices.Sort(out)
			return out
		}
		for i, s := range group {
			if !answers[i].pend { // a start whose edges are its entry's sites' is answered by its own run
				differ("whole", s, names(at[s]), names(answers[i].ruled.m))
			}
		}
	}
	if !relationTabulates(d) {
		return mismatches, rows, nil
	}
	rr, err := gr.Relation(ctx, d, starts, lim, RelationConfig{Scratch: scratch})
	if err != nil {
		return nil, 0, err
	}
	defer func() { err = errors.Join(err, rr.Close()) }()
	got := map[uint32][]string{}
	if err := rr.Each(func(r RelationRow) error {
		if r.Break {
			got[r.Start] = append(got[r.Start], fmt.Sprintf("break %s %s %v", gr.NodeID(r.Node), r.Text, r.Reason))
		} else {
			got[r.Start] = append(got[r.Start], fmt.Sprintf("end %s %s", gr.NodeID(r.Node), r.Text))
		}
		return nil
	}); err != nil {
		return nil, 0, err
	}
	for _, s := range starts {
		slices.Sort(got[s])
		differ("relation", s, alone[s], slices.Compact(got[s]))
	}
	return mismatches, rows, nil
}

// ReadFromStart is what a per-start in predicate reads of answer a for its start i, asked of reader rd.
func ReadFromStart(ctx context.Context, rd query.Reader, a *query.Section, i int) (*query.Section, error) {
	r, ok := rd.(*reader)
	if !ok {
		return nil, fmt.Errorf("a reader of kind %T", rd)
	}
	own, err := r.answerOf(ctx, a, i)
	if err != nil {
		return nil, err
	}
	return newStartsAnswer(own).from(own.Query.Starts[0]), nil
}

// UsesFuse sets the steps the wiring run's router uses may take (RouterUsesWork) until restore; negative: none.
func UsesFuse(n int64) (restore func()) {
	usesFuse = n
	return func() { usesFuse = 0 }
}

// WrapsFuse sets the steps the wiring run's middleware chains may take (WrapsWork) until restore; negative: none.
func WrapsFuse(n int64) (restore func()) {
	wrapsFuse = n
	return func() { wrapsFuse = 0 }
}

// RoutesWork sets the steps the routes question may take until restore.
func RoutesWork(n int64) (restore func()) {
	was := routesWork.Value
	routesWork.Value = n
	return func() { routesWork.Value = was }
}

// UnparsedNaming asks of every node which unparsed places can name it, with what other nodes left in the memo (unparsedNaming), then
// alone. It returns the nodes where the two differ, how many nodes have a place, and how many questions the memo holds.
func UnparsedNaming(gr *Graph) (differ []uint32, named, held int) {
	shared := make([][2][]unitAbsence, len(gr.Kinds))
	for n := range gr.Kinds {
		shared[n] = [2][]unitAbsence{gr.unparsedOf(uint32(n), false), gr.unparsedOf(uint32(n), true)}
	}
	gr.unparsedNaming.Range(func(any, any) bool { held++; return true })
	same := func(a, b unitAbsence) bool { return a.node == b.node && a.detail == b.detail }
	for n := range gr.Kinds {
		for i, tests := range []bool{false, true} {
			gr.unparsedNaming.Clear()
			alone := gr.unparsedOf(uint32(n), tests)
			if len(alone) > 0 {
				named++
			}
			if !slices.EqualFunc(shared[n][i], alone, same) {
				differ = append(differ, uint32(n))
			}
		}
	}
	return differ, named, held
}

// PlacedNodes shows every node of the graph anew, then three times through the kept ones (placedNodes) with what a reader may do to a
// node it was given in between: which nodes were not shown the same, and how many are kept.
func (gr *Graph) PlacedNodes(ctx context.Context) (other []uint32, kept int, err error) {
	for round := range 3 {
		for n := range uint32(len(gr.Kinds)) {
			want, err := gr.placeNode(ctx, n)
			if err != nil {
				continue // a node of no kind is shown nowhere
			}
			got, err := gr.place(ctx, n)
			if err != nil {
				return nil, 0, err
			}
			if !reflect.DeepEqual(want, got) {
				other = append(other, n)
			}
			if gr.Kinds[n] != KindGeneration { // one node for all, which nobody changes in place
				got.Attrs = append(got.Attrs, query.Attr{Name: "end", Value: strconv.Itoa(round)})
				slices.Reverse(got.Attrs)
			}
		}
	}
	for i := range gr.shown.slots {
		if gr.shown.slots[i].Load() != nil {
			kept++
		}
	}
	return other, kept, nil
}

// OtherModulesOfDeclared are the interfaces that a gap at each call of a mere declaration names, and how many such calls there are.
func OtherModulesOfDeclared(gr *Graph) (named []string, calls int) {
	for n, k := range gr.Kinds {
		if k != KindValue {
			continue
		}
		declared := false
		gr.Fwd.Edges(uint32(n), graphaccess.FamLink, func(e uint32) {
			declared = declared || callKinds[gr.Fwd.Kind[e]] && gr.Kinds[gr.Fwd.To[e]] != KindCallable
		})
		if declared {
			calls++
			named = append(named, gr.otherModules(ResBreak{At: uint32(n), Kind: "no_rule", Reason: model.ReasonOutsideCode})...)
		}
	}
	return named, calls
}

// ClosedInterfaces are the interfaces of the repository whose calls run only what the repository has.
func ClosedInterfaces(gr *Graph) (out []string) {
	for x := range gr.closedHere {
		if k := gr.ownInterface(x); !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}
