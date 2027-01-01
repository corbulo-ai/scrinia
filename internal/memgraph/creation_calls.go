package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// FamCreationCall is a creation (a value making a function value: a function taken as a value, a closure, a bound
// method) → each call through a function value that the value reaches as the callee. Load joins over stored rows, no
// decision:
//   - inside the creating function, derive across's AcrossFuncValues rows (the call → each value made there it can
//     call), with the completeness its FamArg and FamRet rows take (localCallRows, indirect.go);
//   - across functions, the reach run's stored answer to who calls a function through a value of it
//     (model.ReachRecord Creations, CreationCalls, CallSites, Sites): on a creation every trajectory of whose value
//     closed (CreationClosed) Exact when it names one call and ClosedSet when it names several, Open on one whose
//     trajectories break; a call that reads its function from a field of an object that is not told apart is stored on
//     neither side, and its rows are made where a question steps them (field_calls.go). A generation without a reach record (the
//     reach run's own load) holds none of these: its JoinReach adds them once the record is stored.
const FamCreationCall graphaccess.Family = 87

func init() {
	Families = append(Families, FamCreationCall)
	familyNames[FamCreationCall] = "creation-call"
	familyDecls[FamCreationCall] = famDecl{Fanout: ProgramWide, Pairs: []pair{{KindValue, KindValue}}, Compl: true}
}

// creationCallRows are the held reach record's creation → indirect call rows, in the record's order (creation rows,
// then each one's call sites ascending), by this load's nodes; a creation or call this load does not hold has none.
func (gr *Graph) creationCallRows() []row {
	rr := gr.reach
	if rr == nil {
		return nil
	}
	var out []row
	for i := range rr.Creations.Spans {
		c, err := gr.NodeOf(rr.Creations.At(model.StrIx(i)))
		if err != nil {
			continue // a creation this load does not hold (a per-scope load)
		}
		sp := rr.CreationCalls[i]
		compl := model.CompletenessOpen
		switch {
		case rr.CreationClosed[i] == 1 && sp.N == 1:
			compl = model.CompletenessExact
		case rr.CreationClosed[i] == 1:
			// every call the value reaches is named, but the value-flow record does not tell one call of a callable
			// from another (reach_flow.go): each row is a candidate of the closed set, not a call the value surely meets
			compl = model.CompletenessClosedSet
		}
		for _, x := range rr.CallSites[sp.Off : sp.Off+sp.N] {
			if n := gr.reachSites[x]; n != model.NoIndex {
				out = append(out, row{from: c, to: n, fam: FamCreationCall, compl: compl})
			}
		}
	}
	return out
}

// heldRows are the rows of family fam held in a (forward), in node order: what a join that replaces the family keeps.
func heldRows(a *Adj, fam graphaccess.Family) []row {
	var out []row
	for n := 0; n+1 < len(a.Off); n++ {
		a.Edges(uint32(n), fam, func(k uint32) {
			out = append(out, row{from: uint32(n), to: a.To[k], fam: fam, kind: a.Kind[k], compl: a.Compl[k], reason: a.Reason[k],
				flag: a.Flag[k], slot: a.Slot[k], aux: a.Aux[k]})
		})
	}
	return out
}
