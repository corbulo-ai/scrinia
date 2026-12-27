package solidity

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// attachment is what one using-for directive attaches: a library's functions, or a list of functions, to a type
// (nil: every type, `for *`), in the scope the directive is read in (its file and contract).
type attachment struct {
	library *typeRef
	fns     []string // the function paths of a list
	target  *st
	file    int
	owner   string
	// missing is a library the directive names that does not resolve (a missing import, a base that does not
	// resolve), as written, with its lookup and why: the functions it attaches are not known
	missing *typeRef
	written string
	why     model.Reason
}

// usingFuncs are the functions using-for directives attach to t of name name (Solidity documentation, "Using For":
// a directive in a contract applies in that contract only, not in contracts deriving from it; at file level, in the
// file; `global`, wherever the type is visible — it is written in the file declaring the type), whose first
// parameter takes a value of t.
func (x *bx) usingFuncs(t *st, name string) []fnRef {
	var out []fnRef
	for _, a := range x.attachments(t) {
		if a.library != nil {
			for _, f := range x.p.funcsOf(a.library.file, a.library.name, name) {
				if f.Kind == fnFunction {
					out = append(out, fnRef{owner: ckey{a.library.file, a.library.name}, kind: declLibrary, f: f})
				}
			}
			continue
		}
		for _, path := range a.fns {
			segs := strings.Split(path, ".")
			if segs[len(segs)-1] != name {
				continue
			}
			if len(segs) == 1 {
				if r := x.lookupIn(a.file, name); r.kind == refFuncs {
					out = append(out, r.fns...)
				}
				continue
			}
			ref, why := x.p.lookupType(a.file, a.owner, strings.Join(segs[:len(segs)-1], "."))
			if why == model.ReasonInvalid && ref.kind == declLibrary {
				for _, f := range x.p.funcsOf(ref.file, ref.name, name) {
					if f.Kind == fnFunction {
						out = append(out, fnRef{owner: ckey{ref.file, ref.name}, kind: declLibrary, f: f})
					}
				}
			}
		}
	}
	var fit []fnRef
	for _, f := range out {
		if len(f.f.Params) == 0 {
			continue
		}
		p := x.p.stText(f.f.Params[0].Type, f.owner.file, f.owner.name, f.f.Params[0].Loc)
		if p.k != kUnres && (sameType(t, p) || implicitly(x.p, t, p, true)) {
			fit = append(fit, f)
		}
	}
	return fit
}

// lookupIn is a global name of a file (a free function a directive lists).
func (x *bx) lookupIn(file int, name string) nameRef {
	if bs := x.p.globals[file][name]; len(bs) > 0 {
		return x.globalRef(bs)
	}
	return nameRef{kind: refUnknown, why: model.ReasonTypeCheckError}
}

// attachments are the using-for directives that apply to a value of t here: the contract's, the file's (not
// global), and the global ones of the file declaring t.
func (x *bx) attachments(t *st) []attachment {
	var out []attachment
	root := x.w.t.Root()
	for i := range root.NamedChildCount() {
		c, _ := root.NamedChild(i)
		switch x.w.kind(c) {
		case "using_directive":
			if !x.w.hasToken(c, "global") {
				out = append(out, x.attachment(c, x.f, "")...)
			}
		case "contract_declaration", "library_declaration":
			if nm, ok := c.Field(x.fl.name); ok && x.w.text(nm) == x.tk.contract {
				if body, ok := c.Field(x.fl.body); ok {
					for _, m := range x.named(body) {
						if x.w.kind(m) == "using_directive" {
							out = append(out, x.attachment(m, x.f, x.tk.contract)...)
						}
					}
				}
			}
		}
	}
	if t.k == kUser {
		if h := x.p.headers[t.ref.file]; h != nil {
			for _, u := range h.Usings {
				out = append(out, x.globalAttachment(u, t.ref.file)...)
			}
		}
	}
	var fit []attachment
	for _, a := range out {
		if a.target == nil || sameType(a.target, t) {
			fit = append(fit, a)
		}
	}
	return fit
}

// attachment reads one using directive (written in file, in contract owner).
func (x *bx) attachment(n treesitter.Node, file int, owner string) []attachment {
	a := attachment{file: file, owner: owner}
	if src, ok := n.Field(x.w.f.source); ok && x.w.kind(src) == "type_name" {
		if te, err := x.w.typeOf(src); err == nil {
			a.target = x.p.stOf(te, file, owner, "")
		}
	}
	for _, c := range x.named(n) {
		switch x.w.kind(c) {
		case "type_alias":
			written := strings.Join(strings.Fields(x.w.text(c)), "")
			ref, why := x.p.lookupType(file, owner, written)
			if why == model.ReasonInvalid && ref.kind == declLibrary {
				r := ref
				a.library = &r
			} else if why != model.ReasonInvalid {
				r := ref
				a.missing, a.written, a.why = &r, written, why
			}
		case "using_alias":
			for _, y := range x.named(c) {
				if x.w.kind(y) == "user_defined_type" {
					a.fns = append(a.fns, strings.Join(strings.Fields(x.w.text(y)), ""))
				}
			}
		}
	}
	if a.library == nil && a.missing == nil && len(a.fns) == 0 {
		return nil
	}
	return []attachment{a}
}

// globalAttachment reads a `using … for T global;` of another file from its text (the header keeps it as written):
// `using L for T global;` or `using {f, g as +} for T global;`.
func (x *bx) globalAttachment(u usingGlobal, file int) []attachment {
	text := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(u.Text), "using"))
	what, _, ok := strings.Cut(text, " for ")
	if !ok {
		return nil
	}
	a := attachment{file: file}
	if te, err := parseType(strings.Join(strings.Fields(u.Type), " ")); err == nil {
		a.target = x.p.stOf(te, file, "", "")
	}
	what = strings.TrimSpace(what)
	if strings.HasPrefix(what, "{") {
		for _, item := range strings.Split(strings.Trim(what, "{} "), ",") {
			f := strings.Fields(item)
			if len(f) > 0 {
				a.fns = append(a.fns, f[0])
			}
		}
		return []attachment{a}
	}
	ref, why := x.p.lookupType(file, "", what)
	switch {
	case why != model.ReasonInvalid:
		a.missing, a.written, a.why = &ref, what, why
	case ref.kind != declLibrary:
		return nil
	default:
		a.library = &ref
	}
	return []attachment{a}
}

// missingAttachments are the using-for directives that apply to a value of t here and name a library that does not
// resolve: a function of one of them may be the member a call names.
func (x *bx) missingAttachments(t *st) []attachment {
	var out []attachment
	for _, a := range x.attachments(t) {
		if a.missing != nil {
			out = append(out, a)
		}
	}
	return out
}

// sameType reports two types equal but for data locations.
func sameType(a, b *st) bool {
	if a == nil || b == nil || a.k != b.k {
		return false
	}
	switch a.k {
	case kElem:
		return a.name == b.name
	case kUser:
		return a.ref.file == b.ref.file && a.ref.owner == b.ref.owner && a.ref.name == b.ref.name
	case kArray:
		return a.n == b.n && sameType(a.elem, b.elem)
	case kMap:
		return sameType(a.key, b.key) && sameType(a.elem, b.elem)
	case kFunc, kTuple, kUnres:
	}
	return false
}
