package rust

import (
	"strconv"
	"strings"
)

// stdDeriveText is the impls rustc's builtin derive of trait name writes for d; "" for a name that is no std derive.
func stdDeriveText(name string, d *derived, all map[string]bool) string {
	g := &derGen{d: d, all: all}
	switch name {
	case "Clone":
		return g.clone()
	case "Copy":
		return g.impl("::core::marker::Copy", "::core::marker::Copy", "")
	case "Debug":
		return g.debug()
	case "Default":
		return g.dflt()
	case "PartialEq":
		return g.impl("::core::cmp::PartialEq", "::core::marker::StructuralPartialEq", "") + g.partialEq()
	case "Eq":
		return g.eq()
	case "PartialOrd":
		return g.ord(true)
	case "Ord":
		return g.ord(false)
	case "Hash":
		return g.hash()
	}
	return ""
}

// derGen writes one item's derived impls.
type derGen struct {
	d   *derived
	all map[string]bool // the derives of the item (Clone with Copy is a copy)
}

// pattern is a variant's binding pattern with prefix (__self, __arg1): Self::B(__self_0, __self_1),
// Self::C { v: __self_0 }.
func pattern(v variant, prefix string) string {
	switch v.shape.form {
	case "tuple":
		var bs []string
		for k := range v.shape.fields {
			bs = append(bs, prefix+"_"+strconv.Itoa(k))
		}
		return "Self::" + v.name + "(" + strings.Join(bs, ", ") + ")"
	case "named":
		var bs []string
		for k, f := range v.shape.fields {
			bs = append(bs, f.name+": "+prefix+"_"+strconv.Itoa(k))
		}
		return "Self::" + v.name + " { " + strings.Join(bs, ", ") + " }"
	}
	return "Self::" + v.name
}

// construct builds name (a path) from a shape with each field's value.
func construct(path string, s fieldShape, val func(k int, f field) string) string {
	var parts []string
	for k, f := range s.fields {
		switch s.form {
		case "named":
			parts = append(parts, f.name+": "+val(k, f))
		default:
			parts = append(parts, val(k, f))
		}
	}
	switch s.form {
	case "named":
		return path + " { " + strings.Join(parts, ", ") + " }"
	case "tuple":
		return path + "(" + strings.Join(parts, ", ") + ")"
	}
	return path
}

// debugCall is the Formatter call rustc writes for a shape named name with field values vals.
func debugCall(name string, s fieldShape, vals []string) string {
	n := len(s.fields)
	if n == 0 {
		return `::core::fmt::Formatter::write_str(f, "` + name + `")`
	}
	if n > 5 {
		var names []string
		for _, f := range s.fields {
			names = append(names, `"`+f.name+`"`)
		}
		vs := "&[" + strings.Join(vals, ", ") + "]"
		if s.form == "tuple" {
			return "let values: &[&dyn ::core::fmt::Debug] = " + vs + "; ::core::fmt::Formatter::debug_tuple_fields_finish(f, \"" +
				name + "\", values)"
		}
		return "let names: &'static _ = &[" + strings.Join(names, ", ") + "]; let values: &[&dyn ::core::fmt::Debug] = " + vs +
			"; ::core::fmt::Formatter::debug_struct_fields_finish(f, \"" + name + "\", names, values)"
	}
	args := []string{"f", `"` + name + `"`}
	for k, f := range s.fields {
		if s.form == "named" {
			args = append(args, `"`+f.name+`"`)
		}
		args = append(args, vals[k])
	}
	kind := "struct"
	if s.form == "tuple" {
		kind = "tuple"
	}
	return "::core::fmt::Formatter::debug_" + kind + "_field" + strconv.Itoa(n) + "_finish(" + strings.Join(args, ", ") + ")"
}

// impl is `#[automatically_derived] impl<params bounded by bound> trait for Name<args> where … { body }`.
func (g *derGen) impl(bound, trait, body string) string {
	var ps, args []string
	for _, p := range g.d.params {
		switch p.kind {
		case "lifetime":
			s := p.name
			if p.bounds != "" {
				s += ": " + p.bounds
			}
			ps, args = append(ps, s), append(args, p.name)
		case "const":
			ps, args = append(ps, "const "+p.name+": "+p.ty), append(args, p.name)
		default:
			b := []string{}
			if p.bounds != "" {
				b = append(b, p.bounds)
			}
			if bound != "" {
				b = append(b, bound)
			}
			s := p.name
			if len(b) > 0 {
				s += ": " + strings.Join(b, " + ")
			}
			ps, args = append(ps, s), append(args, p.name)
		}
	}
	head := "#[automatically_derived] impl"
	if len(ps) > 0 {
		head += "<" + strings.Join(ps, ", ") + ">"
	}
	head += " " + trait + " for " + g.d.name
	if len(args) > 0 {
		head += "<" + strings.Join(args, ", ") + ">"
	}
	if g.d.where != "" {
		head += " where " + g.d.where
	}
	return head + " { " + body + " }\n"
}

func (g *derGen) generic() bool {
	for _, p := range g.d.params {
		if p.kind == "type" {
			return true
		}
	}
	return false
}

// fieldTypes are the distinct field types of the item, in order.
func (g *derGen) fieldTypes() []string {
	var out []string
	seen := map[string]bool{}
	add := func(s fieldShape) {
		for _, f := range s.fields {
			if !seen[f.ty] {
				seen[f.ty] = true
				out = append(out, f.ty)
			}
		}
	}
	add(g.d.shape)
	for _, v := range g.d.variants {
		add(v.shape)
	}
	return out
}

func (g *derGen) clone() string {
	if g.d.kind == "union" || g.all["Copy"] && !g.generic() {
		var b strings.Builder
		for _, t := range g.fieldTypes() {
			b.WriteString("let _: ::core::clone::AssertParamIsClone<" + t + ">; ")
		}
		return g.impl("::core::clone::Clone", "::core::clone::Clone", "#[inline] fn clone(&self) -> Self { "+b.String()+"*self }")
	}
	clone := func(arg string) string { return "::core::clone::Clone::clone(" + arg + ")" }
	var body string
	if g.d.kind == "enum" {
		var arms []string
		for _, v := range g.d.variants {
			val := construct(g.d.name+"::"+v.name, v.shape, func(k int, f field) string { return clone("__self_" + strconv.Itoa(k)) })
			arms = append(arms, pattern(v, "__self")+" => "+val)
		}
		body = "match self { " + strings.Join(arms, ", ") + " }"
		if len(g.d.variants) == 0 {
			body = "match *self {}"
		}
	} else {
		body = construct(g.d.name, g.d.shape, func(k int, f field) string { return clone("&self." + f.name) })
	}
	return g.impl("::core::clone::Clone", "::core::clone::Clone", "#[inline] fn clone(&self) -> Self { "+body+" }")
}

func (g *derGen) debug() string {
	var body string
	if g.d.kind == "enum" {
		var arms []string
		for _, v := range g.d.variants {
			var vals []string
			for k := range v.shape.fields {
				b := "__self_" + strconv.Itoa(k)
				if k == len(v.shape.fields)-1 {
					b = "&" + b
				}
				vals = append(vals, b)
			}
			arms = append(arms, pattern(v, "__self")+" => "+debugCall(v.name, v.shape, vals))
		}
		body = "match self { " + strings.Join(arms, ", ") + " }"
	} else {
		var vals []string
		for k, f := range g.d.shape.fields {
			b := "&self." + f.name
			if k == len(g.d.shape.fields)-1 {
				b = "&" + b
			}
			vals = append(vals, b)
		}
		body = debugCall(g.d.name, g.d.shape, vals)
	}
	return g.impl("::core::fmt::Debug", "::core::fmt::Debug",
		"#[inline] fn fmt(&self, f: &mut ::core::fmt::Formatter) -> ::core::fmt::Result { "+body+" }")
}

func (g *derGen) dflt() string {
	if g.d.kind == "enum" {
		for _, v := range g.d.variants {
			if v.dflt {
				return g.impl("", "::core::default::Default", "#[inline] fn default() -> Self { Self::"+v.name+" }")
			}
		}
		return "" // rustc requires a #[default] variant
	}
	val := construct(g.d.name, g.d.shape, func(int, field) string { return "::core::default::Default::default()" })
	if g.d.shape.form == "unit" {
		val = g.d.name + " {}"
	}
	return g.impl("::core::default::Default", "::core::default::Default", "#[inline] fn default() -> Self { "+val+" }")
}
