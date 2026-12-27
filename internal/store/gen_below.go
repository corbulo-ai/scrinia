package store

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// GenBelowName is the record name of the generation's below run (model.BelowRecord, section SecGenBelow of a
// KindGenBelow blob), stored under its manifest address after the call layer it is numbered by: named by the
// version of the code that computes it (code, the reader's: memgraph.BelowCode) and of the call-layer code, as the
// reach record is (GenReachName).
func GenBelowName(code [32]byte) string {
	return codeName("below", run.KeyOf([]byte("below"), code[:], callLayerCode[:]))
}

// checkBelow reports a record whose columns disagree: per node one entry in each per-node column, every node's set a
// row of Sets, every set's span inside Members and every member a row of Keys; or an Absent record, no node, empty
// columns and one detail.
func checkBelow(r *model.BelowRecord, s Stored) error {
	n := int(r.Head.Nodes)
	if r.Head.Absent != model.ReasonInvalid {
		if n != 0 || r.Head.LibSpawned != 0 || len(r.Unknown)+len(r.Flags)+len(r.Set)+len(r.Sets)+len(r.Members)+r.Keys.Len()+len(r.Below)+len(r.BelowComp) != 0 ||
			len(r.Read)+len(r.ReadSets)+len(r.ReadBelow)+len(r.ReadBelowComp)+len(r.ReadAnyOwn)+len(r.ReadMembers)+r.ReadKeys.Len()+len(r.Escapes)+len(r.EscObj)+len(r.EscWhy) != 0 ||
			len(r.TypedNode)+len(r.TypedOp)+len(r.TypedKind)+len(r.TypedReason) != 0 || len(r.Runs)+len(r.RunSlot) != 0 ||
			r.ChanElems.Len()+len(r.ChanOpen)+len(r.ChanRecvs)+len(r.ChanRecvNode)+len(r.ChanRecvOp) != 0 ||
			len(r.ChanSends)+len(r.ChanSendNode)+len(r.ChanSendOp) != 0 ||
			len(r.ValueNode)+len(r.ValueOp)+len(r.ValueCalls)+len(r.ValueCallee) != 0 ||
			len(r.SkipNode)+len(r.SkipOp)+len(r.SkipKind)+len(r.SkipRef)+len(r.SpawnKind)+len(r.SpawnRef) != 0 || s("Detail") && r.Detail.Len() != 1 {
			return corrupt("absent below record with facts")
		}
		return nil
	}
	if s.rows("Unknown", len(r.Unknown), n) || s.rows("Flags", len(r.Flags), n) || s.rows("Set", len(r.Set), n) ||
		s.rows("Read", len(r.Read), n) || s.rows("Escapes", len(r.Escapes), n) ||
		s.all("EscObj", "EscWhy") && len(r.EscObj) != len(r.EscWhy) || r.Detail.Len() != 0 {
		return corrupt("below record columns differ")
	}
	if s.all("Runs", "RunSlot", "RunWhen", "RunEvent", "RunOutside", "RunWhy") {
		if t := len(r.RunSlot); len(r.Runs) != n || len(r.RunWhen) != t || len(r.RunEvent) != t || len(r.RunOutside) != t || len(r.RunWhy) != t {
			return corrupt("below record run summary columns differ")
		}
		for _, sp := range r.Runs {
			if uint64(sp.Off)+uint64(sp.N) > uint64(len(r.RunSlot)) {
				return corrupt("below record runs past their rows")
			}
		}
	}
	if s.all("TypedNode", "TypedOp", "TypedKind", "TypedReason") {
		if t := len(r.TypedNode); len(r.TypedOp) != t || len(r.TypedKind) != t || len(r.TypedReason) != t {
			return corrupt("below record typed cover columns differ")
		}
		for i, x := range r.TypedNode {
			switch {
			case int(x) >= n:
				return corrupt("below record typed cover names node %d of %d", x, n)
			case i > 0 && (x < r.TypedNode[i-1] || x == r.TypedNode[i-1] && r.TypedOp[i] <= r.TypedOp[i-1]):
				return corrupt("below record typed covers are not in (node, op) order")
			case r.TypedKind[i] != model.RecoverCoverCovered && r.TypedKind[i] != model.RecoverCoverPartial && r.TypedKind[i] != model.RecoverCoverUnknown:
				return corrupt("below record typed cover of kind %v", r.TypedKind[i])
			case (r.TypedKind[i] == model.RecoverCoverUnknown) != (r.TypedReason[i] != model.ReasonInvalid):
				return corrupt("below record typed cover's reason disagrees with its kind")
			}
		}
	}
	if s.all("ChanElems", "ChanOpen", "ChanRecvs", "ChanRecvNode", "ChanRecvOp", "ChanSends", "ChanSendNode", "ChanSendOp") {
		if e := r.ChanElems.Len(); len(r.ChanOpen) != e || len(r.ChanRecvs) != e || len(r.ChanRecvNode) != len(r.ChanRecvOp) ||
			len(r.ChanSends) != e || len(r.ChanSendNode) != len(r.ChanSendOp) {
			return corrupt("below record channel alias columns differ")
		}
		if err := checkChanOps(r.ChanRecvs, r.ChanRecvNode, r.ChanRecvOp, n, "receive"); err != nil {
			return err
		}
		if err := checkChanOps(r.ChanSends, r.ChanSendNode, r.ChanSendOp, n, "send"); err != nil {
			return err
		}
	}
	if s.all("ValueNode", "ValueOp", "ValueCalls", "ValueCallee") {
		if err := checkValueCalls(r, n); err != nil {
			return err
		}
	}
	if s.all("SkipNode", "SkipOp", "SkipKind", "SkipRef", "SpawnKind", "SpawnRef") {
		if err := checkSkips(r, n); err != nil {
			return err
		}
	}
	if s.all("Read", "ReadSets", "ReadMembers", "ReadKeys", "ReadBelow", "ReadBelowComp") {
		if err := checkKeyDAG(r.Read, r.ReadSets, r.ReadMembers, r.ReadKeys.Len(), r.ReadBelow, r.ReadBelowComp, "read-below"); err != nil {
			return err
		}
	}
	if s.all("Sets", "ReadAnyOwn", "ReadMembers", "ReadKeys") {
		if len(r.ReadAnyOwn) != len(r.Sets) {
			return corrupt("below record has %d read-below runs over every call for %d components", len(r.ReadAnyOwn), len(r.Sets))
		}
		if err := checkKeyRuns(r.ReadAnyOwn, r.ReadMembers, r.ReadKeys.Len(), "read-below"); err != nil {
			return err
		}
	}
	if s.all("Escapes", "EscObj") {
		for _, sp := range r.Escapes {
			if uint64(sp.Off)+uint64(sp.N) > uint64(len(r.EscObj)) {
				return corrupt("below record escapes past their objects")
			}
			for i := sp.Off + 1; i < sp.Off+sp.N; i++ {
				if r.EscObj[i] <= r.EscObj[i-1] {
					return corrupt("below record escapes are not ascending objects")
				}
			}
		}
	}
	if !s.all("Set", "Sets", "Members", "Keys", "Below", "BelowComp") {
		return nil
	}
	return checkKeyDAG(r.Set, r.Sets, r.Members, r.Keys.Len(), r.Below, r.BelowComp, "key")
}

// checkChanOps reports a channel alias column of ops through a copy (receives or sends) whose runs pass their rows,
// name a node outside the record's n, or are not in (node, op) order.
func checkChanOps(runs []model.Span, node, op []uint32, n int, what string) error {
	for _, sp := range runs {
		if uint64(sp.Off)+uint64(sp.N) > uint64(len(node)) {
			return corrupt("below record channel %ss past their rows", what)
		}
		for i := sp.Off; i < sp.Off+sp.N; i++ {
			if x := node[i]; int(x) >= n {
				return corrupt("below record channel %s names node %d of %d", what, x, n)
			} else if i > sp.Off && (x < node[i-1] || x == node[i-1] && op[i] <= op[i-1]) {
				return corrupt("below record channel %ss are not in (node, op) order", what)
			}
		}
	}
	return nil
}

// checkValueCalls reports resolved calls through a function value whose columns differ, that are not in (node, op)
// order, or whose callees pass their rows, name a node outside the record's n or are not ascending.
func checkValueCalls(r *model.BelowRecord, n int) error {
	if len(r.ValueOp) != len(r.ValueNode) || len(r.ValueCalls) != len(r.ValueNode) {
		return corrupt("below record value call columns differ")
	}
	for i, x := range r.ValueNode {
		if int(x) >= n {
			return corrupt("below record value call names node %d of %d", x, n)
		}
		if i > 0 && (x < r.ValueNode[i-1] || x == r.ValueNode[i-1] && r.ValueOp[i] <= r.ValueOp[i-1]) {
			return corrupt("below record value calls are not in (node, op) order")
		}
		sp := r.ValueCalls[i]
		if uint64(sp.Off)+uint64(sp.N) > uint64(len(r.ValueCallee)) {
			return corrupt("below record value call callees past their rows")
		}
		for k := sp.Off; k < sp.Off+sp.N; k++ {
			if int(r.ValueCallee[k]) >= n || k > sp.Off && r.ValueCallee[k] <= r.ValueCallee[k-1] {
				return corrupt("below record value call callees are not ascending nodes of the record")
			}
		}
	}
	return nil
}

// checkKeyDAG reports a family of key sets stored as a condensation whose columns disagree: every node's component a
// row of own, every component's own run ascending rows of nkeys keys inside members, and every component's run of
// below inside belowComp, naming components numbered below it (so the components a node reaches end).
func checkKeyDAG(node []uint32, own []model.Span, members []uint32, nkeys int, below []model.Span, belowComp []uint32, what string) error {
	for _, c := range node {
		if int(c) >= len(own) {
			return corrupt("below record names %s component %d of %d", what, c, len(own))
		}
	}
	if len(below) != len(own) {
		return corrupt("below record has %d %s components and %d runs of the components they call", len(own), what, len(below))
	}
	for c, sp := range below {
		if uint64(sp.Off)+uint64(sp.N) > uint64(len(belowComp)) {
			return corrupt("below record %s component's calls past their rows", what)
		}
		for _, d := range belowComp[sp.Off : sp.Off+sp.N] {
			if int(d) >= c {
				return corrupt("below record %s component %d calls component %d, not numbered below it", what, c, d)
			}
		}
	}
	return checkKeyRuns(own, members, nkeys, what)
}

// checkKeyRuns reports a run of key rows past members, or not ascending rows of nkeys keys.
func checkKeyRuns(own []model.Span, members []uint32, nkeys int, what string) error {
	for _, sp := range own {
		if uint64(sp.Off)+uint64(sp.N) > uint64(len(members)) {
			return corrupt("below record %s run past its members", what)
		}
		for i := sp.Off; i < sp.Off+sp.N; i++ {
			if int(members[i]) >= nkeys || i > sp.Off && members[i] <= members[i-1] {
				return corrupt("below record %s run is not ascending rows of its keys", what)
			}
		}
	}
	return nil
}

// AbsentBelow is the record of a below run that failed alone, with why and what failed.
func AbsentBelow(why model.Reason, detail string) *model.BelowRecord {
	r := &model.BelowRecord{Head: model.BelowHead{Absent: why}}
	model.NewInterner(&r.Detail).Intern(detail)
	return r
}

// Below reads the generation's stored below run, computed by below code code; ok is false when the generation has
// none (the run is made at publication, after the call layer it reads). An Absent record (Head.Absent) is returned
// as stored: the run failed.
func (g *Generation) Below(ctx context.Context, code [32]byte) (r *model.BelowRecord, ok bool, err error) {
	return readRecord[model.BelowRecord](ctx, g, GenBelowName(code), KindGenBelow, SecGenBelow, "below")
}

// PutBelow stores r as the generation's below run computed by below code code; it returns the record's bytes.
func (g *Generation) PutBelow(ctx context.Context, code [32]byte, r *model.BelowRecord) (int, error) {
	if err := checkBelow(r, everyField); err != nil {
		return 0, err
	}
	ma, err := ParseAddr(g.Pointer.Manifest)
	if err != nil {
		return 0, err
	}
	b := NewBuilder(KindGenBelow, NewStamps(0))
	if err := b.Add(SecGenBelow, 0, 0, r); err != nil {
		return 0, err
	}
	data, err := b.Bytes()
	if err != nil {
		return 0, err
	}
	return len(data), g.src.PutRecord(ctx, g.Pointer.Project, ma, GenBelowName(code), data)
}

// checkSkips reports def-use edges whose columns differ, that name a node outside the record's n, are not in (node,
// op) order, or end at a node of no kind.
func checkSkips(r *model.BelowRecord, n int) error {
	t := len(r.SkipNode)
	if len(r.SkipOp) != t || len(r.SkipKind) != t || len(r.SkipRef) != t || len(r.SpawnKind) != t || len(r.SpawnRef) != t {
		return corrupt("below record def-use edge columns differ")
	}
	for i, x := range r.SkipNode {
		switch {
		case int(x) >= n:
			return corrupt("below record def-use edge names node %d of %d", x, n)
		case i > 0 && (x < r.SkipNode[i-1] || x == r.SkipNode[i-1] && r.SkipOp[i] <= r.SkipOp[i-1]):
			return corrupt("below record def-use edges are not in (node, op) order")
		case r.SkipKind[i] == model.MemInvalid || r.SpawnKind[i] == model.MemInvalid:
			return corrupt("below record def-use edge ends at a node of no kind")
		}
	}
	return nil
}
