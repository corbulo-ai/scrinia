package gql

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// advisories answers the stored advisories question: every place an advisory sits, the claim "an entry
// or route reaches it" decided for each place alone and the places grouped by verdict; reachable keeps one group.
func (e *Engine) advisories(ctx context.Context, a map[string]any) (any, error) {
	v := strArg(a, "reachable")
	if v == "" {
		// every place, in no verdict group: the start of the question (each row's reachable decides its own)
		f, err := findStep([]string{"callable", "unit", "generation"}, when{"advisories": map[string]any{"ge": 1}})
		if err != nil {
			return nil, err
		}
		return e.list(ctx, recipe{f}, "Affected", e.affectedRow)
	}
	key, ok := map[string]string{"Holds": query.Holds, "Refuted": query.Refuted, "Unresolved": query.Unresolved}[v]
	if !ok {
		return nil, refuse("reachable %q: give Holds, Refuted or Unresolved", v)
	}
	s, err := storedStep("advisories", nil, false)
	if err != nil {
		return nil, err
	}
	// a verdict no place has is a group the answer does not hold: no rows, never a refusal
	return e.list(ctx, recipe{s, {Do: doMembers, Args: []int{0}, Key: key, Optional: true}}, "Affected", e.affectedRow)
}

// affectedRow is one place advisories sit: a repository function whose call reaches them through its library summary,
// a library unit's node (placed, reached by no call), or the generation's (the advisories the graph holds no place
// for).
func (e *Engine) affectedRow(n *query.Node, s *section) *obj {
	o := newObj("Affected")
	o.vals["function"], o.vals["package"] = (*obj)(nil), nil
	switch n.Kind {
	case query.NodeCallable:
		o.vals["function"] = e.functionRow(n, s)
	case "unit":
		o.vals["package"] = n.Name
	}
	o.lazy["advisories"] = func(context.Context, call) (any, error) { return advisoriesOf(n) }
	h := n.Handle
	o.lazy["reachable"] = func(ctx context.Context, _ call) (any, error) { return e.verdict(ctx, "advisory-reachable", h) }
	o.lazy["path"] = func(ctx context.Context, _ call) (any, error) { return e.witnessPath(ctx, "advisory-reachable", h) }
	return o
}

// witnessPath is the places of the first trajectory that decided stored claim question name from h (its witness),
// in the order the answer states them: from the start back to the entry; none when no path decided it.
func (e *Engine) witnessPath(ctx context.Context, name, h string) ([]string, error) {
	st, err := storedStep(name, []string{h}, false)
	if err != nil {
		return nil, err
	}
	sec, _, err := e.answer(ctx, recipe{st}, "Verdict")
	if err != nil {
		return nil, err
	}
	out := []string{}
	if sec.Verdict == nil {
		return out, nil
	}
	for _, id := range sec.Verdict.Way {
		if m, ok := sec.byID[id]; ok {
			out = append(out, fmt.Sprintf("%s %s", e.short(strings.SplitN(m.Name, ":", 2)[0]), place(m)))
		}
	}
	return out, nil
}

// advisoriesOf are the advisories node n carries (its advisoryFact attributes, decoded strictly: one that does not
// decode is a defect of the stored fact).
func advisoriesOf(n *query.Node) ([]*obj, error) {
	out := []*obj{}
	for _, t := range attrs(n, "advisoryFact") {
		var f query.AdvisoryFact
		d := json.NewDecoder(bytes.NewReader([]byte(t)))
		d.DisallowUnknownFields()
		if err := d.Decode(&f); err != nil {
			return nil, defect("an advisory of %s does not decode: %v", n.ID, err)
		}
		a := newObj("Advisory")
		a.vals["ids"], a.vals["aliases"], a.vals["fixed"] = orEmpty(f.IDs), orEmpty(f.Aliases), orEmpty(f.Fixed)
		a.vals["module"], a.vals["version"] = f.Module, f.Version
		a.vals["severity"], a.vals["databaseSeverity"] = nilIfEmpty(f.Severity), nilIfEmpty(f.DatabaseSeverity)
		a.vals["package"], a.vals["symbol"], a.vals["absent"] = nilIfEmpty(f.Package), nilIfEmpty(f.Symbol), nilIfEmpty(f.Absent)
		a.vals["reach"], a.vals["via"] = nilIfEmpty(f.Reach), nilIfEmpty(f.Via)
		out = append(out, a)
	}
	return out, nil
}
