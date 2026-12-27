package solidity

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// tkind is the constructor of a type expression as written.
type tkind uint8

const (
	tElementary tkind = iota + 1 // an elementary type: its canonical name (uint256, address payable, bytes32, string)
	tUser                        // a user-defined type named by a path (S, L.S, C)
	tMapping                     // mapping(key => value)
	tArray                       // elem[len] or elem[]
	tFunc                        // a function type
)

// typeExpr is a type as written in a declaration, names unresolved (Solidity documentation, "Types").
type typeExpr struct {
	kind     tkind
	name     string // tElementary: canonical name; tUser: the dotted path
	length   string // tArray: the length as written ("" dynamic); a literal is in decimal
	elem     *typeExpr
	key      *typeExpr
	params   []*typeExpr
	results  []*typeExpr
	external bool // tFunc: an external function type (24 bytes in storage), else internal (8)
}

// canonical writes a type expression as text: the form the header stores and parseType reads back.
func (t *typeExpr) canonical() string {
	switch t.kind {
	case tMapping:
		return "mapping(" + t.key.canonical() + "=>" + t.elem.canonical() + ")"
	case tArray:
		return t.elem.canonical() + "[" + t.length + "]"
	case tFunc:
		vis := "internal"
		if t.external {
			vis = "external"
		}
		return "function(" + joinTypes(t.params) + ")" + vis + " returns(" + joinTypes(t.results) + ")"
	case tElementary, tUser:
	}
	return t.name
}

func joinTypes(ts []*typeExpr) string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.canonical()
	}
	return strings.Join(out, ",")
}

// elementaryAliases are the elementary spellings that name another type.
var elementaryAliases = map[string]string{"uint": "uint256", "int": "int256", "byte": "bytes1", "ufixed": "ufixed128x18",
	"fixed": "fixed128x18"}

// elementaryName is the canonical name of an elementary type as written.
func elementaryName(text string) string {
	t := strings.Join(strings.Fields(text), " ")
	if a, ok := elementaryAliases[t]; ok {
		return a
	}
	return t
}

// typeOf reads a type_name (or the primitive_type / user_defined_type a mapping key is written as).
func (w *walker) typeOf(n treesitter.Node) (*typeExpr, error) {
	switch w.kind(n) {
	case "primitive_type":
		return &typeExpr{kind: tElementary, name: elementaryName(w.text(n))}, nil
	case "user_defined_type":
		var segs []string
		for i := range n.NamedChildCount() {
			if c, ok := n.NamedChild(i); ok && w.kind(c) == "identifier" {
				segs = append(segs, w.text(c))
			}
		}
		return &typeExpr{kind: tUser, name: strings.Join(segs, ".")}, nil
	case "type_name":
	default:
		return nil, fmt.Errorf("a %s is not a type", w.kind(n))
	}
	if key, ok := n.Field(w.f.keyType); ok {
		k, err := w.typeOf(key)
		if err != nil {
			return nil, err
		}
		val, ok := n.Field(w.f.valueType)
		if !ok {
			return nil, fmt.Errorf("a mapping without a value type")
		}
		v, err := w.typeOf(val)
		if err != nil {
			return nil, err
		}
		return &typeExpr{kind: tMapping, key: k, elem: v}, nil
	}
	if w.hasToken(n, "function") {
		t := &typeExpr{kind: tFunc}
		for i := range n.NamedChildCount() {
			c, _ := n.NamedChild(i)
			switch w.kind(c) {
			case "parameter", "return_parameter":
				tn, ok := c.Field(w.f.typ)
				if !ok {
					return nil, fmt.Errorf("a function type parameter without a type")
				}
				x, err := w.typeOf(tn)
				if err != nil {
					return nil, err
				}
				if w.kind(c) == "parameter" {
					t.params = append(t.params, x)
				} else {
					t.results = append(t.results, x)
				}
			case "visibility":
				t.external = strings.TrimSpace(w.text(c)) == "external"
			}
		}
		return t, nil
	}
	if w.hasToken(n, "[") {
		var elem *typeExpr
		length := ""
		for i := range n.NamedChildCount() {
			c, _ := n.NamedChild(i)
			switch w.kind(c) {
			case "type_name":
				x, err := w.typeOf(c)
				if err != nil {
					return nil, err
				}
				elem = x
			case "expression":
				length = literalLength(w.text(c))
			}
		}
		if elem == nil {
			return nil, fmt.Errorf("an array type without an element type")
		}
		return &typeExpr{kind: tArray, elem: elem, length: length}, nil
	}
	for i := range n.NamedChildCount() {
		if c, ok := n.NamedChild(i); ok {
			return w.typeOf(c)
		}
	}
	return nil, fmt.Errorf("an empty type")
}

// literalLength is an array length in decimal when it is an integer literal, else the expression as written.
func literalLength(text string) string {
	t := strings.ReplaceAll(strings.TrimSpace(text), "_", "")
	if v, ok := new(big.Int).SetString(t, 0); ok && v.Sign() > 0 {
		return v.String()
	}
	return strings.Join(strings.Fields(text), " ")
}

// parseType reads a canonical type back.
func parseType(s string) (*typeExpr, error) {
	p := &typeParser{s: s}
	t, err := p.typ()
	if err != nil {
		return nil, err
	}
	if p.i != len(s) {
		return nil, fmt.Errorf("type %q: trailing %q", s, s[p.i:])
	}
	return t, nil
}

type typeParser struct {
	s string
	i int
}

func (p *typeParser) eat(prefix string) bool {
	if strings.HasPrefix(p.s[p.i:], prefix) {
		p.i += len(prefix)
		return true
	}
	return false
}

func (p *typeParser) typ() (*typeExpr, error) {
	var t *typeExpr
	switch {
	case p.eat("mapping("):
		k, err := p.typ()
		if err != nil {
			return nil, err
		}
		if !p.eat("=>") {
			return nil, fmt.Errorf("type %q: mapping without =>", p.s)
		}
		v, err := p.typ()
		if err != nil {
			return nil, err
		}
		if !p.eat(")") {
			return nil, fmt.Errorf("type %q: unclosed mapping", p.s)
		}
		t = &typeExpr{kind: tMapping, key: k, elem: v}
	case p.eat("function("):
		t = &typeExpr{kind: tFunc}
		ps, err := p.list(")")
		if err != nil {
			return nil, err
		}
		t.params = ps
		switch {
		case p.eat("external"):
			t.external = true
		case p.eat("internal"):
		default:
			return nil, fmt.Errorf("type %q: function type without its kind", p.s)
		}
		if !p.eat(" returns(") {
			return nil, fmt.Errorf("type %q: function type without results", p.s)
		}
		if t.results, err = p.list(")"); err != nil {
			return nil, err
		}
	default:
		start := p.i
		for p.i < len(p.s) && !strings.ContainsRune("[](),=", rune(p.s[p.i])) {
			p.i++
		}
		name := p.s[start:p.i]
		if name == "" {
			return nil, fmt.Errorf("type %q: no name at %d", p.s, start)
		}
		t = &typeExpr{kind: tElementary, name: name}
		if !isElementary(name) {
			t.kind = tUser
		}
	}
	for p.eat("[") {
		end := strings.IndexByte(p.s[p.i:], ']')
		if end < 0 {
			return nil, fmt.Errorf("type %q: unclosed [", p.s)
		}
		t = &typeExpr{kind: tArray, elem: t, length: p.s[p.i : p.i+end]}
		p.i += end + 1
	}
	return t, nil
}

func (p *typeParser) list(closing string) ([]*typeExpr, error) {
	var out []*typeExpr
	if p.eat(closing) {
		return nil, nil
	}
	for {
		t, err := p.typ()
		if err != nil {
			return nil, err
		}
		out = append(out, t)
		if p.eat(closing) {
			return out, nil
		}
		if !p.eat(",") {
			return nil, fmt.Errorf("type %q: list without , or %s", p.s, closing)
		}
	}
}

// isElementary reports a canonical elementary type name (Solidity documentation, "Value Types": bool, address,
// address payable, string, bytes, intN, uintN, bytesN, fixedMxN, ufixedMxN).
func isElementary(name string) bool {
	switch name {
	case "bool", "address", "address payable", "string", "bytes":
		return true
	}
	_, ok := elementaryBits(name)
	return ok
}

// sized is a sized elementary type: its family (uint, int, bytes, fixed, ufixed) and width in bits (bytesN: N*8).
type sized struct {
	family string
	bits   int
}

// elementaryBits splits a sized elementary name; false for an unsized or unknown name.
func elementaryBits(name string) (sized, bool) {
	for _, fam := range []string{"uint", "int", "bytes", "ufixed", "fixed"} {
		rest, ok := strings.CutPrefix(name, fam)
		if !ok || rest == "" {
			continue
		}
		if fam == "ufixed" || fam == "fixed" {
			m, _, ok := strings.Cut(rest, "x")
			if !ok {
				return sized{}, false
			}
			rest = m
		}
		n, err := strconv.Atoi(rest)
		if err != nil || strconv.Itoa(n) != rest {
			return sized{}, false
		}
		if fam == "bytes" {
			if n < 1 || n > maxBytesLen {
				return sized{}, false
			}
			n *= minIntBits
		} else if n < minIntBits || n > wordBits || n%minIntBits != 0 {
			return sized{}, false
		}
		return sized{family: fam, bits: n}, true
	}
	return sized{}, false
}

// namesType reports whether the file writes name as a type: a type_name whose user-defined type is name (a
// variable's, a parameter's or result's, a using-for directive's, an array or mapping element's).
func (w *walker) namesType(name string) bool {
	found := false
	var walk func(n treesitter.Node)
	walk = func(n treesitter.Node) {
		if found {
			return
		}
		if w.kind(n) == "type_name" {
			for i := range n.NamedChildCount() {
				if c, ok := n.NamedChild(i); ok && w.kind(c) == "user_defined_type" && strings.Join(strings.Fields(w.text(c)), "") == name {
					found = true
					return
				}
			}
		}
		for i := range n.NamedChildCount() {
			if c, ok := n.NamedChild(i); ok {
				walk(c)
			}
		}
	}
	walk(w.t.Root())
	return found
}
