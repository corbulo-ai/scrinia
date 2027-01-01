package memgraph

import (
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// calleeOpenBreaks are the breaks of repository callable c's callees answer (neighbours over call, forward): one per
// call of c whose callee set is open, at the call's value, with its stored reason. A call whose callee did not
// resolve (an opaque call: an unresolved package's function, a member of a value of unknown type) has no forward
// call-layer row, so without its break the answer would read complete with the call left out; a call whose row is
// Open (a missing declaration, a dispatch node whose stored candidate set is open) names its stored callee as the
// break's candidate. The call layer stores c's count of such calls (CalleeOpen, link's): fewer held open rows than
// that count is an index defect, and the question fails on it. More is not: link counts a dispatch row open by the
// node as its nodes lookup finds it, and a node it does not find takes the site's own completeness, where the call
// layer holds the node's stored set (an exported trait's `dyn` call: Open, OutsideCode); the wider count is kept.
// An index defect fails alone: a break at c, InternalFailure, naming the counts,
// so the answer around it stands and reads incomplete there.
func (gr *Graph) calleeOpenBreaks(c uint32) []ResBreak {
	nd := &gr.cl.Nodes
	if c >= uint32(len(nd.Unit)) {
		return nil
	}
	if nd.Unit[c] == model.NoIndex {
		if c < uint32(len(nd.Kind)) && nd.Kind[c] == model.LinkUnitFailed {
			// a callable of the repository whose code the generation does not link (its unit's link failed, or
			// another callable of its unit has its key): what it calls is not stored, never "calls nothing"
			return []ResBreak{{At: c, Kind: "absent", Reason: model.ReasonInternalFailure, Paths: 1, Far: c, NoneStored: true,
				Detail: "absent: the callable's code is not linked (its unit's link failed, or another callable of its unit has its key)"}}
		}
		return nil
	}
	stored := nd.CalleeOpen[c]
	f := gr.fns[c]
	if f == nil {
		if stored != 0 {
			return []ResBreak{indexDefect(c, fmt.Sprintf("the call layer stores %d calls with an open callee set and no body is held", stored))}
		}
		return nil
	}
	var out []ResBreak
	rows := uint32(0) // the open call rows found, counted as link counts them
	for i := range f.b.Ops.Kind {
		v := f.value(uint32(i))
		first := len(out) // v's breaks are out[first:], one per (kind, reason)
		for _, fam := range []graphaccess.Family{graphaccess.FamLink, FamFallbackOf} {
			gr.Fwd.Edges(v, fam, func(e uint32) {
				if (fam == graphaccess.FamLink && !callKinds[gr.Fwd.Kind[e]]) || callFlags(gr.Fwd.Kind[e], gr.Fwd.Aux[e])&model.AuxCreation != 0 ||
					!gr.openCallRow(e) {
					if gr.closedHere[gr.Fwd.To[e]] {
						rows++ // link counts it as open
					}
					return
				}
				rows++
				why := gr.Fwd.Reason[e]
				if why == model.ReasonInvalid {
					why = gr.callOpenReason(v)
				}
				kind := "no_rule"
				if why == model.ReasonOpenDispatch {
					kind = "open_dispatch"
				}
				j := slices.IndexFunc(out[first:], func(b ResBreak) bool { return b.Kind == kind && b.Reason == why })
				if j < 0 {
					j = len(out) - first
					out = append(out, ResBreak{At: v, Kind: kind, Reason: why, Detail: "the call's callee did not resolve: no callee is stored",
						Paths: 1, Far: v, NoneStored: true})
				}
				to := gr.Fwd.To[e]
				if dk, ok := gr.Decl(to); fam == FamFallbackOf || ok && dk.Ext == model.LinkUnitOpaque {
					return // the opaque sink and an indirect call's fallback node are no callee
				}
				b := &out[first+j]
				b.NoneStored, b.Detail = false, "the call's callee set is open: the stored callee may not be all it runs"
				b.Candidates = append(b.Candidates, ResEdge{From: v, To: to, Via: "open callee row", Candidate: true})
			})
		}
	}
	if rows < stored {
		out = append(out, indexDefect(c, fmt.Sprintf("the call layer stores %d calls with an open callee set, the held rows name %d", stored, rows)))
	}
	return gr.notModelledCalls(f, out)
}

// codeNotModelled are the not-modelled kinds that stand for code (which may make calls): a region with no
// translation, a syntax gap, work stopped at a budget. An opaque call is a call, with its own row; an opaque value
// is one value, of an expression whose calls are rows of their own.
var codeNotModelled = map[model.OpaqueKind]bool{model.OpaqueRegion: true, model.OpaqueSyntaxGap: true, model.OpaqueTruncated: true}

// callsUnknown is why op i of body b is code that is not modelled where calls may be made: a not-modelled statement
// whose record leaves the call layer open (a body the front end set aside whole, an unexpanded macro, a region it has
// no translation for), its record's reason; ok false for any other op. Such code may call anything and stores no
// call row: a callees answer is open there (notModelledCalls, the callees query's callsUnknown break).
func callsUnknown(b *model.Body, i uint32) (model.Reason, bool) {
	o := &b.Opaques
	if i >= uint32(len(b.Ops.Kind)) || b.Ops.Kind[i] != model.OpOpaqueStmt {
		return model.ReasonInvalid, false
	}
	r := uint32(b.Ops.A[i])
	if r >= uint32(len(o.Kind)) || !codeNotModelled[o.Kind[r]] || o.Open[r]&model.LayerCall == 0 {
		return model.ReasonInvalid, false
	}
	return o.Reason[r], true
}

func init() {
	// callsUnknown is the reason of a value that is code not modelled where calls may be made (callsUnknown); held
	// only there, so `not: {callsUnknown: [Closed]}` selects every such value
	registerAttrs(&heldAttr{Name: "callsUnknown", Carriers: kinds(KindValue), Vocab: subtypesVocab, Reasons: true,
		Valid: func(v uint32) bool { return v == setClosed || model.Reason(v).Valid() },
		Has: func(gr *Graph, n uint32) bool {
			f, i, ok := gr.opOf(n)
			if !ok {
				return false
			}
			_, ok = callsUnknown(f.b, i)
			return ok
		},
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			if f, i, ok := gr.opOf(n); ok {
				if r, ok := callsUnknown(f.b, i); ok {
					visit(uint32(r))
				}
			}
		}})
}

// notModelledCalls are the breaks of f's code that is not modelled where calls may be made (callsUnknown), at each
// such value, with its reason, added to out (the breaks of f's call rows). A callees answer without them would read
// complete with that code's calls left out. A value out already breaks at (a call's own row) is not broken again.
func (gr *Graph) notModelledCalls(f *fnInfo, out []ResBreak) []ResBreak {
	at := map[uint32]bool{}
	for _, b := range out {
		at[b.At] = true
	}
	for i := uint32(0); i < f.n[0]; i++ {
		r, ok := callsUnknown(f.b, i)
		if v := f.value(i); ok && !at[v] {
			out = append(out, ResBreak{At: v, Kind: "not_modelled", Reason: r, Paths: 1, Far: v, NoneStored: true,
				Detail: "the code here is not modelled: the calls it makes are not stored"})
		}
	}
	return out
}

// indexDefect is the break at node n where stored facts disagree: the facts beyond n are not all known.
func indexDefect(n uint32, detail string) ResBreak {
	return ResBreak{At: n, Kind: "absent", Reason: model.ReasonInternalFailure, Detail: "an index defect: " + detail,
		Paths: 1, Far: n, NoneStored: true}
}

// openCallRow reports whether held call row e of the forward adjacency leaves its call's callee set open: an Open
// row, or a row to a dispatch node whose stored candidate set is open. A closed set of library candidates is a known
// callee set (openDispatch's wider sense, no candidate with a body, is value flow's).
func (gr *Graph) openCallRow(e uint32) bool {
	if gr.Fwd.Compl[e] == model.CompletenessOpen {
		return true
	}
	to, nd := gr.Fwd.To[e], &gr.cl.Nodes
	return to < uint32(len(nd.Kind)) && nd.Kind[to] == model.LinkUnitDispatch && nd.Compl[to] == model.CompletenessOpen
}
