package memgraph

import "github.com/corbulo-ai/scrinia/internal/model"

// Open binding rows (steps 2.9.1n W2, 2.9.1p F2): a call whose resolution rests on a type the language does not
// check (a stored argument, receiver, result or call row Open, TypeScript's UncheckedType) binds its callee as a
// candidate, and the set that binding belongs to is open. The rows are stepped like any binding; the written queries'
// breaks (queries/common.json) state the open set on the answer, so no answer through such a row looks complete.

// AuxOpenRow marks a FamArg or FamRet row whose binding's own stored row is Open — the argument, receiver or result
// row, or the call row naming the dispatch node the candidate comes from: the call's resolution rests on a type the
// language does not check (TypeScript's UncheckedType). A step of the value like any binding; the open-arg and
// open-result breaks of the written queries (queries/common.json) state the open set it belongs to. On a FamRecover or
// FamUnwoundFrom row it marks the hop to a callee whose call's set is open (control.go openUnwindBit; the open_dispatch
// breaks of queries/origins.json). Above every other FamArg aux bit (argrows.go).
const AuxOpenRow uint32 = 1 << 22

// openRowBit is AuxOpenRow for a binding whose stored row has completeness c Open, 0 otherwise.
func openRowBit(c model.Completeness) uint32 {
	if c == model.CompletenessOpen {
		return AuxOpenRow
	}
	return 0
}
