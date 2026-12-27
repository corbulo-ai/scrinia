package translate

import (
	"fmt"
	"io"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// PrintBody writes a callable body in the canonical notation fixtures and -explain share: locals, blocks with
// their ops and exits, regions, not-modeled and unresolved records. Sites are not printed; provenance is printed
// only when it is not (Typed, Exact).
func PrintBody(w io.Writer, b *model.Body) error {
	n := BodyNames(b)
	var out strings.Builder
	p := func(format string, args ...any) { out.WriteString(fmt.Sprintf(format, args...) + "\n") }
	var locals []string
	for i := range b.Locals.Role {
		name := n.s(b.Locals.Name[i])
		if name == "" {
			name = "~"
		}
		s := fmt.Sprintf("L%d %s %s %s", i, name, n.Type(b.Locals.Type[i]), strings.ToLower(b.Locals.Role[i].String()))
		if f := b.Locals.Flags[i]; f != 0 {
			s += " [" + strings.ReplaceAll(f.String(), "|", " ") + "]"
		}
		locals = append(locals, s)
	}
	if len(locals) == 0 {
		locals = []string{"none"}
	}
	p("locals: %s", strings.Join(locals, " · "))
	for bi := range b.Blocks.Exit {
		sp := b.Blocks.Ops[bi]
		for j := sp.Off; j < sp.Off+sp.N; j++ {
			prefix := "    "
			if j == sp.Off {
				prefix = fmt.Sprintf("b%d: ", bi)
			}
			p("%s%s", prefix, opLine(n, b, model.OpIx(j)))
		}
		prefix := "    "
		if sp.N == 0 {
			prefix = fmt.Sprintf("b%d: ", bi)
		}
		p("%s%s", prefix, exitLine(n, b, model.BlockIx(bi)))
	}
	for bi, f := range b.Blocks.Flags {
		if f&model.BlockRecovered != 0 {
			p("recovered b%d", bi)
		}
	}
	for i := range b.Regions.Kind {
		after := "-"
		if a := b.Regions.After[i]; a != model.NoBlock {
			after = fmt.Sprintf("b%d", a)
		}
		s := fmt.Sprintf("region %v head b%d after %s", b.Regions.Kind[i], b.Regions.Head[i], after)
		if l := n.s(b.Regions.Label[i]); l != "" {
			s += " label " + l
		}
		p("%s", s)
	}
	for i := range b.Opaques.Kind {
		s := fmt.Sprintf("opaque o%d %v %v row %d", i, b.Opaques.Kind[i], b.Opaques.Reason[i], b.Opaques.Construct[i].Row)
		if sy := b.Opaques.Sym[i]; sy != model.NoSym {
			s += " names " + n.sym(sy)
		}
		p("%s", s)
	}
	for i := range b.Unresolveds.Kind {
		at := "-"
		if op := b.Unresolveds.Op[i]; op != model.NoOp {
			at = n.at(b, op)
		}
		p("unresolved %v %s %v at %s", b.Unresolveds.Kind[i], n.s(b.Unresolveds.Name[i]), b.Unresolveds.Reason[i], at)
	}
	_, err := io.WriteString(w, out.String())
	return err
}

// valueNumbers numbers the ops that yield a value in emission order: v<n> names the n-th value, so statements
// (stores, sends) take no number.
func valueNumbers(b *model.Body) []uint32 {
	out := make([]uint32, len(b.Ops.Kind))
	n := uint32(0)
	for i, k := range b.Ops.Kind {
		if s, ok := model.OpSchemaOf(k); ok && s.Result {
			out[i] = n
			n++
		}
	}
	return out
}

func (n Names) val(v model.ValIx) string {
	if int(v) < len(n.vnum) {
		return fmt.Sprintf("v%d", n.vnum[v])
	}
	return fmt.Sprintf("v?%d", v)
}

func opLine(n Names, b *model.Body, i model.OpIx) string {
	o := &b.Ops
	k := o.Kind[i]
	s, _ := model.OpSchemaOf(k)
	head := k.String()
	if s.Sub != model.SubNone {
		head += "." + model.SubName(s.Sub, o.Sub[i])
	}
	var parts []string
	for j, sl := range []model.OperandSlot{s.A, s.B, s.C} {
		v := []model.Operand{o.A[i], o.B[i], o.C[i]}[j]
		if r := operand(n, sl.Kind, v); r != "" {
			parts = append(parts, r)
		}
	}
	if s.Extra.Kind != model.OperandNone {
		sp := o.Extra[i]
		xs := b.Operands[sp.Off : sp.Off+sp.N]
		var items []string
		if s.Extra.Kind == model.OperandIncoming {
			for j := 0; j+1 < len(xs); j += 2 {
				items = append(items, fmt.Sprintf("b%d %s", xs[j], n.val(model.ValIx(xs[j+1]))))
			}
			parts = append(parts, "["+strings.Join(items, ", ")+"]")
		} else if len(xs) > 0 || k == model.OpCall || k == model.OpOpaqueCall {
			for _, x := range xs {
				items = append(items, operand(n, s.Extra.Kind, x))
			}
			lp, rp := "(", ")"
			if s.Extra.Kind == model.OperandLocal {
				lp, rp = "[", "]"
			}
			parts = append(parts, lp+strings.Join(items, ", ")+rp)
		}
	}
	line := strings.TrimSpace(head + " " + strings.Join(parts, " "))
	if s.Result {
		line = fmt.Sprintf("%s = %s : %s", n.val(i), line, n.Type(o.Type[i]))
	}
	var marks []string
	if f := o.Flags[i]; f != 0 {
		marks = append(marks, strings.Split(f.String(), "|")...)
	}
	if pm := o.Panics[i]; pm != 0 {
		marks = append(marks, strings.Split(pm.String(), "|")...)
	}
	if b.Discarded(i) {
		marks = append(marks, "Discarded") // its Discards row: the program assigns the value to the blank identifier
	}
	if len(marks) > 0 {
		line += " [" + strings.Join(marks, " ") + "]"
	}
	return line + prov(o.Prov[i])
}

func prov(p model.Provenance) string {
	if p.Basis == model.BasisTyped && p.Compl == model.CompletenessExact {
		return ""
	}
	if p.Why != model.ReasonInvalid {
		return fmt.Sprintf(" (%v, %v, %v)", p.Basis, p.Compl, p.Why)
	}
	return fmt.Sprintf(" (%v, %v)", p.Basis, p.Compl)
}

func operand(n Names, k model.OperandKind, v model.Operand) string {
	switch k {
	case model.OperandVal:
		return n.val(model.ValIx(v))
	case model.OperandOptVal:
		if model.ValIx(v) == model.NoOp {
			return ""
		}
		return n.val(model.ValIx(v))
	case model.OperandLocal:
		return fmt.Sprintf("L%d", v)
	case model.OperandSym:
		return n.sym(model.SymIx(v))
	case model.OperandOptSym:
		if model.SymIx(v) == model.NoSym {
			return ""
		}
		return n.sym(model.SymIx(v))
	case model.OperandType:
		return n.Type(model.TypeIx(v))
	case model.OperandLit:
		return n.Lit(model.LitIx(v))
	case model.OperandIndex:
		return fmt.Sprintf("#%d", v)
	case model.OperandOpaque:
		return fmt.Sprintf("o%d", v)
	case model.OperandNone, model.OperandIncoming, model.OperandInvalid:
	}
	return ""
}

func exitLine(n Names, b *model.Body, i model.BlockIx) string {
	bl := &b.Blocks
	args := b.Operands[bl.Args[i].Off : bl.Args[i].Off+bl.Args[i].N]
	sp := bl.Succs[i]
	to := b.Succs.To[sp.Off : sp.Off+sp.N]
	kinds := b.Succs.Kind[sp.Off : sp.Off+sp.N]
	var vs []string
	for _, a := range args {
		vs = append(vs, n.val(model.ValIx(a)))
	}
	switch bl.Exit[i] {
	case model.ExitJump:
		return fmt.Sprintf("jump %s b%d", strings.ToLower(strings.TrimPrefix(kinds[0].String(), "C")), to[0])
	case model.ExitBranch:
		return fmt.Sprintf("branch %s b%d b%d", vs[0], to[0], to[1])
	case model.ExitReturn:
		return strings.TrimSpace("return " + strings.Join(vs, " "))
	case model.ExitPanic:
		return "panic " + vs[0]
	case model.ExitSelect:
		var arms []string
		dflt := ""
		for j, t := range to {
			if kinds[j] == model.EdgeCDefault {
				dflt = fmt.Sprintf(" default b%d", t)
				continue
			}
			arms = append(arms, fmt.Sprintf("b%d", t))
		}
		return "select [" + strings.Join(arms, " ") + "]" + dflt
	case model.ExitNoReturn:
		return "noreturn"
	case model.ExitInvalid:
	}
	return "?exit"
}

// at names the op an unresolved record points at: its value, or for a statement its kind and record.
func (n Names) at(b *model.Body, op model.OpIx) string {
	k := b.Ops.Kind[op]
	if s, ok := model.OpSchemaOf(k); ok && s.Result {
		return n.val(op)
	}
	if k == model.OpOpaqueStmt {
		return fmt.Sprintf("%v o%d", k, b.Ops.A[op])
	}
	return k.String()
}
