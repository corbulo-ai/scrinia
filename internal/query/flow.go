package query

import "fmt"

// Flow is what an origins or reach question is asked for, in the terms of dataflow analysis (IFDS, CodeQL): its
// starts are the sources the flow starts at; Sinks are where it must arrive; a barrier (a node the flow does not
// enter, a start excepted: CodeQL's barrier-in) is stated in the written query's file ("barrier"). Every origins or
// reach question names its sinks or barrier, or states All: the whole answer, with the reason the asker reads all of
// it. A question asked with none is refused (FlowRequired).
//
// A question with Sinks is an exists question: each sink is decided by the first way the flow arrives at it, and the
// run stops once every sink is arrived at; its results are the sinks it arrived at (end "sink"), and a sink it did not
// arrive at may still be past a break or the frontier. A sink is arrived at when the flow enters it (a barrier is not
// entered) or it is a start. The verdict is the whole answer's: arrivals only accumulate, and the run stops only when
// none is left to decide. A sub-query's tabulation never stops, so what it holds never depends on the question asking.
type Flow struct {
	// Sinks are the handles of the nodes the flow must arrive at.
	Sinks []string
	// Exists states the quantifier of Sinks: a sink is decided by the first way that arrives at it. It is required
	// with Sinks; forall (every way checked) is stated in a written query's file, over end names (stopUnlessEnds).
	Exists bool
	// All states that the whole answer is read, and why (one line). It excludes Sinks.
	All string
}

// Stated reports whether f states anything: sinks or the whole answer.
func (f Flow) Stated() bool { return len(f.Sinks) > 0 || f.All != "" }

// FlowRequired is the refusal of an origins or reach question asked with no sinks, barrier or All: what to state
// instead, so the asker learns the choice where the question is asked.
func FlowRequired(name string, starts int) error {
	return Refuse(InvalidArguments, fmt.Errorf("%s asked of %d starts is an origins or reach question: state what the flow is asked for "+
		"(query.Flow), the narrowest that decides it. "+
		"Sinks: Flow{Sinks: handles, Exists: true} when you read whether the flow arrives at these nodes; it stops once every sink is arrived at. "+
		"Barrier: ask a written query whose file names where the flow stops (\"barrier\", e.g. library-cut-origins: not past a library call's result). "+
		"Sinks by end name: allocation-origins, literal-origins, library-origins (forall), open-origins, result-used (exists). "+
		"All: Flow{All: why} when your decision reads the whole answer; say why in one line", name, starts))
}
