package memgraph

import "github.com/corbulo-ai/scrinia/internal/model"

// The held attributes tested and entryReached, on a repository callable with a body the reach run decided: whether a
// test (any entry) reaches it, three-valued: yes when one does, no when none does and its reach is closed
// (untestedConfident, reachedClosed: held_n7.go), and otherwise not decided — a predicate on either value, and its
// negation, is undecided there with the open caller set that leaves it open, so an answer of the callables no test
// reaches is complete only where caller sets are.
//
// Where the generation holds no reach record (its reach run failed, or a record is missing), none of the three is
// known for any callable with facts: a predicate on it is undecided there with the record's absence, never "no
// callable is tested, complete".
func init() {
	registerAttrs(
		&heldAttr{Name: "tested", Carriers: kinds(KindCallable), Vocab: yesNo, Valid: yesNoValid, Has: ran, OpenHides: true,
			Unknown: reachUnknown,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				switch {
				case !ran(gr, n):
				case gr.testReached(n):
					visit(1)
				case gr.testClosed(n):
					visit(2)
				}
			},
			Open: func(gr *Graph, n uint32, _ []uint32) *undecided {
				if !ran(gr, n) || gr.testReached(n) || gr.testClosed(n) {
					return nil
				}
				return gr.reachOpen(n, "tested")
			}},
		&heldAttr{Name: "entryReached", Carriers: kinds(KindCallable), Vocab: yesNo, Valid: yesNoValid, Has: ran, OpenHides: true,
			Unknown: reachUnknown,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				switch {
				case !ran(gr, n):
				case gr.reach.Reached[n] != 0:
					visit(1)
				case gr.reachClosed(n):
					visit(2)
				}
			},
			Open: func(gr *Graph, n uint32, _ []uint32) *undecided {
				if !ran(gr, n) || gr.reach.Reached[n] != 0 || gr.reachClosed(n) {
					return nil
				}
				return gr.reachOpen(n, "entryReached")
			}},
		// testOnly (test-only use): yes when tests reach it and no other entry does (a main, an
		// initialiser, code outside the repository) with its reach closed; no when another entry reaches it, or none
		// does and that is decided (unreached code is used by nothing, not by tests only); otherwise not decided.
		&heldAttr{Name: "testOnly", Carriers: kinds(KindCallable), Vocab: yesNo, Valid: yesNoValid, Has: ran, OpenHides: true,
			Unknown: reachUnknown,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				switch {
				case !ran(gr, n):
				case gr.reach.Reached[n]&^model.CallableTest != 0 || gr.reachClosed(n):
					visit(2)
				case gr.testOnlyClosed(n):
					visit(1)
				}
			},
			Open: func(gr *Graph, n uint32, _ []uint32) *undecided {
				if !ran(gr, n) || gr.reach.Reached[n]&^model.CallableTest != 0 || gr.reachClosed(n) || gr.testOnlyClosed(n) {
					return nil
				}
				return gr.reachOpen(n, "testOnly")
			}},
	)
}

// testOnlyClosed reports whether callable c is reached by tests and by no other entry, decided: its caller set is
// complete and no code the index does not see may reach it (openReach).
func (gr *Graph) testOnlyClosed(c uint32) bool {
	r := gr.reach.Reached[c]
	return r&model.CallableTest != 0 && r&^model.CallableTest == 0 && gr.reach.Complete[c] != 0 &&
		(int(c) >= len(gr.openReach) || !gr.openReach[c])
}

// testClosed reports whether no test reaches callable c and that is decided: its caller set is complete and no
// test may reach it through code the index does not see (openTest).
func (gr *Graph) testClosed(c uint32) bool {
	return !gr.testReached(c) && gr.reach.Complete[c] != 0 && (int(c) >= len(gr.openTest) || !gr.openTest[c])
}

// reachUnknown is why a reach attribute of callable n is not known: the generation holds no reach record (escapes
// states the same).
func reachUnknown(gr *Graph, n uint32) model.Reason {
	if gr.Kinds[n] == KindCallable && gr.Fn(n) && gr.reach == nil {
		return recordAbsent(gr.reachAbsent)
	}
	return model.ReasonInvalid
}

// reachFailed is why a reach attribute of callable n is not known where the generation's reach run failed alone at
// publication (its record Absent): the run's reason; ReasonInvalid otherwise (a load that holds the record,
// or one that has not joined it yet).
func reachFailed(gr *Graph, n uint32) model.Reason {
	if gr.Kinds[n] == KindCallable && gr.Fn(n) && gr.reach == nil && gr.reachAbsent != model.ReasonInvalid {
		return gr.reachAbsent
	}
	return model.ReasonInvalid
}

// reachLost is why the generation's reach record is not held where its reach run failed alone at publication (its
// record Absent): the run's reason; ReasonInvalid where the load holds the record, or has not joined it yet.
// Every decision that reads the record is then a break or an undecided row with this reason, never a default.
func (gr *Graph) reachLost() model.Reason {
	if gr.reach == nil {
		return gr.reachAbsent
	}
	return model.ReasonInvalid
}

// reachOpen is why callable c's reach (attribute name) is not decided: its own caller set is open (the reach run's
// reason), or a caller of it, transitively, may be reached through code the index does not see.
func (gr *Graph) reachOpen(c uint32, name string) *undecided {
	if gr.reach.Complete[c] == 0 {
		return &undecided{kind: "open_caller_set", reason: gr.callerReason(c), detail: name + " is not decided: its caller set is not closed"}
	}
	if gr.reach.Indirect[c] != 0 {
		return &undecided{kind: "open_caller_set", reason: model.ReasonUsedAsValue,
			detail: name + " is not decided: it is called through a function value, whose callers are not followed"}
	}
	return &undecided{kind: "open_caller_set", reason: model.ReasonOutsideCode,
		detail: name + " is not decided: a caller of it, transitively, has a caller set that is not closed"}
}
