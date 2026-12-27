package link

import (
	"context"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// callRowsDigest is what a calls key holds of its unit's link output: its callables, call rows, nodes and the names
// they reach (never its other tables, which a catalogue lookup or a field row changes).
// callsKeyInputs is what the calls key of unit i holds of its link output and of the portions: the call rows'
// digest, the repository units its rows name, and callsInputDigest.
func callsKeyInputs(ctx context.Context, views *sharedPortions, in Input, links []run.Result, ns *Nodes, mods *modules,
	srcs *callsSources, i int) (rows model.KeyHash, callees []unitID, digest model.KeyHash, err error) {
	name := in.Units[i].Name
	v, err := openLink(ctx, in.Reader, links[i].Output)
	if err != nil {
		return model.KeyHash{}, nil, model.KeyHash{}, fmt.Errorf("%s: %w", name, err)
	}
	o := v.tables
	rows, callees, nodes := callRowsDigest(o), repoUnits(o), calledNodes(o)
	if err := v.close(); err != nil {
		return model.KeyHash{}, nil, model.KeyHash{}, err
	}
	if digest, err = callsInputDigest(ctx, views, ns, mods, nodes, srcs, i); err != nil {
		return model.KeyHash{}, nil, model.KeyHash{}, fmt.Errorf("%s: %w", name, err)
	}
	return rows, callees, digest, nil
}

// repoUnits are the repository unit identities a link output's unit table names.
func repoUnits(o *model.LinkOutputTables) []unitID {
	var out []unitID
	for r := range o.Units.Path {
		if o.Units.Kind[r] == model.LinkUnitRepo {
			out = append(out, unitAt(&o.Units, &o.Strings, uint32(r)))
		}
	}
	return out
}

func callRowsDigest(o *model.LinkOutputTables) model.KeyHash {
	h := &rowHash{}
	cs := &o.Callables
	for i, k := range cs.Key {
		h.key(k)
		h.b = append(h.b, cs.Flags[i])
	}
	c := &o.Calls
	for i, k := range c.Kind {
		h.b = append(h.b, byte(k), byte(c.Prov[i].Compl))
		h.unit(unitAt(&o.Units, &o.Strings, c.Src[i].Unit))
		h.key(c.Src[i].Key)
		h.unit(unitAt(&o.Units, &o.Strings, c.Dst[i].Unit))
		h.key(c.Dst[i].Key)
		h.u32(c.Aux[i])
	}
	for i := range o.Nodes.Key {
		n := outputNode(o, i)
		h.key(n.key)
		h.b = append(h.b, byte(n.kind), byte(n.compl), byte(n.reason))
		for _, x := range []string{n.pkg, n.typ, n.name, n.match} {
			h.str(x)
		}
	}
	nm := &o.Names
	for i := range nm.Key {
		h.unit(unitAt(&o.Units, &o.Strings, nm.Unit[i]))
		h.key(nm.Key[i])
		h.str(optAt(&o.Strings, nm.Recv[i]))
		h.str(optAt(&o.Strings, nm.Name[i]))
		h.str(optAt(&o.Strings, nm.Overload[i]))
	}
	return h.sum()
}

// callsInputDigest is what unit i's calls key holds of its other inputs: the completeness of the nodes its call rows
// go through (never their candidates), the values-taken rows naming it, its candidate sub-portion rows with their
// nodes' facts, and its methods the generation's fallback nodes read by name (never the other units'). It reads the
// portions through views, mapped once for every unit of the step.
func callsInputDigest(ctx context.Context, views *sharedPortions, ns *Nodes, mods *modules, nodes []nodeRef, srcs *callsSources, i int) (model.KeyHash, error) {
	h := &rowHash{}
	nl := sharedNodeLookup(ctx, views, ns, mods)
	for _, n := range nodes {
		_, repo := mods.units[n.pkg]
		compl, reason, err := nl.head(n, repo)
		if err != nil {
			return model.KeyHash{}, err
		}
		h.key(n.key)
		h.b = append(h.b, byte(compl), byte(reason))
	}
	err := eachTaken(ctx, views, srcs.taken[i], func(k model.KeyHash) { h.key(k) })
	if err == nil {
		err = eachSub(ctx, views, srcs.subs[i], func(s subRow) {
			h.key(s.key)
			h.key(s.node.key)
			h.str(s.node.pkg)
			h.str(s.node.typ)
			h.b = append(h.b, byte(s.node.kind), byte(s.node.compl), byte(s.node.reason), byte(nodeCall(s.called, s.taken)))
		})
	}
	h.str("named methods")
	for _, k := range srcs.named[i] {
		h.key(k)
	}
	return h.sum(), err
}

// calledNodes are the nodes a link output's call rows go through: its interface-method, structural and virtual nodes
// (a fallback node is no call-layer node).
func calledNodes(o *model.LinkOutputTables) []nodeRef {
	out := make([]nodeRef, 0, len(o.Nodes.Key))
	for i := range o.Nodes.Key {
		out = append(out, outputNode(o, i))
	}
	return out
}

// eachTaken calls f with every callable key of the values-taken runs refs.
func eachTaken(ctx context.Context, views *sharedPortions, refs []takenRef, f func(model.KeyHash)) error {
	for _, t := range refs {
		v, err := views.open(ctx, t.addr)
		if err != nil {
			return err
		}
		if v.taken == nil || t.hi > len(v.taken.Key) {
			return fmt.Errorf("%w: values-taken run past its portion", store.ErrCorrupt)
		}
		for _, k := range v.taken.Key[t.lo:t.hi] {
			f(k)
		}
	}
	return nil
}

// subRow is one candidate sub-portion row: a candidate callable's key, its node, whether the node is called and
// whether its method is taken as a value.
type subRow struct {
	key    model.KeyHash
	node   nodeRef
	called bool
	taken  bool
}

// eachSub calls f with every row of the sub-portions refs (each node portion checked once, when its view opens).
func eachSub(ctx context.Context, views *sharedPortions, refs []subRef, f func(subRow)) error {
	for _, s := range refs {
		sv, err := views.nodes(ctx, s.addr)
		if err != nil {
			return err
		}
		p := sv.v.nodes
		if s.span >= len(p.SubSpan) {
			return fmt.Errorf("%w: sub-portion past its node portion", store.ErrCorrupt)
		}
		sp := p.SubSpan[s.span]
		for r := sp.Off; r < sp.Off+sp.N; r++ {
			n, called, taken := portionRef(p, int(p.SubNode[r]))
			f(subRow{key: p.SubKey[r], node: n, called: called, taken: taken})
		}
	}
	return nil
}

// readCalls views a calls unit's output.
func readCalls(out []byte) (*store.CallsOutput, error) {
	b, err := store.Parse(out)
	if err != nil {
		return nil, err
	}
	i, ok := b.First(store.SecCalls)
	if !ok {
		return nil, fmt.Errorf("%w: calls output without its record", store.ErrCorrupt)
	}
	var r store.CallsOutput
	return &r, b.View(i, store.SecCalls, &r)
}
