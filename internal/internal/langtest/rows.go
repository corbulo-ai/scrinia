package langtest

import (
	"fmt"
	"strings"

	fx "github.com/corbulo-ai/scrinia/internal/fixture"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// RowFacts are a translated body's construct-row answers, anchored at source spans:
//
//	L<line> `<text>` ops: <Kind>[.<Sub>] …   the ops and block exits whose span is exactly <text>, in order
//	L<line> `<text>` may-panic <PanicKind>   an implicit panic an op there can raise
//	L<line> `<text>` flag <OpFlag>           a flag of an op there
//	L<line> `<text>` prov <Basis> <Compl> [<Why>]  an op there whose evidence is not (Typed, Exact); an Open
//	                                         op's reason when the language states one (Provenance.Why)
//	L<line> `<text>` type <T>                the result type of an op there (translate.Names notation)
//	L<line> `<text>` lit <Kind> <bits> <text>  a literal op's row: its fixed-width bits in hex, its exact text
//	                                         quoted ("-" when the bits are exact)
//	L<line> `<text>` names <symbol>          the declaration an op there names: package.receiver.name[#ordinal]
//	                                         (an opaque op: the identity its record names)
//	L<line> `<text>` opaque <Kind> <Reason> row <n>         a not-modelled record
//	L<line> `<text>` unresolved <Kind> <name> <Reason>      a reference that resolved to nothing
//	L<line> `<text>` region <Kind> [label <l>] [handler|finally]  a structured control region (a protected region
//	                                         names where what its blocks raise goes)
//	L<line> `<text>` arg <index> <Form>      a call argument bound otherwise than by position (CallArgs)
//	L<line> `<text>` argument <i> L<l> `<t>`  a call's i-th argument (Extra operand i, from 0) is the op there
//	L<line> `<text>` type-flag NoNil|Error   the type of a value there is never nil, or is the predeclared error
//	L<line> `<text>` derived-from L<l> `<t>`  an op there whose value its schema makes from its operands
//	                                         (SourceOperands) names the op of a flow operand (RoleFlow)
//	local <name> <role> [<flags>]            a local slot ("~" for a temporary)
//
// A block exit reads as jump.<edge> (next, back, break, continue, goto, fallthrough), branch, return, panic,
// select or noreturn; the exit of the recovered-return block as return.recovered.
func RowFacts(src *fx.Source, origin uint32, b *model.Body) (*fx.Facts, *fx.Anchors, error) {
	var spans []fx.Span
	add := func(s model.Site) { spans = append(spans, fx.Span{Start: origin + s.Start, End: origin + s.End}) }
	for _, s := range b.Ops.Site {
		add(s)
	}
	for _, s := range b.Blocks.Site {
		add(s)
	}
	for _, s := range b.Opaques.Site {
		add(s)
	}
	for _, s := range b.Unresolveds.Site {
		add(s)
	}
	for _, s := range b.Regions.Site {
		add(s)
	}
	a, err := fx.NewAnchors(src, spans)
	if err != nil {
		return nil, nil, err
	}
	f := fx.NewFacts()
	n := translate.BodyNames(b)
	nops, nblk := len(b.Ops.Kind), len(b.Blocks.Exit)
	kinds := map[string][]string{}
	var order []string
	note := func(anchor, kind string) {
		if _, ok := kinds[anchor]; !ok {
			order = append(order, anchor)
		}
		kinds[anchor] = append(kinds[anchor], kind)
	}
	for i, k := range b.Ops.Kind {
		name := a.Name(i)
		head := k.String()
		if s, ok := model.OpSchemaOf(k); ok && s.Sub != model.SubNone {
			head += "." + model.SubName(s.Sub, b.Ops.Sub[i])
		}
		note(name, head)
		if fl := b.Ops.Flags[i]; fl != 0 {
			for _, s := range strings.Split(fl.String(), "|") {
				f.Add(name, "flag", s, name)
			}
		}
		if pm := b.Ops.Panics[i]; pm != 0 {
			for _, s := range strings.Split(pm.String(), "|") {
				f.Add(name, "may-panic", s, name)
			}
		}
		if p := b.Ops.Prov[i]; p.Basis != model.BasisTyped || p.Compl != model.CompletenessExact {
			obj := fmt.Sprintf("%v %v", p.Basis, p.Compl)
			if p.Why != model.ReasonInvalid {
				obj += " " + p.Why.String()
			}
			f.Add(name, "prov", obj, name)
		}
		if t := b.Ops.Type[i]; t != model.NoType {
			f.Add(name, "type", n.Type(t), name)
		}
		if s, ok := opSym(b, i); ok {
			f.Add(name, "names", symName(b, s), name)
		}
		if k == model.OpLiteral {
			f.Add(name, "lit", litFact(b, model.LitIx(b.Ops.A[i])), name)
		}
		for _, src := range flowOperands(b, i) {
			f.Add(name, "derived-from", a.Name(int(src)), name)
		}
		if k == model.OpCall {
			sp := b.Ops.Extra[i]
			for j := range sp.N {
				f.Add(name, "argument", fmt.Sprintf("%d %s", j, a.Name(int(b.Operands[sp.Off+j]))), name)
			}
		}
		if t := b.Ops.Type[i]; t != model.NoType {
			for _, fl := range []model.TypeFlags{model.TypeNoNil, model.TypeError} {
				if b.Types.Flags[t]&fl != 0 {
					f.Add(name, "type-flag", fl.String(), name)
				}
			}
		}
	}
	for k := range b.Blocks.Exit {
		exit := exitName(b, model.BlockIx(k))
		if b.Blocks.Flags[k]&model.BlockRecovered != 0 {
			exit += ".recovered"
		}
		note(a.Name(nops+k), exit)
	}
	for _, anchor := range order {
		f.Add(anchor, "ops:", strings.Join(kinds[anchor], " "), anchor)
	}
	base := nops + nblk
	for i := range b.Opaques.Kind {
		o := &b.Opaques
		obj := fmt.Sprintf("%v %v row %d", o.Kind[i], o.Reason[i], o.Construct[i].Row)
		f.Add(a.Name(base+i), "opaque", obj, a.Name(base+i))
	}
	base += len(b.Opaques.Kind)
	for i := range b.Unresolveds.Kind {
		u := &b.Unresolveds
		obj := fmt.Sprintf("%v %s %v", u.Kind[i], str(b, u.Name[i]), u.Reason[i])
		f.Add(a.Name(base+i), "unresolved", obj, a.Name(base+i))
	}
	base += len(b.Unresolveds.Kind)
	for i := range b.Regions.Kind {
		r := &b.Regions
		obj := r.Kind[i].String()
		if l := str(b, r.Label[i]); l != "" {
			obj += " label " + l
		}
		if r.Kind[i] == model.RegionTry {
			if r.Handler[i] != model.NoBlock {
				obj += " handler"
			}
			if r.Finally[i] != model.NoBlock {
				obj += " finally"
			}
			if r.Flags[i]&model.RegionImplicit != 0 {
				obj += " implicit" // the language's region: no protected statement writes it
			}
		}
		if r.Flags[i]&model.RegionMemorySafe != 0 {
			obj += " memory-safe" // inline assembly its author marks memory-safe
		}
		f.Add(a.Name(base+i), "region", obj, a.Name(base+i))
	}
	for k, op := range b.CallArgs.Op {
		name := a.Name(int(op))
		f.Add(name, "arg", fmt.Sprintf("%d %v", b.CallArgs.Index[k], b.CallArgs.Form[k]), name)
	}
	for i, role := range b.Locals.Role {
		name := str(b, b.Locals.Name[i])
		if name == "" {
			name = "~"
		}
		obj := fmt.Sprintf("%s %s %s", name, n.Type(b.Locals.Type[i]), strings.ToLower(role.String()))
		if fl := b.Locals.Flags[i]; fl != 0 {
			obj += " " + strings.ReplaceAll(fl.String(), "|", " ")
		}
		f.Add("", "local", obj, "locals")
	}
	return f, a, nil
}

// opSym is the symbol op i names: its A slot when the kind's schema types it as a symbol (FuncRef, FieldRead,
// GlobalRead, Closure and the other naming ops), else its B slot when that is one.
func opSym(b *model.Body, i int) (model.SymIx, bool) {
	s, ok := model.OpSchemaOf(b.Ops.Kind[i])
	if !ok {
		return model.NoSym, false
	}
	isSym := func(k model.OperandKind) bool { return k == model.OperandSym || k == model.OperandOptSym }
	for _, c := range []struct {
		slot model.OperandSlot
		v    model.Operand
	}{{s.A, b.Ops.A[i]}, {s.B, b.Ops.B[i]}, {s.C, b.Ops.C[i]}} {
		if isSym(c.slot.Kind) && model.SymIx(c.v) != model.NoSym && int(c.v) < len(b.Syms.Kind) {
			return model.SymIx(c.v), true
		}
		if c.slot.Kind == model.OperandOpaque && int(c.v) < len(b.Opaques.Sym) && b.Opaques.Sym[c.v] != model.NoSym {
			return b.Opaques.Sym[c.v], true // the identity an opaque record names (a library call by its name)
		}
	}
	return model.NoSym, false
}

// symName is symbol x of b as package.receiver.name, with #<ordinal> when it has one (a closure, a second init).
func symName(b *model.Body, x model.SymIx) string {
	var parts []string
	for _, p := range []model.StrIx{b.Syms.Pkg[x], b.Syms.Recv[x], b.Syms.Name[x]} {
		if v := str(b, p); v != "" {
			parts = append(parts, v)
		}
	}
	out := strings.Join(parts, ".")
	if o := b.Syms.Ord[x]; o > 0 {
		out += "#" + fmt.Sprint(o)
	}
	return out
}

// litFact is literal l as "<Kind> <bits> <text>": the fixed-width bits in hexadecimal and the exact text ("-" for
// none), so a fixture states both halves of the row.
func litFact(b *model.Body, l model.LitIx) string {
	ls := &b.Lits
	if int(l) >= len(ls.Kind) {
		return "?"
	}
	text := "-"
	if ls.Text[l] != model.NoStr {
		text = fmt.Sprintf("%q", b.Strings.At(ls.Text[l]))
	}
	return fmt.Sprintf("%v %#x %s", ls.Kind[l], ls.Bits[l], text)
}

func exitName(b *model.Body, k model.BlockIx) string {
	if e := b.Blocks.Exit[k]; e != model.ExitJump {
		return strings.ToLower(e.String())
	}
	sp := b.Blocks.Succs[k]
	return "jump." + strings.ToLower(strings.TrimPrefix(b.Succs.Kind[sp.Off].String(), "C"))
}

func str(b *model.Body, i model.StrIx) string {
	if i == model.NoStr {
		return ""
	}
	return b.Strings.At(i)
}

// flowOperands are the ops of op i's flow operands (RoleFlow value slots A, B, C) when its schema makes its value
// from its operands (SourceOperands).
func flowOperands(b *model.Body, i int) []model.ValIx {
	s, ok := model.OpSchemaOf(b.Ops.Kind[i])
	if !ok || s.Source != model.SourceOperands {
		return nil
	}
	var out []model.ValIx
	for j, sl := range []model.OperandSlot{s.A, s.B, s.C} {
		v := []model.Operand{b.Ops.A[i], b.Ops.B[i], b.Ops.C[i]}[j]
		if sl.Role == model.RoleFlow && (sl.Kind == model.OperandVal || sl.Kind == model.OperandOptVal) && model.ValIx(v) != model.NoOp {
			out = append(out, model.ValIx(v))
		}
	}
	return out
}
