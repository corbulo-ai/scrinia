package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Alias unknown (unknown is not everything). Where a write's cell and a read, or a cell and a call's
// operand, may name one object only through the foreign route (cellbind.MeetUnknown: two objects from outside the
// function, a call result, a value read from memory, a package variable, an exposed object or a parameter, and
// nothing proves them one), the follow does not take that step: it breaks there with alias_unknown, and the far
// side lists the step not taken as a candidate a later question can follow. One break per node: every candidate
// it meets that way is on it. A proven meet (the closures meet: the same object, one inside the other) is followed as
// before.
//
// An Open set (cellbind.MeetOpen: a value passed through an op that is not modelled) may be any object: the follow
// takes the step, and the known source stays in the answer, but the set may also name objects no stored row lists,
// so the answer is open there (a read of a cell through an Open base). The break is at from, with
// the set's own reason and the step taken as its candidate; never a stop.

// AliasBreakKind is the break of a step a follow does not take for want of an identity.
const AliasBreakKind = "alias_unknown"

// OpenCellBreakKind is the break of a step taken through an Open set.
const OpenCellBreakKind = "cell"

// aliasMeets reports whether meet m lets the follow take the step from node from to node to (aliasStep), recording the
// break the meet states.
func (r *run) aliasMeets(m cellbind.Meet, open model.Reason, from, to uint32) bool {
	return aliasStep(m, open, from, to, func(b ResBreak) { r.brkKey("", b) })
}

// aliasStep reports whether meet m lets a follow take the step from node from to node to: proven; open takes it and
// breaks at from with open, the Open set's reason; unknown breaks at from (a read whose candidate writes these are, or
// the memory a write's cell stands at, whose candidate reads) with to as a candidate. brk takes the break: a step made
// once and kept keeps its break with it, stated by every fact taking it.
func aliasStep(m cellbind.Meet, open model.Reason, from, to uint32, brk func(ResBreak)) bool {
	switch m {
	case cellbind.MeetProven:
		return true
	case cellbind.MeetOpen:
		brk(ResBreak{At: from, Kind: OpenCellBreakKind, Reason: open,
			Detail:     "an object set of this step is Open: it may name objects no stored row lists; the stored step is followed",
			Candidates: []ResEdge{{From: from, To: to, Via: "an Open set may name it", Candidate: true}}, Far: from})
		return true
	case cellbind.MeetUnknown:
		brk(ResBreak{At: from, Kind: AliasBreakKind, Reason: model.ReasonNoPointsTo,
			Detail:     "the objects may be one only as two objects from outside the function: no stored fact proves it",
			Candidates: []ResEdge{{From: from, To: to, Via: "may be the same object", Candidate: true}}, Far: from})
	case cellbind.MeetNone:
	}
	return false
}
