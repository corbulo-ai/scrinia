package gql

import (
	"context"
	"maps"
	"slices"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// numberTest is a comparison of a value with a constant that is known to be is wherever the value is read.
type numberTest struct {
	op  string // the comparison's operator, the value on its left (attribute predOp)
	lit float64
	is  bool
	row *query.Node // the comparison itself
}

// allows reports whether the value may be v where the test is what it is.
func (t numberTest) allows(v float64) bool {
	switch t.op {
	case "Eq":
		return (v == t.lit) == t.is
	case "Ne":
		return (v != t.lit) == t.is
	case "Lt":
		return (v < t.lit) == t.is
	case "Le":
		return (v <= t.lit) == t.is
	case "Gt":
		return (v > t.lit) == t.is
	case "Ge":
		return (v >= t.lit) == t.is
	}
	return true
}

// ruledOut are the reads of tests, by id, that v cannot come through.
func ruledOut(tests map[string][]numberTest, v float64) map[string]bool {
	out := map[string]bool{}
	for id, ts := range tests {
		if slices.ContainsFunc(ts, func(t numberTest) bool { return !t.allows(v) }) {
			out[id] = true
		}
	}
	return out
}

// excludedConstant is a constant among the origins of a number that a test excludes on every way it takes.
type excludedConstant struct {
	node *query.Node
	v    float64
}

// excludedRows are the constants gone (ExcludedConstant), each with the tests it does not meet at the reads it comes to: reads by id, of
// answer s, whose values the library calls only hand on are stored.
func (e *Engine) excludedRows(s *section, stored map[string]bool, tests map[string][]numberTest, gone []excludedConstant) []*obj {
	rows := []*obj{}
	comes := map[string]map[string]bool{} // per read, the nodes that reach it as they are
	for _, c := range gone {
		o, by, seen := newObj("ExcludedConstant"), []*obj{}, map[string]bool{}
		for _, id := range slices.Sorted(maps.Keys(ruledOut(tests, c.v))) {
			if comes[id] == nil {
				comes[id], _ = unchanged(s, stored, nil, s.byID[id].Handle)
			}
			if !comes[id][c.node.ID] {
				continue
			}
			for _, t := range tests[id] {
				if key := t.row.ID + strconv.FormatBool(t.is); !t.allows(c.v) && !seen[key] {
					seen[key] = true
					row := e.predicateRow(t.row, nil)
					row.vals["when"] = t.is
					by = append(by, row)
				}
			}
		}
		o.vals["constant"], o.vals["tests"] = e.opRow(c.node, s), by
		rows = append(rows, o)
	}
	return rows
}

// testedReads are, per value of origins answer s that the number reaches as it is (same, by id), the tests of that same value
// that hold wherever it is read: the comparisons with a constant which the sides of the branches that dominate its block
// imply (families guard-of and pred-implied), of a value of one identity with it (valueIdentities: a field written between
// the test and the read is of another). A fixed number of questions; none where s has no constant that a test could rule out.
func (e *Engine) testedReads(ctx context.Context, s *section, same map[string]bool) (map[string][]numberTest, error) {
	if !slices.ContainsFunc(s.results(), func(n *query.Node) bool { _, ok := constantOf(n); return ok && same[n.ID] }) {
		return nil, nil
	}
	reads := map[string]string{} // handle → id
	for i := range s.Nodes {
		if n := &s.Nodes[i]; same[n.ID] && n.Kind == query.NodeValue && attr(n, "op") != "Literal" {
			reads[n.Handle] = n.ID
		}
	}
	in, err := e.hopsOfAny(ctx, slices.Sorted(maps.Keys(reads)), "in-block")
	if err != nil {
		return nil, err
	}
	sides, err := e.hopsOfAny(ctx, reachedBy(in), "guard-of")
	if err != nil {
		return nil, err
	}
	rows, err := e.hopsOfAny(ctx, reachedBy(sides), "pred-implied")
	if err != nil {
		return nil, err
	}
	subjects, err := e.hopsOfAny(ctx, reachedBy(rows), "pred-operand")
	if err != nil {
		return nil, err
	}
	tested := reachedBy(subjects)
	if len(tested) == 0 {
		return nil, nil
	}
	ids, err := e.valueIdentities(ctx, append(tested, slices.Sorted(maps.Keys(reads))...))
	if err != nil {
		return nil, err
	}
	out := map[string][]numberTest{}
	for h, id := range reads {
		for _, block := range in[h] {
			for _, side := range sides[block.node.Handle] {
				var taken uint32 // the branch's side: 1 true, 0 false
				switch side.kind {
				case "CTrue":
					taken = 1
				case "CFalse":
				default:
					continue // a switch's case: its test is no predicate row
				}
				for _, row := range rows[side.node.Handle] {
					lit, err := strconv.ParseFloat(attr(row.node, "lit"), 64)
					if err != nil || row.slot/2 != taken {
						continue
					}
					for _, subject := range subjects[row.node.Handle] {
						if subject.slot == 0 && ids[subject.node.Handle] == ids[h] {
							out[id] = append(out[id], numberTest{op: attr(row.node, "predOp"), lit: lit, is: row.slot%2 == 1, row: row.node})
						}
					}
				}
			}
		}
	}
	return out, nil
}

// reachedBy are the nodes the hops of by lead to, once each.
func reachedBy(by map[string][]hopEdge) []string {
	seen := map[string]bool{}
	for _, xs := range by {
		for _, x := range xs {
			seen[x.node.Handle] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}
