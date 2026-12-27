package memgraph

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/link"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// The advisories: the generation's advisory record (model.AdvisoryRecord), read once at load, held as
// attributes of the repository callables whose calls reach them through their library summaries (Reach rows), of
// the library unit of an advisory placed and reached by no call, and of the generation node for an advisory the
// generation holds no place for or one a call only possibly reaches:
//   - advisory: every id of each advisory there (a key attribute: a question narrows to one advisory by its id);
//   - advisories: how many advisories are there (a question's start is every node with one: {"ge": 1});
//   - advisoryFact: each advisory there as query.AdvisoryFact's JSON (its ids, aliases, module, version, severity,
//     fixed versions, the package and symbol it names; on a callable how its call reaches it, on the generation node
//     why it has no place), one per route (Via) a call reaches or may reach it by;
//   - advisoryOpen: on the generation node when it holds an advisory only possibly reached (named by a summary, or a
//     package or module named whole), OutsideCode: library code may reach it (the advisory question's break reads it);
//   - advisoryAbsent: on the generation node, why each advisory without a place has none.
// An advisory placed but reached by no call is held on its library unit's node, which no call leads to.
// Nothing is computed here: the record names the nodes (unit rows, declaration keys) and states each fact.

// advisoryHeld are the advisories by node.
type advisoryHeld struct {
	ids     map[uint32][]string
	facts   map[uint32][]string // one per advisory and route (Via) there
	count   map[uint32]int      // the advisories there
	genOpen bool                // an advisory only possibly reached sits on the generation node (advisoryOpen)
	absent  []model.Reason      // the reasons of the advisories with no place (the generation node's), sorted, distinct
}

func init() {
	registerAttrs(
		&heldAttr{Name: "advisory", Carriers: kinds(KindCallable, KindUnit, KindGeneration), Keys: func(gr *Graph, n uint32, visit func(string)) {
			for _, id := range gr.advisories.ids[n] {
				visit(id)
			}
		}},
		&heldAttr{Name: "advisories", Carriers: kinds(KindCallable, KindUnit, KindGeneration), Num: func(gr *Graph, n uint32) (uint32, bool) {
			c := gr.advisories.count[n]
			return uint32(c), c > 0
		}},
		&heldAttr{Name: "advisoryFact", Carriers: kinds(KindCallable, KindUnit, KindGeneration), Keys: func(gr *Graph, n uint32, visit func(string)) {
			for _, f := range gr.advisories.facts[n] {
				visit(f)
			}
		}},
		&heldAttr{Name: "advisoryOpen", Carriers: kinds(KindGeneration), Reasons: true,
			Vocab: enumVocab(model.ReasonValues()), Valid: func(v uint32) bool { return model.Reason(v).Valid() },
			Has: func(gr *Graph, n uint32) bool { return n == gr.genNode && gr.advisories.genOpen },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if n == gr.genNode && gr.advisories.genOpen {
					visit(uint32(model.ReasonOutsideCode))
				}
			}},
		&heldAttr{Name: "advisoryAbsent", Carriers: kinds(KindGeneration), Reasons: true,
			Vocab: enumVocab(model.ReasonValues()), Valid: func(v uint32) bool { return model.Reason(v).Valid() },
			Has: func(gr *Graph, n uint32) bool { return n == gr.genNode && len(gr.advisories.absent) > 0 },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if n != gr.genNode {
					return
				}
				for _, r := range gr.advisories.absent {
					visit(uint32(r))
				}
			}},
	)
}

// loadAdvisories reads the generation's advisory record into gr.advisories: none stored (a run given no OSV report)
// holds none; an Absent record fails the load (every advisory's place is unknown, and no answer may read it as none).
func (gr *Graph) loadAdvisories(ctx context.Context) error {
	gr.advisories = advisoryHeld{ids: map[uint32][]string{}, facts: map[uint32][]string{}, count: map[uint32]int{}}
	code, err := link.AdvisoryCode()
	if err != nil {
		return err
	}
	r, ok, err := gr.g.Advisories(ctx, code)
	if err != nil || !ok {
		return err
	}
	if r.Head.Absent != model.ReasonInvalid {
		return fmt.Errorf("memgraph: the generation's advisories are absent (%s)", r.Head.Absent)
	}
	s := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return r.Strings.At(x)
	}
	facts := make([]query.AdvisoryFact, r.Head.Advisories)
	for a := range facts {
		facts[a] = query.AdvisoryFact{Ecosystem: s(r.Ecosystem[a]), Module: s(r.Module[a]), Version: s(r.Version[a]),
			Severity: s(r.Severity[a]), DatabaseSeverity: s(r.DatabaseSeverity[a]), IDs: []string{}, Aliases: []string{}, Fixed: []string{}}
	}
	for i, a := range r.Names.Advisory {
		f := &facts[a]
		switch r.Names.Kind[i] {
		case model.AdvisoryNameID:
			f.IDs = append(f.IDs, s(r.Names.Name[i]))
		case model.AdvisoryNameAlias:
			f.Aliases = append(f.Aliases, s(r.Names.Name[i]))
		case model.AdvisoryNameFixed:
			f.Fixed = append(f.Fixed, s(r.Names.Name[i]))
		default:
			return fmt.Errorf("memgraph: advisory name row %d is of kind %s", i, r.Names.Kind[i])
		}
	}
	absent := map[model.Reason]bool{}
	hold := func(n uint32, f query.AdvisoryFact) error {
		b, err := json.Marshal(f)
		if err != nil {
			return fmt.Errorf("memgraph: advisory %s: %w", f.IDs[0], err)
		}
		gr.advisories.facts[n] = append(gr.advisories.facts[n], string(b))
		if !slices.Contains(gr.advisories.ids[n], f.IDs[0]) { // another route of an advisory already here: one advisory
			gr.advisories.ids[n] = append(gr.advisories.ids[n], f.IDs...)
			gr.advisories.count[n]++
		}
		return nil
	}
	reached := map[uint32]bool{}
	for _, a := range r.Reach.Advisory {
		reached[a] = true
	}
	t := &r.Targets
	onUnit := map[[2]uint32]bool{}
	for i, a := range t.Advisory {
		if t.Unit[i] != model.NoIndex {
			// placed: held where calls reach it (Reach); placed and reached by no call, on its library unit (no
			// path from an entry leads there: not reached)
			if reached[a] || onUnit[[2]uint32{t.Unit[i], a}] {
				continue
			}
			if int(t.Unit[i]) >= gr.g.UnitCount() {
				return fmt.Errorf("memgraph: advisory %s names unit %d of %d", facts[a].IDs[0], t.Unit[i], gr.g.UnitCount())
			}
			onUnit[[2]uint32{t.Unit[i], a}] = true
			f := facts[a]
			f.Package, f.Symbol = s(t.Package[i]), s(t.Symbol[i])
			if err := hold(gr.unitBase+t.Unit[i], f); err != nil {
				return err
			}
			continue
		}
		f := facts[a]
		f.Package, f.Symbol, f.Absent = s(t.Package[i]), s(t.Symbol[i]), t.Reason[i].String()
		absent[t.Reason[i]] = true
		if err := hold(gr.genNode, f); err != nil {
			return err
		}
	}
	// an advisory a call reaches sits on every repository callable whose call reaches it; a row only possibly reaching
	// it (named by a summary, a package or module named whole) sits on the generation node, open: no answer may hold it
	// reached that way, and a reached row elsewhere does not drop it. Each route (Via) is a fact of its own.
	x := &r.Reach
	type at struct {
		node, advisory uint32
		via            string
	}
	// what an advisory met at a call names is its stored target row's package and symbol: the one via is, or the
	// advisory's one target
	type named struct{ pkg, sym string }
	targets := map[uint32][]named{}
	for i, a := range t.Advisory {
		targets[a] = append(targets[a], named{s(t.Package[i]), s(t.Symbol[i])})
	}
	held := map[at]bool{}
	for i, a := range x.Advisory {
		f := facts[a]
		f.Via = s(x.Via[i])
		for _, n := range targets[a] {
			if len(targets[a]) == 1 || f.Via == n.pkg || (n.sym != "" && f.Via == n.pkg+"."+n.sym) {
				f.Package, f.Symbol = n.pkg, n.sym
				break
			}
		}
		k := at{gr.genNode, a, f.Via}
		if x.Reached[i] == 1 {
			found := false
			for _, c := range gr.byKey[x.Callable[i]] {
				if gr.cl.Nodes.Unit[c] == x.Unit[i] {
					k.node, found = c, true
				}
			}
			if !found {
				return fmt.Errorf("memgraph: advisory %s is reached from callable %x of unit %d, which the generation does not hold", f.IDs[0], x.Callable[i][:4], x.Unit[i])
			}
			f.Reach = "reached"
		} else {
			f.Reach, gr.advisories.genOpen = "open", true
		}
		if held[k] {
			continue
		}
		held[k] = true
		if err := hold(k.node, f); err != nil {
			return err
		}
	}
	for _, rs := range model.ReasonValues() {
		if absent[rs] {
			gr.advisories.absent = append(gr.advisories.absent, rs)
		}
	}
	return nil
}
