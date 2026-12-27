package rust

// Fragment extents: where an expr, ty, path or pat fragment that starts at a position ends, read forward once as
// rustc's macro_rules matcher reads one (the Reference, "Macros By Example": "Metavariables"; rustc's
// parse_nonterminal): the parser takes the fragment as far as its grammar goes and the matcher continues after it,
// never trying another end. Delimited groups are one token tree each, so the extent is decided by the tokens at the
// fragment's own level: operators, paths and their generic arguments, keywords that open a construct
// (mac_frag_expr.go, mac_frag_typat.go). The grammar check (fragCache.check) then parses that one extent whole;
// trying every end and parsing each made a repetition of n fragments over L tokens cost n·L parses of up to L tokens
// (seed's `$($st_pascal_case:ident => $st:expr),+` over 500 styles ran for hours).

// fragExtent is where a fragment of kind starting at ts[pos] ends as the parser reads it forward (false: the kind is
// not read here, or no fragment of it starts at pos).
func fragExtent(kind string, ts []tt, pos int) (int, bool) {
	s := fragScan{ts: ts}
	var end int
	switch kind {
	case "expr", "expr_2021":
		end = s.expr(pos, false)
	case "ty":
		end = s.ty(pos, true)
	case "path":
		if !s.pathStart(pos) {
			return 0, false
		}
		end = s.path(pos, true)
	case "pat":
		end = s.pat(pos, true)
	case "pat_param":
		end = s.pat(pos, false)
	default:
		return 0, false
	}
	return end, end > pos
}

// extentKinds are the fragment kinds fragExtent reads.
var extentKinds = map[string]bool{"expr": true, "expr_2021": true, "ty": true, "path": true, "pat": true, "pat_param": true}

// fragScan reads extents over one level of token trees.
type fragScan struct{ ts []tt }

func (s fragScan) at(i int) string {
	if i < len(s.ts) && s.ts[i].kind != tkGroup {
		return s.ts[i].text
	}
	return ""
}

func (s fragScan) group(i int, open string) bool {
	return i < len(s.ts) && s.ts[i].kind == tkGroup && s.ts[i].text == open
}

func (s fragScan) ident(i int) bool { return i < len(s.ts) && s.ts[i].kind == tkIdent }

func (s fragScan) kw(i int, k string) bool { return s.ident(i) && s.ts[i].text == k }

// strictKeywords are the identifiers that never name a path segment (the Reference, "Keywords": strict and reserved;
// self, Self, super and crate are path segments and are left out, and so is try: the 2015 edition's `try!(…)`).
var strictKeywords = map[string]bool{"as": true, "break": true, "const": true, "continue": true, "else": true,
	"enum": true, "extern": true, "false": true, "fn": true, "for": true, "if": true, "impl": true, "in": true,
	"let": true, "loop": true, "match": true, "mod": true, "move": true, "mut": true, "pub": true, "ref": true,
	"return": true, "static": true, "struct": true, "trait": true, "true": true, "type": true, "unsafe": true,
	"use": true, "where": true, "while": true, "async": true, "await": true, "dyn": true, "abstract": true,
	"become": true, "box": true, "do": true, "final": true, "macro": true, "override": true, "priv": true,
	"typeof": true, "unsized": true, "virtual": true, "yield": true}

// pathStart reports whether a path starts at i: a segment name, `::`, or a qualified path's `<`.
func (s fragScan) pathStart(i int) bool {
	if s.ident(i) {
		return !strictKeywords[s.ts[i].text]
	}
	switch s.at(i) {
	case "::", "<", "<<":
		return true
	}
	return false
}

// angle is the end of the generic argument list whose `<` is at i: the token after its matching `>` (0 when it does
// not close at this level). `<<` opens two lists and `>>` closes two; groups are single trees.
func (s fragScan) angle(i int) int {
	depth := 0
	for ; i < len(s.ts); i++ {
		switch s.at(i) {
		case "<":
			depth++
		case "<<":
			depth += 2
		case ">", ">=":
			depth--
		case ">>", ">>=":
			depth -= 2
		case ";":
			return 0
		}
		if depth <= 0 {
			if depth < 0 {
				return 0
			}
			return i + 1
		}
	}
	return 0
}

// path reads a path at i: in expressions and patterns generic arguments follow `::` (`f::<T>`); in types they may
// follow a segment directly (`Vec<T>`) and a segment may take parenthesised arguments (`Fn(A) -> B`). A qualified
// path's `<T as Trait>` (`<<A as B>::C as D>` is one list) is followed by `::`.
func (s fragScan) path(i int, inType bool) int {
	switch {
	case s.at(i) == "<" || s.at(i) == "<<":
		if i = s.angle(i); i == 0 || s.at(i) != "::" {
			return 0
		}
	case s.at(i) == "::":
	case s.ident(i) && !strictKeywords[s.ts[i].text]:
		i++
	default:
		return 0
	}
	for {
		switch {
		case inType && (s.at(i) == "<" || s.at(i) == "<<"):
			if i = s.angle(i); i == 0 {
				return 0
			}
		case inType && s.group(i, "("):
			i++
			if s.at(i) == "->" {
				if i = s.ty(i+1, false); i == 0 {
					return 0
				}
			}
		}
		if s.at(i) != "::" {
			return i
		}
		i++
		switch {
		case s.at(i) == "<" || s.at(i) == "<<":
			if i = s.angle(i); i == 0 {
				return 0
			}
		case s.ident(i):
			i++
		default:
			return 0
		}
	}
}
