package memgraph

import (
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Text templates: the one way a text is made, held as a sequence of constant text, values and holes. Where
// a text is made in more than one way (branches, the arguments of several callers), the ways are joined into one
// template (exprArena.join): path segments all ways share stay, the segments they differ in are a value. A text built
// in n branches is one template, never the 2^n sequences it can be, and every reading of it (filling its holes at a
// call site, matching it to a route) is one pass. A route pattern absorbs what the ways differ in when they reach one
// endpoint (a parameter, a catch-all); ways reaching different endpoints are not told apart. Expressions are interned:
// equal expressions are one node.

// texpr is an interned text expression of a network run.
type texpr uint32

// exprKind is what a text expression is.
type exprKind uint8

const (
	exprLit  exprKind = iota // constant text (text; "" is the empty text)
	exprVal                  // a value whose text is not known
	exprHole                 // a parameter of callable fn (with member: that member of it) a call site fills
	exprCat                  // its kids in sequence
)

// exprNode is one interned expression.
type exprNode struct {
	kind   exprKind
	text   string
	fn     uint32
	at     model.OpIx
	member string
	kids   []texpr
}

// exprArena holds a run's interned expressions and what is known of each.
type exprArena struct {
	nodes  []exprNode
	intern map[string]texpr
	flags  map[texpr]exprFlags
	// matchSteps counts the states the path automata (network_pathmatch.go) stepped reading the arena's shapes: the
	// network run's route match work
	matchSteps int64
}

// exprFlags are what an expression holds: constant text, a hole.
type exprFlags struct {
	constant, holed bool
}

func newExprArena() *exprArena {
	a := &exprArena{intern: map[string]texpr{}, flags: map[texpr]exprFlags{}}
	a.add(exprNode{kind: exprLit}) // 0: the empty text
	a.add(exprNode{kind: exprVal}) // 1: a value
	return a
}

// emptyText and valueText are the arena's empty text and its value.
const (
	emptyText texpr = 0
	valueText texpr = 1
)

func (a *exprArena) add(n exprNode) texpr {
	var b strings.Builder
	b.WriteByte(byte('0' + n.kind))
	switch n.kind {
	case exprLit:
		b.WriteString(n.text)
	case exprHole:
		b.WriteString(strconv.FormatUint(uint64(n.fn), 10) + "." + strconv.FormatUint(uint64(n.at), 10) + "." + n.member)
	case exprCat:
		for _, k := range n.kids {
			b.WriteString(strconv.FormatUint(uint64(k), 10) + ",")
		}
	}
	k := b.String()
	if e, ok := a.intern[k]; ok {
		return e
	}
	e := texpr(len(a.nodes))
	a.nodes = append(a.nodes, n)
	a.intern[k] = e
	return e
}

func (a *exprArena) node(e texpr) *exprNode { return &a.nodes[e] }

// lit is constant text t.
func (a *exprArena) lit(t string) texpr {
	if t == "" {
		return emptyText
	}
	return a.add(exprNode{kind: exprLit, text: t})
}

// hole is the hole of the parameter whose OpParam op is at, of callable fn (with member: that member of it).
func (a *exprArena) hole(fn uint32, at model.OpIx, member string) texpr {
	return a.add(exprNode{kind: exprHole, fn: fn, at: at, member: member})
}

// cat is parts in sequence: nested sequences flattened, empty texts dropped, adjacent constant texts joined.
func (a *exprArena) cat(parts ...texpr) texpr {
	var kids []texpr
	push := func(k texpr) {
		if k == emptyText {
			return
		}
		if n := len(kids); n > 0 && a.node(kids[n-1]).kind == exprLit && a.node(k).kind == exprLit {
			kids[n-1] = a.lit(a.node(kids[n-1]).text + a.node(k).text)
			return
		}
		kids = append(kids, k)
	}
	for _, p := range parts {
		if n := a.node(p); n.kind == exprCat {
			for _, k := range n.kids {
				push(k)
			}
			continue
		}
		push(p)
	}
	switch len(kids) {
	case 0:
		return emptyText
	case 1:
		return kids[0]
	}
	return a.add(exprNode{kind: exprCat, kids: kids})
}

// segments are e's path segments: e's parts split at each "/" of its constant text, each segment its parts in
// sequence.
func (a *exprArena) segments(e texpr) []texpr {
	parts := []texpr{e}
	if n := a.node(e); n.kind == exprCat {
		parts = n.kids
	}
	var segs []texpr
	var cur []texpr
	for _, p := range parts {
		n := a.node(p)
		if n.kind != exprLit {
			cur = append(cur, p)
			continue
		}
		pieces := strings.Split(n.text, "/")
		for i, t := range pieces {
			if i > 0 {
				segs = append(segs, a.cat(cur...))
				cur = nil
			}
			cur = append(cur, a.lit(t))
		}
	}
	return append(segs, a.cat(cur...))
}

// join is the one template of the ways ways a text is made (noWay: not a way), noWay when none is. Ways with as many
// path segments keep each segment they all share, a segment they differ in is a value; ways with different numbers of
// segments keep the leading and trailing segments they all share, the segments between are one value. A way that is
// a value alone (its text not known at all) is not joined when another way is known.
func (a *exprArena) join(ways ...texpr) texpr {
	var ws []texpr
	for _, w := range ways {
		if w != noWay {
			ws = append(ws, w)
		}
	}
	slices.Sort(ws)
	ws = slices.Compact(ws)
	if i := slices.Index(ws, valueText); i >= 0 && len(ws) > 1 {
		ws = slices.Delete(ws, i, i+1) // a way whose text is not known at all names no route: the known ways do
	}
	switch len(ws) {
	case 0:
		return noWay
	case 1:
		return ws[0]
	}
	segs := make([][]texpr, len(ws))
	least, same := -1, true
	for i, w := range ws {
		segs[i] = a.segments(w)
		if least >= 0 && len(segs[i]) != least {
			same = false
		}
		if least < 0 || len(segs[i]) < least {
			least = len(segs[i])
		}
	}
	shared := func(at func(s []texpr) texpr) (texpr, bool) {
		x := at(segs[0])
		for _, s := range segs[1:] {
			if at(s) != x {
				return 0, false
			}
		}
		return x, true
	}
	var out []texpr
	if same {
		for j := 0; j < least; j++ {
			x, ok := shared(func(s []texpr) texpr { return s[j] })
			if !ok {
				x = valueText
			}
			out = append(out, x)
		}
	} else {
		var head, tail []texpr
		for j := 0; j < least; j++ {
			x, ok := shared(func(s []texpr) texpr { return s[j] })
			if !ok {
				break
			}
			head = append(head, x)
		}
		for j := 0; j < least-len(head); j++ {
			x, ok := shared(func(s []texpr) texpr { return s[len(s)-1-j] })
			if !ok {
				break
			}
			tail = append([]texpr{x}, tail...)
		}
		out = append(append(head, valueText), tail...)
	}
	parts := make([]texpr, 0, 2*len(out))
	for j, x := range out {
		if j > 0 {
			parts = append(parts, a.lit("/"))
		}
		parts = append(parts, x)
	}
	return a.cat(parts...)
}

// flagsOf are what e holds.
func (a *exprArena) flagsOf(e texpr) exprFlags {
	if f, ok := a.flags[e]; ok {
		return f
	}
	n := a.node(e)
	var f exprFlags
	switch n.kind {
	case exprLit:
		f.constant = n.text != ""
	case exprHole:
		f.holed = true
	case exprCat:
		for _, k := range n.kids {
			kf := a.flagsOf(k)
			f.constant, f.holed = f.constant || kf.constant, f.holed || kf.holed
		}
	}
	a.flags[e] = f
	return f
}

// subst is e with each hole replaced by what with gives for it (memo: the substitutions already made); constant
// reports whether a hole took constant text.
func (a *exprArena) subst(e texpr, with func(h *exprNode) (texpr, error), memo map[texpr]texpr) (texpr, error) {
	if !a.flagsOf(e).holed {
		return e, nil
	}
	if r, ok := memo[e]; ok {
		return r, nil
	}
	n := a.node(e)
	var r texpr
	switch n.kind {
	case exprHole:
		h := *n
		var err error
		if r, err = with(&h); err != nil {
			return 0, err
		}
	case exprCat:
		kids := make([]texpr, len(n.kids))
		copy(kids, n.kids)
		for i, k := range kids {
			s, err := a.subst(k, with, memo)
			if err != nil {
				return 0, err
			}
			kids[i] = s
		}
		r = a.cat(kids...)
	}
	memo[e] = r
	return r, nil
}

// wholeHoles appends to out the parameters (OpParam ops) of callable fn whose whole value is a hole of e (no member).
func (a *exprArena) wholeHoles(e texpr, fn uint32, out []model.OpIx) []model.OpIx {
	if !a.flagsOf(e).holed {
		return out
	}
	n := a.node(e)
	switch n.kind {
	case exprHole:
		if n.fn == fn && n.member == "" {
			out = append(out, n.at)
		}
	case exprCat:
		for _, k := range n.kids {
			out = a.wholeHoles(k, fn, out)
		}
	}
	return out
}

// unfilled is e with every hole a value.
func (a *exprArena) unfilled(e texpr) texpr {
	if !a.flagsOf(e).holed {
		return e
	}
	n := a.node(e)
	if n.kind == exprHole {
		return valueText
	}
	kids := make([]texpr, len(n.kids))
	for i, k := range n.kids {
		kids[i] = a.unfilled(k)
	}
	return a.cat(kids...)
}

// method is the request method template e names: a constant text names a method (MethodAny when it names none), a
// hole is a method hole, anything else is not known.
func (a *exprArena) method(e texpr, rule model.RequestMethod) methodTok {
	n := a.node(e)
	switch n.kind {
	case exprHole:
		return methodTok{hole: true, fn: n.fn, at: n.at, member: n.member, rule: rule}
	case exprLit:
		m, ok := methodNamed(n.text)
		if !ok {
			m = model.MethodAny
		}
		return methodTok{m: m, rule: rule}
	}
	return methodTok{m: model.MethodAny, rule: rule}
}
