package rust

import (
	"fmt"
	"strconv"
	"strings"
)

// macro_rules! rules (the Reference, "Macros By Example"): a macro is an ordered list of rules, each a matcher and a
// transcriber; an invocation expands by the first rule whose matcher matches its tokens.

// melKind is a matcher or transcriber element's kind.
type melKind uint8

const (
	melTok   melKind = iota + 1 // a literal token (matched by text)
	melGroup                    // a delimited group of elements
	melFrag                     // matcher: $name:fragment; transcriber: $name
	melRep                      // $( … ) separator? operator
	melCrate                    // transcriber: $crate
	melMeta                     // transcriber: a metavariable expression ${ignore($x)}, ${index()}, ${count($x)}, ${len()}
)

// mel is one element of a matcher or a transcriber.
type mel struct {
	kind  melKind
	tok   tt     // melTok: the token (its span is the macro's); melGroup: the group's delimiter token
	kids  []mel  // melGroup, melRep: the contents
	name  string // melFrag: the metavariable
	frag  string // melFrag (matcher): the fragment specifier
	sep   *tt    // melRep: the separator token, if any
	parts []tt   // melMeta concat: its arguments (identifiers, literals, $metavariables as `$` tokens before them)
	op    byte   // melRep: '*', '+' or '?'
	depth int    // melFrag (matcher): the repetition depth it is bound at
}

// macRule is one rule: its matcher's contents and its transcriber's.
type macRule struct {
	matcher, transcriber []mel
}

// macroDef is a macro_rules! macro: its name, the crate that defines it ($crate), its rules.
type macroDef struct {
	name  string
	crate string
	rules []macRule
	text  string // the definition's body text (rules), as written: what a surface carries to other crates
}

// splicesFile reports the toolchain's include! (core's #[rustc_builtin_macro] include, whose written rule is the
// placeholder `{{ /* compiler built-in */ }}`): rustc splices in the items or expression of the file it names (a
// checkout file, or one a build script writes to OUT_DIR), never the placeholder's empty block. The index does not
// read that file here, so the invocation does not expand and stays a place hiding declarations: an impl in the
// file may implement any trait of the crate (fixture e2e/testdata/link/rust_closed_include).
func (d *macroDef) splicesFile() bool {
	return d.name == "include" && d.builtin()
}

// builtin reports a toolchain macro the compiler implements (core's #[rustc_builtin_macro] definitions: cfg!,
// include!, …), whose written rule is the placeholder `{ /* compiler built-in */ }`. Expanding the placeholder would
// make an empty block of what is a value (cfg!'s bool) or items: such an invocation never expands.
func (d *macroDef) builtin() bool {
	return strings.Contains(d.text, "/* compiler built-in */")
}

// fragKinds are the fragment specifiers the Reference lists.
var fragKinds = map[string]bool{"item": true, "block": true, "stmt": true, "pat": true, "pat_param": true, "expr": true,
	"expr_2021": true, "ty": true, "ident": true, "path": true, "tt": true, "meta": true, "lifetime": true, "vis": true,
	"literal": true}

// parseRules reads a macro_rules! body's token trees (its group's contents): `matcher => transcriber` rules
// separated by `;` (the last optional), each side one delimited group.
func parseRules(body []tt) ([]macRule, error) {
	var out []macRule
	for i := 0; i < len(body); {
		if i+2 >= len(body) || body[i].kind != tkGroup || body[i+1].text != "=>" || body[i+2].kind != tkGroup {
			return nil, fmt.Errorf("a rule is not `(matcher) => {transcriber}` at token %d", i)
		}
		m, err := parseMatcher(body[i].kids, 0)
		if err != nil {
			return nil, err
		}
		tr, err := parseTranscriber(body[i+2].kids)
		if err != nil {
			return nil, err
		}
		out = append(out, macRule{matcher: m, transcriber: tr})
		i += 3
		if i < len(body) && (body[i].text == ";" || body[i].text == ",") { // `;` (macro_rules!), `,` (macro 2.0)
			i++
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("a macro without rules")
	}
	return out, nil
}

// parseMatcher reads matcher elements at repetition depth d.
func parseMatcher(ts []tt, d int) ([]mel, error) {
	var out []mel
	for i := 0; i < len(ts); i++ {
		t := ts[i]
		switch {
		case t.kind == tkGroup:
			kids, err := parseMatcher(t.kids, d)
			if err != nil {
				return nil, err
			}
			out = append(out, mel{kind: melGroup, tok: t, kids: kids})
		case t.text == "$" && i+1 < len(ts) && ts[i+1].kind == tkGroup && ts[i+1].text == "(":
			kids, err := parseMatcher(ts[i+1].kids, d+1)
			if err != nil {
				return nil, err
			}
			r, n, err := repTail(ts, i+2)
			if err != nil {
				return nil, err
			}
			r.kids = kids
			out = append(out, r)
			i += n
		case t.text == "$" && i+3 < len(ts) && ts[i+1].kind == tkIdent && ts[i+2].text == ":" && ts[i+3].kind == tkIdent:
			f := ts[i+3].text
			if !fragKinds[f] {
				return nil, fmt.Errorf("fragment specifier %q", f)
			}
			out = append(out, mel{kind: melFrag, name: ts[i+1].text, frag: f, depth: d})
			i += 3
		case t.text == "$" && i+1 < len(ts) && ts[i+1].kind == tkIdent && ts[i+1].text == "crate":
			out = append(out, mel{kind: melTok, tok: tt{kind: tkIdent, text: "$crate", start: t.start, end: ts[i+1].end}})
			i++
		default:
			out = append(out, mel{kind: melTok, tok: t})
		}
	}
	return out, nil
}

// repTail reads a repetition's separator and operator after its group (at ts[i]); n counts the tokens read
// including the group.
func repTail(ts []tt, i int) (mel, int, error) {
	r := mel{kind: melRep}
	isOp := func(s string) bool { return s == "*" || s == "+" || s == "?" }
	if i < len(ts) && ts[i].kind == tkPunct && isOp(ts[i].text) {
		r.op = ts[i].text[0]
		return r, 2, nil
	}
	if i+1 < len(ts) && ts[i].kind != tkGroup && ts[i+1].kind == tkPunct && isOp(ts[i+1].text) && ts[i+1].text != "?" {
		sep := ts[i]
		r.sep, r.op = &sep, ts[i+1].text[0]
		return r, 3, nil
	}
	return r, 0, fmt.Errorf("a repetition without its operator")
}

// parseTranscriber reads transcriber elements.
func parseTranscriber(ts []tt) ([]mel, error) {
	var out []mel
	for i := 0; i < len(ts); i++ {
		t := ts[i]
		switch {
		case t.kind == tkGroup:
			kids, err := parseTranscriber(t.kids)
			if err != nil {
				return nil, err
			}
			out = append(out, mel{kind: melGroup, tok: t, kids: kids})
		case t.text == "$" && i+1 < len(ts) && ts[i+1].kind == tkGroup && ts[i+1].text == "(":
			kids, err := parseTranscriber(ts[i+1].kids)
			if err != nil {
				return nil, err
			}
			r, n, err := repTail(ts, i+2)
			if err != nil {
				return nil, err
			}
			r.kids = kids
			out = append(out, r)
			i += n
		case t.text == "$" && i+1 < len(ts) && ts[i+1].kind == tkIdent && ts[i+1].text == "crate":
			out = append(out, mel{kind: melCrate, tok: tt{kind: tkIdent, text: "$crate", start: t.start, end: ts[i+1].end}})
			i++
		case t.text == "$" && i+1 < len(ts) && ts[i+1].kind == tkGroup && ts[i+1].text == "{":
			m, err := metaExpr(ts[i+1])
			if err != nil {
				return nil, err
			}
			out = append(out, m)
			i++
		case t.text == "$" && i+1 < len(ts) && ts[i+1].kind == tkIdent:
			out = append(out, mel{kind: melFrag, name: ts[i+1].text, tok: ts[i+1]})
			i++
		default:
			out = append(out, mel{kind: melTok, tok: t})
		}
	}
	return out, nil
}

// metaExpr reads a metavariable expression `${name(args)}` (the Reference, unstable macro_metavar_expr): its
// function in name, its metavariable (if any) in frag, its depth argument in depth.
func metaExpr(g tt) (mel, error) {
	if len(g.kids) != 2 || g.kids[0].kind != tkIdent || g.kids[1].kind != tkGroup || g.kids[1].text != "(" {
		return mel{}, fmt.Errorf("a metavariable expression is not ${name(…)}")
	}
	m := mel{kind: melMeta, name: g.kids[0].text, tok: g}
	switch m.name {
	case "ignore", "count", "index", "len", "concat":
	default:
		return mel{}, fmt.Errorf("metavariable expression %s", m.name)
	}
	m.parts = g.kids[1].kids
	for _, a := range g.kids[1].kids {
		switch {
		case a.text == "$" || a.text == ",":
		case a.kind == tkIdent:
			m.frag = a.text
		case a.kind == tkLiteral:
			if n, err := strconv.Atoi(a.text); err == nil {
				m.depth = n
			}
		}
	}
	return m, nil
}
