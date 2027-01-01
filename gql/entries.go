package gql

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// entries answers the generation's stored entry rows (query.Reader Entries), one each with the kind the row stores:
// of nil, the rows the arguments keep (kind, basis, in, and test code only when tests is given); of a function, every
// row naming it. Like programs and failures the rows are no nodes: the list is no answer of the session (no id, no
// groups, no within). A unit that failed states none of its entries: one gap
// each, but for a unit of data files, which has no function to enter by.
func (e *Engine) entries(ctx context.Context, a map[string]any, of *query.Node) (any, error) {
	all, err := e.rn.rd.Entries(ctx)
	if err != nil {
		return nil, fmt.Errorf("gql: the generation's entry rows: %w", err)
	}
	fs, err := e.rn.rd.Failures(ctx)
	if err != nil {
		return nil, fmt.Errorf("gql: the failed units, whose entries are not stated: %w", err)
	}
	kinds, bases, in, tests := listArg(a, "kind"), listArg(a, "basis"), strArg(a, "in"), boolArg(a, "tests") || of != nil
	var rows []query.Entry
	left := 0
	for _, r := range all {
		switch {
		case of != nil && (r.Handler == nil || r.Handler.ID != of.ID),
			len(kinds) > 0 && !slices.Contains(kinds, r.Kind),
			len(bases) > 0 && !slices.Contains(bases, r.Basis),
			!strings.HasPrefix(r.Path, in):
		case r.Test && !tests:
			left++
		default:
			rows = append(rows, r)
		}
	}
	gaps := make([]*obj, 0, len(fs))
	for _, f := range fs {
		if f.DataOnly {
			continue
		}
		g := newObj("Gap")
		g.vals["kind"], g.vals["reason"], g.vals["place"], g.vals["at"] = "absent", f.Reason, nil, nil
		g.vals["read"] = "the entries of " + f.Unit + ", a unit that failed (" + f.Step + ")"
		gaps = append(gaps, g)
	}
	if of == nil && (len(kinds) == 0 || slices.Contains(kinds, "HTTPRoute")) {
		g, err := e.unreadRoutes(ctx, in)
		if err != nil {
			return nil, err
		}
		if g != nil {
			gaps = append(gaps, g)
		}
		own, err := ownRoutes(true, "", "", in)
		if err != nil {
			return nil, err
		}
		ns, err := e.nodesOf(ctx, own)
		if err != nil {
			return nil, err
		}
		if len(ns) > 0 {
			g = newObj("Gap")
			g.vals["kind"], g.vals["reason"], g.vals["place"], g.vals["at"] = "no_rule", "NotBuilt", place(ns[0]), nil
			g.vals["read"] = fmt.Sprintf("%d routes registered with a router of the program's own are not entries here: ask `routes`", len(ns))
			gaps = append(gaps, g)
		}
	}
	o := pagedList("EntryList", rows, gaps, e.entryRow)
	o.vals["testCodeLeftOut"] = left
	return o, nil
}

func (e *Engine) entryRow(r query.Entry) *obj {
	o := newObj("Entry")
	place := r.Path // a row no body states and no function is named by has its file alone
	if r.Line > 0 {
		place = fmt.Sprintf("%s:%d", r.Path, r.Line)
	}
	o.vals["kind"], o.vals["place"], o.vals["basis"], o.vals["exact"] = r.Kind, place, r.Basis, r.Exact
	o.vals["method"], o.vals["open"], o.vals["path"], o.vals["concurrent"], o.vals["handler"] = nilIfEmpty(r.Method), nilIfEmpty(r.Open), nil, nil, nil
	if r.Keyed {
		o.vals["path"] = r.Key
	}
	if r.Concurrent != nil {
		o.vals["concurrent"] = *r.Concurrent
	}
	if r.Handler != nil {
		o.vals["handler"] = e.functionRow(r.Handler, nil)
	}
	return o
}
