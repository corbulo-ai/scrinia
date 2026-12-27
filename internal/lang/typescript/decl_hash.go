package typescript

import (
	"crypto/sha256"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// declAt is the declaration whose node is n (-1 for none).
func (m *mod) declAt(n nid) int {
	for i := range m.decls {
		if m.decls[i].node == n && m.decls[i].kind != model.DeclParam && m.decls[i].kind != model.DeclResult {
			return i
		}
	}
	return -1
}

// cjsDeclOf is the declaration a CommonJS export's value declared (-1 when its value is a binding).
func (m *mod) cjsDeclOf(e *cjsExport) int {
	v := m.s.unwrap(e.value)
	if ctor, class := m.cjsClass[e]; class {
		v = ctor // a class stated without class syntax (exports_cjs_alias.go): the export is its constructor function
	}
	for i := range m.decls {
		d := &m.decls[i]
		if d.name == e.name && (d.node == v || d.node == e.first) && d.kind != model.DeclParam && d.kind != model.DeclResult {
			return i
		}
	}
	return -1
}

// bodyFields are the nodes whose source is code no declaration's signature includes: the bodies of callables and
// class static blocks.
func (s *syntax) isBody(n nid) bool {
	if s.k(n) == "class_static_block" {
		return true
	}
	if s.fieldName(n) != "body" {
		return false
	}
	_, ok := functionLike[s.k(s.parent[n])]
	return ok
}

// signatureText is n's source with every callable body inside it cut out: what importers and other callables can
// depend on of a declaration (its parameters, types, initialisers' shapes), not the code its bodies run.
func (s *syntax) signatureText(n, skip nid) []byte {
	var out []byte
	at := s.start[n]
	var cut func(x nid)
	cut = func(x nid) {
		for c := s.first[x]; c != noNode; c = s.next[c] {
			if c == skip || s.isBody(c) {
				out = append(out, s.src[at:s.start[c]]...)
				out = append(out, "{}"...)
				at = s.end[c]
				continue
			}
			cut(c)
		}
	}
	cut(n)
	return append(out, s.src[at:s.end[n]]...)
}

// declHash is the hash of declaration d's signature: its kind, identity and source without bodies. A variable's
// is its declarator's (its initialiser may decide its type); a class's covers its members' signatures.
func (m *mod) declHash(d int) [32]byte {
	di := &m.decls[d]
	n := di.node
	if di.kind == model.DeclVariable && n != noNode && m.s.k(m.s.parent[n]) == "variable_declarator" {
		n = m.s.parent[n]
	}
	h := sha256.New()
	h.Write([]byte{byte(di.kind), di.sub, byte(di.flags), byte(di.flags >> 8)})
	h.Write([]byte(di.name + "\x00" + di.recv + "\x00"))
	if n != noNode && n != m.s.root() {
		h.Write(m.s.signatureText(n, noNode))
	}
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

// typesHash is the hash of the module's declarations as importers' body typing reads them: its source with every
// callable body cut out (a body edit leaves it unchanged).
func (m *mod) typesHash() [32]byte {
	return sha256.Sum256(m.s.signatureText(m.s.root(), noNode))
}
