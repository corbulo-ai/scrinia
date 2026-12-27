package memgraph

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// CheckSchema checks the held graph against the declarations: every edge's family pair, Kind, Aux, Slot, Flag and
// Compl columns, every node flag's carrier kind, and every attribute field's carrier kinds (a predicate on the
// field holds on no node of another kind). A load join making an edge outside its declaration fails here, naming
// the family and the edge.
func (gr *Graph) CheckSchema() error {
	var errs []error
	seen := map[string]bool{}
	fail := func(key, format string, args ...any) {
		if !seen[key] {
			seen[key] = true
			errs = append(errs, fmt.Errorf("memgraph schema: "+format, args...))
		}
	}
	a := &gr.Fwd
	for n := 0; n+1 < len(a.Off); n++ {
		for k := a.Off[n]; k < a.Off[n+1]; k++ {
			f := a.Fam[k]
			decl, ok := familyDecls[f]
			fam := FamilyName(f)
			if !ok {
				fail("decl "+fam, "family %s has no declaration", fam)
				continue
			}
			if k == a.Off[n] || a.Fam[k-1] != f {
				gr.checkFanout(uint32(n), k, decl, fail)
			}
			p := pair{gr.Kinds[n], gr.Kinds[a.To[k]]}
			found := false
			for _, q := range decl.Pairs {
				found = found || q == p
			}
			if !found {
				fail(fmt.Sprint("pair", fam, p), "family %s edge %d → %d: %s → %s is no declared pair", fam, n, a.To[k], p[0], p[1])
			}
			if decl.UnitLocal && !gr.sameBody(uint32(n), a.To[k]) {
				fail("unitlocal "+fam, "family %s edge %d → %d: %s → %s leaves one callable's body, declared UnitLocal", fam, n, a.To[k], p[0], p[1])
			}
			if !decl.holdsKind(a.Kind[k]) {
				fail(fmt.Sprint("kind", fam, a.Kind[k]), "family %s edge %d → %d: Kind %s is outside its domain", fam, n, a.To[k], a.Kind[k])
			}
			if decl.AuxEnd {
				if e := model.LibraryEnd(a.Aux[k] >> 24); !e.Valid() {
					fail(fmt.Sprint("auxend", fam, e), "family %s edge %d → %d: Aux's library end %d is no LibraryEnd", fam, n, a.To[k], e)
				}
			} else if decl.AuxData == "" {
				var bits uint32
				for _, b := range decl.AuxBits {
					bits |= b
				}
				v := a.Aux[k] &^ bits
				ok := v == 0
				for _, x := range decl.AuxValues {
					ok = ok || x == v
				}
				if !ok {
					fail(fmt.Sprint("aux", fam, a.Aux[k]), "family %s edge %d → %d: Aux %#x is outside its domain", fam, n, a.To[k], a.Aux[k])
				}
			}
			if a.Slot[k] != 0 && !decl.Slot {
				fail("slot "+fam, "family %s edge %d → %d: Slot %d in a column declared empty", fam, n, a.To[k], a.Slot[k])
			}
			if a.Flag[k] != 0 && !decl.Flag {
				fail("flag "+fam, "family %s edge %d → %d: Flag %d in a column declared empty", fam, n, a.To[k], a.Flag[k])
			}
			if a.Compl[k] != model.CompletenessInvalid && !decl.Compl {
				fail("compl "+fam, "family %s edge %d → %d: Compl %s in a column declared empty", fam, n, a.To[k], a.Compl[k])
			}
		}
	}
	for n, fl := range gr.Flags {
		for b := Flag(1); b < flagLimit; b <<= 1 {
			if fl&b != 0 && flagKinds(b)&kinds(gr.Kinds[n]) == 0 {
				fail(fmt.Sprint("flagkind", b, gr.Kinds[n]), "node %d (%s) carries flag %s, declared on %s", n, gr.Kinds[n], flagName(b), flagKinds(b))
			}
		}
	}
	for probe, p := range attributeProbes() {
		field := strings.Fields(probe)[0]
		carriers := fieldCarriers(field)
		for n := range gr.Kinds {
			if carriers&kinds(gr.Kinds[n]) == 0 && gr.holdsNode(&p, uint32(n)) {
				fail("attr "+field+gr.Kinds[n].String(), "node %d (%s): a predicate on %s holds, declared on %s", n, gr.Kinds[n], field, carriers)
			}
		}
	}
	for _, name := range HeldAttributes() {
		h := heldAttrs[name]
		for n := range gr.Kinds {
			if h.Carriers&kinds(gr.Kinds[n]) != 0 {
				continue
			}
			some := false
			switch {
			case h.Num != nil:
				_, some = h.Num(gr, uint32(n))
			case h.Keys != nil:
				h.Keys(gr, uint32(n), func(string) { some = true })
			default:
				h.Each(gr, uint32(n), func(uint32) { some = true })
			}
			if some {
				fail("attr "+name+gr.Kinds[n].String(), "node %d (%s) holds a value of %s, declared on %s", n, gr.Kinds[n], name, h.Carriers)
			}
		}
	}
	return errors.Join(errs...)
}

// checkFanout checks node n's edges of one family, the first at row k, against the family's fan-out class: a held
// family declares one, and a Bounded family's node has at most its bound. The other classes bound a node's degree by
// facts the held arrays do not keep (its unit's rows, its site's closed set): their growth is checked on generated
// programs (e2e TestFamilyDegreeLinear) and on stored generations.
func (gr *Graph) checkFanout(n, k uint32, decl famDecl, fail func(key, format string, args ...any)) {
	a := &gr.Fwd
	f := a.Fam[k]
	fam := FamilyName(f)
	if !decl.Fanout.Declared() {
		fail("fanout "+fam, "family %s declares no fan-out class", fam)
		return
	}
	bound, ok := decl.Fanout.Bound()
	if !ok {
		return
	}
	deg := 0
	for j := k; j < a.Off[n+1] && a.Fam[j] == f; j++ {
		deg++
	}
	if deg > bound {
		fail("fanout bound "+fam, "family %s (%s): node %d (%s) has %d edges (the first such node)", fam, decl.Fanout, n, gr.Kinds[n], deg)
	}
}

// HeldAttributes are the names of every held attribute (heldAttrs' keys), sorted: what the load checks value by value
// (CheckSchema, checkHeldAttrs) and what the published-facts rule holds the GraphQL schema to
// (conformance.TestStoredFactsArePublishedOrExplained).
func HeldAttributes() []string {
	out := make([]string, 0, len(heldAttrs))
	for n := range heldAttrs {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// checkHeldAttrs fails on a stored value of a held enum attribute that the model's Valid rejects (lane rule 1: a
// value this reader does not know is an error naming it, never a value no query names or a default). In a generation
// read by other names than this reader's (store.Generation.OtherNames) the zero value is what a column the
// generation does not store, or a stored name this reader does not know, reads as: it names no value and is no
// error.
func (gr *Graph) checkHeldAttrs(ctx context.Context, lim *capacity.Limits) error {
	as := make([]*heldAttr, 0, len(heldAttrs))
	for _, name := range HeldAttributes() {
		as = append(as, heldAttrs[name])
	}
	return gr.checkAttrs(ctx, lim, as)
}

// checkAttrs tests every enum attribute of as on each node of a carrier kind; the error is the first attribute's (in
// as order) at its first bad node. The nodes are checked in ranges at the run's width, one range per slot: the check
// costs alike per node and every load runs it (checked in one pass, it took 60 s of CPU in Sentry's 3m21s load).
// Each range keeps every attribute's first bad node in it, and the ranges are committed in node order, so the first
// range naming an attribute names its first bad node, as one pass over the nodes does.
func (gr *Graph) checkAttrs(ctx context.Context, lim *capacity.Limits, as []*heldAttr) error {
	zero := gr.g != nil && gr.g.OtherNames()
	type checked struct {
		ix int
		h  *heldAttr
	}
	var byKind [kindCount][]checked
	for i, h := range as {
		if h.Keys != nil || h.Num != nil || h.Joined {
			continue
		}
		for k := range kindCount {
			if h.Carriers&kinds(k) != 0 {
				byKind[k] = append(byKind[k], checked{i, h})
			}
		}
	}
	bad := make([]error, len(as))
	err := inRanges(ctx, lim, "memgraph-check-attrs", len(gr.Kinds),
		func(_ context.Context, lo, hi int) ([]error, error) {
			found := make([]error, len(as))
			for n := lo; n < hi; n++ {
				k := gr.Kinds[n]
				for _, c := range byKind[k] {
					if found[c.ix] != nil {
						continue
					}
					h := c.h
					h.Each(gr, uint32(n), func(v uint32) {
						if found[c.ix] == nil && !h.Valid(v) && (v != 0 || !zero) {
							found[c.ix] = fmt.Errorf("memgraph: node %d (%s) holds %s value %d, which the model this reader is built with does not define", n, k, h.Name, v)
						}
					})
				}
			}
			return found, nil
		},
		func(found []error) error {
			for i, err := range found {
				if bad[i] == nil {
					bad[i] = err
				}
			}
			return nil
		})
	if err != nil {
		return err
	}
	for _, err := range bad {
		if err != nil {
			return err
		}
	}
	return nil
}

// attributeProbes are, per attribute field, predicates setting that field so that it holds on every node carrying
// the field (every value of its vocabulary; a Tri field once per value): on a node of another kind each must fail.
func attributeProbes() map[string]NodePred {
	all := func(f func(*NodePred)) NodePred {
		var p NodePred
		f(&p)
		return p
	}
	out := map[string]NodePred{
		"ops":           all(func(p *NodePred) { p.Ops = model.OpKindValues() }),
		"notOps":        all(func(p *NodePred) { p.NotOps = []model.OpKind{model.OpKind(len(model.OpKindValues()) + 1)} }), // no op is this kind
		"sources":       all(func(p *NodePred) { p.Sources = model.SourceKindValues() }),
		"origins":       all(func(p *NodePred) { p.Origins = append(model.OriginKindValues(), model.OriginNone) }),
		"iterSources":   all(func(p *NodePred) { p.IterSources = model.IterSourceValues() }),
		"mem":           all(func(p *NodePred) { p.Mem = model.MemNodeKindValues() }),
		"parts":         all(func(p *NodePred) { p.Parts = model.PartitionKindValues() }),
		"defOps":        all(func(p *NodePred) { p.DefOps = model.OpKindValues() }),
		"exits":         all(func(p *NodePred) { p.Exits = model.ExitKindValues() }),
		"wiringEntries": all(func(p *NodePred) { p.WiringEntries = model.EntryKindValues() }),
		"wiringKinds":   all(func(p *NodePred) { p.WiringKinds = model.WiringItemKindValues() }),
	}
	for _, t := range []Tri{Yes, No} {
		s := "yes"
		if t == No {
			s = "no"
		}
		out["origin "+s] = NodePred{Origin: t}
		out["merge "+s] = NodePred{Merge: t}
		out["repo "+s] = NodePred{Repo: t}
		out["wiringEntry "+s] = NodePred{WiringEntry: t}
		out["ownerEntry "+s] = NodePred{OwnerEntry: t}
		out["ownerOpen "+s] = NodePred{OwnerOpen: t}
		out["ownerLoop "+s] = NodePred{OwnerLoop: t}
		out["private "+s] = NodePred{Private: t}
	}
	return out
}

// holdsKind reports whether an edge of the family may carry Kind k: one of Kinds when they are set (every edge
// carries one), else no kind or one of EdgeFamilies' kinds.
func (d famDecl) holdsKind(k model.EdgeKind) bool {
	if len(d.Kinds) > 0 {
		return in(d.Kinds, k)
	}
	return k == model.EdgeInvalid || in(d.EdgeFamilies, k.Family())
}

// sameBody reports whether nodes a and b lie in one callable's body (famDecl.UnitLocal): each is that callable or a
// node it owns (Owner), or a file (a callable's own file, in-file's far end).
func (gr *Graph) sameBody(a, b uint32) bool {
	home := func(n uint32) (uint32, bool) {
		if gr.Kinds[n] == KindCallable {
			return n, true
		}
		if gr.Kinds[n] == KindFile || int(n) >= len(gr.Owner) || gr.Owner[n] == model.NoIndex {
			return 0, false
		}
		return gr.Owner[n], true
	}
	ha, oka := home(a)
	hb, okb := home(b)
	switch {
	case oka && okb:
		return ha == hb
	case oka:
		return gr.Kinds[b] == KindFile
	case okb:
		return gr.Kinds[a] == KindFile
	}
	return false
}
