package memgraph

import (
	"testing"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestRelationTab_everyFactStatesItsSubQueryDefects: in a relation's tabulation each fact asking a sub-query answer
// that reaches an index-defect break states that break, so every start reaching any of those facts has it in its rows,
// as its demand run does. Stated once per run (a demand run's rule), the first fact asking took it and a start
// reaching the answer through another fact went without: on a large project's sync run, event rows stated another first
// reason and fewer made roots than each value asked alone.
func TestRelationTab_everyFactStatesItsSubQueryDefects(t *testing.T) {
	t.Parallel()
	sub, err := newSubLog(&Desc{Name: "callee-query"}, tabSub)
	if err != nil {
		t.Fatal(err)
	}
	i := sub.defect(ResBreak{At: 7, Kind: "no_stored_hop", Reason: model.ReasonInternalFailure})
	s := &subRun{r: &run{log: sub}}
	a := &SubAnswer{defectFrom: []*subAns{{defects: []uint32{i}}}}
	q := &SubQuery{Desc: &Desc{Name: "callee-query"}}
	lg, err := newSubLog(&Desc{Name: "chan-origins"}, tabRelation)
	if err != nil {
		t.Fatal(err)
	}
	lg.rel = newRelLog()
	lg.facts = make([]subFact, 3)
	r := &run{log: lg}
	for f := range lg.facts {
		lg.src = uint32(f) // each fact, as expand asks the answer from it
		r.takeDefects(q, s, a)
	}
	for f := range lg.facts {
		its := lg.rel.at[uint32(f)]
		if len(its) != 1 || !lg.rel.items[its[0]].brk || lg.rel.items[its[0]].node != 7 || lg.rel.items[its[0]].reason != model.ReasonInternalFailure {
			t.Fatalf("fact %d states %v, not the sub-query's defect at node 7", f, its)
		}
	}
}
