package gql

import (
	"context"

	"github.com/corbulo-ai/scrinia/gql/callertest"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// callerTests are the tests found on the ways through function h, shaped from the one answer of the stored question
// caller-tests (gql/callertest); nil for a language whose callers are no accounts.
func (e *Engine) callerTests(ctx context.Context, h, language string) (any, error) {
	if language != "Solidity" {
		return (*obj)(nil), nil
	}
	st, err := storedStep(callertest.Query, []string{h}, false)
	if err != nil {
		return nil, err
	}
	s, err := e.rn.run(ctx, recipe{st})
	if err != nil {
		return nil, err
	}
	w := wrap(s)
	start := ""
	for i := range s.Nodes {
		if s.Nodes[i].Handle != h {
			continue
		}
		if attr(&s.Nodes[i], "callableKind") == "Constructor" {
			return (*obj)(nil), nil // it runs once, as the contract is deployed
		}
		start = s.Nodes[i].ID
	}
	library, err := e.rn.rd.CallSummaries(ctx, callertest.LibraryCalls(s))
	if err != nil {
		return nil, err
	}
	tree := callertest.Shape(s, start, library)
	return e.callerTestsOf(tree, w, s.Complete), nil
}

// callerTestsOf is tree, shaped of answer w, which is complete or not.
func (e *Engine) callerTestsOf(tree *callertest.Test, w *section, complete bool) *obj {
	o := newObj("CallerTests")
	o.vals["complete"], o.vals["text"] = complete && tree.Complete(), tree.String()
	o.vals["missing"] = append([]string{}, tree.Missing()...)
	o.vals["gaps"], o.vals["tree"], o.vals["neverReturns"] = e.gaps(w), (*obj)(nil), nil
	if tree.Found() {
		o.vals["tree"] = e.callerTest(tree, w)
	}
	if never := tree.NeverReturns(); never != nil && (complete || !*never) { // of an answer cut short, a way may be missing
		o.vals["neverReturns"] = *never
	}
	return o
}

func (e *Engine) callerTest(t *callertest.Test, w *section) *obj {
	o := newObj("CallerTest")
	o.vals["kind"], o.vals["why"], o.vals["looksAt"] = string(t.Kind), nilIfEmpty(t.Why), nilIfEmpty(t.Place)
	o.vals["form"], o.vals["whose"] = nilIfEmpty(string(t.Form)), nilIfEmpty(string(t.Whose))
	o.vals["operator"], o.vals["against"] = nilIfEmpty(t.Operator), nilIfEmpty(t.Against)
	o.vals["lets"], o.vals["toldApart"], o.vals["when"] = nil, nil, nil
	if t.Kind == callertest.CallerTest {
		o.vals["lets"], o.vals["toldApart"] = t.Lets, t.TellsApart
	}
	if t.Side != nil {
		o.vals["when"] = *t.Side
	}
	tests := make([]*obj, len(t.Tests))
	for i, c := range t.Tests {
		tests[i] = e.callerTest(c, w)
	}
	fields := []*obj{}
	for _, d := range t.Decls {
		if n, ok := w.byID[d]; ok {
			fields = append(fields, e.fieldRow(n, w))
		}
	}
	o.vals["tests"], o.vals["fields"] = tests, fields
	o.vals["place"], o.vals["condition"] = nil, (*obj)(nil)
	if n, ok := w.byID[t.Node]; ok {
		o.vals["place"] = nilIfEmpty(place(n))
		if n.Kind == query.NodePred {
			o.vals["condition"] = e.predicateRow(n, w)
		}
	}
	return o
}
