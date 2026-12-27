package typescript

// nestingKinds are the control structures that add a nesting level (model.Callables.Nesting): conditionals,
// loops, switches and try statements. The cases of a switch and the clauses of a try add none.
var nestingKinds = map[string]bool{"if_statement": true, "for_statement": true, "for_in_statement": true,
	"while_statement": true, "do_statement": true, "switch_statement": true, "try_statement": true}

// nesting is callable i's nesting depth: the deepest stack of control structures written in its body (as Go's,
// lang/golang/nesting.go). An else-if continues its chain at the chain's depth, while an if written inside an else
// block is one level deeper. A nested function, method or class member with a body is its own callable: its body
// adds nothing here. Statements in sequence do not stack.
func (m *mod) nesting(i int) uint32 {
	body := m.decls[i].body
	if body == noNode {
		return 0
	}
	// own: n is the body or the node of another callable with a body of its own (the declaration index)
	own := func(n nid) bool {
		for _, j := range m.dx.callables[n] {
			m.declReads.Add(1)
			if j != i && m.decls[j].body != body {
				return true
			}
		}
		return false
	}
	s := m.s
	var best uint32
	var walk func(n nid, depth uint32, elseIf nid)
	walk = func(n nid, depth uint32, elseIf nid) {
		if own(n) {
			return
		}
		next := noNode
		if nestingKinds[s.k(n)] {
			if n != elseIf {
				depth++
			}
			best = max(best, depth)
			if s.k(n) == "if_statement" {
				if alt := s.child(n, "alternative"); alt != noNode {
					for _, c := range s.children(alt) {
						if s.k(c) == "if_statement" {
							next = c
						}
					}
				}
			}
		}
		for _, c := range s.children(n) {
			if s.k(c) == "else_clause" {
				for _, e := range s.children(c) {
					walk(e, depth, next)
				}
				continue
			}
			walk(c, depth, noNode)
		}
	}
	walk(body, 0, noNode)
	return best
}
