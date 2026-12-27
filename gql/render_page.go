package gql

import (
	"fmt"
	"strings"
)

// page writes a list: its header, cohorts, groups, gaps, then its rows.
func (w *textWriter) page(key string, p *out, ind int, nested bool) {
	id := str(p.vals["answer"])
	status := "INCOMPLETE"
	if b, _ := p.vals["complete"].(bool); b {
		status = "complete"
	}
	total, _ := p.vals["total"].(int)
	w.line(ind, "%s → %s · %d · %s", key, id, total, status)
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
		w.line(ind+1, "by %s: %s", by, s)
	}
	gaps, _ := p.vals["gaps"].([]*out)
	w.gaps(gaps, ind, nested)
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
	rows, _ := p.vals["rows"].([]*out)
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

type gapGroup struct {
	g     *out
	count int
}

// gaps writes a list's gaps grouped: one line per kind, reason and function with a
// count; more than five collapse to one line per kind and reason with two example places.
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
	}
	if len(order) > 5 {
		type kr struct {
			n, fns int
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
			total += gg.count
			if len(ks[kk].ex) < 2 {
				ks[kk].ex = append(ks[kk].ex, orDefault(str(gg.g.vals["place"]), str(gg.g.vals["at"])))
			}
		}
		w.line(ind+1, "gaps: %d in %d places", total, len(order))
		for _, kk := range korder {
			x := ks[kk]
			w.line(ind+2, "%s ×%d in %d functions, e.g. %s", kk, x.n, x.fns, strings.Join(x.ex, "; "))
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
		w.line(ind+1, "gap%s: %s", n, gapLine(gg.g))
	}
	if len(order) > lim {
		w.line(ind+1, "+%d more kinds of gap", len(order)-lim)
	}
}
