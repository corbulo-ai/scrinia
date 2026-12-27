package ported

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// correctedText prints what a corrected rule states of its results in the oracle file's notation: per group of
// results one clause — "from <inputs> derived", "external <Source>", "nil always", "made" — or "gap" for a rule that
// is not the whole boundary.
func correctedText(s *c.Summary, before *c.Summary) string {
	if !s.Complete {
		return "gap"
	}
	join := func(rs []uint8) string {
		var out []string
		for _, r := range rs {
			out = append(out, endpointText(c.Res(r)))
		}
		return strings.Join(out, ", ")
	}
	var clauses []string
	// flows added by the correction, grouped by their sources
	var flowOrder []string
	bySources := map[string][]uint8{}
	froms := map[uint8][]string{}
	for _, f := range s.Flows[len(before.Flows):] {
		if f.To.Kind == model.PositionResult {
			froms[f.To.Index] = append(froms[f.To.Index], endpointText(f.From))
		}
	}
	for r := uint8(0); r < s.NResults; r++ {
		if len(froms[r]) == 0 {
			continue
		}
		k := strings.Join(froms[r], ", ")
		if _, ok := bySources[k]; !ok {
			flowOrder = append(flowOrder, k)
		}
		bySources[k] = append(bySources[k], r)
	}
	for _, k := range flowOrder {
		clauses = append(clauses, join(bySources[k])+" from "+k+" derived")
	}
	var srcOrder []model.InputSource
	bySource := map[model.InputSource][]uint8{}
	for _, x := range s.Externals {
		if _, ok := bySource[x.Source]; !ok {
			srcOrder = append(srcOrder, x.Source)
		}
		bySource[x.Source] = append(bySource[x.Source], x.To.Index)
	}
	for _, src := range srcOrder {
		clauses = append(clauses, join(bySource[src])+" external "+src.String())
	}
	for _, r := range s.Results[len(before.Results):] {
		word := "made"
		if r.Nil == c.NilAlways {
			word = "nil always"
		}
		clauses = append(clauses, endpointText(c.Res(r.Slot))+" "+word)
	}
	return strings.Join(clauses, "; ")
}

// Every corrected rule has an oracle line read from the library source saying what it now states — the correction on
// an old record, the record itself once read again — and no ported rule marked complete leaves a result unstated
// (the catalogue refuses one).
func TestResultOracles(t *testing.T) {
	raw, err := os.ReadFile("testdata/result_oracles.txt")
	require.NoError(t, err)
	want := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.SplitN(line, "|", 3)
		require.Len(t, f, 3, line)
		require.NotEmpty(t, f[2], "%s: an oracle line cites the library lines", f[0])
		want[f[0]] = f[1]
	}
	recs, err := Records()
	require.NoError(t, err)
	p, err := Load()
	require.NoError(t, err)
	_, err = c.New(p)
	require.NoError(t, err)
	got := map[string]string{}
	for i, e := range p.Entries {
		fix, ok := resultCorrections[e.Callee]
		if !ok {
			continue
		}
		require.NotNil(t, e.Summary, e.Callee.String())
		// what the correction adds: itself applied to an empty summary of the rule's shape
		added := &c.Summary{NResults: e.Summary.NResults, Complete: true}
		fix.apply(added)
		got[e.Callee.String()] = correctedText(added, &c.Summary{})
		if !reread(recs[i]) {
			require.Equal(t, added.Complete, e.Summary.Complete, e.Callee.String())
			require.Contains(t, e.Source, fix.source, e.Callee.String())
			continue
		}
		// a record read again states the oracle line itself: everything the correction would add is in it
		if !added.Complete {
			require.False(t, e.Summary.Complete, "%s: the gap is stated", e.Callee)
		}
		for _, f := range added.Flows {
			require.Contains(t, e.Summary.Flows, f, "%s: the re-read states the oracle's flow", e.Callee)
		}
		for _, x := range added.Externals {
			require.Contains(t, e.Summary.Externals, x, "%s: the re-read states the oracle's external", e.Callee)
		}
		for _, r := range added.Results {
			stated := false
			for _, have := range e.Summary.Results {
				stated = stated || have.Slot == r.Slot && have.Nil == r.Nil
			}
			require.True(t, stated, "%s: the re-read states result %d", e.Callee, r.Slot)
		}
	}
	require.Len(t, got, len(resultCorrections), "a correction of a callee the tables do not have")
	require.Equal(t, want, got)
}

// The corrected rules state what their oracle lines say: Unmarshal writes what its second argument points at and
// never its data; Marshal's bytes may be nil.
func TestRuleOracles(t *testing.T) {
	raw, err := os.ReadFile("testdata/rule_oracles.txt")
	require.NoError(t, err)
	want := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.SplitN(line, "|", 4)
		require.Len(t, f, 4, line)
		require.NotEmpty(t, f[3], "%s: an oracle line cites the library lines", f[0])
		want[f[0]] = f[2]
	}
	recs, err := Records()
	require.NoError(t, err)
	p, err := Load()
	require.NoError(t, err)
	got := map[string]string{}
	for i, e := range p.Entries {
		if _, ok := want[e.Callee.String()]; !ok {
			continue
		}
		var parts []string
		written := map[c.Endpoint]bool{}
		for _, w := range e.Summary.Writes {
			written[w] = true
		}
		if reread(recs[i]) { // a write from an input is stated as its flow (the hunters' card)
			for _, f := range e.Summary.Flows {
				if f.To.Kind == model.PositionArg || f.To.Kind == model.PositionReceiver {
					written[c.Endpoint{Kind: f.To.Kind, Index: f.To.Index}] = true
				}
			}
		}
		for _, w := range []c.Endpoint{c.Recv(), c.Arg(0), c.Arg(1), c.Arg(2)} {
			if written[w] {
				parts = append(parts, "writes "+endpointText(w))
			}
		}
		for slot := uint8(0); slot < e.Summary.NResults; slot++ {
			maybe := reread(recs[i]) // a re-read never says "maybe": a slot it does not say never nil of may be nil
			for _, r := range e.Summary.Results {
				if r.Slot == slot {
					maybe = r.Nil == c.NilMaybe || reread(recs[i]) && r.Nil != c.NilNever
				}
			}
			named := endpointText(c.Res(slot)) + " may be nil"
			if maybe && strings.Contains(want[e.Callee.String()], named) {
				parts = append(parts, named)
			}
		}
		got[e.Callee.String()] = strings.Join(parts, "; ")
		if fix, ok := ruleCorrections[e.Callee]; ok && !reread(recs[i]) {
			require.Contains(t, e.Source, fix.source)
		}
		if fix, ok := formCorrections[e.Callee]; ok {
			require.Contains(t, e.Source, fix.source)
		}
	}
	require.Equal(t, want, got)
	um := p.Entries[0]
	for _, e := range p.Entries {
		if e.Callee == c.Fn("encoding/json", "Unmarshal") {
			um = e
		}
	}
	for _, f := range um.Summary.Flows {
		require.False(t, f.To.Kind == model.PositionArg && f.To.Index == 0, "nothing reaches the memory of data")
	}
}
