package link

import (
	"context"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Nodes are the nodes units' outputs: per build unit its node portion (zero when it declares no repository
// interface), per node-request range its node range's; a failed unit's is zero with its reason; and the counters of
// the units that built them.
type Nodes struct {
	Unit        []store.Addr
	UnitAbsent  []model.Reason
	Range       []store.Addr
	RangeAbsent []model.Reason
	Counts      run.Counts
	merged      *Merged
}

// NodesOf reads NodesStep's results (in plan order) for n build units over the merged structures m.
func NodesOf(n int, m *Merged, plan []NodeUnit, res []run.Result) (*Nodes, error) {
	if len(plan) != len(res) {
		return nil, fmt.Errorf("%d nodes units but %d results", len(plan), len(res))
	}
	ns := &Nodes{Unit: make([]store.Addr, n), UnitAbsent: make([]model.Reason, n), Range: make([]store.Addr, len(m.Ranges[structRequests])),
		RangeAbsent: append([]model.Reason(nil), m.Absent[structRequests]...), Counts: run.Counts{}, merged: m}
	for i, nu := range plan {
		var a store.Addr
		reason := model.ReasonInvalid
		if res[i].State == run.StateFailed {
			reason = res[i].Err.Reason
		} else {
			o, err := readNodesOutput(res[i].Output)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", res[i].ID.Name, err)
			}
			c, err := o.Counts.Counts(&o.Strings)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", res[i].ID.Name, err)
			}
			a = o.Portion
			ns.Counts.Merge(c)
		}
		if nu.unit >= 0 {
			ns.Unit[nu.unit], ns.UnitAbsent[nu.unit] = a, reason
			continue
		}
		ns.Range[nu.rng], ns.RangeAbsent[nu.rng] = a, reason
	}
	return ns, nil
}

// rangeTable is the node range parts as the manifest lists them.
func (ns *Nodes) rangeTable() store.RangeTable {
	t := ns.merged.table(structRequests)
	t.Addr, t.Absent = ns.Range, ns.RangeAbsent
	return t
}

// nodeLookup finds a node by its identity in the node portions, through portions mapped once (sharedPortions).
type nodeLookup struct {
	ctx    context.Context
	ns     *Nodes
	byPath map[string][]int // module path → the build units declaring under it (rows of ns.Unit; modules.units)
	views  *sharedPortions
	owned  bool // the lookup mapped its own views and close unmaps them
}

// newNodeLookup is a lookup mapping its own views, unmapped by close.
func newNodeLookup(ctx context.Context, rd store.Reader, ns *Nodes, mods *modules) *nodeLookup {
	return &nodeLookup{ctx: ctx, ns: ns, byPath: mods.units, views: newSharedPortions(rd), owned: true}
}

// sharedNodeLookup is a lookup reading through views another owner holds: close leaves them mapped.
func sharedNodeLookup(ctx context.Context, views *sharedPortions, ns *Nodes, mods *modules) *nodeLookup {
	return &nodeLookup{ctx: ctx, ns: ns, byPath: mods.units, views: views}
}

func (nl *nodeLookup) portion(a store.Addr) (*model.NodePortion, error) {
	sv, err := nl.views.nodes(nl.ctx, a)
	if err != nil {
		return nil, err
	}
	return sv.v.nodes, nil
}

// locate returns where node n is as the nodes units built it: its portion and row (found), or absent with the failed
// unit's reason, or neither (no unit built a node of that key: the site's own identity stands, without candidates).
// A repository interface's node is in the node portion of a unit of its package; every other node in the node range
// of its request key.
func (nl *nodeLookup) locate(n nodeRef, repo bool) (p *model.NodePortion, row int, absent model.Reason, found bool, err error) {
	look := func(a store.Addr) (*model.NodePortion, int, bool, error) {
		p, err := nl.portion(a)
		if err != nil {
			return nil, 0, false, err
		}
		i, ok := findNode(p, n.key)
		return p, i, ok, nil
	}
	if n.kind == model.DispatchInterface && repo {
		missing := model.ReasonInvalid
		for _, u := range nl.byPath[n.pkg] {
			if r := nl.ns.UnitAbsent[u]; r != model.ReasonInvalid {
				missing = r
				continue
			}
			if a := nl.ns.Unit[u]; a != (store.Addr{}) {
				if p, row, found, err = look(a); err != nil || found {
					return p, row, model.ReasonInvalid, found, err
				}
			}
		}
		return nil, 0, missing, false, nil
	}
	rk := n.key
	if n.kind == model.DispatchInterface {
		rk = ifaceRequestKey(n.pkg, n.typ)
	}
	ri := nl.ns.merged.part(structRequests, rk)
	if ri < 0 {
		return nil, 0, model.ReasonInvalid, false, nil
	}
	if r := nl.ns.RangeAbsent[ri]; r != model.ReasonInvalid {
		return nil, 0, r, false, nil
	}
	p, row, found, err = look(nl.ns.Range[ri])
	return p, row, model.ReasonInvalid, found, err
}

// head is node n's completeness as the nodes units built it: the site's own when no unit built it, Open with the
// failed unit's reason when absent. A caller's rows depend on it, never on the candidate set.
func (nl *nodeLookup) head(n nodeRef, repo bool) (compl model.Completeness, reason model.Reason, err error) {
	p, i, absent, found, err := nl.locate(n, repo)
	switch {
	case err != nil:
		return 0, 0, err
	case absent != model.ReasonInvalid:
		return model.CompletenessOpen, absent, nil
	case !found:
		return n.compl, n.reason, nil
	}
	return p.Nodes.Compl[i], p.Nodes.Reason[i], nil
}

func (nl *nodeLookup) close() error {
	if !nl.owned {
		return nil
	}
	return nl.views.close()
}
