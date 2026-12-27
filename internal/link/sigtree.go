package link

import (
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// A signature tree is a method signature's type written out as a tree, so that the signature of a generic type's
// method (one that names a type parameter, model.ShapeTypeParams) can be matched against an interface method's: an
// instance of the type has the method with type arguments in its parameters' places, so it has the interface's
// method exactly when some substitution of the parameters makes the two signatures one type (sigUnify).
//
// Each node is one type row: its canonical key (model.TypeKeys) and, unless it is a leaf, its head (the row's own
// fields, as the key hashes them) and its children (element, key type, members), each under the label the key
// hashes it by. A concrete tree (an interface method's) is written out to the named types, leaves as the key has
// them (a named type is its symbol; an instance is a node, its type arguments its children). A pattern (a generic method's) is a leaf at every subtree that names no type parameter, and a
// parameter node at each type parameter (its symbol text, and whether its constraint admits every type).
type sigNode struct {
	tag           byte // treeLeaf, treeParam, treeNode
	key           model.KeyHash
	head          string // treeNode: the row's own fields; treeParam: the parameter's symbol text
	unconstrained bool   // treeParam: its constraint admits every type (model.TypeUnconstrained)
	labels        []string
	children      []*sigNode
}

const (
	treeLeaf byte = iota + 1
	treeParam
	treeNode
)

// sigTree writes type row ix of tables st as a signature tree: a pattern when pattern is set. A length past 32 bits
// (a type of more than 4G members or bytes) is an error.
func sigTree(st *tables, ix model.TypeIx, pattern bool) ([]byte, error) {
	var out []byte
	var bad error
	appendBytes := func(out, b []byte) []byte {
		n, err := model.U32(len(b), "signature tree bytes")
		bad = errors.Join(bad, err)
		return append(binary.LittleEndian.AppendUint32(out, n), b...)
	}
	var write func(ix model.TypeIx)
	write = func(ix model.TypeIx) {
		key := st.Key(ix)
		ty := st.types
		if ix == model.NoType || int(ix) >= len(ty.Kind) || ty.Kind[ix] == model.TypeNamed || pattern && !namesParam(st, ix) {
			out = append(append(out, treeLeaf), key[:]...)
			return
		}
		if ty.Kind[ix] == model.TypeParam {
			out = append(append(out, treeParam), key[:]...)
			out = appendBytes(out, []byte(st.SymText(ty.Sym[ix])))
			out = append(out, boolByte(ty.Flags[ix]&model.TypeUnconstrained != 0))
			return
		}
		out = append(append(out, treeNode), key[:]...)
		out = appendBytes(out, st.Head(ix))
		type child struct {
			label string
			ix    model.TypeIx
		}
		cs := []child{{"elem", ty.Elem[ix]}, {"key", ty.Key[ix]}}
		sp := ty.Members[ix]
		for m := sp.Off; m < sp.Off+sp.N && int(m) < len(st.mems.Kind); m++ {
			cs = append(cs, child{string(st.MemberLabel(ix, m)), st.mems.Type[m]})
		}
		k, err := model.U32(len(cs), "signature tree children")
		bad = errors.Join(bad, err)
		out = binary.LittleEndian.AppendUint32(out, k)
		for _, c := range cs {
			out = appendBytes(out, []byte(c.label))
			write(c.ix)
		}
	}
	write(ix)
	return out, bad
}

// namesParam reports whether type row ix of st is or contains a type parameter (namesTypeParam over any tables).
func namesParam(st *tables, x model.TypeIx) bool {
	t, tm := st.types, st.mems
	seen := map[model.TypeIx]bool{}
	var walk func(x model.TypeIx) bool
	walk = func(x model.TypeIx) bool {
		if x == model.NoType || int(x) >= len(t.Kind) || seen[x] {
			return false
		}
		seen[x] = true
		if t.Kind[x] == model.TypeParam {
			return true
		}
		if t.Kind[x] != model.TypeNamed && (walk(t.Elem[x]) || walk(t.Key[x])) {
			return true
		}
		sp := t.Members[x]
		for k := sp.Off; k < sp.Off+sp.N && int(k) < len(tm.Type); k++ {
			if walk(tm.Type[k]) {
				return true
			}
		}
		return false
	}
	return walk(x)
}

// decodeSigTree reads a signature tree; bytes that are no whole tree are corrupt.
func decodeSigTree(b []byte) (*sigNode, error) {
	n, rest, err := readSigNode(b)
	if err != nil {
		return nil, err
	}
	if len(rest) != 0 {
		return nil, fmt.Errorf("%w: signature tree with %d trailing bytes", store.ErrCorrupt, len(rest))
	}
	return n, nil
}

func readSigNode(b []byte) (*sigNode, []byte, error) {
	bad := fmt.Errorf("%w: truncated signature tree", store.ErrCorrupt)
	if len(b) < 1+len(model.KeyHash{}) {
		return nil, nil, bad
	}
	n := &sigNode{tag: b[0]}
	copy(n.key[:], b[1:])
	b = b[1+len(n.key):]
	bytesOf := func() (string, bool) {
		if len(b) < 4 {
			return "", false
		}
		l := binary.LittleEndian.Uint32(b)
		if uint64(len(b)-4) < uint64(l) {
			return "", false
		}
		s := string(b[4 : 4+l])
		b = b[4+l:]
		return s, true
	}
	switch n.tag {
	case treeLeaf:
		return n, b, nil
	case treeParam:
		h, ok := bytesOf()
		if !ok || len(b) < 1 {
			return nil, nil, bad
		}
		n.head, n.unconstrained, b = h, b[0] != 0, b[1:]
		return n, b, nil
	case treeNode:
		h, ok := bytesOf()
		if !ok || len(b) < 4 {
			return nil, nil, bad
		}
		n.head = h
		k := binary.LittleEndian.Uint32(b)
		b = b[4:]
		for ; k > 0; k-- {
			l, ok := bytesOf()
			if !ok {
				return nil, nil, bad
			}
			c, rest, err := readSigNode(b)
			if err != nil {
				return nil, nil, err
			}
			n.labels, n.children, b = append(n.labels, l), append(n.children, c), rest
		}
		return n, b, nil
	}
	return nil, nil, fmt.Errorf("%w: signature tree node of tag %d", store.ErrCorrupt, n.tag)
}

// sigBinding is a substitution of type parameters (by symbol text) by concrete types (by key), and whether some
// parameter it binds has a constraint that does not admit every type (whether the bound type satisfies it is not
// decided here).
type sigBinding struct {
	to          map[string]model.KeyHash
	constrained bool
}

// sigUnify reports whether pattern p, under b extended as needed, is concrete tree c: a leaf is c when their keys
// are equal, a parameter binds c (or is c when bound), and a node is c when their heads are equal and so is each
// labelled child. b is extended only on success.
func sigUnify(p, c *sigNode, b *sigBinding) bool {
	saved := map[string]model.KeyHash{}
	for k, v := range b.to {
		saved[k] = v
	}
	constrained := b.constrained
	if unify(p, c, b) {
		return true
	}
	b.to, b.constrained = saved, constrained
	return false
}

func unify(p, c *sigNode, b *sigBinding) bool {
	switch p.tag {
	case treeLeaf:
		return p.key == c.key
	case treeParam:
		if k, ok := b.to[p.head]; ok {
			return k == c.key
		}
		b.to[p.head] = c.key
		b.constrained = b.constrained || !p.unconstrained
		return true
	case treeNode:
		if c.tag != treeNode || c.head != p.head || len(c.children) != len(p.children) {
			return false
		}
		for i := range p.children {
			if p.labels[i] != c.labels[i] || !unify(p.children[i], c.children[i], b) {
				return false
			}
		}
		return true
	}
	return false
}
