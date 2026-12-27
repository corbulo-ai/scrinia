package model

import "encoding/binary"

// CondOp is the operator of one node of a presence condition expression.
type CondOp uint8

// Condition operators.
const (
	CondInvalid CondOp = iota // zero value; never stored
	CondTrue                  // always present
	CondAtom                  // the build condition named by Atom holds (a build tag, an OS, a feature)
	CondNot                   // the single child does not hold
	CondAnd                   // every child holds
	CondOr                    // at least one child holds
)

// Conds is a table of presence-condition expression nodes (primitive D16): the build condition under which a file
// or declaration exists. Conditions are inherited: a body has its callable's condition, a declaration its file's
// condition combined with its own.
type Conds struct {
	Op       []CondOp // operator
	Atom     []StrIx  // for CondAtom: the condition's name; otherwise NoStr
	Args     []Span   // children, a run of Children
	Children []CondIx // child lists referenced by Args
}

// CanonicalCond returns the canonical encoding of condition ix: a prefix form in which the children of And and Or
// are sorted, so equivalent spellings of one condition encode identically. NoCond encodes as nil. It is the Cond
// input of a StableKey. A name or child encoding of more than 65,535 bytes, or a node of more than 255 children,
// does not fit its length prefix and fails with ErrTooLarge. It panics on an out-of-range index, like a slice
// index; Validate rejects such tables.
func CanonicalCond(c *Conds, s *Strings, ix CondIx) ([]byte, error) {
	if ix == NoCond {
		return nil, nil
	}
	return appendCanonical(nil, c, s, ix)
}

func appendCanonical(dst []byte, c *Conds, s *Strings, ix CondIx) ([]byte, error) {
	op := c.Op[ix]
	dst = append(dst, byte(op))
	switch op {
	case CondInvalid, CondTrue:
		return dst, nil
	case CondAtom:
		name := s.At(c.Atom[ix])
		n, err := U16(len(name), "condition name bytes")
		if err != nil {
			return nil, err
		}
		dst = binary.BigEndian.AppendUint16(dst, n)
		return append(dst, name...), nil
	case CondNot, CondAnd, CondOr:
		args := c.Args[ix]
		parts := make([][]byte, 0, args.N)
		for _, ch := range c.Children[args.Off : args.Off+args.N] {
			p, err := appendCanonical(nil, c, s, ch)
			if err != nil {
				return nil, err
			}
			parts = append(parts, p)
		}
		if op != CondNot {
			sortBytes(parts)
		}
		count, err := U8(len(parts), "condition children")
		if err != nil {
			return nil, err
		}
		dst = append(dst, count)
		for _, p := range parts {
			n, err := U16(len(p), "condition child encoding bytes")
			if err != nil {
				return nil, err
			}
			dst = binary.BigEndian.AppendUint16(dst, n)
			dst = append(dst, p...)
		}
		return dst, nil
	}
	return dst, nil
}

func sortBytes(parts [][]byte) {
	for i := 1; i < len(parts); i++ {
		for j := i; j > 0 && string(parts[j]) < string(parts[j-1]); j-- {
			parts[j], parts[j-1] = parts[j-1], parts[j]
		}
	}
}
