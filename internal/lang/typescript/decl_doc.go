package typescript

import "strings"

// writesDocs reports whether file f's fragment writes its callables' doc comments (model.DeclaredSignaturesStated):
// a repository file's does; a library slice's and a generated stub's (the Standard types, npm stubs: a memory run)
// do not — what is documented there is no repository callable's documentation.
func (p *plan) writesDocs(f int) bool {
	_, stub := p.src.(memSource)
	return !stub && p.libPkg[f] == nil
}

// docComment is the JSDoc comment of the declaration at node n (model.AttributeDoc): the /** … */ comment written
// immediately before the statement declaring it — n itself, or the statement n is the value of (an arrow function
// or function expression bound by a variable declaration, a class member, an export statement wrapping either) —
// with nothing but white space between them; noNode when there is none.
func (s *syntax) docComment(n nid) nid {
	for {
		p := s.parent[n]
		if p == noNode {
			break
		}
		switch s.k(p) {
		case "export_statement", "variable_declarator", "lexical_declaration", "variable_declaration",
			"public_field_definition", "pair", "assignment_expression", "expression_statement":
			n = p
			continue
		}
		break
	}
	p := s.parent[n]
	if p == noNode {
		return noNode
	}
	// The nodes are numbered depth first: what stands before n is the last node of the sibling before it, or p.
	prev := n - 1
	for prev != p && s.parent[prev] != p {
		s.siblingReads.Add(1)
		prev = s.parent[prev]
	}
	if prev == p {
		return noNode
	}
	if s.k(prev) != "comment" || !strings.HasPrefix(s.text(prev), "/**") {
		return noNode
	}
	if strings.TrimSpace(string(s.src[s.end[prev]:s.start[n]])) != "" {
		return noNode
	}
	return prev
}
