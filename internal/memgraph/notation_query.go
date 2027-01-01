package memgraph

import (
	"encoding/json"
	"fmt"
	"path"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// query decodes the query named n (memoised; an extends cycle is an error).
func (d *decoder) query(n string) (*Desc, error) {
	if q, ok := d.qs.Descs[n]; ok {
		d.readAll(q.reads)
		return q, nil
	}
	var desc *Desc
	reads, err := d.collect(func() (err error) {
		desc, err = d.queryOnce(n)
		return err
	})
	if err != nil {
		return nil, err
	}
	desc.reads = reads
	return desc, nil
}

// queryOnce decodes the query named n, not decoded before (query).
func (d *decoder) queryOnce(n string) (*Desc, error) {
	f, ok := d.qs.files[n]
	if !ok || n == commonFile {
		return nil, fmt.Errorf("memgraph: no query file %s.json", n)
	}
	if d.busy[n] {
		return nil, fmt.Errorf("memgraph: query file %s.json: it extends or asks itself", n)
	}
	d.busy[n] = true
	defer delete(d.busy, n)
	s := scope{d: d, defs: f}
	desc := &Desc{}
	if f.Extends != "" {
		base, err := d.query(f.Extends)
		if err != nil {
			return nil, err
		}
		if (f.Ask != "" && query.Ask(f.Ask) != query.AskFollow) || f.Direction != "" || len(f.Rules) > 0 || len(f.Ends) > 0 ||
			len(f.Breaks) > 0 || f.Otherwise != nil || f.Start != nil {
			return nil, s.errf("a query that extends %s states only rules+, ends+, breaks+, set, narrow and ask follow", f.Extends)
		}
		*desc = *base
		desc.Rules = append([]Rule{}, base.Rules...)
		desc.Ends = append([]EndRule{}, base.Ends...)
		desc.Breaks = slices.Clone(base.Breaks)
		desc.Endless = base.Endless && len(f.RulesPlus) == 0
		desc.Content = base.Content || f.Content
		if f.Lanes != nil {
			return nil, s.errf("a query that extends %s takes its lanes", f.Extends)
		}
		s.lanes = d.qs.Lanes[f.Extends] // before ends+: an added end may name the extended query's lanes
		if len(f.LanesPlus) > 0 {
			if err := s.addLanes(desc, f.Extends, f.LanesPlus); err != nil {
				return nil, err
			}
		}
		if err := s.settle(desc, f.Settled); err != nil {
			return nil, err
		}
		if err := s.items(f.EndsPlus, "ends+", func(s scope, it json.RawMessage) error {
			e, err := s.end(it)
			desc.Ends = append(desc.Ends, e)
			return err
		}); err != nil {
			return nil, err
		}
		if err := s.items(f.BreaksPlus, "breaks+", func(s scope, it json.RawMessage) error {
			b, err := s.brk(it)
			desc.Breaks = append(desc.Breaks, b)
			return err
		}); err != nil {
			return nil, err
		}
		if f.Ask != "" {
			desc.Ask, desc.Base = query.AskFollow, base.question() // a user's follow built on a written query (UserQuery)
		}
	} else {
		if len(f.RulesPlus) > 0 || len(f.EndsPlus) > 0 || len(f.BreaksPlus) > 0 || len(f.Set) > 0 || len(f.LanesPlus) > 0 || len(f.Settled) > 0 {
			return nil, s.errf("breaks+, rules+, lanes+, ends+, set and settled need extends")
		}
		switch query.Ask(f.Ask) {
		case query.AskOrigins, query.AskReach, query.AskRoutes, query.AskGuards, query.AskFollow:
			desc.Ask = query.Ask(f.Ask)
		case query.AskFind:
			if err := s.find(f); err != nil {
				return nil, err
			}
			desc.Ask = query.AskFind
		default:
			return nil, s.errf("ask %q is not find, follow, origins, reach, routes or guards", f.Ask)
		}
		switch query.Direction(f.Direction) {
		case query.Backward, query.Forward:
			desc.Direction = query.Direction(f.Direction)
		case "":
			if desc.Ask != query.AskFind {
				return nil, s.errf("direction %q is not backward or forward", f.Direction)
			}
		default:
			return nil, s.errf("direction %q is not backward or forward", f.Direction)
		}
		desc.MatchSites, desc.Content, desc.StartsApart = f.MatchSites, f.Content, f.StartsApart
		if len(f.Lanes) > 0 && f.Lanes[0] != "value" {
			return nil, s.errf("lanes: the first lane is value (the fact's own)")
		}
		s.lanes = append([]string{"value"}, tail(f.Lanes)...)
		var err error
		if desc.Last, err = s.laneList(f.Last); err != nil {
			return nil, err
		}
		if desc.NodeKinds, err = s.kindNames(f.NodeKinds, "nodeKinds"); err != nil {
			return nil, err
		}
		if f.Start != nil {
			if desc.StartKinds, err = s.kindNames(f.Start.Kinds, "start.kinds"); err != nil {
				return nil, err
			}
			if desc.StartWhen, err = s.pred(f.Start.When); err != nil {
				return nil, err
			}
		}
		if f.Scope != nil {
			desc.Scope = *f.Scope
		}
		if desc.Rules, err = s.rules(f.Rules); err != nil {
			return nil, err
		}
		if err := s.items(f.Ends, "ends", func(s scope, it json.RawMessage) error {
			e, err := s.end(it)
			desc.Ends = append(desc.Ends, e)
			return err
		}); err != nil {
			return nil, err
		}
		if err := s.items(f.Breaks, "breaks", func(s scope, it json.RawMessage) error {
			b, err := s.brk(it)
			desc.Breaks = append(desc.Breaks, b)
			return err
		}); err != nil {
			return nil, err
		}
		if f.Otherwise != nil {
			if f.Otherwise.Kind == "" {
				return nil, s.errf("otherwise: kind is required")
			}
			desc.Otherwise, desc.Endless = f.Otherwise.Kind, f.Otherwise.Endless
			if desc.OtherwiseInLanes, err = s.laneList(f.Otherwise.InLanes); err != nil {
				return nil, err
			}
			if desc.OtherwiseWhen, err = s.pred(f.Otherwise.When); err != nil {
				return nil, err
			}
			if f.Otherwise.Unless != nil {
				u, err := s.pred(f.Otherwise.Unless)
				if err != nil {
					return nil, err
				}
				desc.OtherwiseUnless = &u
			}
		}
	}
	desc.Name, desc.Hash, desc.written = n, f.hash, f.hash
	plus, err := s.rules(f.RulesPlus)
	if err != nil {
		return nil, err
	}
	desc.Rules = append(desc.Rules, plus...)
	if err := s.applySet(desc, f.Set); err != nil {
		return nil, err
	}
	if f.Narrow != nil {
		if err := s.narrow(desc, f.Narrow); err != nil {
			return nil, err
		}
	}
	if err := s.paths(desc, f); err != nil {
		return nil, err
	}
	if _, perSource := query.PerSourceKey(desc.Trajectories); !perSource {
		for i := range desc.Ends {
			if desc.Ends[i].Past {
				// a start is one fact for every start's walk: only a per-source answer reads whether a source's own
				// walk reaches a start again in a step
				return nil, s.errf("end %s is stated past: it is read per source (trajectories %s<end>)", desc.Ends[i].Name, query.GroupPerSourceOf)
			}
		}
	}
	if f.StartArgument != nil {
		if *f.StartArgument < 0 {
			return nil, s.errf("startArgument %d: arguments count from 0", *f.StartArgument)
		}
		if desc.Ask == query.AskFind {
			return nil, s.errf("startArgument: a find takes no start")
		}
		desc.StartArgument = f.StartArgument
	}
	if f.StartOperand != nil {
		if *f.StartOperand < 0 || f.StartArgument != nil || desc.Ask == query.AskFind {
			return nil, s.errf("startOperand %d: a slot from 0, on a query with starts and no startArgument", *f.StartOperand)
		}
		desc.StartOperand = f.StartOperand
	}
	for _, e := range f.KeepEnds {
		if _, ok := endNames[e]; !ok {
			return nil, s.errf("keepEnds: %q is no end name", e)
		}
	}
	desc.KeepEnds = f.KeepEnds
	for _, e := range f.StopUnlessEnds {
		if _, ok := endNames[e]; !ok {
			return nil, s.errf("stopUnlessEnds: %q is no end name", e)
		}
	}
	if len(f.StopUnlessEnds) > 0 {
		desc.StopUnlessEnds = f.StopUnlessEnds
	}
	if f.StopPastStarts {
		desc.StopPastStarts = true // a query extending one that sets it keeps it (*desc = *base)
	}
	if f.StopAtBreak {
		desc.StopAtBreak = true
	}
	if f.Content {
		desc.Content = true // also of a query that extends one asked of the start values themselves
	}
	if f.StartsApart {
		desc.StartsApart = true
	}
	if f.StartsAsOne {
		if desc.Ask != query.AskFollow || desc.StartsApart || desc.Trajectories != "" {
			return nil, s.errf("startsAsOne: a follow with no trajectories whose starts are not told apart")
		}
		desc.StartsAsOne = true
	}
	if f.Contents {
		desc.Contents = true
	}
	if err := s.flow(desc, f); err != nil {
		return nil, err
	}
	if f.ResultsOnly {
		// a per-source answer reads its starts and ends (the sinks) from the run's record, not the answer's paths
		if _, perSource := query.PerSourceKey(desc.Trajectories); desc.Ask != query.AskFollow || desc.Trajectories != "" && !perSource || desc.Claim != "" {
			return nil, s.errf("resultsOnly: a follow with no trajectories but per-source and no claim (they read the paths it leaves out)")
		}
		desc.ResultsOnly = true
	}
	if f.FirstBreaks {
		if !f.ResultsOnly {
			return nil, s.errf("firstBreaks: a follow for its results only")
		}
		desc.FirstBreaks = true
	}
	if f.Kept != "" {
		i := slices.Index(f.Lanes, f.Kept)
		if i <= 0 {
			return nil, s.errf("kept: %q is no lane of the query's own beside the starts'", f.Kept)
		}
		desc.KeptLane = uint8(i)
		if why := keepable(desc); why != "" {
			return nil, s.errf("kept: %s", why)
		}
	}
	if f.MatchesOnly {
		if desc.Ask != query.AskFind {
			return nil, s.errf("matchesOnly: a find (a follow's undecided nodes are its trajectories' breaks)")
		}
		desc.MatchesOnly = true
	}
	if len(f.Group) > 0 {
		if desc.Ask != query.AskFind {
			return nil, s.errf("group: a find's matches are grouped (a follow's answer is grouped by Reader.Group)")
		}
		g, err := s.findGroup(f.Group)
		if err != nil {
			return nil, err
		}
		desc.Group = g
	}
	if f.StartSubject {
		if f.StartArgument != nil || f.StartOperand != nil || f.StartEntry || desc.Ask == query.AskFind {
			return nil, s.errf("startSubject: a query with starts and no startArgument, startOperand or startEntry")
		}
		desc.StartSubject = true
	}
	if f.StartFailing {
		if f.StartArgument != nil || f.StartOperand != nil || f.StartSubject || f.StartEntry || desc.Ask == query.AskFind {
			return nil, s.errf("startFailing: a query with starts and no startArgument, startOperand, startSubject or startEntry")
		}
		desc.StartFailing = true
	}
	if f.StartEntry {
		if f.StartArgument != nil || f.StartOperand != nil || desc.Ask == query.AskFind {
			return nil, s.errf("startEntry: a query with starts and no startArgument or startOperand")
		}
		desc.StartEntry = true
	}
	d.qs.Lanes[n] = s.lanes
	d.qs.Descs[n] = desc
	return desc, nil
}

// flow decodes what an origins or reach question's file states its flow is asked for (query.Flow): a barrier, or the
// whole answer with its reason. Either is an origins or reach question's alone, and the whole answer excludes a
// barrier and every stop (each states sinks).
func (s scope) flow(desc *Desc, f *qFile) error {
	if len(f.Barrier) == 0 && f.All == "" {
		return nil // a query extending one keeps what it states (*desc = *base)
	}
	if !desc.flowQuestion() {
		return s.errf("barrier and all state an origins or reach question's flow (ask %s)", desc.Ask)
	}
	if len(f.Barrier) > 0 {
		b, err := s.pred(f.Barrier)
		if err != nil {
			return err
		}
		desc.Barrier, desc.BarrierText = &b, string(f.Barrier)
	}
	if f.All != "" {
		desc.All = f.All
	}
	if desc.All != "" && (desc.Barrier != nil || len(desc.StopUnlessEnds) > 0 || desc.StopAtBreak || desc.StopPastStarts) {
		return s.errf("all states the whole answer: no barrier, stopUnlessEnds, stopAtBreak or stopPastStarts beside it")
	}
	return nil
}

// find checks a find's file: kinds and attribute predicates with no start node, so it states its
// start (kinds, and a predicate) and nothing a traversal reads.
func (s scope) find(f *qFile) error {
	if f.Start == nil || len(f.Start.Kinds) == 0 {
		return s.errf("a find states start.kinds")
	}
	if f.Direction != "" || f.MatchSites || f.Content || f.StartsApart || f.StartsAsOne || len(f.Lanes) > 0 || len(f.NodeKinds) > 0 || f.Scope != nil || len(f.Rules) > 0 ||
		len(f.Ends) > 0 || len(f.Breaks) > 0 || f.Otherwise != nil || f.Narrow != nil {
		return s.errf("a find states only its start (kinds and when): no direction, matchSites, lanes, nodeKinds, scope, " +
			"rules, ends, breaks, otherwise or narrow")
	}
	return nil
}

// narrow decodes a query's narrowing into desc: its scope (on a query with none of its own), node kinds, edge kinds
// (each the via of one of its rules) and attribute predicate.
func (s scope) narrow(desc *Desc, nw *qNarrow) error {
	if nw.Scope != nil {
		if len(desc.Scope.Packages)+len(desc.Scope.Files)+len(desc.Scope.Functions) > 0 {
			return s.errf("narrow.scope: the query has a scope of its own")
		}
		desc.Scope = *nw.Scope
	}
	var err error
	// An extended query's vias are its base's, which every user's query built on it shares (UserQuery): copied
	// before any is added.
	desc.Narrow.Vias = append([]string(nil), desc.Narrow.Vias...)
	if desc.Narrow.Kinds, err = s.kindNames(nw.NodeKinds, "narrow.nodeKinds"); err != nil {
		return err
	}
	for _, via := range nw.EdgeKinds {
		found := false
		for i := range desc.Rules {
			found = found || desc.Rules[i].Via == via
		}
		if !found {
			return s.errf("narrow.edgeKinds: %q is the via of no rule", via)
		}
		desc.Narrow.Vias = append(desc.Narrow.Vias, via)
	}
	if len(nw.Where) > 0 {
		w, err := s.pred(nw.Where)
		if err != nil {
			return err
		}
		desc.Narrow.Where, desc.Narrow.WhereText = &w, string(nw.Where)
	}
	return nil
}

// paths decodes a follow's trajectories and claim (query/path.go): a claim reads the end its verdict names, which the
// query must state, and groups the answer by end unless it names start-end.
func (s scope) paths(desc *Desc, f *qFile) error {
	if f.Trajectories == "" && f.Claim == "" {
		return nil // a query extending a path question keeps its trajectories and claim
	}
	if desc.Ask != query.AskFollow {
		return s.errf("trajectories and claim are a follow's (ask %s)", desc.Ask)
	}
	focus, cohort := query.CohortKey(f.Trajectories)
	nearest, isNearest := query.NearestKey(f.Trajectories)
	sinks, perSource := query.PerSourceKey(f.Trajectories)
	switch {
	case f.Trajectories == "", f.Trajectories == query.GroupEnd, f.Trajectories == query.GroupStartEnd, cohort:
	case isNearest:
		focus = nearest
	case perSource:
		focus = sinks
	case f.Trajectories == query.GroupVerdict:
		if f.Claim == "" {
			return s.errf("trajectories %s groups the starts by their verdict on a claim: state the claim", f.Trajectories)
		}
	default:
		return s.errf("trajectories %q is not %s, %s, %s, %s or %s<end>, nor %s<end>", f.Trajectories, query.GroupEnd, query.GroupStartEnd,
			query.GroupCohort, query.GroupVerdict, query.GroupNearestOf, query.GroupPerSourceOf)
	}
	if _, ok := endNames[focus]; focus != "" && !ok {
		return s.errf("trajectories %s: %q is no end name", f.Trajectories, focus)
	}
	if (cohort || isNearest || perSource) && f.Claim != "" {
		return s.errf("a claim reads trajectories by end, not cohorts: trajectories %s with claim %s", f.Trajectories, f.Claim)
	}
	desc.Trajectories = f.Trajectories
	if f.Claim == "" {
		return nil
	}
	end, err := query.ClaimEnd(query.Claim(f.Claim))
	if err != nil {
		return s.errf("%v", err)
	}
	stated := false
	for i := range desc.Ends {
		stated = stated || desc.Ends[i].Name == end
	}
	if !stated {
		return s.errf("claim %s reads the end %s: the query states none", f.Claim, end)
	}
	desc.Claim, desc.IfReturns, desc.Here = query.Claim(f.Claim), f.IfReturns, f.Here
	for _, a := range f.Assume {
		if !query.Assumption(a).Valid() {
			return s.errf("assume %q: no such assumption (%s)", a, query.AssumeOutsideReturns)
		}
		desc.Assume = append(desc.Assume, query.Assumption(a))
	}
	if desc.Trajectories == "" {
		desc.Trajectories = query.GroupEnd
	}
	return nil
}

func tail(xs []string) []string {
	if len(xs) == 0 {
		return nil
	}
	return xs[1:]
}

// subQuery decodes common's sub-query of the given name (memoised: one value per name).
func (d *decoder) subQuery(n string) (*SubQuery, error) {
	if q, ok := d.qs.Subs[n]; ok {
		d.readAll(q.reads)
		return q, nil
	}
	var q *SubQuery
	reads, err := d.collect(func() (err error) {
		q, err = d.subQueryOnce(n)
		return err
	})
	if err != nil {
		return nil, err
	}
	q.reads = reads
	return q, nil
}

// subQueryOnce decodes common's sub-query of the given name, not decoded before (subQuery).
func (d *decoder) subQueryOnce(n string) (*SubQuery, error) {
	c, ok := d.qs.files[commonFile]
	if !ok {
		return nil, fmt.Errorf("memgraph: sub-query %q: no %s.json", n, commonFile)
	}
	sq, ok := c.SubQueries[n]
	if !ok {
		return nil, fmt.Errorf("memgraph: no sub-query %q in %s.json", n, commonFile)
	}
	key := "sub:" + n
	if d.busy[key] {
		return nil, fmt.Errorf("memgraph: sub-query %q asks itself", n)
	}
	d.busy[key] = true
	defer delete(d.busy, key)
	if sq.Record != "" {
		if sq.Record != recordValueFlow || sq.Query != "" || len(sq.Hop) > 0 || sq.StoredCallers {
			return nil, fmt.Errorf("memgraph: sub-query %q: a record answers %q only, with no query, hop or stored callers", n, recordValueFlow)
		}
		q := &SubQuery{Record: sq.Record}
		d.qs.Subs[n] = q
		return q, nil
	}
	desc, err := d.query(sq.Query)
	if err != nil {
		return nil, fmt.Errorf("memgraph: sub-query %q: %w", n, err)
	}
	s := scope{d: d, defs: c}
	q := &SubQuery{Desc: desc, StoredCallers: sq.StoredCallers}
	for _, h := range sq.Hop {
		e, err := s.has(h)
		if err != nil {
			return nil, fmt.Errorf("memgraph: sub-query %q hop: %w", n, err)
		}
		q.Hop = append(q.Hop, e)
		q.ByName = q.ByName || e.To.ByName
	}
	q.ByName = q.ByName || descByName(desc)
	d.qs.Subs[n] = q
	return q, nil
}

// fileName is the query file of a written query, for messages.
func fileName(n string) string { return path.Join("queries", n+".json") }
