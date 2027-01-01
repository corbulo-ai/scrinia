package java

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Resources: routes whose path and request method are annotations of their own (JAX-RS: @Path, @GET), and whose path may lead through a
// method that gives the object that serves the rest. Such a method, a locator, has a path and no request method: it runs for each request
// below its path, before the method that serves it, and what it returns is asked on. A class that only a locator gives is served nowhere by
// itself: its routes are those of each way that leads to it.
//
// The classes a locator may give are read from what it returns: the class of an object made there, every class of the program that stands for
// the type of any other value, and where that type says nothing (Object), what the method called returns, in each class that has it. Where
// none is found, the locator is a route of its own whose handler is not known: below its path there is something.

// reached is one way to a class: the path it is under, and the locators on the way, the first the outermost.
type reached struct {
	prefix  mapped
	through []*annotated
}

// resources are the ways to each class of the unit, by its binary name.
type resources struct {
	once  sync.Once
	ways  map[string][]reached
	lost  map[*annotated]bool // the locators of which no class is found
	slots map[string][]*annotated
	below map[string][]string // the classes that derive from one, directly
	again map[served]bool
}

// served is way number way to class bin, for method m that serves its objects: in again where it is a route that another class has: a
// locator that gives an object of a class or of one that derives from it leads to the methods of the first twice.
type served struct {
	bin string
	m   *annotated
	way int
}

// same reports whether both ways are under one path through the same locators.
func (w reached) same(o reached) bool {
	return w.prefix == o.prefix && slices.Equal(w.through, o.through)
}

// findAgain finds the routes that several classes have: that of the class that declares the method counts, or of the first by name.
func (u *unit) findAgain(s *resources, bins []string) {
	s.again = map[served]bool{}
	type route struct {
		reached
		rest string // what the annotations of the class add
	}
	has := map[*annotated][]route{}
	for _, own := range []bool{true, false} {
		for _, bin := range bins {
			if len(s.ways[bin]) == 0 {
				continue
			}
			above := u.above(bin)
			for _, m := range u.serving(bin) {
				if slices.Contains(u.classes[bin].methods, m) != own {
					continue
				}
				var rest strings.Builder
				for _, k := range u.narrowed(m, above) {
					fmt.Fprint(&rest, k.Fixed, placesOf(named(k.written, k.Names)))
				}
				for _, b := range u.boundTo(m, above) {
					fmt.Fprintf(&rest, " %p", b)
				}
				for i, w := range s.ways[bin] {
					if slices.ContainsFunc(has[m], func(r route) bool { return r.same(w) && r.rest == rest.String() }) {
						s.again[served{bin, m, i}] = true
						continue
					}
					has[m] = append(has[m], route{w, rest.String()})
				}
			}
		}
	}
}

// waysShown is the most ways to one class that are followed: locators that lead to one another by many names would else be followed without
// end. Every class of a program is reached by a few.
const waysShown = 256

// resourcesOf finds the ways to every class once.
func (u *unit) resourcesOf() *resources {
	s := &u.served
	s.once.Do(func() {
		s.ways, s.lost, s.slots, s.below = map[string][]reached{}, map[*annotated]bool{}, map[string][]*annotated{}, map[string][]string{}
		if !u.annotations.resources {
			return
		}
		bins := make([]string, 0, len(u.classes))
		for bin := range u.classes {
			bins = append(bins, bin)
		}
		slices.Sort(bins)
		for _, bin := range bins {
			info := u.classes[bin]
			for _, b := range append([]string{info.super}, info.ifaces...) {
				if b != "" {
					s.below[b] = append(s.below[b], bin)
				}
			}
			for _, m := range info.methods {
				for _, slot := range m.slots {
					s.slots[slot] = append(s.slots[slot], m)
				}
			}
		}
		for _, bin := range bins {
			if u.made(bin) {
				if p, ok := u.pathOf(u.above(bin)); ok {
					u.reach(s, bin, reached{prefix: mapped{}.under(p)})
				}
			}
		}
		u.findAgain(s, bins)
	})
	return s
}

// made reports whether an object of class bin can be.
func (u *unit) made(bin string) bool {
	info := u.classes[bin]
	return info != nil && !info.abstract && info.kind != "INTERFACE" && info.kind != "ANNOTATION_TYPE"
}

// pathOf is the path that the nearest of the classes above states.
func (u *unit) pathOf(above []string) (mapped, bool) {
	for _, b := range above {
		if info := u.classes[b]; info != nil {
			for _, k := range u.known(info.anns) {
				if k.Role == AnnotationPath {
					return k.path(), true
				}
			}
		}
	}
	return mapped{}, false
}

// path is what an annotation of a path states.
func (k stated) path() mapped {
	if ps := placesOf(named(k.written, k.Names)); len(ps) == 1 {
		return ps[0]
	}
	return mapped{unknown: true}
}

// serving are the methods that serve an object of class bin, its own and those it inherits, each once.
func (u *unit) serving(bin string) []*annotated {
	var out []*annotated
	filled := map[string]bool{}
	for _, b := range u.above(bin) {
		info := u.classes[b]
		if info == nil {
			continue
		}
		for _, m := range info.methods {
			if m.m.Ctor || m.m.Body == nil || slices.ContainsFunc(m.slots, func(s string) bool { return filled[s] }) {
				continue
			}
			for _, s := range m.slots {
				filled[s] = true
			}
			out = append(out, m)
		}
	}
	return out
}

// resource is what the annotations of a method say of it as part of a resource: its request methods, its path, and whether either is there.
// A method without any of these annotations has those of the one it replaces.
func (u *unit) resource(m *annotated, above []string) (verbs []stated, path mapped, hasPath bool) {
	for _, o := range u.replaced(m, above) {
		for _, k := range u.known(annsOf(o.d, o.m.Anns)) {
			switch {
			case k.Role == AnnotationVerb:
				verbs = append(verbs, k)
			case k.Role == AnnotationPath && !hasPath:
				path, hasPath = k.path(), true
			}
		}
		if hasPath || len(verbs) > 0 {
			break
		}
	}
	return verbs, path, hasPath
}

// replaced are method m and those of the classes above that it replaces.
func (u *unit) replaced(m *annotated, above []string) []*annotated {
	same := []*annotated{m}
	for _, b := range above {
		info := u.classes[b]
		if info == nil {
			continue
		}
		for _, o := range info.methods {
			if o != m && len(m.slots) > 0 && slices.ContainsFunc(o.slots, func(s string) bool { return slices.Contains(m.slots, s) }) {
				same = append(same, o)
			}
		}
	}
	return same
}

// reach adds way w to class bin, and the ways that its locators lead on.
func (u *unit) reach(s *resources, bin string, w reached) {
	if len(s.ways[bin]) >= waysShown || slices.ContainsFunc(s.ways[bin], w.same) {
		return
	}
	s.ways[bin] = append(s.ways[bin], w)
	above := u.above(bin)
	for _, m := range u.serving(bin) {
		verbs, path, ok := u.resource(m, above)
		if !ok || len(verbs) > 0 || slices.Contains(w.through, m) {
			continue
		}
		next := reached{prefix: w.prefix.under(path), through: append(slices.Clone(w.through), m)}
		given := u.gives(m, bin, map[*annotated]bool{})
		if len(given) == 0 {
			s.lost[m] = true
		}
		for _, c := range given {
			u.reach(s, c, next)
		}
	}
}

// gives are the classes of the unit that an object returned by method m of an object of class bin may be of, in order.
func (u *unit) gives(m *annotated, bin string, seen map[*annotated]bool) []string {
	if seen[m] || m.m.Body == nil {
		return nil
	}
	seen[m] = true
	found := map[string]bool{}
	locals := map[int][]*Node{}
	var returned []*Node
	walkNodes(m.m.Body, func(n *Node) {
		switch {
		case n.K == "VARIABLE" && n.Var != nil && n.Var.Init != nil:
			locals[n.Var.L] = append(locals[n.Var.L], n.Var.Init)
		case n.K == "ASSIGNMENT" && n.LHS != nil && n.LHS.L != 0:
			locals[n.LHS.L] = append(locals[n.LHS.L], n.RHS)
		case n.K == "RETURN" && n.X != nil:
			returned = append(returned, n.X)
		}
	})
	done := map[*Node]bool{}
	var of func(n *Node)
	of = func(n *Node) {
		if n == nil || done[n] {
			return
		}
		done[n] = true
		switch n.K {
		case "PARENTHESIZED", "TYPE_CAST":
			of(n.X)
			return
		case "CONDITIONAL_EXPRESSION":
			of(n.Then)
			of(n.Else)
			return
		case "NULL_LITERAL":
			return
		case "NEW_CLASS":
			if n.Class != nil && n.Class.Bin != "" {
				found[n.Class.Bin] = true
			} else if c := m.d.unitClass(n.T); c != "" {
				found[c] = true
			}
			return
		}
		if n.K == "IDENTIFIER" && n.Name == "this" {
			if found[bin] = true; !u.made(bin) {
				for _, d := range u.derived(bin) {
					found[d] = true
				}
			}
			return
		}
		if c := m.d.unitClass(n.T); c != "" {
			for _, d := range append([]string{c}, u.derived(c)...) {
				if u.made(d) {
					found[d] = true
				}
			}
			return
		}
		if n.L != 0 && len(locals[n.L]) > 0 {
			for _, v := range locals[n.L] {
				of(v)
			}
			return
		}
		if n.K == "METHOD_INVOCATION" { // its type says nothing of the object: what does the method return?
			r := m.d.ref(n.Ref)
			if r == nil {
				return
			}
			for _, slot := range slotsOf(r) {
				for _, o := range u.served.slots[slot] { // methods of one name and form, of any class
					if !u.standsFor(o.owner, m.d.ref(r.Owner)) {
						continue
					}
					for _, c := range u.gives(o, o.owner, seen) {
						found[c] = true
					}
				}
			}
			if r.Static {
				if c := m.d.ref(r.Owner); c != nil && u.classes[c.Bin] != nil {
					for _, o := range u.classes[c.Bin].methods {
						if or := o.d.ref(o.m.Self); or != nil && or.Name == r.Name && or.Sig == r.Sig {
							for _, c := range u.gives(o, o.owner, seen) {
								found[c] = true
							}
						}
					}
				}
			}
		}
	}
	for _, n := range returned {
		of(n)
	}
	out := make([]string, 0, len(found))
	for c := range found {
		if u.made(c) {
			out = append(out, c)
		}
	}
	slices.Sort(out)
	return out
}

// standsFor reports whether class bin of the unit is the class of, or derives from it.
func (u *unit) standsFor(bin string, of *Ref) bool {
	if of == nil {
		return false
	}
	if of.Origin == "source" {
		return u.subclassOf(bin, of.Bin)
	}
	return slices.ContainsFunc(u.above(bin), func(b string) bool { return slices.Contains(u.classes[b].libraryBasesOrNone(), of.Q) })
}

// derived are the classes of the unit that derive from bin.
func (u *unit) derived(bin string) []string {
	out := slices.Clone(u.served.below[bin])
	for i := 0; i < len(out); i++ {
		for _, c := range u.served.below[out[i]] {
			if !slices.Contains(out, c) {
				out = append(out, c)
			}
		}
	}
	return out
}

// resourceRegisters are the calls for the routes of class c: for each way to it and each request method of each of its methods, one call of
// that method's annotation with the whole path, the locators of the way, what is bound to the method by name, and the method; and what each
// method, and each locator, is given of a request.
func (ft *fileTr) resourceRegisters(c *Class) []*ctree.Stmt {
	u := ft.u
	ways := u.resourcesOf().ways[c.Bin]
	if len(ways) == 0 {
		return nil
	}
	var out []*ctree.Stmt
	above := u.above(c.Bin)
	for _, m := range u.serving(c.Bin) {
		verbs, path, hasPath := u.resource(m, above)
		r := m.d.ref(m.m.Self)
		if r == nil || len(verbs) == 0 && !hasPath {
			continue
		}
		at := func(w written) ctree.Site {
			switch {
			case w.d == ft.d:
				return ctree.Site{Start: w.a.S, End: w.a.E}
			case m.d == ft.d:
				return ctree.Site{Start: m.m.S, End: m.m.S + uint32(len(m.m.Name))}
			}
			return ctree.Site{Start: c.S, End: c.S + 1} // written in another file: the class it registers for
		}
		literal := func(site ctree.Site, p mapped) *ctree.Expr {
			if p.unknown {
				return &ctree.Expr{Kind: ctree.ExprOpaque, Site: site, Row: rowAnnotations, Reason: model.ReasonDynamicName, Type: ctree.Basic(model.BasicString, 0)}
			}
			return &ctree.Expr{Kind: ctree.ExprLit, Site: site, Row: rowAnnotations, Lit: model.LitString, Text: p.text, Type: ctree.Basic(model.BasicString, 0)}
		}
		var also []*ctree.Expr
		for _, k := range u.narrowed(m, above) {
			all := mapped{}
			for i, p := range placesOf(named(k.written, k.Names)) {
				if i > 0 {
					all.text += ", "
				}
				all.text, all.unknown = all.text+p.text, all.unknown || p.unknown
			}
			x := literal(at(k.written), all)
			x.Keyword = k.Fixed
			also = append(also, x)
		}
		bound := u.boundTo(m, above)
		for i, w := range ways {
			if u.served.again[served{c.Bin, m, i}] {
				continue
			}
			whole := w.prefix.under(path)
			if !hasPath {
				whole = w.prefix
			}
			for _, k := range verbs {
				site := at(k.written)
				args := []*ctree.Expr{literal(site, whole)}
				for _, l := range append(slices.Clone(w.through), bound...) {
					args = append(args, ft.methodRef(site, l, l.d.ref(l.m.Self)))
				}
				reg := ft.registration(site, k.Name, append(args, ft.methodRef(site, m, r))...)
				reg.X.Keywords = also
				out = append(out, reg)
			}
			if len(verbs) == 0 && u.served.lost[m] {
				site := ctree.Site{Start: m.m.S, End: m.m.S + uint32(len(m.m.Name))}
				if m.d != ft.d {
					site = ctree.Site{Start: c.S, End: c.S + 1}
				}
				args := []*ctree.Expr{literal(site, whole.under(mapped{text: "{" + restOfPath + "}"}))}
				for _, l := range append(slices.Clone(w.through), m) {
					args = append(args, ft.methodRef(site, l, l.d.ref(l.m.Self)))
				}
				out = append(out, ft.registration(site, u.annotations.locator, append(args, &ctree.Expr{Kind: ctree.ExprOpaque, Site: site, Row: rowAnnotations,
					Reason: model.ReasonOpenDispatch, Type: ctree.Unknown(model.ReasonMissingType)})...))
			}
		}
		if len(verbs) > 0 {
			out = append(out, ft.asked(m, above, at, literal)...)
		}
		out = append(out, ft.given(m, above, at, len(verbs) > 0)...)
	}
	return out
}

// asked are the calls for what is asked before method m runs: what is written on it, else on its class, each annotation by itself.
func (ft *fileTr) asked(m *annotated, above []string, at func(written) ctree.Site, literal func(ctree.Site, mapped) *ctree.Expr) []*ctree.Stmt {
	u := ft.u
	var out []*ctree.Stmt
	own := map[string]bool{}
	add := func(ks []stated) {
		here := map[string]bool{}
		for _, k := range ks {
			if k.Role != AnnotationCheck || own[k.Name] {
				continue
			}
			here[k.Name] = true
			args := []*ctree.Expr{ft.methodRef(at(k.written), m, m.d.ref(m.m.Self))}
			for _, p := range placesOf(named(k.written, k.Names)) {
				args = append(args, literal(at(k.written), p))
			}
			out = append(out, ft.registration(at(k.written), k.Name, args...))
		}
		for n := range here {
			own[n] = true
		}
	}
	for _, o := range u.replaced(m, above) {
		add(u.known(annsOf(o.d, o.m.Anns)))
	}
	for _, b := range above {
		if info := u.classes[b]; info != nil {
			add(u.known(info.anns))
		}
	}
	return out
}

// restOfPath names what is below the path of a locator whose object is not known.
const restOfPath = "rest"

// narrowed are the annotations that say which requests a route takes beside its path, the method's own before its class's.
func (u *unit) narrowed(m *annotated, above []string) []stated {
	var out []stated
	add := func(ks []stated) {
		for _, k := range ks {
			if k.Role == AnnotationNarrows && !slices.ContainsFunc(out, func(o stated) bool { return o.Fixed == k.Fixed }) {
				out = append(out, k)
			}
		}
	}
	for _, o := range u.replaced(m, above) {
		add(u.known(annsOf(o.d, o.m.Anns)))
	}
	for _, b := range above {
		if info := u.classes[b]; info != nil {
			add(u.known(info.anns))
		}
	}
	return out
}

// given are the calls that say what the parameters of method m are given of a request. serves: it serves one, so that a parameter of which
// nothing is said is given the body.
func (ft *fileTr) given(m *annotated, above []string, at func(written) ctree.Site, serves bool) []*ctree.Stmt {
	u := ft.u
	r := m.d.ref(m.m.Self)
	var out []*ctree.Stmt
	same := u.replaced(m, above)
	for i, p := range m.m.Params {
		site := ctree.Site{Start: c0(ft, m, p.S), End: c0(ft, m, p.E)}
		var k *stated
		other := false // it has an annotation that the table does not have
		for _, o := range same {
			if i >= len(o.m.Params) {
				continue
			}
			for _, a := range u.known(annsOf(o.d, o.m.Params[i].Anns)) {
				if a.Role == AnnotationParameter && k == nil {
					k, site = &a, at(a.written)
				}
			}
			other = other || len(o.m.Params[i].Anns) > 0 && k == nil && slices.ContainsFunc(o.m.Params[i].Anns, func(a Ann) bool { return u.annotations.injected[o.d.annotationName(a)] })
		}
		name := u.annotations.entity
		if k != nil {
			name = k.Name
		} else if !serves || other || name == "" {
			continue
		}
		args := []*ctree.Expr{ft.methodRef(site, m, r), {Kind: ctree.ExprLit, Site: site, Row: rowAnnotations, Lit: model.LitInt, Text: strconv.Itoa(i), Bits: uint64(i), Type: primitives["int"]}}
		if k != nil && len(k.Names) > 0 {
			x := &ctree.Expr{Kind: ctree.ExprLit, Site: site, Row: rowAnnotations, Lit: model.LitString, Text: p.Name, Type: ctree.Basic(model.BasicString, 0)}
			if ps := placesOf(named(k.written, k.Names)); len(ps) > 0 && ps[0].unknown {
				x = &ctree.Expr{Kind: ctree.ExprOpaque, Site: site, Row: rowAnnotations, Reason: model.ReasonDynamicName, Type: ctree.Basic(model.BasicString, 0)}
			} else if len(ps) > 0 && ps[0].text != "" {
				x.Text = ps[0].text
			}
			args = append(args, x)
		}
		out = append(out, ft.registration(site, name, args...))
	}
	return out
}

// c0 is offset o of method m's file where that is the file translated, else the start of it.
func c0(ft *fileTr, m *annotated, o uint32) uint32 {
	if m.d == ft.d {
		return o
	}
	return 0
}

// boundTo are the methods of the program's filters that run for method m because both have an annotation that binds them by name.
func (u *unit) boundTo(m *annotated, above []string) []*annotated {
	names := map[string]bool{}
	note := func(ws []written) {
		for _, w := range ws {
			if b := u.binding(w); b != "" {
				names[b] = true
			}
		}
	}
	for _, o := range u.replaced(m, above) {
		note(annsOf(o.d, o.m.Anns))
	}
	for _, b := range above {
		if info := u.classes[b]; info != nil {
			note(info.anns)
		}
	}
	if len(names) == 0 {
		return nil
	}
	var out []*annotated
	for _, f := range u.boundFilters() {
		if slices.ContainsFunc(f.names, func(n string) bool { return names[n] }) {
			out = append(out, f.method)
		}
	}
	return out
}

// binding is the annotation type of the program that w is of, where that binds by name (@NameBinding @interface Admin); else "".
func (u *unit) binding(w written) string {
	r := w.d.classOf(w.a.T)
	if r == nil || r.Origin != "source" {
		return ""
	}
	info := u.classes[r.Bin]
	if info != nil && slices.ContainsFunc(u.known(info.anns), func(k stated) bool { return k.Role == AnnotationBinds }) {
		return r.Bin
	}
	return ""
}

// boundFilter is the method of a filter of the program that runs for what has one of the annotations names.
type boundFilter struct {
	method *annotated
	names  []string
}

func (u *unit) boundFilters() []boundFilter {
	u.filters.once.Do(func() {
		bins := make([]string, 0, len(u.classes))
		for bin := range u.classes {
			bins = append(bins, bin)
		}
		slices.Sort(bins)
		for _, bin := range bins {
			names := u.bindsOf(bin)
			if len(names) == 0 || !u.made(bin) {
				continue
			}
			above := u.above(bin)
			for _, b := range above {
				for _, t := range u.classes[b].libraryBasesOrNone() {
					for _, cb := range u.annotations.callbacks[t] {
						for _, m := range u.serving(bin) {
							if m.m.Name == cb.Method {
								u.filters.all = append(u.filters.all, boundFilter{m, names})
							}
						}
					}
				}
			}
		}
	})
	return u.filters.all
}

// bindsOf are the annotations that bind class bin by name.
func (u *unit) bindsOf(bin string) []string {
	var out []string
	for _, w := range u.classes[bin].anns {
		if b := u.binding(w); b != "" {
			out = append(out, b)
		}
	}
	return out
}

func (i *classInfo) libraryBasesOrNone() []string {
	if i == nil {
		return nil
	}
	return i.libraryBases
}

// resourceTable checks and sets what the table says of resources.
func (t *annotationTable) resourceTable(r Registers) error {
	for _, a := range r.Annotations {
		t.resources = t.resources || a.Role == AnnotationVerb
	}
	t.locator, t.entity, t.injected = r.Locator, r.Entity, map[string]bool{}
	for _, n := range r.Injected {
		t.injected[n] = true
	}
	if t.resources && (r.Locator == "" || !strings.Contains(r.Locator, ".")) {
		return fmt.Errorf("the annotations state request methods, and no call for a locator of which the object is not known")
	}
	return nil
}
