package link

import (
	"bytes"
	"context"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// candRule is what the catalogue says of candidate c: a repository candidate has its body (RuleNone); a library
// candidate's rule is stated (its summary is complete), incomplete, or missing; key is the catalogue lookup made
// (zero for a repository candidate). A rule stating a form no stored row holds (catalog.Entry.Unstored, the
// decision derive across applies at a call) is RuleIncomplete — never stated whole. The rule's hops are derive
// across's, at each call through a repository interface's node (libraryRows), where the call's operands are known.
func candRule(cat *catalog.Catalog, c nodeCand) (state model.CandidateRule, key model.KeyHash) {
	if c.id.kind == model.LinkUnitRepo {
		return model.RuleNone, model.KeyHash{}
	}
	callee := catalog.Callee{Pkg: c.id.path, Recv: c.recv, Name: c.name}
	key = catalog.Key(callee.String())
	if cat == nil {
		return model.RuleMissing, key
	}
	for _, e := range cat.Lookup(callee) {
		if e.Summary == nil {
			continue
		}
		if len(e.Unstored()) > 0 || !e.Summary.Complete {
			return model.RuleIncomplete, key
		}
		return model.RuleStated, key
	}
	return model.RuleMissing, key
}

// candRules writes the rule states of portion p's candidates (in candidate order: cands[i] is candidate row i), and
// the catalogue lookups made, sorted by key with the digest each read.
func candRules(cat *catalog.Catalog, p *model.NodePortion, cands []nodeCand) [][]byte {
	lookups := map[model.KeyHash]model.KeyHash{}
	states := make([][]byte, len(cands))
	for i, c := range cands {
		state, key := candRule(cat, c)
		p.Candidates.Rule = append(p.Candidates.Rule, state)
		states[i] = []byte{byte(state)}
		if key != (model.KeyHash{}) && cat != nil {
			d := cat.Digest(key)
			lookups[key] = d
			states[i] = append(states[i], d[:]...)
		}
	}
	keys := make([]model.KeyHash, 0, len(lookups))
	for k := range lookups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return bytes.Compare(keys[i][:], keys[j][:]) < 0 })
	for _, k := range keys {
		p.Lookups.Key, p.Lookups.Digest = append(p.Lookups.Key, k), append(p.Lookups.Digest, lookups[k])
	}
	return states
}

// nodesHolds is what a nodes unit's output names that its reuse reads: its node portion.
func nodesHolds(out []byte) ([][32]byte, error) {
	o, err := readNodesOutput(out)
	if err != nil {
		return nil, err
	}
	return blobsHeld(o.Portion), nil
}

// nodesPresent reports whether a nodes unit's node portion is still in the store and every catalogue lookup its
// candidates' rules made has the digest the catalogue gives now (else the unit re-runs).
func nodesPresent(rd store.Reader, cat *catalog.Catalog) func([]byte) (run.ReuseCheck, error) {
	return func(out []byte) (run.ReuseCheck, error) {
		hs, err := nodesHolds(out)
		if err != nil {
			return run.ReuseCheck{}, err
		}
		ok, err := has(rd, hs)
		if err != nil || !ok {
			return run.GoneUnless(ok, hs), err
		}
		v, err := openPortions(context.Background(), rd, store.Addr(hs[0]))
		if err != nil {
			return run.ReuseCheck{}, err
		}
		c := run.Held(hs)
		if v.nodes == nil || !lookupsCurrent(cat, &v.nodes.Lookups) {
			c = run.StaleUnless(false)
		}
		return c, v.close()
	}
}
