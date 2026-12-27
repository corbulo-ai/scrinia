package gql

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// inputMeets are the gaps of the places where an input's trail stops on the way back from the function asked: the values
// the function returns, raises, writes or tests are followed back (behind: wayBack), and where that trail comes to a
// place an input's trail stopped at, or may go on to, the input may lead to f. Each value names the nearest such place
// alone: the one gap that, were it closed, would make the read a row of that value. named says whether a row names read
// k for value id already; here whether a break is told at its own place (stoppedHere).
func (e *Engine) inputMeets(behind, flowed *section, from []*query.Node, here func(query.Break) bool, named func(id string, k int) bool) []*obj {
	stops := map[string][]query.Break{} // node id → the breaks an input's trail ends in there, or may go on from to it
	for _, b := range flowed.Breaks {
		if b.Detail == query.StartNotApart || here(b) {
			continue
		}
		stops[b.At] = append(stops[b.At], b)
		for _, c := range b.Candidates {
			if c.To != b.At {
				stops[c.To] = append(stops[c.To], b)
			}
		}
	}
	if len(stops) == 0 {
		return nil
	}
	next := map[string][]string{}
	for _, ed := range behind.Edges {
		next[ed.From] = append(next[ed.From], ed.To)
	}
	leads := map[meeting][]string{}      // → the places of f's values it leads to
	inputs := map[meeting]map[int]bool{} // → the reads
	stood := map[meeting]string{}        // → its node: the first one, of several at one place
	for k, start := range behind.Query.Starts {
		for _, m := range nearest(start, func(id string) []int {
			var ks []int
			for _, b := range stops[id] {
				if n, ok := flowed.byID[b.At]; ok {
					for _, r := range startsOf(n, flowed) {
						if !named(start, r) {
							ks = append(ks, r)
						}
					}
				}
			}
			return ks
		}, func(id string) []string {
			return slices.DeleteFunc(slices.Clone(next[id]), func(to string) bool {
				n, ok := behind.byID[to]
				return !ok || !slices.Contains(startsOf(n, behind), k)
			})
		}) {
			b, node := stops[m.at][0], m.at
			at := meeting{why: cmp.Or(b.Detail, "its trail stops ("+b.Reason+")")}
			if d, ok := flowed.byID[b.At]; ok && (d.Kind == query.NodeField || d.Kind == query.NodeGlobal) {
				at.decl = b.At
				if node == b.At {
					node = m.before // the declaration has no place: the read the way back came to it from has
				}
			}
			at.place = place(behind.byID[node])
			if _, ok := stood[at]; !ok {
				stood[at] = node
			}
			if v := place(behind.byID[start]); !slices.Contains(leads[at], v) {
				leads[at] = append(leads[at], v)
			}
			if inputs[at] == nil {
				inputs[at] = map[int]bool{}
			}
			for _, r := range m.reads {
				inputs[at][r] = true
			}
		}
	}
	var out []*obj
	for _, m := range slices.SortedFunc(maps.Keys(leads), func(a, b meeting) int {
		return cmp.Or(strings.Compare(a.place, b.place), strings.Compare(a.decl, b.decl), strings.Compare(a.why, b.why))
	}) {
		g := notRecorded(e.meetingSays(flowed, m, leads[m], readPlacesOf(inputs[m], from)))
		g.vals["place"], g.vals["at"] = nilIfEmpty(m.place), e.short(behind.byID[stood[m]].Name)
		out = append(out, g)
	}
	return out
}

// writtenIntoMade goes on from an object made on the way back to each value written into it, as the reads are followed into
// what holds them: by the literal that makes it, or later through the local it is given to.
var writtenIntoMade = func() []any {
	made, writes := when{"origins": []string{"OriginCreation"}}, when{"ops": []string{"FieldWrite", "ElemWrite"}}
	aux := func(role string) map[string]any { return map[string]any{"aux": []string{role}} }
	return []any{
		map[string]any{"via": "made → written into", "family": "operand", "adj": "out", "edge": aux("RoleBase"), "to": writes},
		map[string]any{"via": "made → the uses of its local", "family": "def-use", "adj": "out", "from": made},
		map[string]any{"via": "written into ← the value", "family": "operand", "adj": "in", "from": writes, "edge": aux("RoleStored")},
	}
}()

// wayBack is the way back from the values function f returns, raises, writes or tests (stored query origins).
func (e *Engine) wayBack(ctx context.Context, f string) (*section, error) {
	ends, err := storedStep("input-ends", []string{f}, false)
	if err != nil {
		return nil, err
	}
	q := storedQuery("origins")
	q["rules+"] = writtenIntoMade
	back, err := queryStep(wholeFlow(q, "Function.reachedByInput names the place nearest to the function an input's trail stops at"), nil, false)
	if err != nil {
		return nil, err
	}
	back.Do, back.Args = doFrom, []int{0}
	sec, err := e.rn.run(ctx, recipe{ends}.then(back))
	if err != nil {
		return nil, err
	}
	return e.rn.wrap(sec), nil
}

// meeting is a place an input's trail stops at, or may go on to, that the way back from a function's values comes to:
// the declaration the trail stops at ("": at an operation or a state) and why it stops.
type meeting struct{ place, decl, why string }

// meetingSays is what the gap of meeting m says: the places of the function's values it leads to, and the reads whose
// trail stops; at a declaration, the declaration and where it is written.
func (e *Engine) meetingSays(flowed *section, m meeting, leads, reads []string) string {
	slices.Sort(leads)
	to, by := strings.Join(leads, ", "), strings.Join(reads, ", ")
	if m.decl == "" {
		return fmt.Sprintf("the input read at %s may lead here, and from here to %s: %s", by, to, m.why)
	}
	var written []string
	for _, from := range flowed.edgesInto(m.decl) {
		if w, ok := flowed.byID[from]; ok && w.Kind == query.NodeValue && !slices.Contains(written, place(w)) {
			written = append(written, place(w))
		}
	}
	slices.Sort(written)
	return fmt.Sprintf("%s is read here on the way to %s, and written at %s with the input read at %s: whether of one object is not known",
		e.short(flowed.byID[m.decl].Name), to, strings.Join(written, ", "), by)
}

// readPlacesOf are the places of reads ks (positions in from), each once, in order.
func readPlacesOf(ks map[int]bool, from []*query.Node) []string {
	var out []string
	for k := range ks {
		out = append(out, place(from[k]))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// met is a node a trail came to with reads there, and the node before it on the trail.
type met struct {
	at, before string
	reads      []int
}

// nearest are the nodes with reads at the least number of steps from start over next, in the order they are come to;
// none when no node reached has any.
func nearest(start string, reads func(id string) []int, next func(id string) []string) []met {
	seen := map[string]bool{start: true}
	level := []met{{at: start}}
	for len(level) > 0 {
		var found, further []met
		for _, m := range level {
			if m.reads = reads(m.at); len(m.reads) > 0 {
				found = append(found, m)
			}
			for _, to := range next(m.at) {
				if !seen[to] {
					seen[to] = true
					further = append(further, met{at: to, before: m.at})
				}
			}
		}
		if len(found) > 0 {
			return found
		}
		level = further
	}
	return nil
}
