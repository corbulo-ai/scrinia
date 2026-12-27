package memgraph

import (
	"errors"
	"fmt"
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// checker collects the schema errors of one query.
type checker struct {
	q    string
	desc *Desc
	errs []error
}

func (c *checker) fail(rule, where, format string, args ...any) {
	c.errs = append(c.errs, fmt.Errorf("%s: %s %s: %s", rule, fileName(c.q), where, fmt.Sprintf(format, args...)))
}

// Check checks every query of the set against the schema (S1 and S10's resolution are the
// decoding's).
func (qs *QuerySet) Check() error {
	names := make([]string, 0, len(qs.Descs))
	for n := range qs.Descs {
		names = append(names, n)
	}
	sort.Strings(names)
	var errs []error
	for _, n := range names {
		errs = append(errs, qs.checkQuery(n))
	}
	subs := make([]string, 0, len(qs.Subs))
	for n := range qs.Subs {
		subs = append(subs, n)
	}
	sort.Strings(subs)
	for _, n := range subs {
		q := qs.Subs[n]
		if q.Record != "" {
			continue // a record answers it: no query of its own to check
		}
		c := &checker{q: commonFile, desc: q.Desc}
		if descAsksSub(q.Desc) {
			c.fail("S5", "sub-query "+n, "its query %s asks a sub-query of its own", q.Desc.Name)
		}
		for i := range q.Hop {
			c.has("sub-query "+n+" hop", &q.Hop[i], allKinds, false)
		}
		errs = append(errs, c.errs...)
	}
	return errors.Join(errs...)
}

// checkQuery checks the query named n against the schema.
func (qs *QuerySet) checkQuery(n string) error {
	c := &checker{q: n, desc: qs.Descs[n]}
	c.query(qs.Lanes[n])
	return errors.Join(c.errs...)
}

func (c *checker) query(lanes []string) {
	d := c.desc
	if len(d.StartKinds) > 0 || d.StartWhen.Sub != nil {
		// the predicate is tested on nodes of the start kinds only: an attribute none of them carries holds on none
		w := d.StartWhen
		if len(w.Kinds) == 0 {
			w.Kinds = d.StartKinds
		}
		c.pred("start.when", &w, false, true)
		if d.Group != nil && d.Group.Edge != nil {
			c.has("group.by", d.Group.Edge, kinds(d.StartKinds...), false)
		}
	}
	moved := map[uint8]string{}
	read := map[uint8]bool{}
	anyLane := false
	for i := range d.Rules {
		ru := &d.Rules[i]
		where := fmt.Sprintf("rule %q", ru.Via)
		decl := familyDecl(ru.Fam)
		from := c.pred(where+" from", &ru.From, true, true)
		to := c.pred(where+" to", &ru.To, true, true)
		if l := decl.leaving(ru.Adj); from&l == 0 {
			c.fail("S2", where, "family %s read %s leaves %s, the node left is %s", FamilyName(ru.Fam), adjName(ru.Adj), l, from)
		}
		reached := decl.reached(ru.Adj)
		if ru.Through == nil && to&reached == 0 {
			c.fail("S2", where, "family %s read %s reaches %s, the node reached is %s", FamilyName(ru.Fam), adjName(ru.Adj), reached, to)
		}
		if h := ru.Through; h != nil {
			// the hub is what the first hop reaches and the second leaves; the node reached is the second's
			hd := familyDecl(h.Fam)
			if l := hd.leaving(h.Adj); reached&l == 0 {
				c.fail("S2", where, "family %s read %s reaches %s, the hub family %s read %s leaves %s", FamilyName(ru.Fam), adjName(ru.Adj),
					reached, FamilyName(h.Fam), adjName(h.Adj), l)
			}
			c.edge(where+" through", h.Fam, &h.Edge, false)
			if hd.NoFollow {
				c.fail("S12", where, "a follow rule through %s, which no rule may step: a break's candidates name it", FamilyName(h.Fam))
			}
			if r := hd.reached(h.Adj); to&r == 0 {
				c.fail("S2", where, "the hub family %s read %s reaches %s, the node reached is %s", FamilyName(h.Fam), adjName(h.Adj), r, to)
			}
		}
		c.edge(where, ru.Fam, &ru.Edge, true)
		if decl.NoFollow {
			c.fail("S12", where, "a follow rule on %s, which no rule may step: a break's candidates name it", FamilyName(ru.Fam))
		}
		if ru.Label != Plain {
			if !decl.Binds {
				c.fail("S6", where, "a push or pop on %s, which binds no call", FamilyName(ru.Fam))
			}
			if !d.MatchSites {
				c.fail("S6", where, "a push or pop in a query without matchSites")
			}
		}
		if ru.SetsLane {
			moved[ru.Lane] = where
		}
		if len(ru.InLanes) == 0 {
			anyLane = true
		}
		for _, l := range ru.InLanes {
			read[l] = true
		}
	}
	for i := range d.Ends {
		e := &d.Ends[i]
		where := "end " + e.Name
		if !IsEndName(e.Name) {
			c.fail("S7", where, "%q is no end name", e.Name)
		}
		c.pred(where, &e.When, true, true)
		if len(e.InLanes) == 0 {
			anyLane = true
		}
		for _, l := range e.InLanes {
			read[l] = true
		}
	}
	for i := range d.Breaks {
		br := &d.Breaks[i]
		where := "break " + br.Kind
		if !breakKinds[br.Kind] || br.Kind == "no_stored_hop" {
			c.fail("S7", where, "%q is no break kind a break rule states", br.Kind)
		}
		if br.Reason == model.ReasonInvalid && !br.FromNode && !br.FromEdge && !br.FromEntry && !br.FromFar && !br.FromAbsent && !br.Below && br.FromAttr == nil &&
			br.CellEntry != CellEntryOpen {
			c.fail("S7", where, "no reason source (reason, fromNode, fromEdge, fromEntry, fromFar, fromAbsent, below or cellEntry open)")
		}
		for _, l := range br.InLanes { // a break that names the lane reads it: a path that stops there is not decided
			read[l] = true
		}
		// the far side: a far key, and candidates (stated, or the call decision's) or none_stored
		if br.NoneStored == (len(br.Candidates) > 0 || br.Below) {
			c.fail("S11", where, "the far side states candidates or far none_stored, exactly one")
		}
		ks := c.pred(where+" when", &br.When, true, true)
		if h := br.FromAttr; h != nil {
			if !h.Reasons {
				c.fail("S7", where, "fromAttr %s: its values are no reasons", h.Name)
			}
			if ks&h.carriers() == 0 {
				c.fail("S3", where, "fromAttr %s (carried by %s) on %s", h.Name, h.carriers(), ks)
			}
		}
		var at kindSet
		switch br.FarKey.Mode {
		case FarSelf:
			at = ks
		case FarOwner:
			at = kinds(KindCallable)
		case FarDef:
			at = kinds(KindValue)
		case FarSteps:
			at = c.steps(where+" far key", ks, br.FarKey.Steps)
		case FarInvalid:
			c.fail("S11", where, "no far key")
		}
		c.steps(where+" candidate", at, br.Candidates)
	}
	if d.Otherwise != "" {
		if d.Otherwise != "no_stored_hop" {
			c.fail("S7", "otherwise", "%q: the fallback break is no_stored_hop", d.Otherwise)
		}
		c.pred("otherwise.when", &d.OtherwiseWhen, true, true)
		if d.OtherwiseUnless != nil {
			c.pred("otherwise.unless", d.OtherwiseUnless, true, true)
		}
	}
	for l, where := range moved {
		if int(l) >= len(lanes) {
			c.fail("S9", where, "lane %d is not declared", l)
			continue
		}
		if !anyLane && !read[l] {
			c.fail("S9", where, "lane %s is moved into and read by no rule or end, and no break names it", lanes[l])
		}
	}
}

func adjName(a Adjacency) string {
	if a == Out {
		return "out"
	}
	return "in"
}

// pred checks a node predicate (S3, S5 and its edge shapes' S2/S4) and returns the kinds it can match. sub: a Sub is
// allowed here; run: the engine evaluates the predicate through the question's run, which reads the attributes
// decoded when tested (RunCarriers).
func (c *checker) pred(where string, p *NodePred, sub, run bool) kindSet {
	ks, bad := predKinds(p)
	for _, b := range bad {
		c.fail("S3", where, "%s", b)
	}
	if len(p.Ops) > 0 && (len(p.Sources) > 0 || len(p.Origins) > 0) && !opSchemaMeets(p.Ops, p.Sources, p.Origins) {
		c.fail("S3", where, "no op of %v has a schema with these sources and origins", p.Ops)
	}
	if p.Sub != nil && !sub {
		c.fail("S5", where, "a sub-query where the graph form of Holds reads the predicate")
	}
	if !run {
		for i := range p.Attrs {
			if h := p.Attrs[i].Attr; h.RunCarriers&ks != 0 {
				c.fail("S5", where, "%s on %s is decoded when tested, where the graph form of Holds reads the predicate", h.Name, h.RunCarriers)
			}
		}
	}
	if p.Not != nil {
		if p.Not.Sub != nil {
			c.fail("S5", where, "a sub-query inside not")
		}
		c.pred(where+" not", p.Not, false, run)
	}
	for _, hs := range []struct {
		name string
		list []HasEdge
		at   kindSet
		sub  bool // the run reads the far node's predicate (run.hasSub): a positive has, where the run reads p
	}{{"has", p.Has, ks, run}, {"hasNot", p.HasNot, ks, false}, {"defHasNot", p.DefHasNot, valueK, false}, {"defHas", p.DefHas, valueK, false}} {
		for i := range hs.list {
			c.has(fmt.Sprintf("%s %s %d", where, hs.name, i), &hs.list[i], hs.at, hs.sub)
		}
	}
	return ks
}

// has checks an edge shape read from a node of kinds at.
func (c *checker) has(where string, h *HasEdge, at kindSet, sub bool) {
	decl := familyDecl(h.Fam)
	if l := decl.leaving(h.Adj); at&l == 0 {
		c.fail("S2", where, "family %s read %s leaves %s, the node is %s", FamilyName(h.Fam), adjName(h.Adj), l, at)
	}
	to := c.pred(where+" to", &h.To, sub, false)
	if r := decl.reached(h.Adj); to&r == 0 {
		c.fail("S2", where, "family %s read %s reaches %s, the node reached is %s", FamilyName(h.Fam), adjName(h.Adj), r, to)
	}
	c.edge(where, h.Fam, &h.Edge, false)
	if h.ToOwner {
		if at&^ownerK != 0 {
			c.fail("S2", where, "toOwner reads the owner of a node of kinds %s, some of which no callable owns", at)
		}
		if to&kinds(KindCallable) == 0 {
			c.fail("S2", where, "toOwner reaches the owning callable, the node reached is %s", to)
		}
	}
	if h.Eq != nil {
		// an attribute key is carried by some kinds only (S3, as for the attribute's own predicate): an end of no
		// carrier kind holds no value, and the equality never holds
		for _, e := range []struct {
			end, key string
			ks       kindSet
		}{{"from", h.Eq.From, at}, {"to", h.Eq.To, to}} {
			if a, err := keyAttrOf(e.key); err == nil && a != nil && e.ks&a.Carriers == 0 {
				c.fail("S3", where, "eq %s key %s (carried by %s) on %s", e.end, e.key, a.Carriers, e.ks)
			}
		}
	}
}

// edge checks an edge predicate against family f's columns (S4) and its narrowing's placement (S5).
func (c *checker) edge(where string, f graphaccess.Family, p *EdgePred, narrow bool) {
	decl := familyDecl(f)
	for _, ks := range [][]model.EdgeKind{p.Kinds, p.NotKinds} {
		for _, k := range ks {
			switch {
			case len(decl.Kinds) > 0:
				if !in(decl.Kinds, k) {
					c.fail("S4", where, "edge kind %s is not held by family %s", k, FamilyName(f))
				}
			case k.Implicit():
				c.fail("S4", where, "edge kind %s is implicit: never a row", k)
			case !in(decl.EdgeFamilies, k.Family()) || len(decl.EdgeFamilies) == 0:
				c.fail("S4", where, "edge kind %s (model family %s) is not held by family %s", k, k.Family(), FamilyName(f))
			}
		}
	}
	// control's Aux is a side only on a control-dependence edge: aux names a side, so it reads that kind alone
	if f == graphaccess.FamControl && len(p.Aux) > 0 && !slices.Equal(p.Kinds, []model.EdgeKind{model.EdgeCControlDep}) {
		c.fail("S4", where, "aux on family control names a deciding side: it needs edge kinds [CControlDep] alone")
	}
	if len(p.AuxEnd) > 0 && !decl.AuxEnd {
		c.fail("S4", where, "auxEnd on family %s, whose Aux holds no library end", FamilyName(f))
	}
	if p.Flag != Any && !decl.Flag {
		c.fail("S4", where, "flag on family %s, whose Flag column is not filled", FamilyName(f))
	}
	if len(p.Slot) > 0 && !decl.Slot {
		c.fail("S4", where, "slot on family %s, whose Slot column is not filled", FamilyName(f))
	}
	if p.Exact != Any && !decl.Compl {
		c.fail("S4", where, "exact on family %s, whose Compl column is not filled", FamilyName(f))
	}
	if p.Narrow != nil {
		if !narrow {
			c.fail("S5", where, "a narrowing where no rule's edge reads it")
		} else if !decl.Binds {
			c.fail("S5", where, "a narrowing on %s, which binds no call", FamilyName(f))
		}
	}
}

// queryNames are the family names and node-predicate field keys the set's queries name (the record holding
// table's held rows must each be named).
func (qs *QuerySet) queryNames() map[string]bool {
	out := map[string]bool{}
	var pred func(p *NodePred)
	has := func(h *HasEdge) {
		out[FamilyName(h.Fam)] = true
		if h.ToOwner {
			out["toOwner"] = true
		}
		if h.Eq != nil {
			out["eq"] = true
		}
		pred(&h.To)
	}
	pred = func(p *NodePred) {
		set := map[string]bool{"ops": len(p.Ops) > 0, "notOps": len(p.NotOps) > 0, "sources": len(p.Sources) > 0,
			"origin": p.Origin != Any, "origins": len(p.Origins) > 0, "merge": p.Merge != Any, "all": p.All != 0, "none": p.None != 0,
			"mem": len(p.Mem) > 0, "parts": len(p.Parts) > 0, "private": p.Private != Any, "carried": p.Carried != Any, "exits": len(p.Exits) > 0, "ownerEntry": p.OwnerEntry != Any,
			"ownerOpen": p.OwnerOpen != Any, "ownerLoop": p.OwnerLoop != Any, "yieldCall": p.YieldCall != Any, "repo": p.Repo != Any, "defOps": len(p.DefOps) > 0, "defNone": p.DefNone != 0,
			"defHasNot": len(p.DefHasNot) > 0, "defHas": len(p.DefHas) > 0, "iterSources": len(p.IterSources) > 0, "wiringEntry": p.WiringEntry != Any,
			"wiringEntries": len(p.WiringEntries) > 0, "wiringKinds": len(p.WiringKinds) > 0}
		for k, v := range set {
			if v {
				out[k] = true
			}
		}
		for i := range p.Attrs {
			out[p.Attrs[i].Attr.Name] = true
		}
		for i := range p.Names {
			out[p.Names[i].src.attr] = true // a name is its held attribute's keys
		}
		if p.Not != nil {
			out["not"] = true
			pred(p.Not)
		}
		for _, l := range [][]HasEdge{p.Has, p.HasNot, p.DefHasNot, p.DefHas} {
			for i := range l {
				has(&l[i])
			}
		}
	}
	for _, d := range qs.Descs {
		pred(&d.StartWhen)
		pred(&d.OtherwiseWhen)
		if d.OtherwiseUnless != nil {
			pred(d.OtherwiseUnless)
		}
		for i := range d.Rules {
			ru := &d.Rules[i]
			out[FamilyName(ru.Fam)] = true
			if ru.Edge.Narrow != nil {
				out["narrow"] = true // a narrowed call's stored types and its candidates' (subquery.go narrowedTypes)
			}
			pred(&ru.From)
			pred(&ru.To)
		}
		for i := range d.Ends {
			pred(&d.Ends[i].When)
		}
		for i := range d.Breaks {
			pred(&d.Breaks[i].When)
			if a := d.Breaks[i].FromAttr; a != nil {
				out[a.Name] = true // a break reads its reason from it
			}
			if d.Breaks[i].Below {
				out["below"] = true // the call decision reads the below run's record (belowcall.go)
			}
			for j := range d.Breaks[i].Candidates {
				cs := &d.Breaks[i].Candidates[j]
				out[FamilyName(cs.Fam)] = true
				pred(&cs.To)
			}
		}
	}
	for _, q := range qs.Subs {
		for i := range q.Hop {
			has(&q.Hop[i])
		}
	}
	return out
}

// steps checks candidate steps from nodes of kinds at against the schema and returns the kinds the last reaches.
func (c *checker) steps(where string, at kindSet, steps []CandidateStep) kindSet {
	for j := range steps {
		cs := &steps[j]
		sw := fmt.Sprintf("%s step %d (%s)", where, j, cs.Via)
		decl := familyDecl(cs.Fam)
		if l := decl.leaving(cs.Adj); at&l == 0 {
			rule := "S2"
			if j == 0 {
				rule = "S8"
			}
			c.fail(rule, sw, "family %s read %s leaves %s, the step starts at %s", FamilyName(cs.Fam), adjName(cs.Adj), l, at)
		}
		c.edge(sw, cs.Fam, &cs.Edge, false)
		to := c.pred(sw+" to", &cs.To, false, false)
		r := decl.reached(cs.Adj)
		if to&r == 0 {
			c.fail("S2", sw, "family %s read %s reaches %s, the node reached is %s", FamilyName(cs.Fam), adjName(cs.Adj), r, to)
		}
		at = to & r
	}
	return at
}

// opSchemaMeets reports whether some op of ops has a schema whose Source is in sources and whose Origin is in
// origins (empty lists: any).
func opSchemaMeets(ops []model.OpKind, sources []model.SourceKind, origins []model.OriginKind) bool {
	for _, op := range ops {
		sc, ok := model.OpSchemaOf(op)
		if ok && in(sources, sc.Source) && in(origins, sc.Origin) {
			return true
		}
	}
	return false
}
