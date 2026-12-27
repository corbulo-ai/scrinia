package rust

// Expression extents (fragExtent's expr): the Reference's "Expressions", read at one level of token trees.

// exprStart reports whether an expression may start at i (noStruct: in a condition or scrutinee, where `{` opens the
// construct's block, not an operand).
func (s fragScan) exprStart(i int, noStruct bool) bool {
	if i >= len(s.ts) {
		return false
	}
	t := s.ts[i]
	switch t.kind {
	case tkLiteral, tkLifetime:
		return true
	case tkGroup:
		return t.text != "{" || !noStruct
	case tkIdent:
		switch t.text {
		case "true", "false", "if", "match", "while", "loop", "for", "unsafe", "async", "move", "return", "break",
			"continue", "let", "static", "const", "yield", "become", "try", "box":
			return true
		}
		return !strictKeywords[t.text]
	case tkPunct:
	}
	switch t.text {
	case "::", "<", "<<", "-", "!", "*", "&", "&&", "|", "||", "..", "..=", "#":
		return true
	}
	return false
}

// binaryOps are the infix operators (the Reference, "Operator expressions"; `as` and ranges are read apart).
var binaryOps = map[string]bool{"+": true, "-": true, "*": true, "/": true, "%": true, "^": true, "&": true, "|": true,
	"<<": true, ">>": true, "&&": true, "||": true, "==": true, "!=": true, "<": true, ">": true, "<=": true,
	">=": true, "=": true, "+=": true, "-=": true, "*=": true, "/=": true, "%=": true, "^=": true, "&=": true,
	"|=": true, "<<=": true, ">>=": true}

// expr reads an expression at i: operands joined by infix operators, casts and ranges (precedence does not move an
// extent).
func (s fragScan) expr(i int, noStruct bool) int {
	if r := s.at(i); r == ".." || r == "..=" {
		i++
		if s.exprStart(i, noStruct) {
			return s.expr(i, noStruct)
		}
		return i
	}
	if i = s.unary(i, noStruct); i == 0 {
		return 0
	}
	for {
		switch op := s.at(i); {
		case s.kw(i, "as"):
			if i = s.ty(i+1, false); i == 0 {
				return 0
			}
		case op == ".." || op == "..=":
			i++
			if s.exprStart(i, noStruct) {
				return s.expr(i, noStruct)
			}
			if op == "..=" {
				return 0
			}
			return i
		case binaryOps[op]:
			if i = s.unary(i+1, noStruct); i == 0 {
				return 0
			}
		default:
			return i
		}
	}
}

// unary reads prefix operators, an operand and its postfix operators.
func (s fragScan) unary(i int, noStruct bool) int {
	for {
		switch s.at(i) {
		case "-", "!", "*":
			i++
			continue
		case "&", "&&":
			i++
			if s.kw(i, "raw") && (s.kw(i+1, "const") || s.kw(i+1, "mut")) {
				i += 2
			} else if s.kw(i, "mut") {
				i++
			}
			continue
		case "#":
			if !s.group(i+1, "[") {
				return 0
			}
			i += 2
			continue
		}
		break
	}
	if r := s.at(i); r == ".." || r == "..=" {
		return s.expr(i, noStruct)
	}
	i, post := s.operand(i, noStruct)
	if i == 0 || !post {
		return i
	}
	return s.postfix(i)
}

// postfix reads `?`, field and method accesses, `.await`, calls and indexing after an operand.
func (s fragScan) postfix(i int) int {
	for {
		switch {
		case s.at(i) == "?":
			i++
		case s.at(i) == ".":
			i++
			if i >= len(s.ts) || (s.ts[i].kind != tkIdent && s.ts[i].kind != tkLiteral) {
				return 0
			}
			i++
			if s.at(i) == "::" {
				if s.at(i+1) != "<" {
					return 0
				}
				if i = s.angle(i + 1); i == 0 {
					return 0
				}
			}
		case s.group(i, "(") || s.group(i, "["):
			i++
		default:
			return i
		}
	}
}

// operand reads one operand at i; post is false when what it ends with takes no postfix operator (a closure body or
// a jump's operand already took everything after it).
func (s fragScan) operand(i int, noStruct bool) (int, bool) {
	if i >= len(s.ts) {
		return 0, false
	}
	t := s.ts[i]
	switch t.kind {
	case tkLiteral:
		return i + 1, true
	case tkGroup:
		if t.text == "{" && noStruct {
			return 0, false
		}
		return i + 1, true
	case tkLifetime:
		// a label: `'a: loop {}`, `'a: { … }`
		if s.at(i+1) != ":" {
			return 0, false
		}
		return s.operand(i+2, noStruct)
	case tkIdent, tkPunct:
	}
	if t.kind == tkIdent {
		switch t.text {
		case "true", "false", "_":
			return i + 1, true
		case "if":
			return s.ifExpr(i), true
		case "match", "while":
			if i = s.expr(i+1, true); i == 0 || !s.group(i, "{") {
				return 0, false
			}
			return i + 1, true
		case "loop", "unsafe", "const":
			if !s.group(i+1, "{") {
				return 0, false
			}
			return i + 2, true
		case "try":
			// a try block; `try!(…)` (the 2015 edition's macro) is a path
			if s.group(i+1, "{") {
				return i + 2, true
			}
		case "for":
			if i = s.pat(i+1, true); i == 0 || !s.kw(i, "in") {
				return 0, false
			}
			if i = s.expr(i+1, true); i == 0 || !s.group(i, "{") {
				return 0, false
			}
			return i + 1, true
		case "let":
			if i = s.pat(i+1, true); i == 0 || s.at(i) != "=" {
				return 0, false
			}
			return s.unary(i+1, true), false
		case "async":
			if s.kw(i+1, "move") && s.group(i+2, "{") {
				return i + 3, true
			}
			if s.group(i+1, "{") {
				return i + 2, true
			}
			return s.closure(i + 1), false
		case "move", "static":
			return s.closure(i + 1), false
		case "return", "break", "yield", "become", "continue":
			i++
			if (t.text == "break" || t.text == "continue") && i < len(s.ts) && s.ts[i].kind == tkLifetime {
				i++
			}
			if t.text != "continue" && s.exprStart(i, noStruct) {
				return s.expr(i, noStruct), false
			}
			return i, false
		case "box":
			return s.unary(i+1, noStruct), false
		}
	}
	switch s.at(i) {
	case "|", "||":
		return s.closure(i), false
	}
	if !s.pathStart(i) {
		return 0, false
	}
	if i = s.path(i, false); i == 0 {
		return 0, false
	}
	switch {
	case s.at(i) == "!" && i+1 < len(s.ts) && s.ts[i+1].kind == tkGroup:
		return i + 2, true
	case s.group(i, "{") && !noStruct:
		return i + 1, true
	}
	return i, true
}

// ifExpr reads `if cond { … } [else if … | else { … }]` at i.
func (s fragScan) ifExpr(i int) int {
	if i = s.expr(i+1, true); i == 0 || !s.group(i, "{") {
		return 0
	}
	i++
	if !s.kw(i, "else") {
		return i
	}
	if s.kw(i+1, "if") {
		return s.ifExpr(i + 1)
	}
	if !s.group(i+1, "{") {
		return 0
	}
	return i + 2
}

// closure reads a closure from its parameter list at i: `|…|` or `||`, then a body expression, or `-> T { … }`.
func (s fragScan) closure(i int) int {
	if s.kw(i, "async") || s.kw(i, "move") {
		return s.closure(i + 1)
	}
	switch s.at(i) {
	case "||":
		i++
	case "|":
		for i++; i < len(s.ts) && s.at(i) != "|"; i++ {
			if s.at(i) == "||" || s.at(i) == ";" {
				return 0
			}
		}
		if i >= len(s.ts) {
			return 0
		}
		i++
	default:
		return 0
	}
	if s.at(i) == "->" {
		if i = s.ty(i+1, false); i == 0 || !s.group(i, "{") {
			return 0
		}
		return i + 1
	}
	return s.expr(i, false)
}
