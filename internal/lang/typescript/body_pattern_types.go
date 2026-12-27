package typescript

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Destructuring types (LANG2 note §1.2): a name a pattern binds has the type of the part of the destructured value
// it receives: a member's (object pattern), an element's (array pattern: a tuple's slot, an array's element) of the
// pattern's own type, which is its parameter's (declared, or given by the call that passes the callback), its
// variable's (declared, or its initialiser's) or its for…of element's. A default replaces undefined: the part
// without undefined. A rest element's type is not established.

// patStep is one step from a pattern to a name it binds: a member by name, or an element by index.
type patStep struct {
	member string
	index  int
	dflt   bool // the part has a default (its undefined is replaced)
}

// patternType is the type of the name id an object or array pattern binds (not established for a name bound
// otherwise or a rest element).
func (f *fn) patternType(id nid, c *sctx) model.TypeIx {
	var steps []patStep
	x := id
	for {
		st, container, ok := f.patternStep(x)
		if !ok {
			break
		}
		steps = append(steps, st)
		x = container
	}
	if len(steps) == 0 {
		return f.unknown()
	}
	return f.walkPattern(f.patternRoot(x, c), steps)
}

// patternStep is how pattern part x is reached from the pattern holding it (a member or an element, a default
// replacing undefined), and that pattern; ok is false when x is no part of a pattern, or a part whose type is not
// established (a computed key, a rest element, an element after a hole).
func (f *fn) patternStep(x nid) (st patStep, container nid, ok bool) {
	s := f.s
	p := s.parent[x]
	switch s.k(p) {
	case "object_pattern":
		if s.k(x) == "shorthand_property_identifier_pattern" {
			return patStep{member: s.text(x)}, p, true
		}
	case "object_assignment_pattern":
		if s.child(p, "left") == x && s.k(x) == "shorthand_property_identifier_pattern" && s.k(s.parent[p]) == "object_pattern" {
			return patStep{member: s.text(x), dflt: true}, s.parent[p], true
		}
	case "pair_pattern":
		if key := s.child(p, "key"); s.child(p, "value") == x && s.k(key) != "computed_property_name" {
			return patStep{member: propertyName(s, key)}, s.parent[p], true
		}
	case "assignment_pattern":
		if s.child(p, "left") == x {
			st, container, ok = f.patternStep(p)
			st.dflt = true
			return st, container, ok
		}
	case "array_pattern":
		if s.k(x) == "rest_pattern" || strings.Contains(s.text(p), ",,") || strings.HasPrefix(strings.TrimLeft(s.text(p)[1:], " \t\n"), ",") {
			return patStep{}, noNode, false // a rest element, or a hole before the element: its index is not the child's
		}
		for i, ch := range s.children(p) {
			if ch == x {
				return patStep{index: i}, p, true
			}
		}
	}
	return patStep{}, noNode, false
}

// walkPattern applies steps (innermost last) to the type of the pattern's root.
func (f *fn) walkPattern(t model.TypeIx, steps []patStep) model.TypeIx {
	for i := len(steps) - 1; i >= 0; i-- {
		st := steps[i]
		if st.member != "" {
			t = f.lookup(t, st.member).typ
		} else {
			t = f.elementType(t, st.index)
		}
		if st.dflt {
			t = f.nonNull(t)
		}
		if !f.established(t) {
			return f.unknown()
		}
	}
	return t
}

// elementType is element i of a value of type t an array pattern reads: a tuple's slot, an array's element, an
// iterable's element.
func (f *fn) elementType(t model.TypeIx, i int) model.TypeIx {
	sp, ok := f.tb.specs[t]
	switch {
	case !ok:
	case sp.Kind == model.TypeTuple:
		if i < len(sp.Members) {
			return sp.Members[i].Type
		}
	case sp.Kind == model.TypeSlice:
		return sp.Elem
	default:
		if e, ok := f.iterElem(t, false); ok {
			return e
		}
	}
	return f.unknown()
}

// patternRoot is the type of the value pattern pat destructures: its parameter's (annotated, or the contextual type
// the call passing the callback gives), its declarator's (annotated, or its initialiser's), a for…of's element.
func (f *fn) patternRoot(pat nid, c *sctx) model.TypeIx {
	s := f.s
	p := s.parent[pat]
	switch s.k(p) {
	case "required_parameter", "optional_parameter":
		if how, tn := annotated(s, p); how == tyNode {
			return f.w.typ(tn)
		}
		return f.paramContext(p)
	case "variable_declarator":
		if s.child(p, "name") != pat {
			return f.unknown()
		}
		if how, tn := annotated(s, p); how == tyNode {
			return f.w.typ(tn)
		}
		return f.staticType(s.child(p, "value"), c)
	case "for_in_statement":
		if s.child(p, "left") == pat && s.token(p, "of") {
			e, _ := f.iterElem(f.staticType(s.child(p, "right"), c), s.token(p, "await"))
			return e
		}
	}
	return f.unknown()
}

// paramContext is the contextual type of parameter node p of a closure of the group: what the call passing the
// closure gave its position.
func (f *fn) paramContext(p nid) model.TypeIx {
	s := f.s
	list := s.parent[p]
	fnNode := s.parent[list]
	d, ok := f.m.index().declAt[fnNode]
	if !ok {
		return f.unknown()
	}
	ps, ok := f.g.ctx[d]
	if !ok {
		return f.unknown()
	}
	pos := 0
	for _, ch := range s.children(list) {
		if ch == p {
			break
		}
		if pat := s.child(ch, "pattern"); pat == noNode || s.k(pat) != "this" {
			pos++
		}
	}
	if pos >= len(ps) {
		return f.unknown()
	}
	return f.imported(ps[pos])
}
