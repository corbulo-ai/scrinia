package gql

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

// writeText writes the answer as text: every list starts with its id, total and completeness, then
// its gaps grouped, then its rows, each with its place and source line.
func (e *Engine) writeText(op *ast.OperationDefinition, res *out, errs []gqlError) string {
	var w textWriter
	w.e = e
	for _, f := range e.selection(op.SelectionSet, nil) {
		key := f.Alias
		call := f.Name
		if len(f.Arguments) > 0 {
			as := make([]string, len(f.Arguments))
			for i, a := range f.Arguments {
				as[i] = a.Name + ": " + valueText(a.Value)
			}
			call += "(" + strings.Join(as, ", ") + ")"
		}
		if key != f.Name {
			call = key + ": " + call
		}
		v, ok := res.vals[key]
		if sv, scalar := v.(string); scalar {
			w.line(0, "%s: %s", key, sv)
			w.line(0, "")
			continue
		}
		switch t := v.(type) {
		case *out:
			switch {
			case !ok || t == nil:
				w.line(0, "%s → no answer", call)
			case t.list:
				w.page(call, t, 0, false)
			case t.typ == "Overview":
				w.overview(t)
			case t.typ == "FunctionResult":
				w.functionResult(call, t)
			default:
				w.value(call, t, 0)
			}
		default:
			w.line(0, "%s → no answer", call)
		}
		w.line(0, "")
	}
	for _, er := range errs {
		at := ""
		if len(er.Path) > 0 {
			ps := make([]string, len(er.Path))
			for i, p := range er.Path {
				ps[i] = fmt.Sprint(p)
			}
			at = " (at " + strings.Join(ps, ".") + ")"
		}
		w.line(0, "error: %s%s", er.Message, at)
	}
	return strings.TrimRight(w.b.String(), "\n")
}

type textWriter struct {
	e    *Engine
	b    strings.Builder
	said map[string]bool // the gaps of the lists of uses written so far (newGaps)
}

func (w *textWriter) line(ind int, format string, args ...any) {
	w.b.WriteString(strings.Repeat("  ", ind))
	fmt.Fprintf(&w.b, format, args...)
	w.b.WriteString("\n")
}

func str(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case []string:
		return strings.Join(t, ", ")
	case []*out:
		if len(t) == 0 {
			return ""
		}
	}
	return fmt.Sprint(v)
}

func sub(o *out, k string) *out {
	s, _ := o.vals[k].(*out)
	return s
}

// label is a row's one-line form and the fields it shows.
func label(o *out) (line string, shown map[string]bool) {
	switch o.typ {
	case "Origin":
		at := sub(o, "at")
		s := str(o.vals["kind"])
		if at != nil {
			s += "  " + str(at.vals["place"])
		}
		if in := cmp.Or(str(o.vals["inputs"]), str(o.vals["input"])); in != "" {
			s += "  input: " + in
		}
		if at != nil && str(at.vals["source"]) != "" {
			s += "    | " + str(at.vals["source"])
		}
		return s, map[string]bool{"kind": true, "input": true, "inputs": true, "at": true}
	case "Route":
		h := sub(o, "handler")
		hn, hp := "?", ""
		if h != nil {
			hn, hp = str(h.vals["name"]), str(h.vals["place"])
		}
		path := str(o.vals["path"])
		if path == "" {
			path = "<no path>"
		}
		return fmt.Sprintf("%s %s  → %s %s  (registered at %s)", str(o.vals["method"]), path, hn, hp, str(o.vals["place"])),
			map[string]bool{"method": true, "path": true, "handler": true, "place": true}
	}
	used := map[string]bool{"place": true, "source": true}
	var s string
	if _, ok := o.vals["name"]; ok && o.typ != "CohortRow" {
		s = str(o.vals["name"])
		if p := str(o.vals["place"]); p != "" {
			s += "  " + p
		}
		used["name"] = true
	} else {
		s = str(o.vals["place"])
	}
	if v, ok := o.vals["op"]; ok {
		if _, row := v.(*out); !row { // an operand's op is an operation, which rest writes below the line; an operation's own is its kind
			s += "  " + str(v)
			used["op"] = true
		}
	}
	if v, ok := o.vals["way"]; ok && o.typ == "Op" {
		if way, _ := v.(*out); way != nil {
			s += fmt.Sprintf(" (way %s of %s)", str(way.vals["number"]), str(way.vals["of"]))
		}
		used["way"] = true
	}
	if v, ok := o.vals["open"]; ok {
		if r := str(v); r != "" {
			s += " (open: " + r + ")"
		}
		used["open"] = true
	}
	if when, ok := o.vals["when"]; ok && o.typ == "Condition" {
		if str(o.vals["source"]) == "" {
			s += "  " + str(o.vals["kind"])
		}
		if b, ok := when.(bool); ok {
			s += fmt.Sprintf(", must be %v as written", b)
		}
		used["kind"], used["when"] = true, true
	}
	if src := str(o.vals["source"]); src != "" {
		s += "    | " + src
	}
	return s, used
}

// value writes a non-list value under key: a verdict, an object, or a list of objects.
func (w *textWriter) value(key string, v any, ind int) {
	switch t := v.(type) {
	case *out:
		switch {
		case t == nil:
			w.line(ind, "%s: —", key)
		case t.list:
			w.page(key, t, ind, true)
		case t.typ == "Verdict":
			w.line(ind, "%s: %s  [%s]", key, str(t.vals["result"]), str(t.vals["answer"]))
			if ws, ok := t.vals["witness"].([]string); ok {
				for _, x := range ws {
					w.line(ind+1, "via %s", x)
				}
			}
			w.assumedCalls(t, ind+1)
			w.ifCallsReturn(t, ind+1)
			if here := str(t.vals[hereUnasked]); here != "" {
				w.line(ind+1, "%s", here)
			}
			gaps, _ := t.vals["gaps"].([]*out)
			for _, g := range gaps[:min(3, len(gaps))] {
				w.line(ind+1, "gap: %s", gapLine(g))
			}
			if len(gaps) > 3 {
				w.line(ind+1, "+%d more gaps: ask gaps { reason place read } with -json for all", len(gaps)-3)
			}
		default:
			lab, used := label(t)
			w.line(ind, "%s: %s", key, lab)
			w.rest(t, used, ind+1)
		}
	case []*out:
		switch len(t) {
		case 0:
			w.line(ind, "%s: —", key)
		case 1:
			lab, used := label(t[0])
			w.line(ind, "%s: %s", key, lab)
			w.rest(t[0], used, ind+1)
		default:
			w.line(ind, "%s:", key)
			for _, x := range t[:min(5, len(t))] {
				lab, used := label(x)
				w.line(ind+1, "- %s", lab)
				w.rest(x, used, ind+2)
			}
			if len(t) > 5 {
				w.line(ind+1, "+%d more", len(t)-5)
			}
		}
	default:
		s := str(v)
		if s == "" {
			s = "—"
		}
		w.line(ind, "%s: %s", key, s)
	}
}

// rest writes a row's fields its label does not show: scalars on one line, then the nested values.
func (w *textWriter) rest(o *out, used map[string]bool, ind int) {
	var scal []string
	for _, k := range o.keys {
		if used[k] {
			continue
		}
		switch t := o.vals[k].(type) {
		case *out:
			if t != nil {
				continue
			}
		case []*out:
			if len(t) > 0 {
				continue
			}
		}
		s := str(o.vals[k])
		if s == "" {
			s = "—"
		}
		scal = append(scal, k+": "+s)
	}
	if len(scal) > 0 {
		w.line(ind, "%s", strings.Join(scal, "  "))
	}
	for _, k := range o.keys {
		if used[k] {
			continue
		}
		switch t := o.vals[k].(type) {
		case *out:
			if t != nil {
				w.value(k, t, ind)
			}
		case []*out:
			if len(t) > 0 {
				w.value(k, t, ind)
			}
		}
	}
}

func gapLine(g *out) string {
	s := str(g.vals["kind"])
	if r := str(g.vals["reason"]); r != "" {
		if s == "" { // the kind was not asked
			s = r
		} else {
			s += " (" + r + ")"
		}
	}
	if at := str(g.vals["at"]); at != "" {
		s += " at " + at
	}
	if p := str(g.vals["place"]); p != "" {
		s += " " + p
	}
	if r := str(g.vals["read"]); r != "" {
		s += " — " + r
	}
	return s
}

func (w *textWriter) overview(o *out) {
	w.line(0, "overview of %s", str(o.vals["repository"]))
	var languages []string
	langs, _ := o.vals["languages"].([]*out)
	for _, g := range langs {
		languages = append(languages, fmt.Sprintf("%s %s", str(g.vals["key"]), str(g.vals["count"])))
	}
	switch n, ok := o.vals["functions"]; {
	case ok && len(languages) > 0:
		w.line(1, "functions: %s (%s)", str(n), strings.Join(languages, ", "))
	case ok:
		w.line(1, "functions: %s", str(n))
	case len(languages) > 0:
		w.line(1, "functions by language: %s", strings.Join(languages, ", "))
	}
	if c, ok := o.vals["complete"].(bool); ok && !c {
		// an answer the numbers come from crosses a gap: each count is a lower bound, never left unsaid
		w.line(1, "incomplete: the counts below are lower bounds")
		gaps, _ := o.vals["gaps"].([]*out)
		for _, g := range gaps[:min(3, len(gaps))] {
			w.line(2, "gap: %s", gapLine(g))
		}
		if len(gaps) > 3 {
			w.line(2, "+%d more gaps", len(gaps)-3)
		}
	}
	for _, f := range []struct{ list, kind, what string }{{"entries", "kind", "entry %s: %s — %s"},
		{"effects", "effect", "effect %s: %s — %s"}, {"panics", "panic", "may panic %s: %s — %s"}} {
		rows, _ := o.vals[f.list].([]*out)
		for _, r := range rows {
			fns := str(r.vals["functions"])
			if fl := sub(r, "functions"); fl != nil { // a list of functions: those shown, and how many there are
				var names []string
				shown, _ := fl.vals["rows"].([]*out)
				for _, x := range shown {
					names = append(names, str(x.vals["name"]))
				}
				fns = fmt.Sprintf("in %s functions", str(fl.vals["total"]))
				if total, _ := fl.vals["total"].(int); total == 1 {
					fns = "in 1 function"
				}
				if len(names) > 0 {
					fns += ": " + strings.Join(names, ", ")
				}
				if total, _ := fl.vals["total"].(int); len(names) < total && str(fl.vals["answer"]) != "" {
					a := str(fl.vals["answer"])
					fns += fmt.Sprintf(" (the rest: answer %s)", a)
				}
			}
			w.line(1, f.what, str(r.vals[f.kind]), str(r.vals["count"]), fns)
		}
		if f.list == "entries" {
			if rt := sub(o, "routes"); rt != nil {
				w.page("routes", rt, 1, true)
			}
		}
	}
	w.lists(o)
}

// lists writes the overview's lists that hold a row or lack one: those of neither are named in one line.
func (w *textWriter) lists(o *out) {
	rows, _ := o.vals["lists"].([]*out)
	var none []string
	for _, r := range rows {
		n, _ := r.vals["count"].(int)
		gaps, _ := r.vals["gaps"].([]*out)
		if n == 0 && len(gaps) == 0 {
			none = append(none, str(r.vals["list"]))
			continue
		}
		s := fmt.Sprintf("list %s: %d", str(r.vals["list"]), n)
		var kinds []string
		ks, _ := r.vals["kinds"].([]*out)
		for _, k := range ks {
			kinds = append(kinds, str(k.vals["key"])+" "+str(k.vals["count"]))
		}
		if len(kinds) > 0 {
			s += " (" + strings.Join(kinds, ", ") + ")"
		}
		if len(gaps) > 0 {
			s += " — incomplete: " + gapLine(gaps[0])
			if more := len(gaps) - 1; more > 0 {
				s += fmt.Sprintf(" (+%d more gaps)", more)
			}
		}
		w.line(1, "%s", s)
	}
	if len(none) > 0 {
		w.line(1, "none: %s", strings.Join(none, ", "))
	}
}

func (w *textWriter) functionResult(call string, o *out) {
	if fn := sub(o, "function"); fn != nil {
		w.value(call, fn, 0)
		return
	}
	cands, _ := o.vals["candidates"].([]*out)
	w.line(0, "%s → %d candidates (name one by its place)", call, len(cands))
	for _, c := range cands {
		w.line(1, "- %s  %s    | %s", str(c.vals["name"]), str(c.vals["place"]), str(c.vals["source"]))
	}
	if near, _ := o.vals["nearest"].([]string); len(near) > 0 {
		w.line(1, "near: %s", strings.Join(near, ", "))
	}
}

// valueText writes an argument as the agent would: lists with ", " between items.
func valueText(v *ast.Value) string {
	if v.Kind == ast.ListValue {
		items := make([]string, len(v.Children))
		for i, c := range v.Children {
			items[i] = valueText(c.Value)
		}
		return "[" + strings.Join(items, ", ") + "]"
	}
	if v.Kind == ast.ObjectValue {
		items := make([]string, len(v.Children))
		for i, c := range v.Children {
			items[i] = c.Name + ": " + valueText(c.Value)
		}
		return "{" + strings.Join(items, ", ") + "}"
	}
	return v.String()
}
