package rust

import (
	"strconv"
	"strings"
)

// scalar reports a written type rustc's PartialEq derive compares first (a primitive scalar).
func scalar(ty string) bool {
	switch ty {
	case "bool", "char", "u8", "u16", "u32", "u64", "u128", "usize", "i8", "i16", "i32", "i64", "i128", "isize", "f32", "f64":
		return true
	}
	return false
}

// eqFields is the conjunction comparing two bindings' fields, scalar fields first (rustc's order).
func eqFields(s fieldShape, left, right func(k int, f field) string) string {
	var first, rest []string
	for k, f := range s.fields {
		c := left(k, f) + " == " + right(k, f)
		if scalar(f.ty) {
			first = append(first, c)
		} else {
			rest = append(rest, c)
		}
	}
	first = append(first, rest...)
	if len(first) == 0 {
		return "true"
	}
	return strings.Join(first, " && ")
}

// chain is rustc's lexicographic comparison of field pairs: each compared in order, the next only on Equal.
func chain(call, equal string, pairs [][2]string, empty string) string {
	if len(pairs) == 0 {
		return empty
	}
	out := call + "(" + pairs[len(pairs)-1][0] + ", " + pairs[len(pairs)-1][1] + ")"
	for i := len(pairs) - 2; i >= 0; i-- {
		out = "match " + call + "(" + pairs[i][0] + ", " + pairs[i][1] + ") { " + equal + " => " + out + ", cmp => cmp }"
	}
	return out
}

// discriminant binds name to the discriminant of the enum value of. rustc's expansion leaves the type to inference
// (the compiler's own <E as DiscriminantKind>::Discriminant); it is written here.
func (g *derGen) discriminant(name, of string) string {
	return "let " + name + ": " + g.d.discr + " = ::core::intrinsics::discriminant_value(" + of + "); "
}

// discriminants binds both values' discriminants.
func (g *derGen) discriminants() string {
	return g.discriminant("__self_discr", "self") + g.discriminant("__arg1_discr", "other")
}

func (g *derGen) partialEq() string {
	var body string
	if g.d.kind == "enum" {
		var arms []string
		hasFields := false
		for _, v := range g.d.variants {
			if len(v.shape.fields) == 0 {
				continue
			}
			hasFields = true
			c := eqFields(v.shape, func(k int, f field) string { return "__self_" + strconv.Itoa(k) },
				func(k int, f field) string { return "__arg1_" + strconv.Itoa(k) })
			arms = append(arms, "("+pattern(v, "__self")+", "+pattern(v, "__arg1")+") => "+c)
		}
		disc := "__self_discr == __arg1_discr"
		switch {
		case !hasFields:
			body = g.discriminants() + disc
			if len(g.d.variants) <= 1 {
				body = "true"
			}
		case len(g.d.variants) == 1:
			body = "match (self, other) { " + strings.Join(arms, ", ") + " }"
		default:
			if len(arms) < len(g.d.variants) {
				arms = append(arms, "_ => true")
			}
			body = g.discriminants() + disc + " && match (self, other) { " + strings.Join(arms, ", ") + " }"
		}
	} else {
		body = eqFields(g.d.shape, func(k int, f field) string { return "self." + f.name },
			func(k int, f field) string { return "other." + f.name })
	}
	return g.impl("::core::cmp::PartialEq", "::core::cmp::PartialEq", "#[inline] fn eq(&self, other: &Self) -> bool { "+body+" }")
}

func (g *derGen) eq() string {
	var b strings.Builder
	for _, t := range g.fieldTypes() {
		b.WriteString("let _: ::core::cmp::AssertParamIsEq<" + t + ">; ")
	}
	return g.impl("::core::cmp::Eq", "::core::cmp::Eq",
		"#[inline] #[doc(hidden)] #[coverage(off)] fn assert_fields_are_eq(&self) { "+b.String()+"}")
}

func (g *derGen) ord(partial bool) string {
	call, equal, trait := "::core::cmp::Ord::cmp", "::core::cmp::Ordering::Equal", "::core::cmp::Ord"
	sig := "fn cmp(&self, other: &Self) -> ::core::cmp::Ordering"
	empty := equal
	if partial {
		call, equal, trait = "::core::cmp::PartialOrd::partial_cmp", "::core::option::Option::Some(::core::cmp::Ordering::Equal)", "::core::cmp::PartialOrd"
		sig = "fn partial_cmp(&self, other: &Self) -> ::core::option::Option<::core::cmp::Ordering>"
		empty = equal
		if g.all["Ord"] && !g.generic() && g.d.kind != "enum" && len(g.d.shape.fields) > 0 {
			return g.impl(trait, trait, "#[inline] "+sig+" { ::core::option::Option::Some(::core::cmp::Ord::cmp(self, other)) }")
		}
	}
	var body string
	if g.d.kind == "enum" {
		disc := call + "(&__self_discr, &__arg1_discr)"
		var arms []string
		for _, v := range g.d.variants {
			if len(v.shape.fields) == 0 {
				continue
			}
			var pairs [][2]string
			for k := range v.shape.fields {
				pairs = append(pairs, [2]string{"__self_" + strconv.Itoa(k), "__arg1_" + strconv.Itoa(k)})
			}
			arms = append(arms, "("+pattern(v, "__self")+", "+pattern(v, "__arg1")+") => "+chain(call, equal, pairs, empty))
		}
		if len(arms) == 0 {
			body = g.discriminants() + disc
		} else {
			body = g.discriminants() + "match (self, other) { " + strings.Join(arms, ", ") + ", _ => " + disc + " }"
		}
	} else {
		var pairs [][2]string
		for _, f := range g.d.shape.fields {
			pairs = append(pairs, [2]string{"&self." + f.name, "&other." + f.name})
		}
		body = chain(call, equal, pairs, empty)
	}
	return g.impl(trait, trait, "#[inline] "+sig+" { "+body+" }")
}

func (g *derGen) hash() string {
	h := func(arg string) string { return "::core::hash::Hash::hash(" + arg + ", state)" }
	var body string
	if g.d.kind == "enum" {
		var stmts []string
		if len(g.d.variants) > 1 {
			stmts = append(stmts, strings.TrimSuffix(g.discriminant("__self_discr", "self"), "; "), h("&__self_discr"))
		}
		var arms []string
		for _, v := range g.d.variants {
			if len(v.shape.fields) == 0 {
				continue
			}
			var hs []string
			for k := range v.shape.fields {
				hs = append(hs, h("__self_"+strconv.Itoa(k)))
			}
			arms = append(arms, pattern(v, "__self")+" => { "+strings.Join(hs, "; ")+" }")
		}
		if len(arms) > 0 {
			if len(arms) < len(g.d.variants) {
				arms = append(arms, "_ => {}")
			}
			stmts = append(stmts, "match self { "+strings.Join(arms, ", ")+" }")
		}
		body = strings.Join(stmts, "; ")
	} else {
		var hs []string
		for _, f := range g.d.shape.fields {
			hs = append(hs, h("&self."+f.name))
		}
		body = strings.Join(hs, "; ")
	}
	return g.impl("::core::hash::Hash", "::core::hash::Hash",
		"#[inline] fn hash<__H: ::core::hash::Hasher>(&self, state: &mut __H) { "+body+" }")
}
