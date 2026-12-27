package typescript

import "github.com/corbulo-ai/scrinia/internal/model"

// A captured variable bound once (lang.SummaryCode.Bound). A callable read for a library summary is read alone; the
// variables of the functions around it that it captures hold what those functions' code put in them. One of them
// holds one value for good when the source states it so:
//   - it is a var, let or const of the function declaring it (no parameter, function or class binding), declared
//     once, and nothing reads or writes it by a run-time name (a direct eval, a with body);
//   - it is written exactly once: by its declaration's initialiser and no assignment, or, declared without one,
//     by one assignment — a statement of the declaring function's own body, in no block, loop or condition;
//   - that write is a statement of the declaring function before the statement in which the capturing callable is
//     made (the statement holding it, which is no function declaration: a function declaration is made when the
//     function starts, before any statement runs).
// Then every reading of the callable starts with the variable holding what that write gives it. Anything else is
// not bound: the capture's value is not established and the call through it stays open.

// boundOnce reports whether binding b, which callable i captures, is bound once before i is made.
func (m *mod) boundOnce(b, i int) bool {
	s, bd := m.s, &m.b.binds[b]
	if bd.kind != bVar && bd.kind != bLet && bd.kind != bConst || bd.dynamic || m.declarations(b) != 1 {
		return false
	}
	owner := m.ownerOf(b)
	if owner < 0 || owner == i {
		return false
	}
	body := m.ownerBody(owner)
	if body == noNode {
		return false
	}
	write := noNode
	if d := s.parent[bd.node]; s.k(d) == "variable_declarator" && s.child(d, "name") == bd.node && s.child(d, "value") != noNode {
		write = d
	}
	for k := range m.b.refs {
		rf := &m.b.refs[k]
		if rf.kind != refBinding || rf.binding != b {
			continue
		}
		if rf.dynamic {
			return false
		}
		if !rf.write {
			continue
		}
		if write != noNode {
			return false // a second write
		}
		write = rf.node
	}
	if write == noNode {
		return false
	}
	ws := m.statementIn(write, body, true)
	cs := m.statementIn(m.decls[i].node, body, false)
	if ws == noNode || cs == noNode || s.k(cs) == "function_declaration" || s.k(cs) == "generator_function_declaration" {
		return false
	}
	return s.start[cs] >= s.end[ws]
}

// declarations counts the name nodes binding b is declared by (a var declared twice is one binding).
func (m *mod) declarations(b int) int {
	if m.declCount == nil {
		m.declCount = make([]int, len(m.b.binds))
		for _, j := range m.b.bindAt {
			m.declCount[j]++
		}
	}
	return m.declCount[b]
}

// ownerBody is the statement list of callable owner's code: a function's body block, the module's program.
func (m *mod) ownerBody(owner int) nid {
	s, d := m.s, &m.decls[owner]
	if d.sub == uint8(model.CallablePackageInit) {
		return s.root()
	}
	if d.node == noNode {
		return noNode
	}
	if b := s.child(d.node, "body"); b != noNode && s.k(b) == "statement_block" {
		return b
	}
	return noNode
}

// statementIn is the statement of body holding node n (noNode when none does). With write set, n is the write of a
// variable and is reached through nothing but its declaration or an assignment statement: a declarator of a
// variable statement, or an identifier on the left of an assignment (in a destructuring pattern, in parentheses)
// that is the whole expression of its statement.
func (m *mod) statementIn(n, body nid, write bool) nid {
	s := m.s
	c := n
	for c != noNode && s.parent[c] != body {
		c = s.parent[c]
	}
	if c == noNode || !write {
		return c
	}
	switch s.k(c) {
	case "lexical_declaration", "variable_declaration":
		return c
	case "expression_statement":
		x := n
		for x != c && s.k(x) != "assignment_expression" {
			x = s.parent[x]
		}
		if x == c || !s.token(x, "=") {
			return noNode
		}
		for p := s.parent[x]; p != c; p = s.parent[p] {
			if s.k(p) != "parenthesized_expression" {
				return noNode
			}
		}
		return c
	}
	return noNode
}
