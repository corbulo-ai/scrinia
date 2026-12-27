package gql

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// notInput holds on a value no rule says is an input: where one is, the way back need go no further.
var notInput = map[string]any{"not": map[string]any{"inputSources": "@input-sources"}}

// outsideBase is what the object a value is read out of is: back over the operations that hand it on, to the package
// variable it comes from.
var outsideBase = map[string]any{"ask": "follow", "direction": "backward", "rules": []any{
	map[string]any{"via": "read out of", "family": "operand", "adj": "in", "from": notInput,
		"edge": map[string]any{"aux": []string{"RoleBase", "RoleFlow", "RoleStored"}}},
	map[string]any{"via": "the local's value", "family": "def-use", "adj": "in"},
	map[string]any{"via": "parameter ← argument", "family": "arg", "adj": "in"},
	map[string]any{"via": "variable", "family": "link", "adj": "in", "edge": map[string]any{"kinds": []string{"VGlobalRead"}}},
}, "ends": []any{map[string]any{"name": "target", "when": map[string]any{"ops": []string{"GlobalRead"}}}}}

// outsideValues are the nodes of behind, the way back from what a function returns, raises, writes or tests (stored query
// origins), whose value code outside the repository gives and no rule says where it has it from. It may be an input:
// a call of a library's function without a rule, a call on an object from outside that is not resolved, and what is read
// out of a variable from outside. A variable itself is one only where nothing says what it is: a library's own (io.EOF)
// is no input.
func (e *Engine) outsideValues(ctx context.Context, behind *section) ([]*query.Node, error) {
	unresolved := map[string]bool{}
	for _, b := range behind.Breaks {
		unresolved[b.At] = unresolved[b.At] || b.Kind == "open_dispatch"
	}
	var out, reads []*query.Node
	for i := range behind.Nodes {
		n := &behind.Nodes[i]
		if n.Kind != query.NodeValue || len(attrs(n, "inputSources")) > 0 {
			continue
		}
		switch op := attr(n, "op"); {
		case attr(n, "libGap") != "":
			if attr(n, "libGap") != "Runtime" && len(attrs(n, "libHop")) == 0 {
				out = append(out, n)
			}
		case op == "Call" && unresolved[n.ID] && attr(n, "internalCall") == "no" && len(n.CalleeNames()) == 0:
			out = append(out, n)
		case op == "FieldRead", op == "ElemRead", op == "GlobalRead" && attr(n, "opOpen") != "":
			reads = append(reads, n)
		}
	}
	if len(reads) == 0 {
		return out, nil
	}
	byID, hs := map[string]*query.Node{}, []string{}
	for _, n := range reads {
		byID[n.ID] = n
		hs = append(hs, n.Handle)
	}
	q, err := queryStep(outsideBase, hs, false)
	if err != nil {
		return nil, err
	}
	s, err := e.rn.run(ctx, recipe{q})
	if err != nil {
		return nil, err
	}
	bases := e.rn.wrap(s)
	declared := map[string]bool{} // the reads of a variable the repository declares
	for _, ed := range bases.Edges {
		for _, end := range [][2]string{{ed.From, ed.To}, {ed.To, ed.From}} {
			if d, ok := bases.byID[end[1]]; ok && d.Kind == query.NodeGlobal {
				declared[end[0]] = true
			}
		}
	}
	taken := map[string]bool{}
	for _, g := range bases.results() {
		if declared[g.ID] || len(attrs(g, "inputSources")) > 0 {
			continue
		}
		for _, k := range startsOf(g, bases) {
			if n := byID[bases.Query.Starts[k]]; n != nil && !taken[n.ID] {
				taken[n.ID] = true
				out = append(out, n)
			}
		}
	}
	return out, nil
}

// firstPlaces is how many places a gap that counts them names.
const firstPlaces = 5

// unruled is the gap that counts outsideValues and names the first places; none where there is none.
func (e *Engine) unruled(outside []*query.Node) []*obj {
	var at []string
	for _, n := range outside {
		at = append(at, place(n))
	}
	slices.Sort(at)
	if at = slices.Compact(at); len(at) == 0 {
		return nil
	}
	named, more := at, ""
	if len(at) > firstPlaces {
		named, more = at[:firstPlaces], fmt.Sprintf(" and %d more", len(at)-firstPlaces)
	}
	g := notRecorded(fmt.Sprintf("at %d place%s a library gives a value that comes to what this function returns, raises, writes or tests, "+
		"and no rule says where the library has it from: it may be an input (%s%s)", len(at), plural(len(at)), strings.Join(named, ", "), more))
	g.vals["kind"], g.vals["reason"] = "no_rule", "OutsideCode"
	if len(at) == 1 {
		g.vals["place"], g.vals["at"] = nilIfEmpty(at[0]), e.short(outside[0].Name)
	}
	return []*obj{g}
}
