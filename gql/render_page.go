package gql

import (
	"fmt"
	"slices"
	"strings"
)

// notKnown says, for the first line of a list asked with then, of how many of its rows the answer is not known: the rows that are would
// else be read as the whole.
func notKnown(p *out, total int, gonePast bool) string {
	var s strings.Builder
	for _, k := range p.keys {
		cs, _ := p.vals[k].([]*out)
		if p.name[k] != "then" {
			continue
		}
		for _, c := range cs {
			if c.vals["key"] != "Unresolved" {
				continue
			}
			n, _ := c.vals["count"].(int)
			fmt.Fprintf(&s, " · %s: NOT KNOWN for %d of %d, which is no \"no\"; `rows { gaps }` under Unresolved says why", k, n, total)
			if gonePast {
				s.WriteString("; where that is a function that was passed, ask that one row with intoPassed: true")
			}
		}
	}
	return s.String()
}

// page writes a list: its header, cohorts, groups, gaps, then its rows.
func (w *textWriter) page(key string, p *out, ind int, nested bool) {
	id := str(p.vals["answer"])
	status := "INCOMPLETE"
	if b, _ := p.vals["complete"].(bool); b {
		status = "complete"
	}
	if only, ok := p.vals[otherModulesUnasked].([]string); ok {
		status = "complete for this repository; only another module could add to it: " + strings.Join(only, ", ")
	}
	total, _ := p.vals["total"].(int)
	head := fmt.Sprintf("%s → %s · %d · %s", key, id, total, status)
	if places, ok := p.vals["places"].(int); ok && places != total {
		head += fmt.Sprintf(" · %d places: a call in a finally block has a row for each way into it", places)
	}
	head += notKnown(p, total, w.e.views[id].gonePast)
	w.line(ind, "%s", head)
	for _, k := range p.keys {
		if cs, ok := p.vals[k].([]*out); ok && (p.name[k] == "cohorts" || p.name[k] == "then") {
			w.cohorts(k, cs, ind)
		}
	}
	for _, k := range p.keys {
		gs, ok := p.vals[k].([]*out)
		if !ok || p.name[k] != "groups" {
			continue
		}
		var parts []string
		for _, g := range gs {
			part := fmt.Sprintf("%s %s", str(g.vals["key"]), str(g.vals["count"]))
			if id := str(g.vals["answer"]); id != "" {
				part += " (" + id + ")"
			}
			parts = append(parts, part)
		}
		by := w.e.views[id].groupBy
		if by == "" {
			by = "key"
		}
		s := strings.Join(parts, ", ")
		if s == "" {
			s = "—"
		}
		if all := w.e.views[id].groups; len(gs) < all {
			by += fmt.Sprintf(" (the largest %d of %d)", len(gs), all)
		}
		w.line(ind+1, "by %s: %s", by, s)
	}
	rows, _ := p.vals["rows"].([]*out)
	gaps, _ := p.vals["gaps"].([]*out)
	if areUses(rows) { // a type has two such lists for each field: what stands in one is not said again in the next
		w.newGaps(gaps, ind, nested)
	} else {
		w.gaps(gaps, ind, nested)
	}
	// a list's own answers beside its rows (relations): each written as a value of the list
	for _, k := range p.keys {
		if r, ok := p.vals[k].(*out); ok && r != nil && p.name[k] == "relations" {
			w.value(k, r, ind+1)
		}
	}
	for _, k := range p.keys {
		if fs, ok := p.vals[k].([]*out); ok && p.name[k] == "inherited" {
			w.line(ind+1, "%s: %d functions of libraries, whose code is not in the graph", k, len(fs))
			for _, f := range fs {
				lab, used := label(f)
				w.line(ind+2, "- %s", lab)
				w.rest(f, used, ind+3)
			}
		}
	}
	v := w.e.views[id]
	if len(rows) > 0 && rows[0].typ == "Condition" && anyFalse(rows) {
		// the conditions that must be true, one per line; those that must be false (sibling branches not taken)
		// together on one line, as written
		var falses []string
		for i, r := range rows {
			if b, ok := r.vals["when"].(bool); ok && !b {
				src := strings.TrimSpace(strings.TrimRight(str(r.vals["source"]), "{ "))
				pl := str(r.vals["place"])
				falses = append(falses, fmt.Sprintf("%s (%s)", src, pl[strings.LastIndex(pl, "/")+1:]))
				continue
			}
			lab, _ := label(r)
			w.line(ind+1, "%s.%d  %s", id, v.start+i+1, lab)
		}
		if len(falses) > 0 {
			w.line(ind+1, "and must be false: %s", strings.Join(falses, "; "))
		}
	} else if areUses(rows) {
		w.uses(rows, ind+1)
	} else {
		for i, r := range rows {
			lab, used := label(r)
			w.line(ind+1, "%s.%d  %s", id, v.start+i+1, lab)
			w.rest(r, used, ind+2)
		}
	}
	if more := total - v.start - len(rows); more > 0 && len(rows) > 0 {
		w.line(ind+1, "+%d more (%s): rows(first: 25, after: \"%d\") on this list", more, id, v.start+len(rows))
	}
}

func anyFalse(rows []*out) bool {
	for _, r := range rows {
		if b, ok := r.vals["when"].(bool); ok && !b {
			return true
		}
	}
	return false
}

// pathPlaces is how many places of a cohort row's path a text answer shows (the path's start, its checks, its end).
const pathPlaces = 8

// cohorts writes the groups answered under key, a list's cohorts or then.
func (w *textWriter) cohorts(key string, cs []*out, ind int) {
	if key == "cohorts" {
		key = "cohort"
	}
	for _, c := range cs {
		count, _ := c.vals["count"].(int)
		head := fmt.Sprintf("%s %s: %d", key, str(c.vals["key"]), count)
		if id := str(c.vals["answer"]); id != "" {
			head += " (" + id + ": its rows as an answer; within: to narrow)"
		}
		if as, _ := c.vals["assumed"].([]string); len(as) > 0 {
			head += ", assumed: " + strings.Join(as, ", ")
		}
		w.line(ind+1, "%s", head)
		rows, _ := c.vals["rows"].([]*out)
		for _, r := range rows {
			s := fmt.Sprintf("- %s  %s", str(r.vals["place"]), str(r.vals["name"]))
			if src := str(r.vals["source"]); src != "" {
				s += "    | " + src
			}
			w.line(ind+2, "%s", s)
			if re := str(r.vals["reached"]); re != "" {
				w.line(ind+4, "reached at %s", re)
			}
			if es, ok := r.vals["ends"].([]string); ok {
				for _, e := range es {
					w.line(ind+4, "reaches %s", e)
				}
			}
			if gs, ok := r.vals["gaps"].([]*out); ok {
				if at := itselfNext(gs, str(r.vals["name"])); len(at) > 0 {
					w.line(ind+4, "may come back to this function: `candidates` names it at %s", strings.Join(at, ", "))
				}
				w.gaps(gs, ind+3, false)
			}
			if ps, ok := r.vals["path"].([]string); ok && len(ps) > 0 {
				s := strings.Join(ps[:min(pathPlaces, len(ps))], ", ")
				if len(ps) > pathPlaces {
					s += " …"
				}
				w.line(ind+4, "path: %s", s)
			}
		}
		if count > len(rows) {
			w.line(ind+2, "+%d more", count-len(rows))
		}
	}
}

// itselfNext are the places of the gaps whose candidates, where they are asked, name function name: what the row waits for or holds there
// may be its own.
func itselfNext(gaps []*out, name string) []string {
	var at []string
	for _, g := range gaps {
		candidates, _ := of(g, "candidates").(*out)
		if candidates == nil {
			continue
		}
		rows, _ := of(candidates, "rows").([]*out)
		if slices.ContainsFunc(rows, func(c *out) bool { return str(of(c, "name")) == name }) {
			if p := str(of(g, "place")); !slices.Contains(at, p) {
				at = append(at, p)
			}
		}
	}
	return at
}

type gapGroup struct {
	g      *out
	count  int
	places []string // of its gaps, where they name no function: each once
}

// gapPlaces are the most places a group of gaps is named by: with more it is a question to ask again, not a list to read.
const gapPlaces = 12

// also are the places of g after its first, where they are few enough to go through.
func (g *gapGroup) also() string {
	if len(g.places) < 2 || len(g.places) > gapPlaces {
		return ""
	}
	return "; also " + strings.Join(g.places[1:], ", ")
}

// gaps writes a list's gaps grouped: one line per kind, reason and function with a
// count; more than five collapse to one line per kind and reason with two example places, and in a row of another list to one line.
func (w *textWriter) gaps(gaps []*out, ind int, nested bool) {
	var order []string
	byKey := map[string]*gapGroup{}
	fnOf := func(g *out) string {
		at := str(g.vals["at"])
		for _, sep := range []string{" memory#", " wiring#", ":"} {
			if i := strings.Index(at, sep); i >= 0 {
				at = at[:i]
			}
		}
		return at
	}
	for _, g := range gaps {
		k := str(g.vals["kind"]) + "\x00" + str(g.vals["reason"]) + "\x00" + fnOf(g)
		if _, ok := byKey[k]; !ok {
			// the group names its function, not the first gap's node in it
			fg := &out{typ: g.typ, keys: g.keys, name: g.name, vals: map[string]any{}}
			for kk, vv := range g.vals {
				fg.vals[kk] = vv
			}
			if fn := fnOf(g); fn != "" {
				fg.vals["at"] = fn
			}
			byKey[k] = &gapGroup{g: fg}
			order = append(order, k)
		}
		byKey[k].count++
		if p := str(g.vals["place"]); p != "" && fnOf(g) == "" && len(byKey[k].places) <= gapPlaces && !slices.Contains(byKey[k].places, p) {
			byKey[k].places = append(byKey[k].places, p)
		}
	}
	if len(order) > 5 {
		type kr struct {
			n, fns int
			places int // of its gaps that name no function, where they are few enough to be listed (gapPlaces)
			ex     []string
		}
		var korder []string
		ks := map[string]*kr{}
		total := 0
		for _, k := range order {
			gg := byKey[k]
			kk := str(gg.g.vals["kind"]) + " (" + str(gg.g.vals["reason"]) + ")"
			if _, ok := ks[kk]; !ok {
				ks[kk] = &kr{}
				korder = append(korder, kk)
			}
			ks[kk].n += gg.count
			ks[kk].fns++
			if n := len(gg.places); n <= gapPlaces {
				ks[kk].places += n
			}
			total += gg.count
			if len(ks[kk].ex) < 2 {
				ks[kk].ex = append(ks[kk].ex, orDefault(str(gg.g.vals["place"]), str(gg.g.vals["at"]))+gg.also())
			}
		}
		if nested { // in a row of another list, which has many such: the kinds alone
			kinds := make([]string, len(korder))
			for i, kk := range korder {
				kinds[i] = fmt.Sprintf("%s ×%d", kk, ks[kk].n)
			}
			w.line(ind+1, "gaps: %d in %d places: %s; ask gaps { reason place read } with -json for them", total, len(order), strings.Join(kinds, ", "))
			return
		}
		w.line(ind+1, "gaps: %d in %d places", total, len(order))
		for _, kk := range korder {
			x := ks[kk]
			in := fmt.Sprintf("in %d functions", x.fns)
			if x.fns == 1 && x.places > 0 { // one group of no function
				in = fmt.Sprintf("in %d places", x.places)
			}
			w.line(ind+2, "%s ×%d %s, e.g. %s", kk, x.n, in, strings.Join(x.ex, "; "))
		}
		return
	}
	lim := 5
	if nested {
		lim = 2
	}
	for _, k := range order[:min(lim, len(order))] {
		gg := byKey[k]
		n := ""
		if gg.count > 1 {
			n = fmt.Sprintf(" ×%d", gg.count)
		}
		w.line(ind+1, "gap%s: %s", n, gapLine(gg.g)+gg.also())
	}
	if len(order) > lim {
		w.line(ind+1, "+%d more kinds of gap", len(order)-lim)
	}
}
