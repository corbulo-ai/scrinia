package gql

import (
	"fmt"
	"slices"

	"github.com/vektah/gqlparser/v2/ast"
)

// hints are what the asker can change in the document to be told more, or to be told what it meant to ask (Config.Hints). Each is
// about the question, never about the code: what the answer means is the asker's to say. Each is given once for a field of the
// document, however many rows it was answered for.
func (e *Engine) hints(op *ast.OperationDefinition, res *out) []string {
	h := &hinting{e: e}
	h.under(op.SelectionSet, e.schema.Query, []*out{res}, "")
	return h.told
}

type hinting struct {
	e    *Engine
	told []string
}

func (h *hinting) say(path, format string, args ...any) {
	h.told = append(h.told, path+": "+fmt.Sprintf(format, args...))
}

// under looks at the fields of ss, whose answers are in objs, one for each row of the list it is asked of.
func (h *hinting) under(ss ast.SelectionSet, def *ast.Definition, objs []*out, path string) {
	if len(objs) == 0 || def == nil {
		return
	}
	for _, f := range h.e.selection(ss, def) {
		if f.Definition == nil {
			continue
		}
		key := f.Alias
		if key == "" {
			key = f.Name
		}
		at := key
		if path != "" {
			at = path + "." + key
		}
		var below []*out
		for _, o := range objs {
			switch v := o.vals[key].(type) {
			case *out:
				if v != nil {
					below = append(below, v)
				}
			case []*out:
				below = append(below, v...)
			}
		}
		typ := h.e.schema.Types[f.Definition.Type.Name()]
		switch {
		case f.Name == "then":
			h.then(f, below, at)
		case f.Name == "cohorts":
			for _, c := range below {
				h.group(c, at)
			}
		case f.Name == "heldLocks" && len(below) == 0 && len(objs) > 0:
			h.say(at, "empty for every row. It is told only at reads and writes of shared data, not at calls. For the locks a "+
				"function is entered with ask Function.heldAtEntry; for a lock taken under another, `scrinia recipes nested-locks`")
		}
		h.lists(f, below, at)
		h.under(f.SelectionSet, typ, below, at)
	}
}

// argument is the value the document gives the argument, or nil.
func argument(f *ast.Field, name string) *ast.Value {
	if a := f.Arguments.ForName(name); a != nil {
		return a.Value
	}
	return nil
}

// gives reports whether v, a list or one value, holds one of names.
func gives(v *ast.Value, names ...string) bool {
	if v == nil {
		return false
	}
	return slices.Contains(names, v.Raw) || slices.ContainsFunc(v.Children, func(c *ast.ChildValue) bool { return slices.Contains(names, c.Value.Raw) })
}

func (h *hinting) then(f *ast.Field, verdicts []*out, at string) {
	releases := []string{"LockRelease", "Release"}
	object := func(effect *ast.Value) string {
		if gives(effect, "LockRelease") {
			return "Subject"
		}
		return "Result"
	}
	if before := argument(f, "before"); before != nil && before.Children.ForName("same") == nil {
		if effect := before.Children.ForName("effect"); gives(effect, releases...) {
			h.say(at, "`before` ends a way at the release of anything, not only of what the row took. For that alone: before: {…, same: %s}", object(effect))
		}
	}
	if effect := argument(f, "effect"); gives(effect, releases...) && argument(f, "same") == nil {
		h.say(at, "the release of anything counts, not only of what the row took. For that alone: same: %s", object(effect))
	}
	open, full, all := 0, false, len(verdicts)
	for _, v := range verdicts {
		if v.typ == "Cohort" {
			h.group(v, at)
			n, _ := v.vals["count"].(int)
			if v.vals["key"] == "Unresolved" {
				open += n
			}
			all += n - 1
			continue
		}
		if v.vals["result"] == "Unresolved" {
			open++
		}
		for _, key := range v.keys {
			if ends, ok := v.vals[key].([]string); ok && v.name[key] == "witness" && len(ends) == witnessesShown {
				full = true
			}
		}
	}
	if open > 0 && argument(f, "assume") == nil {
		h.say(at, "%d of %d are Unresolved. A call into code outside the graph leaves a claim open; assume: [OutsideReturns] takes such calls to return, and `assumed` lists them", open, all)
	}
	if full {
		h.say(at, "a witness shows %d ends unless told: there may be more. witnessTotal counts them, witness(first: 100) shows them", witnessesShown)
	}
}

// group says of a group of rows that not all are shown. Of those refuted nothing is said: they are what was not looked for.
func (h *hinting) group(c *out, at string) {
	count, known := c.vals["count"].(int)
	rows, asked := c.vals["rows"].([]*out)
	if key := str(c.vals["key"]); known && asked && count > len(rows) && key != "Refuted" && key != "none" && key != absentKey {
		h.say(at, "%d of %d rows under %s are shown: rows(first: %d)", len(rows), count, key, count)
	}
}

// lists says of the lists f was answered with whether rows were left on a later page, and whether an answer that is not complete
// was asked where.
func (h *hinting) lists(f *ast.Field, lists []*out, at string) {
	asks := map[string]string{} // field → the key it is asked under
	for _, s := range Fields(f.SelectionSet) {
		if _, ok := asks[s.Name]; !ok {
			asks[s.Name] = s.Alias
		}
	}
	rows, asked := asks["rows"]
	if !asked {
		return
	}
	// a text answer shows a list's total and completeness unasked, each under its own name
	key := func(name string) string {
		if k, ok := asks[name]; ok {
			return k
		}
		return name
	}
	cut, most, open, unasked := 0, 0, 0, 0
	for _, l := range lists {
		if !l.list {
			continue
		}
		shown, _ := l.vals[rows].([]*out)
		total, known := l.vals[key("total")].(int)
		if known && total > len(shown) {
			cut, most = cut+1, max(most, total)
		}
		switch c, ok := l.vals[key("complete")].(bool); {
		case !ok:
			unasked++
		case !c:
			open++
		}
	}
	if cut > 0 && h.e.format == JSON { // a text answer says at the end of a page how to go on
		h.say(at, "%s not shown whole; the longest has %d rows: rows(first: %d)", counted(cut, len(lists)), most, most)
	}
	if _, ok := asks["total"]; !ok && unasked > 0 {
		h.say(at, "`total` and `complete` were not asked: a page has 20 rows unless `first` says more, and rows may be missing")
	}
	if _, ok := asks["gaps"]; !ok && h.e.format == JSON && open > 0 {
		h.say(at, "%s not complete, so rows may be missing: gaps { reason place read candidates { rows { name place } } } says where", counted(open, len(lists)))
	}
}

// counted is n of all lists, as the beginning of a sentence.
func counted(n, all int) string {
	if all == 1 {
		return "the list is"
	}
	return fmt.Sprintf("%d of %d lists are", n, all)
}
