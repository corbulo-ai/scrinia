package memgraph

import (
	"fmt"
	"math"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// The held attributes of the stored per-unit aggregates (aggregate),
// each a column of the unit's aggregate portion the load already holds (gr.aggs), read as stored — no count is
// folded or computed here:
//   - on a unit node, its fixed counts (AggregateCounts): exported (production functions callable from outside the
//     repository), testFiles, testFilesWithoutCase (test files declaring no callable the runner calls), testCases;
//   - on a repository callable the test runner calls by its declaration, and on every callable of a test file, its
//     test shape row (TestShapes): asserts, doubles and sleeps, the labelled ops of its body and of the closures
//     declared inside it (a test's subtests and registered callbacks); a unit whose rows were written before they
//     counted closures (TestShapeBodiesInvalid) answers them as not recorded (NotBuilt).
//
// A unit whose aggregate portion is absent knows none of them: a predicate on one is undecided there (an absent
// break), never a zero. FunctionMetrics' params and fanOut and the derived head's cyclomatic and nesting are
// held_n7.go's.
//
// And the attributes of a group node (KindGroup, group.go), which no node of the held graph carries: a predicate on
// one is tested only by a find of kind group run on a group answer (groupHolds).
func init() {
	unitCount := func(col func(*model.AggregateCounts) uint64) func(gr *Graph, n uint32) (uint32, bool) {
		return func(gr *Graph, n uint32) (uint32, bool) {
			if gr.Kinds[n] != KindUnit {
				return 0, false
			}
			p := gr.aggs[n-gr.unitBase]
			if p == nil {
				return 0, false
			}
			return uint32(col(&p.Counts)), true // checkAggregateCounts proved every count fits at load
		}
	}
	unit := func(gr *Graph, n uint32) bool { return gr.Kinds[n] == KindUnit }
	shape := func(col func(*model.TestShapes) []uint32) func(gr *Graph, n uint32) (uint32, bool) {
		return func(gr *Graph, n uint32) (uint32, bool) {
			p, row, ok := gr.testShapeRow(n)
			if !ok || p.Tests.Bodies == model.TestShapeBodiesInvalid {
				return 0, false
			}
			return col(&p.Tests)[row], true
		}
	}
	isTest := func(gr *Graph, n uint32) bool { _, _, ok := gr.testShapeRow(n); return ok }
	shapeUnknown := func(gr *Graph, n uint32) model.Reason {
		if r := aggregateUnknown(gr, n); r != model.ReasonInvalid {
			return r
		}
		if p, _, ok := gr.aggRow(n); ok && p.Tests.Bodies == model.TestShapeBodiesInvalid {
			return model.ReasonNotBuilt // written before the rows counted a test's closures: not recorded
		}
		return model.ReasonInvalid
	}
	none := func(*Graph, uint32) (uint32, bool) { return 0, false }
	noKeys := func(*Graph, uint32, func(string)) {}
	registerAttrs(
		&heldAttr{Name: "exported", Carriers: kinds(KindUnit), Has: unit, Unknown: unitAggregateUnknown,
			Num: unitCount(func(c *model.AggregateCounts) uint64 { return c.Exported })},
		&heldAttr{Name: "testFiles", Carriers: kinds(KindUnit), Has: unit, Unknown: unitAggregateUnknown,
			Num: unitCount(func(c *model.AggregateCounts) uint64 { return c.TestFiles })},
		&heldAttr{Name: "testFilesWithoutCase", Carriers: kinds(KindUnit), Has: unit, Unknown: unitAggregateUnknown,
			Num: unitCount(func(c *model.AggregateCounts) uint64 { return c.TestFilesWithoutCase })},
		&heldAttr{Name: "testCases", Carriers: kinds(KindUnit), Has: unit, Unknown: unitAggregateUnknown,
			Num: unitCount(func(c *model.AggregateCounts) uint64 { return c.TestCases })},
		&heldAttr{Name: "asserts", Carriers: kinds(KindCallable), Has: isTest, Unknown: shapeUnknown,
			Num: shape(func(t *model.TestShapes) []uint32 { return t.Asserts })},
		&heldAttr{Name: "doubles", Carriers: kinds(KindCallable), Has: isTest, Unknown: shapeUnknown,
			Num: shape(func(t *model.TestShapes) []uint32 { return t.Doubles })},
		&heldAttr{Name: "sleeps", Carriers: kinds(KindCallable), Has: isTest, Unknown: shapeUnknown,
			Num: shape(func(t *model.TestShapes) []uint32 { return t.Sleeps })},

		&heldAttr{Name: query.GroupAttrCount, Carriers: kinds(KindGroup, KindClass), Num: (*Graph).classCount},
		&heldAttr{Name: query.GroupAttrRank, Carriers: kinds(KindGroup), Num: none},
		&heldAttr{Name: query.GroupAttrCountDistinct, Carriers: kinds(KindGroup), Num: none},
		&heldAttr{Name: query.GroupAttrKey, Carriers: kinds(KindGroup, KindClass), Has: func(gr *Graph, n uint32) bool { _, ok := gr.layerClass(n); return ok },
			Keys: (*Graph).classKey},
		&heldAttr{Name: query.GroupAttrBy, Carriers: kinds(KindGroup), Keys: noKeys},
		&heldAttr{Name: query.GroupAttrCountExact, Carriers: kinds(KindGroup), Vocab: yesNo, Valid: yesNoValid,
			Each: func(*Graph, uint32, func(uint32)) {}},
		// a trajectory's group (paths.go)
		&heldAttr{Name: query.TrajAttrEnd, Carriers: kinds(KindGroup), Keys: noKeys},
		&heldAttr{Name: query.TrajAttrEndNode, Carriers: kinds(KindGroup), Keys: noKeys},
		&heldAttr{Name: query.TrajAttrStartNode, Carriers: kinds(KindGroup), Keys: noKeys},
		&heldAttr{Name: query.TrajAttrCrossesBreak, Carriers: kinds(KindGroup), Vocab: yesNo, Valid: yesNoValid,
			Each: func(*Graph, uint32, func(uint32)) {}},
	)
}

// unitAggregateUnknown is why unit node n's aggregate counts are not known: its aggregate portion is absent.
func unitAggregateUnknown(gr *Graph, n uint32) model.Reason {
	if gr.Kinds[n] != KindUnit || gr.aggs[n-gr.unitBase] != nil {
		return model.ReasonInvalid
	}
	return absentOr(at(gr.g.Manifest.Units.AggregateAbsent, int(n-gr.unitBase)))
}

// testShapeRow is repository callable n's unit aggregate portion and its TestShapes row: the runner calls it.
func (gr *Graph) testShapeRow(n uint32) (*model.AggregatePortion, int, bool) {
	p, i, ok := gr.aggRow(n)
	if !ok {
		return nil, 0, false
	}
	row, found := slices.BinarySearch(p.Tests.Callable, i) // TestShapes rows are in unit-wide callable order
	return p, row, found
}

// checkAggregateCounts fails the load on a unit count a numeric attribute cannot state whole (lane rule 1: never a
// value cut to fit).
func checkAggregateCounts(u int, p *model.AggregatePortion) error {
	c := &p.Counts
	for _, v := range []struct {
		name string
		n    uint64
	}{{"exported", c.Exported}, {"testFiles", c.TestFiles}, {"testFilesWithoutCase", c.TestFilesWithoutCase}, {"testCases", c.TestCases}} {
		if v.n > math.MaxUint32 {
			return fmt.Errorf("memgraph: unit %d's %s count %d exceeds a numeric attribute", u, v.name, v.n)
		}
	}
	if !slices.IsSorted(p.Tests.Callable) {
		return fmt.Errorf("memgraph: unit %d's test shape rows are not in callable order", u)
	}
	return nil
}
