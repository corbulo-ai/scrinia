package readcmd

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/indexer"
)

// events writes the held generation's load and every query's heartbeat and answer; the answers go to stdout.
type events struct {
	say func(text string)
	// quiet leaves out the queries answered without an error: the map asks several per place, of hundreds of thousands,
	// and has an event of its own per document.
	quiet bool
}

var _ held.Sink = events{}

func (s events) printf(format string, of ...any) { s.say(fmt.Sprintf(format, of...)) }

// Emit writes one read event.
func (s events) Emit(e held.Event) {
	if s.quiet && (e.Kind == indexer.EventQueryPlaced || e.Kind == indexer.EventQueryAnswered && e.Query.Err == "") {
		return
	}
	switch e.Kind {
	case indexer.EventGraphLoaded:
		l := e.Load
		s.printf("event load %s/%s: %v wall, %d B charged of %d, spilled %v (%d B), over-claim %v\n", l.Project,
			l.Manifest, l.Wall, l.Charged, l.Budget, l.Spilled, l.SpillBytes, l.OverClaim)
		for _, ph := range l.Phases {
			s.printf("event load phase %-13s %v\n", ph.Name, ph.Wall)
		}
		for _, r := range l.Rows {
			s.printf("event load rows %-13s %v\n", r.Name, r.Busy)
		}
		for _, c := range l.Nodes {
			s.printf("event load nodes %-13s %10d\n", c.Name, c.N)
		}
		s.printf("event load callables with facts %d, of which facts absent %d; link shards %d\n", l.Callables,
			l.Absent, l.LinkTables)
		for _, c := range l.Edges {
			s.printf("event load edges %-13s %10d  %12d B both directions\n", c.Name, c.N, c.Bytes)
		}
		s.printf("event load held form: adjacency %d B, node columns %d B\n", l.AdjacencyBytes, l.NodeBytes)
	case indexer.EventQueryProgress:
		q := e.Query
		s.printf("event progress %s: %d expanded, %d scanned, %v\n", q.Name, q.Expanded, q.Scanned, q.Elapsed)
	case indexer.EventQueryAnswered:
		q := e.Query
		breaks := 0
		for _, n := range q.Breaks {
			breaks += n
		}
		s.printf("event query %s: %d nodes, %d edges, %d expanded, %d breaks by kind %v, %d frontier, %v %s\n",
			q.Name, q.Nodes, q.Edges, q.Expanded, breaks, q.Breaks, q.Frontier, q.Duration, q.Err)
	case indexer.EventQueryPlaced:
		s.printf("event placed %s: %d nodes, %v\n", e.Query.Name, e.Query.Nodes, e.Query.Duration)
	default:
		s.printf("event %s (not a read event)\n", e.Kind)
	}
}
