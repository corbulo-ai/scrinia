package gql

import (
	"cmp"
	"context"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// What a path is made of, to say of two of them whether they are the same file, or one the directory the other is in.
// One follow goes from each path back to its parts. It leaves the function the path is in only into what that calls, and back by
// the call it came in by: what another caller gives is no part of it (bindings has the callers').

// calls of path/filepath that make a path of others
const (
	pathJoin  = `^path(/filepath)?\.Join$`
	pathDir   = `^path(/filepath)?\.Dir$`
	pathClean = `^path(/filepath)?\.Clean$`
)

// The lanes of partsOf say what a value is of the path asked about.
const (
	pathWhole   = "value"   // the path, or the last of the parts it is joined of
	pathEnding  = "ending"  // as pathWhole, but for a constant ending the path has after it (path + ".tmp")
	pathDropped = "dropped" // as pathWhole, but the path is the directory of what is joined
	pathFirst   = "first"   // the first part
	pathInner   = "inner"   // one between the first and the last
	pathOther   = "other"   // it is in the path in a way that is not told
)

// joinedLanes are the lanes of the last of some parts, which the parts of that stand under too: the first part of it is no first part of
// the path. What is found in one is read as in the lane it names.
var joinedLanes = map[string]string{"last": pathWhole, "last-ending": pathEnding, "last-dropped": pathDropped}

// partLanes are the lanes of the follow, that of the path itself first.
var partLanes = append(slices.Clone(pathLanes), slices.Sorted(maps.Keys(joinedLanes))...)

// pathFile and pathMade are no lanes: they name the calls that open the file asked about, and the calls of the program's functions the
// path comes out of.
const (
	pathFile = "file"
	pathMade = "made"
)

var pathLanes = []string{pathWhole, pathEnding, pathDropped, pathFirst, pathInner, pathOther}

const (
	roleSyncs      = "EffectSyncs"
	roleThrough    = "EffectWritesThrough"
	rolePath       = "EffectPath"
	fileType       = "*os.File"
	separators     = `/\`
	mostPartsAsked = 9
)

// plainText is a constant text with no separator of a path in it: put after a path, it leads to no other directory.
func plainText() map[string]any {
	return map[string]any{"ops": []string{"Literal"}, "litKind": []string{"String"}, "name": nameOf("literal", `^[^/\\]+$`)}
}

// opensFile is a call that opens a file by its path.
func opensFile() map[string]any {
	return map[string]any{"ops": []string{"Call"}, "has": []any{withRole(rolePath),
		map[string]any{"family": "operand", "adj": "out", "to": map[string]any{"ops": []string{"Extract"}, "opType": []string{fileType}}}}}
}

// partsOf is the follow of a path, or of a file to the path it is opened by, to what it is made of: a value read from a field or a
// variable to that, and to every value the program stores there, whatever the object. Its ends are those in lane, or with pathFile the calls that open the file.
func partsOf(lane string) map[string]any {
	kinds := func(k ...string) map[string]any { return map[string]any{"kinds": k} }
	aux := func(a ...string) map[string]any { return map[string]any{"aux": a} }
	rule := func(via, family, adj string, more map[string]any) map[string]any {
		r := map[string]any{"via": via, "family": family, "adj": adj}
		maps.Copy(r, more)
		return r
	}
	isCall := map[string]any{"sources": []string{"Call"}, "not": opensFile()}
	stores := []string{"VFieldWrite", "VGlobalWrite", "VGlobalInit"}
	rules := []any{
		rule("the file", "effect-operand", "out", map[string]any{"edge": aux(roleSyncs, roleThrough)}),
		rule("def→use", "def-use", "in", map[string]any{"from": map[string]any{"sources": []string{"DefUse"}}}),
		rule("one of what it may be", "merge", "in", map[string]any{"from": map[string]any{"merge": "yes"}}),
		rule("the same value", "operand", "in", map[string]any{"from": map[string]any{"ops": []string{"Convert", "TypeAssert", "Extract"}}, "edge": aux("RoleFlow")}),
		rule("the value the local is given", "operand", "in", map[string]any{"from": map[string]any{"ops": []string{"Define", "Assign"}}, "edge": aux("RoleStored")}),
		rule("captured", "capture", "in", map[string]any{"from": map[string]any{"sources": []string{"Capture"}}}),
		rule("read of", "link", "in", map[string]any{"from": kinds("value"), "edge": kinds("VFieldRead", "VGlobalRead")}),
		rule("a write of the variable", "link", "in", map[string]any{"from": kinds("decl"), "edge": kinds(stores...)}),
		rule("the value stored", "operand", "in", map[string]any{"from": map[string]any{"has": []any{map[string]any{"family": "link", "adj": "out", "edge": kinds(stores...)}}},
			"edge": aux("RoleStored")}),
		rule("result ← callee", "ret", "in", map[string]any{"from": isCall, "edge": map[string]any{"narrow": "callee-query"}, "label": "push"}),
		rule("returned value", "return", "in", map[string]any{"from": kinds("slot")}),
		rule("parameter ← argument", "arg", "in", map[string]any{"from": map[string]any{"sources": []string{"Param"}},
			"edge": map[string]any{"narrow": "callee-query"}, "label": "pop", "context": "entered"}),
		rule("opened by the path", "operand", "in", map[string]any{"from": opensFile(), "edge": map[string]any{"slot": []int{firstArgument}}}),
		rule("the same path", "operand", "in", map[string]any{"from": calledAs(pathClean), "edge": map[string]any{"slot": []int{firstArgument}}}),
	}
	step := func(via string, from, edge map[string]any, lanes map[string]string) {
		by := map[string][]string{} // the lane it leads to ("": the one it comes from) → the lanes it comes from
		for _, in := range partLanes {
			to := lanes[in]
			if to == in {
				to = ""
			}
			by[to] = append(by[to], in)
		}
		for _, to := range slices.Sorted(maps.Keys(by)) {
			more := map[string]any{"from": from, "edge": edge, "inLanes": by[to]}
			if to != "" {
				more["lane"] = to
			}
			rules = append(rules, rule(via, "operand", "in", more))
		}
	}
	same, other := map[string]string{}, map[string]string{}
	for _, l := range partLanes {
		same[l], other[l] = l, pathOther
	}
	as := func(base, but map[string]string) map[string]string {
		l := maps.Clone(base)
		maps.Copy(l, but)
		return l
	}
	first := map[string]any{"slot": []int{firstArgument}}
	step("the directory of", calledAs(pathDir), first, as(other, map[string]string{pathWhole: pathDropped, pathEnding: pathDropped,
		"last": "last-dropped", "last-ending": "last-dropped"}))
	step("with an ending", map[string]any{"ops": []string{"Operator"}, "has": []any{map[string]any{"family": "operand", "adj": "in",
		"edge": map[string]any{"slot": []int{1}}, "to": plainText()}}}, map[string]any{"aux": []string{"RoleFlow"}, "slot": []int{0}},
		as(same, map[string]string{pathWhole: pathEnding, "last": "last-ending", pathFirst: pathOther, pathInner: pathOther}))
	step("the parts joined", calledAs(pathJoin), aux("RoleArg"), same)
	element := func(n int) map[string]any {
		return map[string]any{"family": "operand", "adj": "in", "edge": map[string]any{"slot": []int{firstArgument + n}}}
	}
	inner := map[string]string{pathOther: pathOther}
	for _, l := range partLanes {
		if l != pathOther {
			inner[l] = pathInner
		}
	}
	firsts := as(inner, map[string]string{pathWhole: pathFirst, pathEnding: pathFirst, pathDropped: pathFirst, pathFirst: pathFirst})
	lasts := as(same, map[string]string{pathWhole: "last", pathEnding: "last-ending", pathDropped: "last-dropped", pathFirst: pathInner})
	for n := range mostPartsAsked {
		list := func(last bool) map[string]any {
			l := map[string]any{"ops": []string{"ConstructCollection"}, "has": []any{map[string]any{"family": "operand", "adj": "out",
				"edge": aux("RoleArg"), "to": calledAs(pathJoin)}}}
			if last {
				l["hasNot"] = []any{element(n + 1)}
			} else {
				l["has"] = append(l["has"].([]any), element(n+1))
			}
			return l
		}
		at := map[string]any{"slot": []int{firstArgument + n}}
		only, before := lasts, inner
		if n == 0 {
			only, before = same, firsts
		}
		step("a part", list(true), at, only)
		step("a part", list(false), at, before)
	}
	step("a part of many", map[string]any{"ops": []string{"ConstructCollection"}, "has": []any{element(mostPartsAsked)}}, map[string]any{"aux": []string{"RoleFlow", "RoleStored"}}, other)
	ends := []any{map[string]any{"name": query.EndTarget, "when": opensFile()}}
	switch lane {
	case pathFile:
	case pathMade:
		ends = []any{map[string]any{"name": query.EndTarget, "when": map[string]any{"sources": []string{"Call"}, "not": opensFile(),
			"has": []any{map[string]any{"family": "ret", "adj": "in"}}}}}
	default:
		ends = []any{map[string]any{"name": query.EndTarget, "inLanes": []string{lane}, "when": map[string]any{"kinds": []string{"decl"}}},
			map[string]any{"name": query.EndTarget, "inLanes": []string{lane}, "when": map[string]any{"kinds": []string{"value"}}, "alone": true}}
	}
	return map[string]any{"name": "what a path is made of", "ask": "follow", "direction": "backward", "matchSites": true, "lanes": partLanes, "rules": rules, "ends": ends}
}

// pathParts are what one path is made of, by lane (pathLanes): the fields and variables on the way, and the values it ends at.
type pathParts map[string][]*query.Node

// partsOfRows are the parts of the path of each row of step rows of p, by the row's handle.
func (e *Engine) partsOfRows(ctx context.Context, p *stateRecipe, rows int) (map[string]pathParts, error) {
	out := map[string]pathParts{}
	asked := append([]string{pathFile, pathMade}, partLanes...)
	at := make([]int, len(asked))
	for i, lane := range asked {
		q := partsOf(lane)
		q["trajectories"], q["resultsOnly"] = query.GroupPerSourceOf+query.EndTarget, true
		at[i] = p.from(rows, q, nil)
	}
	for i, lane := range asked {
		of, err := e.perSource(ctx, p, at[i])
		if err != nil {
			return nil, err
		}
		for h, ns := range of {
			if out[h] == nil {
				out[h] = pathParts{}
			}
			as := cmp.Or(joinedLanes[lane], lane)
			out[h][as] = append(out[h][as], ns...)
		}
	}
	return out, nil
}

// perSource is the answer of step i of p, a follow grouped per source: what each start reaches, by the start's handle.
func (e *Engine) perSource(ctx context.Context, p *stateRecipe, i int) (map[string][]*query.Node, error) {
	if p.err != nil {
		return nil, p.err
	}
	s, err := e.rn.run(ctx, p.upTo(i))
	if err != nil {
		return nil, err
	}
	w := wrap(s)
	out := map[string][]*query.Node{}
	for j := range s.Nodes {
		g := &s.Nodes[j]
		from := w.byID[attr(g, query.TrajAttrStartNode)]
		if g.Kind != query.NodeGroup || from == nil {
			continue
		}
		ids, err := w.members(g.ID)
		if err != nil {
			return nil, err
		}
		out[from.Handle] = []*query.Node{}
		for _, id := range ids {
			out[from.Handle] = append(out[from.Handle], w.byID[id])
		}
	}
	return out, nil
}

// isText reports whether n is a constant text, and which.
func isText(n *query.Node) (string, bool) {
	return attr(n, "lit"), attr(n, "op") == "Literal" && attr(n, "lit") != ""
}

// texts are the constant texts among ns; known: they are all of what ns say the value may be.
func texts(ns []*query.Node) (out []string, known bool) {
	known = len(ns) > 0
	for _, n := range ns {
		if t, ok := isText(n); ok {
			out = append(out, strings.Trim(t, `"`))
		} else if attr(n, "op") != "" {
			known = false
		}
	}
	slices.Sort(out)
	return slices.Compact(out), known
}

// sameAnswer is what is known of two paths being one.
type sameAnswer int

const (
	notSame      sameAnswer = iota
	mayBeSame               // nothing shows that they are, nor that they are not
	oneOfSeveral            // they share a field, a variable or a value, and one of them has several values, or a part that is not known
	isSame
)

// tail is what stands in path p after its first part, with directory in the path of the directory p is in, as one constant text; ended: a
// constant ending follows it, which is not read. ok is false where the text is not known, or not one.
func (p pathParts) tail(directory bool) (text string, ended, ok bool) {
	lanes, last := 0, []*query.Node(nil)
	for _, lane := range []string{pathWhole, pathEnding, pathDropped} {
		if len(p[lane]) > 0 {
			lanes, last = lanes+1, append(last, p[lane]...)
		}
	}
	end, known := texts(last)
	inner, all := texts(p[pathInner])
	if len(p[pathOther]) > 0 || !known || len(end) != 1 || len(p[pathInner]) > 0 && (!all || len(inner) != 1) || lanes > 1 && (!directory || len(p[pathDropped]) > 0) {
		return "", false, false
	}
	text = path.Join(append(inner, end[0])...)
	if len(p[pathDropped]) > 0 {
		text = path.Dir(text)
	}
	if directory {
		return path.Dir(text), false, true
	}
	return text, len(p[pathEnding]) > 0, true
}

// sameInner reports whether the texts between the first and the last part of a and b are the same.
func sameInner(a, b pathParts) bool {
	x, xAll := texts(a[pathInner])
	y, yAll := texts(b[pathInner])
	return slices.Equal(x, y) && (len(a[pathInner]) == 0 || xAll) && (len(b[pathInner]) == 0 || yAll)
}

// start are the values of the first part of p. A text that stands between the first and the last part too is no value of it: it is the first
// of parts joined before, as "data" of Join(root, Join("data", "state")).
func (p pathParts) start() []*query.Node {
	inner, _ := texts(p[pathInner])
	return slices.DeleteFunc(slices.Clone(p[pathFirst]), func(n *query.Node) bool {
		t, ok := isText(n)
		return ok && slices.Contains(inner, strings.Trim(t, `"`))
	})
}

// same says whether p, or with directory the directory p is in, is the file or the directory b. Two paths are one where both are the
// same value, or a read of the same field or variable, whatever the object, or are joined of the same first part and the same value or
// constant text after it. One constant text alone is no reason: it may be anything. Where one may have a value the other has not, they are
// one on some way only.
func (p pathParts) same(b pathParts, directory bool, shared func(x, y []*query.Node) bool) sameAnswer {
	of, in := p[pathWhole], b[pathWhole]
	if directory {
		of, in = append(slices.Clone(of), p[pathEnding]...), b[pathDropped]
	}
	pFirst, bFirst := p.start(), b.start()
	some := shared
	anew := !sameEnds(p[pathMade], b[pathMade])
	shared = func(x, y []*query.Node) bool { return some(x, y) && sameEnds(x, y) && (!anew || !differs(x)) }
	first := shared(pFirst, bFirst)
	alike := (first || !slices.ContainsFunc(append(slices.Clone(pFirst), bFirst...), notText)) && sameInner(p, b)
	x, xEnded, xKnown := p.tail(directory)
	y, yEnded, yKnown := b.tail(false)
	known := xKnown && yKnown
	switch {
	case !directory && (shared(p[pathFile], b[pathFile]) || alike && shared(p[pathDropped], b[pathDropped])), alike && shared(of, in):
		return isSame
	case first && known && !mayMeet(x, xEnded, y, yEnded):
		return notSame
	case first && known && !xEnded && !yEnded:
		return isSame
	case directory && alike && shared(p[pathWhole], b[pathWhole]), !directory && alike && shared(p[pathWhole], b[pathDropped]):
		return notSame // one is the directory of the other
	case xKnown && shared(pFirst, b[pathWhole]): // b is what p is joined to, or is made of the same first part
		switch {
		case directory && (x == "." || yKnown && x == y):
			return isSame
		case !yKnown && len(bFirst) == 0 && x != ".":
			return notSame
		}
	}
	switch {
	case some(of, in), !directory && (some(p[pathFile], b[pathFile]) || some(p[pathWhole], b[pathWhole])),
		some(pFirst, append(slices.Clone(bFirst), b[pathWhole]...)) && mayShareText(p, b, directory):
		return oneOfSeveral
	}
	return mayBeSame
}

// mayShareText reports whether what stands after the first part of p, or with directory of the directory p is in, may be what stands after
// that of b, where each may have several texts.
func mayShareText(p, b pathParts, directory bool) bool {
	last := func(p pathParts) ([]string, bool) {
		ts, known := texts(append(append(slices.Clone(p[pathWhole]), p[pathEnding]...), p[pathDropped]...))
		return ts, known && len(p[pathInner])+len(p[pathOther])+len(p[pathDropped]) == 0
	}
	xs, xKnown := last(p)
	if directory {
		for i := range xs {
			xs[i] = path.Dir(xs[i])
		}
	}
	ys, yKnown := last(b)
	if !yKnown && len(b[pathFirst]) == 0 && !slices.ContainsFunc(b[pathWhole], func(n *query.Node) bool { _, ok := isText(n); return ok }) {
		ys, yKnown = []string{"."}, true // b is what the parts of p are joined to
	}
	if !xKnown || !yKnown {
		return true
	}
	return slices.ContainsFunc(xs, func(x string) bool {
		return slices.ContainsFunc(ys, func(y string) bool {
			return mayMeet(x, !directory && len(p[pathEnding]) > 0, y, len(b[pathEnding]) > 0)
		})
	})
}

// differs reports whether a value that ends at ns may be another where another call of a function gives it: one is made on the way, or it
// is one of several texts.
func differs(ns []*query.Node) bool {
	several, _ := texts(ns)
	return len(several) > 1 || slices.ContainsFunc(ns, func(n *query.Node) bool { return attr(n, "op") != "" && attr(n, "op") != "Param" && notText(n) })
}

// sameEnds reports whether the values x and y end at are the same ones, a constant text by what it says.
func sameEnds(x, y []*query.Node) bool {
	ends := func(ns []*query.Node) map[string]bool {
		out := map[string]bool{}
		for _, n := range ns {
			if t, ok := isText(n); ok {
				out[t] = true
			} else if attr(n, "op") != "" {
				out[n.Handle] = true
			}
		}
		return out
	}
	return maps.Equal(ends(x), ends(y))
}

// mayMeet reports whether paths x and y, each with an ending after it that is not known where ended is set, may be one.
func mayMeet(x string, xEnded bool, y string, yEnded bool) bool {
	if !xEnded && !yEnded {
		return x == y
	}
	from := func(long, short string) bool {
		return path.Dir(long) == path.Dir(short) && strings.HasPrefix(long, short)
	}
	return yEnded && from(x, y) || xEnded && from(y, x)
}

func notText(n *query.Node) bool { _, ok := isText(n); return !ok }

// at is p where it stands in lane in of another path: p is what a parameter there is given.
func (p pathParts) at(in string) pathParts {
	as := map[string]string{}
	switch in {
	case pathWhole:
		return p
	case pathEnding:
		as = map[string]string{pathWhole: pathEnding, pathEnding: pathEnding, pathFirst: pathFirst, pathInner: pathInner}
	case pathDropped:
		as = map[string]string{pathWhole: pathDropped, pathEnding: pathDropped, pathFirst: pathFirst, pathInner: pathInner}
	case pathFirst:
		as = map[string]string{pathWhole: pathFirst, pathFirst: pathFirst, pathInner: pathInner}
		if len(p[pathFirst]) > 0 {
			as[pathWhole] = pathInner
		}
	case pathInner:
		as = map[string]string{pathWhole: pathInner, pathFirst: pathInner, pathInner: pathInner}
	}
	out := pathParts{pathFile: p[pathFile], pathMade: p[pathMade]}
	for _, lane := range pathLanes {
		to := as[lane]
		if to == "" {
			to = pathOther
		}
		if len(p[lane]) > 0 {
			out[to] = append(out[to], p[lane]...)
		}
	}
	return out
}

// params are the parameters of the function the path is in that it is made of: which path it is says each call of the function.
func (p pathParts) params() []*query.Node {
	var out []*query.Node
	for _, lane := range pathLanes {
		for _, n := range p[lane] {
			if attr(n, "op") == "Param" {
				out = append(out, n)
			}
		}
	}
	return out
}

// given is p with what of has for a parameter in its place.
func (p pathParts) given(of map[string]pathParts) pathParts {
	out := pathParts{pathFile: slices.Clone(p[pathFile]), pathMade: slices.Clone(p[pathMade])}
	for _, lane := range pathLanes {
		for _, n := range p[lane] {
			arg, ok := of[n.Handle]
			if !ok {
				out[lane] = append(out[lane], n)
				continue
			}
			for l, ns := range arg.at(lane) { // with what it comes out of (pathMade)
				out[l] = append(out[l], ns...)
			}
		}
	}
	return out
}
