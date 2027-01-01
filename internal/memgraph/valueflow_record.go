package memgraph

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// record is the run's model.ValueFlowRecord: the sites in callable then op order with their interned sets, callees and
// reasons; the escaped callables; the arguments that refine a parameter (closed and naming a creation).
func (vf *valueFlow) record() *model.ValueFlowRecord {
	gr := vf.gr
	r := &model.ValueFlowRecord{}
	sets := map[string]uint32{}
	var key strings.Builder
	setOf := func(ids []uint32) uint32 {
		ms := make([][2]uint32, 0, len(ids))
		for _, c := range ids {
			if c < vfHeld && !vf.objf.holder[c] && !vf.standsForClass(c) { // vfOther, vfNil, vfHeld and holders (as vfOther) are no node
				ms = append(ms, [2]uint32{gr.Owner[c], gr.Local(c)})
			}
		}
		if len(ms) == 0 {
			return model.NoIndex
		}
		slices.SortFunc(ms, func(a, b [2]uint32) int {
			if a[0] != b[0] {
				return int(a[0]) - int(b[0])
			}
			return int(a[1]) - int(b[1])
		})
		key.Reset()
		for _, m := range ms {
			key.WriteString(strconv.FormatUint(uint64(m[0]), 36))
			key.WriteByte('.')
			key.WriteString(strconv.FormatUint(uint64(m[1]), 36))
			key.WriteByte(' ')
		}
		if id, ok := sets[key.String()]; ok {
			return id
		}
		id := uint32(len(r.Sets))
		sets[key.String()] = id
		r.Sets = append(r.Sets, model.Span{Off: uint32(len(r.MemberFn)), N: uint32(len(ms))})
		for _, m := range ms {
			r.MemberFn, r.MemberOp = append(r.MemberFn, m[0]), append(r.MemberOp, model.OpIx(m[1]))
		}
		return id
	}
	order := make([]int, 0, len(vf.sites))
	for i := range vf.sites {
		if vf.sites[i].kind != model.ValueSiteInvalid {
			order = append(order, i)
		}
	}
	slices.SortStableFunc(order, func(a, b int) int {
		sa, sb := &vf.sites[a], &vf.sites[b]
		fa, fb := gr.Owner[sa.v], gr.Owner[sb.v]
		if fa != fb {
			return int(fa) - int(fb)
		}
		return int(sa.i) - int(sb.i)
	})
	for _, i := range order {
		s := &vf.sites[i]
		v := &vf.vars[s.on]
		why := v.why
		if s.open != model.ReasonInvalid {
			why = s.open
		} else if why != model.ReasonInvalid && s.kind == model.ValueSiteDispatch {
			if rowWhy, open := rowOpen(gr, s.v); open && rowWhy != model.ReasonOpenDispatch {
				// a call row resting on a type the language does not check (or a stub, a missing type): the receiver
				// may be any object of the type's shape, whatever the node's candidates; a row open only because the
				// node's implementers are not all stored (OpenDispatch) is the node's to decide (closedNode)
				why = rowWhy
			} else if vf.closedNode(s) {
				// a receiver not known at a node no outside code implements runs one of the stored candidates, all bound
				why = model.ReasonInvalid
			}
		}
		if why == model.ReasonInvalid && s.objCalled {
			why = model.ReasonUncheckedType // an object's call method runs there (objectCalled)
		}
		r.SiteFn, r.SiteOp, r.SiteKind = append(r.SiteFn, gr.Owner[s.v]), append(r.SiteOp, model.OpIx(s.i)), append(r.SiteKind, s.kind)
		set := setOf(v.set)
		if s.nohub {
			set = model.NoIndex // a dispatch no repository method runs at: closed, its receiver is only nil; open, any
			// value runs code outside the repository: no creation of its receiver is an answer there
		}
		r.SiteSet, r.SiteWhy = append(r.SiteSet, set), append(r.SiteWhy, why)
		perDecl := uint8(0)
		if s.kind == model.ValueSiteCall && vf.calleePerDecl(s.f, s.i) || s.kind == model.ValueSiteChannel && vf.chanPerDecl(s.f, s.i) {
			perDecl = 1
		}
		r.SitePerDecl = append(r.SitePerDecl, perDecl)
		callees := make([]uint32, 0, len(s.bound))
		for t := range s.bound {
			callees = append(callees, t)
		}
		if s.all && s.kind == model.ValueSiteDispatch && why == model.ReasonInvalid {
			// a receiver not known at a closed node runs any of its candidates (bound through the node's hub)
			for _, x := range vf.siteNodes(s) {
				for _, tf := range vf.hub(x).cands {
					if c := gr.Owner[tf.value(0)]; !s.bound[c] {
						callees = append(callees, c)
					}
				}
			}
			slices.Sort(callees)
			callees = slices.Compact(callees)
		}
		slices.Sort(callees)
		r.SiteCallees = append(r.SiteCallees, model.Span{Off: uint32(len(r.Callee)), N: uint32(len(callees))})
		r.Callee = append(r.Callee, callees...)
	}
	escaped := make([]uint32, 0, len(vf.escaped))
	for t := range vf.escaped {
		escaped = append(escaped, t)
	}
	slices.Sort(escaped)
	for _, t := range escaped {
		r.EscapeFn, r.EscapeWhy = append(r.EscapeFn, t), append(r.EscapeWhy, vf.escaped[t])
	}
	// the channels outside code may hold: each make whose value reached code outside the repository, for the reason it
	// left what the run follows (escapedWhy), or that a container outside code holds holds it (leaked)
	for c := range gr.fns {
		f := gr.fns[c]
		if f == nil || f.absent {
			continue
		}
		for i, k := range f.b.Ops.Kind {
			if k != model.OpChanMake {
				continue
			}
			m := f.value(uint32(i))
			why, ok := vf.escapedWhy(m)
			if !ok && vf.leaked[vf.place(m)] {
				why, ok = model.ReasonOutsideCode, true
			}
			if ok {
				r.ChanEscFn, r.ChanEscOp, r.ChanEscWhy = append(r.ChanEscFn, uint32(c)), append(r.ChanEscOp, model.OpIx(i)), append(r.ChanEscWhy, why)
			}
		}
	}
	args := vf.groupArgs(slices.Clone(vf.args))
	if vf.rowsReversed {
		slices.Reverse(args)
	}
	slices.SortFunc(args, func(a, b vfArg) int {
		if fa, fb := gr.Owner[a.site], gr.Owner[b.site]; fa != fb {
			return int(fa) - int(fb)
		}
		if la, lb := gr.Local(a.site), gr.Local(b.site); la != lb {
			return int(la) - int(lb)
		}
		if a.callee != b.callee {
			return int(a.callee) - int(b.callee)
		}
		return int(a.pos+1) - int(b.pos+1) // the receiver (NoIndex) first
	})
	for i := 0; i < len(args); {
		// every argument: a closed one is what its parameter is under that site (NoIndex: only nil); an open one
		// only its reason (its known part is no answer under that site: a question entered through it is open
		// there), so a question entered through the site never reads other sites' values. One site may bind one
		// parameter of one callee from several arguments (candidates after a spread or a keyword argument): its row is
		// all of them, open for the least reason when one is open, never the binding met first
		a := args[i]
		why := model.ReasonInvalid
		j := i
		for ; j < len(args) && args[j].site == a.site && args[j].callee == a.callee && args[j].pos == a.pos; j++ {
			if v := &vf.vars[args[j].x]; v.why != model.ReasonInvalid && (why == model.ReasonInvalid || reasonBefore(v.why, why)) {
				why = v.why
			}
		}
		set := model.NoIndex
		switch {
		case why != model.ReasonInvalid:
			// an open row states its reason alone: its members are not read
		case j == i+1 && a.nodes != nil:
			// a dispatch call's receiver row: the calls of one receiver var, callee and nodes share it (rowSet)
			set = vf.rowSet(a, setOf)
		default:
			var members []uint32
			for k := i; k < j; k++ {
				if args[k].nodes == nil {
					members = append(members, vf.vars[args[k].x].set...)
					continue
				}
				members = append(members, vf.rowMembers(args[k])...)
			}
			slices.Sort(members)
			set = setOf(slices.Compact(members))
		}
		i = j
		r.ArgFn, r.ArgOp, r.ArgCallee = append(r.ArgFn, gr.Owner[a.site]), append(r.ArgOp, model.OpIx(gr.Local(a.site))), append(r.ArgCallee, a.callee)
		r.ArgPos, r.ArgSet, r.ArgWhy = append(r.ArgPos, a.pos), append(r.ArgSet, set), append(r.ArgWhy, why)
	}
	r.Head = model.ValueFlowHead{Sites: uint32(len(r.SiteFn)), Callees: uint32(len(r.Callee)), Sets: uint32(len(r.Sets)),
		Members: uint32(len(r.MemberFn)), Escapes: uint32(len(r.EscapeFn)), ChanEscapes: uint32(len(r.ChanEscFn)), Args: uint32(len(r.ArgFn))}
	return r
}

// ValueFlowCounts states a value-flow record per site kind: its sites, the closed ones and those closed with one
// callee (one creation for a channel op); its distinct sets and escaped callables; its argument rows, the closed ones,
// and the members of the sets only argument rows name.
func ValueFlowCounts(r *model.ValueFlowRecord) string {
	type count struct{ sites, closed, one int }
	by := map[model.ValueSiteKind]*count{}
	for i, k := range r.SiteKind {
		c := by[k]
		if c == nil {
			c = &count{}
			by[k] = c
		}
		c.sites++
		if r.SiteWhy[i] != model.ReasonInvalid {
			continue
		}
		c.closed++
		n := int(r.SiteCallees[i].N)
		if k == model.ValueSiteChannel && r.SiteSet[i] != model.NoIndex {
			n = int(r.Sets[r.SiteSet[i]].N)
		}
		if n == 1 {
			c.one++
		}
	}
	out := ""
	for _, k := range []model.ValueSiteKind{model.ValueSiteCall, model.ValueSiteDispatch, model.ValueSiteRange, model.ValueSiteChannel, model.ValueSiteInvoked} {
		if c := by[k]; c != nil {
			out += fmt.Sprintf(", %s sites %d closed %d one %d", k, c.sites, c.closed, c.one)
		}
	}
	// the members of the sets only argument rows name, and of those sites name: what each part of the record holds
	siteSet, argSet := map[uint32]bool{}, map[uint32]bool{}
	for _, x := range r.SiteSet {
		if x != model.NoIndex {
			siteSet[x] = true
		}
	}
	closedArgs := 0
	for i, x := range r.ArgSet {
		if r.ArgWhy[i] == model.ReasonInvalid {
			closedArgs++
		}
		if x != model.NoIndex && !siteSet[x] {
			argSet[x] = true
		}
	}
	argMembers := 0
	for x := range argSet {
		argMembers += int(r.Sets[x].N)
	}
	return out + fmt.Sprintf(", sets %d, members %d, escaped callables %d, escaped channels %d, argument rows %d (closed %d), members of sets only arguments name %d",
		r.Head.Sets, r.Head.Members, r.Head.Escapes, r.Head.ChanEscapes, len(r.ArgFn), closedArgs, argMembers)
}

// ValueFlowSite is one site of a value-flow record by name: where it is, what it runs, whether it is open (the tests'
// view).
type ValueFlowSite struct {
	At      string // "<callable name>:<line>"
	Kind    model.ValueSiteKind
	Callees []string // the callables' names, ascending by node
	Makes   []string // the creations' "<callable name>:<line>", ascending by callable then op
	Why     model.Reason
	PerDecl bool   // a call or channel op reading its callee or channel from a field's per-declaration place (SitePerDecl)
	Set     uint32 // the record set Makes names (model.NoIndex: none); sites naming one set share its Makes
}

// ValueFlowChanEscapes names record r's channel escapes on gr (the load that made it): "<callable>:<line> <reason>"
// of each make code outside the repository may hold.
func ValueFlowChanEscapes(ctx context.Context, gr *Graph, r *model.ValueFlowRecord) ([]string, error) {
	out := make([]string, 0, len(r.ChanEscFn))
	for i, c := range r.ChanEscFn {
		_, _, name, err := gr.callableNames(ctx, c)
		if err != nil {
			return nil, err
		}
		t, err := gr.lineTableOf(ctx, c)
		if err != nil {
			return nil, err
		}
		line, _ := lineCol(t.starts, t.origin+gr.fns[c].b.Ops.Site[r.ChanEscOp[i]].Start)
		out = append(out, fmt.Sprintf("%s:%d %s", name, line, r.ChanEscWhy[i]))
	}
	return out, nil
}

// ValueFlowSites names record r's sites on gr (the load that made it). A record set is named once and its names are
// shared by every site naming it (Set), never copied per site: on Keycloak's Java head naming each site's creations
// in full outgrew 64 GB.
func ValueFlowSites(ctx context.Context, gr *Graph, r *model.ValueFlowRecord) ([]ValueFlowSite, error) {
	at := func(c uint32, op model.OpIx) (string, error) {
		_, _, name, err := gr.callableNames(ctx, c)
		if err != nil {
			return "", err
		}
		t, err := gr.lineTableOf(ctx, c)
		if err != nil {
			return "", err
		}
		line, _ := lineCol(t.starts, t.origin+gr.fns[c].b.Ops.Site[op].Start)
		return fmt.Sprintf("%s:%d", name, line), nil
	}
	named := map[uint32][]string{}
	out := make([]ValueFlowSite, 0, len(r.SiteFn))
	for i := range r.SiteFn {
		s := ValueFlowSite{Kind: r.SiteKind[i], Why: r.SiteWhy[i], PerDecl: r.SitePerDecl[i] == 1, Set: r.SiteSet[i]}
		var err error
		if s.At, err = at(r.SiteFn[i], r.SiteOp[i]); err != nil {
			return nil, fmt.Errorf("naming value-flow site %d: %w", i, err)
		}
		sp := r.SiteCallees[i]
		for _, c := range r.Callee[sp.Off : sp.Off+sp.N] {
			if gr.cl.Nodes.Unit[c] == model.NoIndex {
				s.Callees = append(s.Callees, store.ExternalName(gr.cl, c)) // a callable outside the repository
				continue
			}
			_, _, name, err := gr.callableNames(ctx, c)
			if err != nil {
				return nil, fmt.Errorf("naming value-flow site %d's callee: %w", i, err)
			}
			s.Callees = append(s.Callees, name)
		}
		if set := r.SiteSet[i]; set != model.NoIndex {
			names, ok := named[set]
			if !ok {
				ms := r.Sets[set]
				names = make([]string, 0, ms.N)
				for j := ms.Off; j < ms.Off+ms.N; j++ {
					m, err := at(r.MemberFn[j], r.MemberOp[j])
					if err != nil {
						return nil, fmt.Errorf("naming value-flow set %d: %w", set, err)
					}
					names = append(names, m)
				}
				named[set] = names
			}
			s.Makes = names
		}
		out = append(out, s)
	}
	return out, nil
}

// WriteValueFlowSites writes record r's sites by name to w, one line each (tab-separated): where, kind, why (Invalid:
// closed), the callables it runs (comma-separated) and the creations it can be as "@<set>", a set of the record named
// once; then each set ("set", its id, its creations comma-separated) and each channel escape ("chan-escape", the make
// and its reason), written as they are named.
func WriteValueFlowSites(ctx context.Context, gr *Graph, r *model.ValueFlowRecord, w io.Writer) error {
	sites, err := ValueFlowSites(ctx, gr, r)
	if err != nil {
		return err
	}
	bw := bufio.NewWriter(w)
	sets := map[uint32][]string{}
	for _, s := range sites {
		set := ""
		if s.Set != model.NoIndex {
			set, sets[s.Set] = "@"+strconv.FormatUint(uint64(s.Set), 10), s.Makes
		}
		if _, err := fmt.Fprintf(bw, "%s\t%s\t%s\t%s\t%s\n", s.At, s.Kind, s.Why, strings.Join(s.Callees, ","), set); err != nil {
			return fmt.Errorf("writing the value-flow sites: %w", err)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(sets)) {
		if _, err := fmt.Fprintf(bw, "set\t%d\t%s\n", id, strings.Join(sets[id], ",")); err != nil {
			return fmt.Errorf("writing the value-flow sets: %w", err)
		}
	}
	esc, err := ValueFlowChanEscapes(ctx, gr, r)
	if err != nil {
		return fmt.Errorf("naming the value-flow channel escapes: %w", err)
	}
	for _, e := range esc {
		if _, err := fmt.Fprintf(bw, "chan-escape\t%s\n", e); err != nil {
			return fmt.Errorf("writing the value-flow channel escapes: %w", err)
		}
	}
	if err := bw.Flush(); err != nil {
		return fmt.Errorf("writing the value-flow sites: %w", err)
	}
	return nil
}
