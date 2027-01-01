package java

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Annotations that register. A framework reads a class's annotations and serves its methods by them: no statement of the program does
// it. What is registered is stated by a callable of the class (annotationsName), which no one calls: one call of the annotation for each
// registration, of the method it registers and what it is registered under, put together as the framework does (the class's paths, each
// before each of the method's, for each request method). Which annotations do so is a table the catalogue gives (Annotation), and what
// each call means is its rule there.

// annotationsName is that callable. No name of a program can be it.
const annotationsName = "<annotations>"

// AnnotationRole is what an annotation does.
type AnnotationRole uint8

// Annotation roles.
const (
	AnnotationInvalid   AnnotationRole = iota
	AnnotationServes                   // on a class: the routes of its methods are served
	AnnotationRoute                    // on a class: what its routes are under; on a method: a route. Call: (method, path[, request method])
	AnnotationListens                  // on a method: it is given messages, or run at times. Call: (method, each name)
	AnnotationParameter                // on a parameter of a method that is registered: what it is given. Call: (method, position, name)
	AnnotationCheck                    // on a class or a method: what is asked before it runs. Call: (method, the text)
	AnnotationMakes                    // on a class: the framework makes an object of it by itself
	AnnotationTurnsOn                  // on a class: something of the framework works only with it. Call: no argument
	// on a class: the path its routes are under, where no locator leads to it; on a method: its path, below that (resources.go)
	AnnotationPath
	AnnotationVerb    // on a method: it serves the request method Fixed. Call: (path, each locator on the way, the method)
	AnnotationNarrows // on a class or a method: which requests are taken, the keyword argument Fixed of the route's call
	AnnotationBinds   // on an annotation type of the program: what has one of it is bound to the filters that have it too
	AnnotationEach    // on an annotation's holder: its value is a list of another annotation (@JmsListeners)
)

// Annotation is an annotation of a library that registers what it is written on.
type Annotation struct {
	Name string // its qualified name
	Role AnnotationRole
	// Names are its elements that state the path, the destination, the parameter's name or the text, each under the same meaning: the
	// first of them that is given counts. A parameter's without any is given the whole (a body), which has no name.
	Names []string
	// Methods is its element naming request methods; Fixed the request method it always means.
	Methods, Fixed string
	// Also are the elements of a route, and of its class, that narrow what it serves: keyword arguments of its call (consumes="text/plain").
	Also []string
	// Simple, Other and Any are what a parameter without an annotation of the table is given as: the annotation that would say so, by its
	// qualified name, for one of a simple type, of a class of the program, and of any type ("": nothing is said of it).
	Simple, Other, Any string
}

// Callback is a type of a library whose method a framework runs: each class of the program of it is stated by a call of the type's name,
// of the method, and of MadeByItself where the framework makes an object of the class without more.
type Callback struct {
	Type   string // its qualified name
	Method string // the method of the program's class that is run
}

// MadeByItself is that argument.
const MadeByItself = "made"

// Registers is what a framework reads of a program's classes.
type Registers struct {
	Annotations []Annotation
	Callbacks   []Callback
	// Of resources (resources.go): Locator is the call that stands for a locator whose object is not known, Entity the annotation that would
	// say that a parameter is given the body, which none does, and Injected those that say it is given something else than a part of the request.
	Locator, Entity string
	Injected        []string
	Repositories
}

// annotationTable is the table by qualified name.
type annotationTable struct {
	by        map[string]*Annotation
	callbacks map[string][]Callback
	// repositories are the interfaces whose methods a library writes (stores.go)
	repositories Repositories
	// resources: some annotation states a request method alone; locator, entity and injected are Registers'
	resources       bool
	locator, entity string
	injected        map[string]bool
}

func newAnnotationTable(r Registers) (annotationTable, string, error) {
	as := r.Annotations
	table := annotationTable{by: map[string]*Annotation{}, callbacks: map[string][]Callback{}, repositories: r.Repositories}
	if err := table.resourceTable(r); err != nil {
		return annotationTable{}, "", err
	}
	for _, c := range r.Callbacks {
		table.callbacks[c.Type] = append(table.callbacks[c.Type], c)
	}
	t := table.by
	for i := range as {
		a := &as[i]
		if a.Name == "" || a.Role == AnnotationInvalid || t[a.Name] != nil {
			return annotationTable{}, "", fmt.Errorf("annotation %q: no name, no role, or stated twice", a.Name)
		}
		t[a.Name] = a
	}
	b, err := json.Marshal(r)
	if err != nil {
		return annotationTable{}, "", fmt.Errorf("the annotations: %w", err)
	}
	return table, fmt.Sprintf("annotations %x", sha256.Sum256(b)), nil
}

// written is an annotation as written in one file.
type written struct {
	d *doc
	a Ann
}

// stated is a written annotation the table has.
type stated struct {
	written
	*Annotation
}

// annotated is what the unit holds of a method for them.
type annotated struct {
	d     *doc
	m     *Member
	owner string
	slots []string // its override slots
}

func annsOf(d *doc, as []Ann) []written {
	out := make([]written, len(as))
	for i, a := range as {
		out[i] = written{d, a}
	}
	return out
}

// known are the annotations among ws the table has, those of an annotation type of the unit standing for it (a composed annotation:
// @AdminOnly, itself @PreAuthorize("…")), and those a holder lists.
func (u *unit) known(ws []written) []stated {
	var out []stated
	seen := map[string]bool{}
	for todo := ws; len(todo) > 0; {
		w := todo[0]
		todo = todo[1:]
		if t := u.annotationOf(w); t != nil {
			if t.Role == AnnotationEach {
				for _, arg := range w.a.Args {
					for _, n := range elements(arg.V) {
						if n.Ann != nil {
							todo = append(todo, written{w.d, *n.Ann})
						}
					}
				}
				continue
			}
			out = append(out, stated{w, t})
			continue
		}
		if r := w.d.classOf(w.a.T); r != nil && r.Origin == "source" && !seen[r.Bin] {
			seen[r.Bin] = true
			if info := u.classes[r.Bin]; info != nil {
				todo = append(todo, info.anns...)
			}
		}
	}
	return out
}

// annotationOf is the table's annotation w is (nil: none): by its qualified name, or, where its library is not there and no import names
// it, by a package the file imports on demand.
func (u *unit) annotationOf(w written) *Annotation {
	if t := u.annotations.by[w.d.annotationName(w.a)]; t != nil {
		return t
	}
	if r := w.d.classOf(w.a.T); r != nil && r.Q != "" || strings.Contains(w.a.Written, ".") {
		return nil
	}
	for _, im := range w.d.File.Imports {
		if p, all := strings.CutSuffix(im.Name, ".*"); all && !im.Static {
			if t := u.annotations.by[p+"."+w.a.Written]; t != nil {
				return t
			}
		}
	}
	return nil
}

// elements are the values of an annotation element: a list's, or the one.
func elements(n *Node) []*Node {
	if n == nil {
		return nil
	}
	if n.K == "NEW_ARRAY" {
		return n.Elems
	}
	return []*Node{n}
}

// named is what elements names of w give, the first that is given: each a constant text, or the node where it is none.
func named(w written, names []string) []*Node {
	for _, name := range names {
		for _, a := range w.a.Args {
			if a.Name == name {
				return elements(a.V)
			}
		}
	}
	return nil
}

// text is the constant text value n is.
func text(n *Node) (string, bool) {
	raw := n.CV
	if len(raw) == 0 && n.K == "STRING_LITERAL" {
		raw = n.V
	}
	var s string
	if len(raw) == 0 || json.Unmarshal(raw, &s) != nil {
		return "", false
	}
	return s, true
}

// mapped is a path, or a part of one: unknown where it is no constant.
type mapped struct {
	text    string
	unknown bool
}

func placesOf(ns []*Node) []mapped {
	var out []mapped
	for _, n := range ns {
		s, ok := text(n)
		out = append(out, mapped{s, !ok})
	}
	return out
}

// under is path p below prefix, as the framework joins them: one slash between, one before.
func (prefix mapped) under(p mapped) mapped {
	if prefix.unknown || p.unknown {
		return mapped{unknown: true}
	}
	a, b := strings.TrimSuffix(prefix.text, "/"), strings.TrimPrefix(p.text, "/")
	if a != "" && !strings.HasPrefix(a, "/") {
		a = "/" + a
	}
	if b == "" && p.text == "" {
		if a == "" {
			return mapped{text: "/"}
		}
		return mapped{text: a}
	}
	return mapped{text: a + "/" + b}
}

// above are class bin and those of the unit it extends and implements, itself first.
func (u *unit) above(bin string) []string {
	out := []string{bin}
	for i := 0; i < len(out); i++ {
		info := u.classes[out[i]]
		if info == nil {
			continue
		}
		for _, b := range append([]string{info.super}, info.ifaces...) {
			if b != "" && !slices.Contains(out, b) {
				out = append(out, b)
			}
		}
	}
	return out
}

// registers are the calls of class c's annotations callable; nil where the class registers nothing.
func (ft *fileTr) registers(c *Class) []*ctree.Stmt {
	u := ft.u
	if len(u.annotations.by) == 0 || c.Kind == "INTERFACE" || c.Kind == "ANNOTATION_TYPE" || has(c.Mods, "abstract") || c.Bin == "" {
		return nil
	}
	var out []*ctree.Stmt
	above := u.above(c.Bin)
	serves, made := false, false
	prefixes := []mapped{{}}
	var outer written // the class's route annotation
	var classChecks []stated
	routed := false
	for _, b := range above {
		info := u.classes[b]
		if info == nil {
			continue
		}
		for _, k := range u.known(info.anns) {
			switch {
			case k.Role == AnnotationServes:
				serves = true
			case k.Role == AnnotationRoute && !routed: // the nearest counts
				routed, outer = true, k.written
				if ps := placesOf(named(k.written, k.Names)); len(ps) > 0 {
					prefixes = ps
				}
			case k.Role == AnnotationMakes:
				made = made || b == c.Bin
			case k.Role == AnnotationTurnsOn && b == c.Bin:
				out = append(out, ft.registration(ctree.Site{Start: k.a.S, End: k.a.E}, k.Name))
			case k.Role == AnnotationCheck:
				classChecks = append(classChecks, k)
			}
		}
	}
	if len(u.bindsOf(c.Bin)) == 0 { // else it runs for what is bound to it alone (boundTo)
		out = append(out, ft.callbacks(c, above, made)...)
	}
	out = append(out, ft.resourceRegisters(c)...)
	// the class's methods, and those it inherits, each once: an inherited one that is replaced is not served
	filled := map[string]bool{}
	for _, b := range above {
		info := u.classes[b]
		if info == nil || info.kind == "INTERFACE" && b != c.Bin && info.methods == nil {
			continue
		}
		for _, m := range info.methods {
			if m.m.Ctor || m.m.Body == nil || slices.ContainsFunc(m.slots, func(s string) bool { return filled[s] }) {
				continue
			}
			for _, s := range m.slots {
				filled[s] = true
			}
			out = append(out, ft.methodRegisters(c, above, m, serves, prefixes, outer, classChecks)...)
		}
	}
	return out
}

func (ft *fileTr) methodRegisters(c *Class, above []string, m *annotated, serves bool, prefixes []mapped, outer written, classChecks []stated) []*ctree.Stmt {
	u := ft.u
	// what is written on the method, and on what it replaces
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
	r := m.d.ref(m.m.Self)
	if r == nil {
		return nil
	}
	site := func(w written) ctree.Site {
		if w.d == ft.d {
			return ctree.Site{Start: w.a.S, End: w.a.E}
		}
		if m.d == ft.d {
			return ctree.Site{Start: m.m.S, End: m.m.S + uint32(len(m.m.Name))}
		}
		return ctree.Site{Start: c.S, End: c.S + 1} // written in another file: the class it registers for
	}
	var out []*ctree.Stmt
	call := func(w written, q string, args ...*ctree.Expr) {
		at := site(w)
		out = append(out, ft.registration(at, q, append([]*ctree.Expr{ft.methodRef(at, m, r)}, args...)...))
	}
	literal := func(w written, p mapped) *ctree.Expr {
		if p.unknown {
			return &ctree.Expr{Kind: ctree.ExprOpaque, Site: site(w), Row: rowAnnotations, Reason: model.ReasonDynamicName, Type: ctree.Basic(model.BasicString, 0)}
		}
		return &ctree.Expr{Kind: ctree.ExprLit, Site: site(w), Row: rowAnnotations, Lit: model.LitString, Text: p.text, Type: ctree.Basic(model.BasicString, 0)}
	}
	registered, routed := false, false
	var by *stated // the registration
	for _, o := range same {
		nearer := routed // one nearer states the route
		for _, k := range u.known(annsOf(o.d, o.m.Anns)) {
			switch {
			case k.Role == AnnotationRoute && serves && !nearer:
				registered, routed, by = true, true, &k
				paths := placesOf(named(k.written, k.Names))
				if len(paths) == 0 {
					paths = []mapped{{}}
				}
				methods := []string{k.Fixed}
				if k.Methods != "" {
					if ns := named(k.written, []string{k.Methods}); len(ns) > 0 {
						methods = nil
						for _, n := range ns {
							methods = append(methods, n.Name) // RequestMethod.POST
						}
					}
				}
				for _, prefix := range prefixes {
					for _, p := range paths {
						for _, method := range methods {
							args := []*ctree.Expr{literal(k.written, prefix.under(p))}
							if method != "" {
								args = append(args, literal(k.written, mapped{text: method}))
							}
							call(k.written, k.Name, args...)
							reg := out[len(out)-1].X
							for _, name := range k.Also {
								ps := placesOf(named(k.written, []string{name}))
								if len(ps) == 0 && outer.d != nil {
									ps = placesOf(named(outer, []string{name}))
								}
								if len(ps) == 0 {
									continue
								}
								all := mapped{}
								for i, p := range ps {
									all.unknown = all.unknown || p.unknown
									if i > 0 {
										all.text += ", "
									}
									all.text += p.text
								}
								x := literal(k.written, all)
								x.Keyword = name
								reg.Keywords = append(reg.Keywords, x)
							}
						}
					}
				}
			case k.Role == AnnotationListens:
				registered, by = true, &k
				var args []*ctree.Expr
				for _, p := range placesOf(named(k.written, k.Names)) {
					args = append(args, literal(k.written, p))
				}
				if len(args) == 0 {
					call(k.written, k.Name)
				}
				for _, a := range args { // each destination is a registration
					call(k.written, k.Name, a)
				}
			}
		}
	}
	if !registered {
		return out
	}
	// what is asked before it runs: the method's own, else the class's of the same annotation
	own := map[string]bool{}
	check := func(k stated) {
		var args []*ctree.Expr
		for _, p := range placesOf(named(k.written, k.Names)) {
			args = append(args, literal(k.written, p))
		}
		call(k.written, k.Name, args...)
	}
	for _, o := range same {
		here := map[string]bool{}
		for _, k := range u.known(annsOf(o.d, o.m.Anns)) {
			if k.Role == AnnotationCheck && !own[k.Name] {
				here[k.Name] = true
				check(k)
			}
		}
		for n := range here {
			own[n] = true
		}
	}
	for _, k := range classChecks {
		if !own[k.Name] {
			own[k.Name] = true
			check(k)
		}
	}
	for i := range m.m.Params {
		position := func(w written) *ctree.Expr {
			return &ctree.Expr{Kind: ctree.ExprLit, Site: site(w), Row: rowAnnotations, Lit: model.LitInt, Text: strconv.Itoa(i), Bits: uint64(i), Type: primitives["int"]}
		}
		said := false
		for _, o := range same {
			if i >= len(o.m.Params) {
				continue
			}
			ks := u.known(annsOf(o.d, o.m.Params[i].Anns))
			j := slices.IndexFunc(ks, func(k stated) bool { return k.Role == AnnotationParameter })
			if j < 0 {
				continue
			}
			k := ks[j]
			name := mapped{text: m.m.Params[i].Name}
			if ps := placesOf(named(k.written, k.Names)); len(ps) > 0 && (ps[0].unknown || ps[0].text != "") {
				name = ps[0]
			}
			if args := []*ctree.Expr{position(k.written), literal(k.written, name)}; len(k.Names) > 0 {
				call(k.written, k.Name, args...)
			} else {
				call(k.written, k.Name, args[0])
			}
			said = true
			break
		}
		if unwritten := by.unwritten(m.d, m.m.Params[i].T); !said && unwritten != "" {
			args := []*ctree.Expr{position(by.written)}
			if t := u.annotations.by[unwritten]; t != nil && len(t.Names) > 0 {
				args = append(args, literal(by.written, mapped{text: m.m.Params[i].Name}))
			}
			call(by.written, unwritten, args...)
		}
	}
	return out
}

// registration is the call of qualified name q with args at site at.
func (ft *fileTr) registration(at ctree.Site, q string, args ...*ctree.Expr) *ctree.Stmt {
	dot := strings.LastIndexByte(q, '.')
	return &ctree.Stmt{Kind: ctree.StmtExpr, Site: at, Row: rowAnnotations, X: &ctree.Expr{Kind: ctree.ExprCall, Site: at, Row: rowAnnotations, Type: ctree.Void(),
		Sym: ctree.Sym{Kind: ctree.SymFunction, Pkg: libPkg(q[:max(dot, 0)]), Name: q[dot+1:]}, Args: args}}
}

func (ft *fileTr) methodRef(at ctree.Site, m *annotated, r *Ref) *ctree.Expr {
	sym := ctree.Sym{Kind: ctree.SymMethod, Owner: m.owner, Name: m.m.Name}
	sym.Overload, sym.Ord = ft.u.ordinal(m.owner, m.m.Name, r.Sig)
	return &ctree.Expr{Kind: ctree.ExprFuncRef, Site: at, Row: rowAnnotations, Type: ctree.Unknown(model.ReasonMissingType), Sym: sym}
}

// callbacks are the calls for the library types class c is of whose method a framework runs (Callback).
func (ft *fileTr) callbacks(c *Class, above []string, made bool) []*ctree.Stmt {
	u := ft.u
	var out []*ctree.Stmt
	for _, b := range above {
		info := u.classes[b]
		if info == nil {
			continue
		}
		for _, t := range info.libraryBases {
			for _, cb := range u.annotations.callbacks[t] {
				for _, o := range above {
					i := -1
					if info := u.classes[o]; info != nil {
						i = slices.IndexFunc(info.methods, func(m *annotated) bool { return m.m.Name == cb.Method && m.m.Body != nil })
						if i >= 0 {
							at := ctree.Site{Start: c.S, End: c.E}
							args := []*ctree.Expr{ft.methodRef(at, info.methods[i], info.methods[i].d.ref(info.methods[i].m.Self))}
							if made {
								args = append(args, &ctree.Expr{Kind: ctree.ExprLit, Site: at, Row: rowAnnotations, Lit: model.LitString, Text: MadeByItself,
									Type: ctree.Basic(model.BasicString, 0)})
							}
							out = append(out, ft.registration(at, t, args...))
							break
						}
					}
				}
			}
		}
	}
	return out
}

// libraryBases are the qualified names of the library types class c of d extends and implements: as javac names them, or, where the
// library is not there, as the file's imports do.
func (u *unit) libraryBasesOf(d *doc, c *Class) []string {
	var out []string
	for _, i := range append([]int{c.Super}, c.Ifaces...) {
		if r := d.classOf(i); r != nil && r.Origin != "source" {
			out = append(out, r.Q)
		}
	}
	for _, name := range c.Missing {
		if strings.Contains(name, ".") {
			out = append(out, name)
			continue
		}
		for _, im := range d.File.Imports {
			if im.Static {
				continue
			}
			if strings.HasSuffix(im.Name, "."+name) {
				out = append(out, im.Name)
			} else if p, all := strings.CutSuffix(im.Name, ".*"); all && (u.annotations.callbacks[p+"."+name] != nil || slices.Contains(u.annotations.repositories.Types, p+"."+name)) {
				out = append(out, p+"."+name)
			}
		}
	}
	return out
}

// unwritten is the annotation that says what a parameter of type row t without one is given ("": nothing is said of it).
func (a *Annotation) unwritten(d *doc, t int) string {
	if a.Any != "" {
		return a.Any
	}
	ty := d.typ(t)
	if ty == nil {
		return ""
	}
	if ty.P != "" {
		return a.Simple
	}
	r := d.classOf(t)
	switch {
	case r == nil:
		return ""
	case r.Q == "java.lang.String" || boxes[r.Q] != "" || r.Kind == "ENUM":
		return a.Simple
	case r.Origin == "source":
		return a.Other
	}
	return ""
}

// slotsOf are the override slots of method r.
func slotsOf(r *Ref) []string {
	if r.Match == "" {
		return nil
	}
	return strings.Split(r.Match, "\n")
}
