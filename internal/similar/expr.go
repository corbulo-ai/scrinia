package similar

import (
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// exprMember is one op of a member callable's body that an expression shape class may join: its basis, its key and
// its op ordinal; or, when why is set, a written expression whose shape is unknown (an opaque op naming nothing, an
// implicit op standing for no established written expression): it joins no class, and every class of its basis and
// language may miss it.
type exprMember struct {
	basis model.ClassBasis
	lang  model.LanguageID
	key   string
	op    uint32
	why   model.Reason
}

// shaper computes the expression shape keys of one body's ops: the operand
// tree of the op, its leaves by role — a parameter's position (p<i>), the receiver (recv), a literal by kind and value,
// a named constant, a package variable, a function by its symbol — and every other op by its kind, sub-kind and
// operands. A local the translation introduces and defines once is read through its definition; any other local is a
// leaf (local), as a merge is (merge). Two equal keys are one structure, never one value: value numbers (§5.12) are
// the exact "same value" inside one function.
//
// The operand tree is a DAG: one op may be the operand of several (a method call's receiver is both its callee's
// object and its this argument), and a chain of n such calls is a tree of 2^n leaves. So an op's form is held once, as
// a node of a table of distinct forms (forms; its operands' forms by node), and a key is written from the table with
// each composite form written in full once and again as ^k (render): the key of a chain is linear in its length, and
// two keys are equal exactly when their trees are.
type shaper struct {
	b      *model.Body
	memo   map[uint32]formID
	forms  []form
	formOf map[string]formID // a form's identity (its text and its operands' nodes) → its node
	pos    map[uint32]uint32 // a parameter's local → its position
	temp   map[uint32]uint32 // a translation temporary's local → the value of its one definition
	keys   *model.TypeKeys
	active map[uint32]bool // the ops on the path being shaped: a cycle through a temporary is a leaf
	// unknown are the ops whose shape is unknown, with why: an opaque op whose record names no callee or member (its
	// untranslated expression is not established), or an op one of whose operands is unknown; cur is the reason of
	// the op being shaped
	unknown map[uint32]model.Reason
	cur     model.Reason
}

func newShaper(b *model.Body) *shaper {
	s := &shaper{b: b, memo: map[uint32]formID{}, formOf: map[string]formID{}, pos: map[uint32]uint32{}, temp: map[uint32]uint32{}, active: map[uint32]bool{},
		unknown: map[uint32]model.Reason{}}
	o := &b.Ops
	defs := map[uint32]int{}
	for i, k := range o.Kind {
		if k == model.OpParam && model.ParamKind(o.Sub[i]) != model.ParamReceiver {
			s.pos[uint32(o.A[i])] = uint32(o.B[i])
		}
		if k == model.OpDefine || k == model.OpAssign {
			l := uint32(o.A[i])
			defs[l]++
			s.temp[l] = uint32(o.B[i])
		}
	}
	for l := range s.temp {
		if defs[l] != 1 || int(l) >= len(b.Locals.Role) || b.Locals.Role[l] != model.LocalTemp {
			delete(s.temp, l)
		}
	}
	return s
}

func (s *shaper) str(i model.StrIx) string {
	if i == model.NoStr || int(i) >= s.b.Strings.Len() {
		return ""
	}
	return s.b.Strings.At(i)
}

func (s *shaper) sym(x model.Operand) string {
	sy := &s.b.Syms
	if int(x) >= len(sy.Kind) {
		return "-"
	}
	return symName(s.str(sy.Pkg[x]), s.str(sy.Recv[x]), s.str(sy.Name[x]), sy.Ord[x])
}

func (s *shaper) typeKey(t model.TypeIx) string {
	if s.keys == nil {
		s.keys = model.NewTypeKeys(&s.b.Syms, &s.b.Types, &s.b.TypeMembers, &s.b.Strings, &s.b.Lits)
	}
	k := s.keys.Key(t)
	return hex.EncodeToString(k[:])
}

// lit is a literal's form: its kind and value.
func (s *shaper) lit(l model.Operand) string {
	ls := &s.b.Lits
	if int(l) >= len(ls.Kind) {
		return "lit(?)"
	}
	switch ls.Kind[l] {
	case model.LitNil, model.LitUndefined:
		return "lit(" + strings.ToLower(ls.Kind[l].String()) + ")" // the one absent value: no value to tell apart
	case model.LitInvalid, model.LitBool, model.LitInt, model.LitFloat, model.LitImaginary, model.LitRune, model.LitString, model.LitRegex:
	}
	v := s.str(ls.Text[l])
	if ls.Text[l] == model.NoStr {
		v = strconv.FormatUint(ls.Bits[l], 10)
	}
	return "lit(" + strings.ToLower(ls.Kind[l].String()) + ":" + strconv.Quote(v) + ")"
}

// form is op i's form.
func (s *shaper) form(i uint32) formID {
	o := &s.b.Ops
	if int(i) >= len(o.Kind) {
		return s.leaf("?")
	}
	if k, ok := s.memo[i]; ok {
		s.taint(s.unknown[i])
		return k
	}
	if s.active[i] {
		return s.leaf("cycle")
	}
	s.active[i] = true
	outer := s.cur
	s.cur = model.ReasonInvalid
	k := s.compute(i)
	if s.cur != model.ReasonInvalid {
		s.unknown[i] = s.cur
	}
	s.cur = outer
	s.taint(s.unknown[i])
	delete(s.active, i)
	s.memo[i] = k
	return k
}

// taint marks the op being shaped unknown for why (the first reason found stays).
func (s *shaper) taint(why model.Reason) {
	if s.cur == model.ReasonInvalid {
		s.cur = why
	}
}

// opaque is an opaque op's identity: the callee or member its record names, which two opaque ops over the same
// operand shapes share only when they are one structure (ext.A(p0) twice); a record naming nothing leaves the
// untranslated expression unestablished, so the op's shape is unknown (taint) rather than equal to every other
// opaque op of its kind over the same operands.
func (s *shaper) opaque(i uint32) string {
	o, q := &s.b.Ops, &s.b.Opaques
	r := o.A[i]
	if int(r) >= len(q.Sym) || q.Sym[r] == model.NoSym {
		why := model.ReasonUnsupportedConstruct
		if int(r) < len(q.Reason) && q.Reason[r] != model.ReasonInvalid {
			why = q.Reason[r]
		}
		s.taint(why)
		return "[?]"
	}
	return "[" + s.sym(model.Operand(q.Sym[r])) + "]"
}

// leaves are the ops whose form is their role, not their operands' forms (and a field read, whose field is part of
// its form). Set in init: a leaf's form may be its operand's (form), which reads the table.
var leaves map[model.OpKind]func(s *shaper, i uint32) formID

func init() {
	leaves = map[model.OpKind]func(s *shaper, i uint32) formID{
		model.OpParam: func(s *shaper, i uint32) formID {
			if model.ParamKind(s.b.Ops.Sub[i]) == model.ParamReceiver {
				return s.leaf("recv")
			}
			return s.leaf(fmt.Sprintf("p%d", s.b.Ops.B[i]))
		},
		model.OpUse: (*shaper).use,
		model.OpLiteral: func(s *shaper, i uint32) formID {
			if c := s.b.Ops.B[i]; c != model.NoOperand && int(c) < len(s.b.Syms.Kind) {
				return s.leaf("const(" + s.sym(c) + ")")
			}
			return s.leaf(s.lit(s.b.Ops.A[i]))
		},
		model.OpGlobalRead: func(s *shaper, i uint32) formID { return s.leaf("global(" + s.sym(s.b.Ops.A[i]) + ")") },
		model.OpFuncRef: func(s *shaper, i uint32) formID {
			o := &s.b.Ops
			if b := o.B[i]; b != model.NoOperand && int(b) < len(o.Kind) {
				var f formBuilder
				f.str("fn(" + s.sym(o.A[i]) + ",")
				f.kid(s.form(uint32(b)))
				f.str(")")
				return s.node(&f)
			}
			return s.leaf("fn(" + s.sym(o.A[i]) + ")")
		},
		model.OpFieldRead: func(s *shaper, i uint32) formID {
			var f formBuilder
			f.str("field(")
			f.kid(s.form(uint32(s.b.Ops.A[i])))
			f.str("," + s.sym(s.b.Ops.B[i]) + ")")
			return s.node(&f)
		},
		model.OpMerge:     func(s *shaper, _ uint32) formID { return s.leaf("merge") },
		model.OpCaptureIn: func(s *shaper, _ uint32) formID { return s.leaf("capture") },
	}
}

// typed are the ops whose own type is part of their form: what a conversion, an assertion or a creation makes.
var typed = map[model.OpKind]bool{model.OpConvert: true, model.OpTypeAssert: true, model.OpConstructObject: true,
	model.OpConstructCollection: true, model.OpZero: true}

// use is a local's read: a parameter's position, the receiver, a translation temporary's one definition, a capture,
// or a local.
func (s *shaper) use(i uint32) formID {
	l := uint32(s.b.Ops.A[i])
	if int(l) >= len(s.b.Locals.Role) {
		return s.leaf("local")
	}
	switch s.b.Locals.Role[l] {
	case model.LocalReceiver:
		return s.leaf("recv")
	case model.LocalParam:
		if p, ok := s.pos[l]; ok {
			return s.leaf(fmt.Sprintf("p%d", p))
		}
	case model.LocalTemp:
		if d, ok := s.temp[l]; ok {
			return s.form(d)
		}
	case model.LocalCapture:
		return s.leaf("capture")
	case model.LocalInvalid, model.LocalVar, model.LocalResult:
	}
	return s.leaf("local")
}

func (s *shaper) compute(i uint32) formID {
	o := &s.b.Ops
	if leaf, ok := leaves[o.Kind[i]]; ok {
		return leaf(s, i)
	}
	var f formBuilder
	f.str(o.Kind[i].String())
	if o.Sub[i] != 0 {
		f.str("/" + strconv.Itoa(int(o.Sub[i])))
	}
	if typed[o.Kind[i]] {
		f.str(":" + s.typeKey(o.Type[i]))
	}
	if k := o.Kind[i]; k == model.OpOpaqueValue || k == model.OpOpaqueCall || k == model.OpOpaqueStmt {
		f.str(s.opaque(i))
	}
	f.str("(")
	first := true
	model.ValueOperands(s.b, int(i), func(v model.OpIx, slot uint32) {
		if !first {
			f.str(",")
		}
		first = false
		f.str(strconv.FormatUint(uint64(slot), 10) + "=")
		f.kid(s.form(uint32(v)))
	})
	f.str(")")
	return s.node(&f)
}

// exprMembers are the written expressions of body b that expression shape classes may join (§4.2): each call's
// arguments (keyed by the callee's shape and the argument's written position), each branch condition, each switch's
// subject (the compared operand of its head's condition: an equality's left side or a type test's value) and each
// returned value (keyed by its result slot). An op the language inserts around a written expression is shaped
// through (writtenOf), never skipped: an implicit conversion or load is the expression it converts, an implicit
// variadic pack is its elements at their written positions. A call the language makes (OpImplicit), and every op of
// the handler or cleanup block of a protected region the language adds (RegionImplicit: an async callable's
// rejection of what it raised), is code nobody wrote, so no member. Every key starts with the language: no class
// mixes languages.
func exprMembers(b *model.Body, lang model.LanguageID) []exprMember {
	s := newShaper(b)
	o := &b.Ops
	l := fmt.Sprintf("l%d ", lang)
	var out []exprMember
	added := implicitOps(b)
	inBody := func(op model.Operand) bool { return int(op) < len(o.Kind) && !added[uint32(op)] }
	// member adds the written expressions op stands for under basis, key(the expression's shape, its index among
	// them) keying each; a shape that is unknown (pre: the callee's, or the expression's own) is an unknown member
	member := func(basis model.ClassBasis, op model.Operand, pre model.Reason, key func(shape string, k int) string) {
		for k, w := range s.writtenOf(op, nil) {
			sh := ""
			if w.why == model.ReasonInvalid {
				sh = s.shape(w.op)
			}
			if r := cmpOr(pre, cmpOr(w.why, s.unknown[w.op])); r != model.ReasonInvalid {
				out = append(out, exprMember{basis: basis, lang: lang, op: w.op, why: r})
				continue
			}
			out = append(out, exprMember{basis: basis, lang: lang, key: key(sh, k), op: w.op})
		}
	}
	for i, k := range o.Kind {
		if k != model.OpCall || o.Flags[i]&model.OpImplicit != 0 || !inBody(model.Operand(i)) {
			continue
		}
		callee := s.shape(uint32(o.A[i]))
		cw := s.unknown[uint32(o.A[i])]
		sp := o.Extra[i]
		for j, a := range b.Operands[sp.Off : sp.Off+sp.N] {
			if !inBody(a) {
				continue
			}
			member(model.ClassShapeArgument, a, cw, func(sh string, k int) string {
				return fmt.Sprintf("%scallee %s arg %d %s", l, callee, j+k, sh)
			})
		}
	}
	bl := &b.Blocks
	for blk, e := range bl.Exit {
		args := b.Operands[bl.Args[blk].Off : bl.Args[blk].Off+bl.Args[blk].N]
		switch e {
		case model.ExitBranch:
			if len(args) > 0 && inBody(args[0]) {
				member(model.ClassShapeCondition, args[0], model.ReasonInvalid, func(sh string, _ int) string { return l + sh })
			}
		case model.ExitReturn:
			for j, a := range args {
				if inBody(a) {
					member(model.ClassShapeReturn, a, model.ReasonInvalid, func(sh string, _ int) string {
						return fmt.Sprintf("%sslot %d %s", l, j, sh)
					})
				}
			}
		case model.ExitInvalid, model.ExitJump, model.ExitPanic, model.ExitSelect, model.ExitNoReturn:
		}
	}
	rg := &b.Regions
	for r, k := range rg.Kind {
		if k != model.RegionSwitch && k != model.RegionTypeSwitch {
			continue
		}
		if subj, ok := switchSubject(b, rg.Head[r]); ok && inBody(model.Operand(subj)) {
			member(model.ClassShapeSwitch, model.Operand(subj), model.ReasonInvalid, func(sh string, _ int) string { return l + sh })
		}
	}
	return out
}

func cmpOr(a, b model.Reason) model.Reason {
	if a != model.ReasonInvalid {
		return a
	}
	return b
}

// written is one written expression an op stands for, or (why set) one whose form is not established.
type written struct {
	op  uint32
	why model.Reason
}
