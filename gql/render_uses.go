package gql

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// useFields are what the rows of a list of uses hold: where shared state is read or changed, in which function, and under which locks. A
// row of such a list is one line of text; one that asks more is written as any other.
var useFields = map[string][]string{
	"":            {"place", "way", "op", "open", "source", "owner", "heldLocks", "changesInside"},
	"way":         {"number", "of"},
	"owner":       {"name", "place", "source", "heldAtEntry"},
	"heldLocks":   {"read", "objects"},
	"heldAtEntry": {"read", "objects"},
	"objects":     {"name"},
}

// areUses reports whether the rows of a list are uses: they ask the function and the locks held, and nothing that one line cannot say.
func areUses(rows []*out) bool {
	return len(rows) > 0 && !slices.ContainsFunc(rows, func(r *out) bool {
		return r.typ != "Op" || of(r, "owner") == nil || of(r, "heldLocks") == nil || !holdsOnly(r, "")
	})
}

// of is what o holds of field, under whatever key; nil where the document does not ask it.
func of(o *out, field string) any {
	for _, k := range o.keys {
		if o.name[k] == field {
			return o.vals[k]
		}
	}
	return nil
}

func holdsOnly(o *out, field string) bool {
	for _, k := range o.keys {
		name := o.name[k]
		if !slices.Contains(useFields[field], name) {
			return false
		}
		switch v := o.vals[k].(type) {
		case *out:
			if v != nil && !holdsOnly(v, name) {
				return false
			}
		case []*out:
			if slices.ContainsFunc(v, func(x *out) bool { return !holdsOnly(x, name) }) {
				return false
			}
		}
	}
	return true
}

// useVerbs say what each operation on a field or variable does with it.
var useVerbs = map[string]string{"FieldWrite": "changes", "GlobalWrite": "changes", "FieldRead": "reads", "GlobalRead": "reads",
	"AddrField": "takes address", "AddrGlobal": "takes address"}

// noLockSeen stands for the locks of a use for which none is known.
const noLockSeen = "-"

// uses writes each row of a list of uses as one line: what is done, in which function, where, under which locks, and the source.
func (w *textWriter) uses(rows []*out, ind int) {
	const columns = 4
	widest := [columns]int{0, 48, 60, 40} // a longer one moves what follows it
	var width [columns]int
	lines := make([][columns]string, len(rows))
	for i, r := range rows {
		verb := str(of(r, "op"))
		if said, ok := useVerbs[verb]; ok {
			verb = said
		}
		if inside, _ := of(r, "changesInside").(bool); inside {
			verb = "changes inside"
		}
		owner, _ := of(r, "owner").(*out)
		function, locks := "-", locksHeld(of(r, "heldLocks"), "")
		if owner != nil {
			function = shortestName(str(of(owner, "name")))
			for _, l := range locksHeld(of(owner, "heldAtEntry"), " on entry") {
				if !slices.Contains(locks, strings.TrimSuffix(l, " on entry")) {
					locks = append(locks, l)
				}
			}
		}
		if len(locks) == 0 {
			locks = []string{noLockSeen}
		}
		place := str(of(r, "place"))
		if way, _ := of(r, "way").(*out); way != nil {
			place += fmt.Sprintf(" (way %s of %s)", str(of(way, "number")), str(of(way, "of")))
		}
		if open := str(of(r, "open")); open != "" {
			place += " (open: " + open + ")"
		}
		lines[i] = [columns]string{verb, function, place, strings.Join(locks, ", ")}
		for c, text := range lines[i] {
			if n := utf8.RuneCountInString(text); widest[c] == 0 || n <= widest[c] {
				width[c] = max(width[c], n)
			}
		}
	}
	for i, l := range lines {
		var b strings.Builder
		for c, text := range l {
			fmt.Fprintf(&b, "%-*s  ", width[c], text)
		}
		if source := str(of(rows[i], "source")); source != "" {
			b.WriteString("| " + source)
		}
		w.line(ind, "%s", strings.TrimRight(b.String(), " "))
	}
}

// newGaps writes the gaps that no list of uses before this one had, and how many it shares with those.
func (w *textWriter) newGaps(gaps []*out, ind int, nested bool) {
	var fresh []*out
	for _, g := range gaps {
		if !w.said[gapLine(g)] {
			fresh = append(fresh, g)
		}
	}
	for _, g := range fresh {
		if w.said == nil {
			w.said = map[string]bool{}
		}
		w.said[gapLine(g)] = true
	}
	w.gaps(fresh, ind, nested)
	if again := len(gaps) - len(fresh); again > 0 {
		w.line(ind+1, "gaps said above: %d", again)
	}
}

// locksHeld are the names of the locks in list, each once, a read lock with an R.
func locksHeld(list any, when string) []string {
	var held []string
	locks, _ := list.([]*out)
	for _, l := range locks {
		mode := ""
		if read, _ := of(l, "read").(bool); read {
			mode = " R"
		}
		objects, _ := of(l, "objects").([]*out)
		names := make([]string, len(objects))
		for i, o := range objects {
			names[i] = shortestName(str(of(o, "name")))
		}
		if len(names) == 0 {
			names = []string{"a lock"}
		}
		for _, n := range names {
			if n += mode + when; !slices.Contains(held, n) {
				held = append(held, n)
			}
		}
	}
	return held
}

// shortestName is a name without its package, which the place beside it tells: "Pool.Push" of "example.com/m/worker.Pool.Push(int)". It still
// finds what it names.
func shortestName(name string) string {
	name = strings.TrimSuffix(name, paramsOf(name))
	name = name[strings.LastIndexByte(name, '/')+1:]
	if _, inFile, ok := strings.Cut(name, ".sol."); ok {
		return inFile
	}
	if _, rest, ok := strings.Cut(name, "."); ok && strings.Contains(rest, ".") && !strings.Contains(name, "<") {
		return rest
	}
	return name
}

// paramsOf are the parameter types that a name ends with, "" where it has none.
func paramsOf(name string) string {
	if i := strings.IndexByte(name, '('); i > 0 && strings.HasSuffix(name, ")") {
		return name[i:]
	}
	return ""
}
