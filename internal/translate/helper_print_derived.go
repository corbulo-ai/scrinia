package translate

import (
	"fmt"
	"io"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// PrintDerived writes a body's derived facts in the notation -explain and the derive fixtures share: trees,
// control dependence, guards, predicates, merges, def→use (open ones with their reason), returns, loops, exits, and
// the use index (value→user#slot; a block exit user is b<block> <exit kind>#<argument>).
func PrintDerived(w io.Writer, b *model.Body, d *model.Derived) error {
	n := BodyNames(b)
	var out strings.Builder
	p := func(format string, args ...any) { out.WriteString(fmt.Sprintf(format, args...) + "\n") }
	list := func(label, sep string, items []string) {
		if len(items) == 0 {
			items = []string{"none"}
		}
		p("%-8s %s", label, strings.Join(items, sep))
	}
	h := d.Head
	if h.Status != model.DeriveComplete {
		p("-- derived %v: %v (limit %d)", h.Status, h.Reason, h.Limit)
		_, err := io.WriteString(w, out.String())
		return err
	}
	open := ""
	if h.BodyOpen == 1 {
		open = " · body truncated"
	}
	p("-- derived · cyclomatic %d · nesting %d · lines %d%s", h.Cyclomatic, h.Nesting, h.Lines, open)
	nops := uint32(len(b.Ops.Kind))
	val := func(v uint32) string {
		switch {
		case v == model.NoIndex:
			return "-"
		case v >= nops:
			return fmt.Sprintf("m%d", v-nops)
		}
		return n.val(model.OpIx(v))
	}
	tree := func(label string, t *model.BlockTree, exit bool) {
		var parts []string
		for v, par := range t.Parent {
			switch {
			case par != model.NoBlock:
				parts = append(parts, fmt.Sprintf("b%d←b%d", v, par))
			case exit && t.Pre[v] != model.NoIndex:
				parts = append(parts, fmt.Sprintf("b%d←exit", v))
			}
		}
		list(label, " ", parts)
	}
	tree("dom", &d.Dom, false)
	tree("postdom", &d.PostDom, true)
	succName := func(blk model.BlockIx, k uint32) string {
		if b.Blocks.Exit[blk] == model.ExitBranch {
			return map[uint32]string{0: "true", 1: "false"}[k]
		}
		return fmt.Sprintf("arm %d", k)
	}
	var cd, exits, cleanup []string
	for i, k := range d.Edges.Kind {
		e := &d.Edges
		if k == model.EdgeCControlDep {
			cd = append(cd, fmt.Sprintf("b%d→b%d %s", e.From[i], e.To[i], succName(model.BlockIx(e.From[i]), e.Aux[i])))
			continue
		}
		if k == model.EdgeCExit {
			exits = append(exits, fmt.Sprintf("b%d noreturn %v %s", e.From[i], model.NoReturnKind(e.Aux[i]), val(e.To[i])))
			continue
		}
		if k == model.EdgeCPanic && e.To[i] != model.NoIndex {
			exits = append(exits, fmt.Sprintf("b%d panic→b%d r%d", e.From[i], e.To[i], e.Aux[i])) // caught in the body
			continue
		}
		if k == model.EdgeCReturn || k == model.EdgeCPanic {
			exits = append(exits, fmt.Sprintf("b%d %s", e.From[i], strings.ToLower(strings.TrimPrefix(k.String(), "C"))))
			continue
		}
		if k == model.EdgeCCleanup || k == model.EdgeCRecover {
			kind := "cleanup"
			if k == model.EdgeCRecover {
				kind = "recover"
			}
			from := fmt.Sprintf("b%d", e.From[i])
			if e.From[i] == model.NoIndex {
				from = "implicit"
			}
			if k == model.EdgeCRecover {
				// Aux is the recovered-return block, where control resumes
				why := ""
				if r := e.Reason[i]; r != model.ReasonInvalid {
					why = " " + r.String()
				}
				cleanup = append(cleanup, fmt.Sprintf("%s %s→%s resumes b%d%s%s", kind, from, val(e.To[i]), e.Aux[i], prov(e.Prov[i]), why))
				continue
			}
			cleanup = append(cleanup, fmt.Sprintf("%s %s→%s #%d%s", kind, from, val(e.To[i]), e.Aux[i], prov(e.Prov[i])))
		}
	}
	list("cdep", " · ", cd)
	var gs []string
	for v, r := range d.Guards.First {
		if r == model.NoIndex {
			continue
		}
		var chain []string
		for ; r != model.NoIndex; r = d.Guards.Up[r] {
			chain = append(chain, fmt.Sprintf("b%d %s", d.Guards.Branch[r], succName(d.Guards.Branch[r], d.Guards.Succ[r])))
		}
		gs = append(gs, fmt.Sprintf("b%d: %s", v, strings.Join(chain, ", ")))
	}
	list("guards", " · ", gs)
	var pred func(r uint32) string
	pred = func(r uint32) string {
		t := &d.Preds
		subj := func() string { return fmt.Sprintf("%s (%v)", val(t.Subject[r]), t.Origin[r]) }
		kids := func() []string {
			sp := t.Children[r]
			var out []string
			for _, c := range t.Child[sp.Off : sp.Off+sp.N] {
				out = append(out, pred(c))
			}
			return out
		}
		switch t.Kind[r] {
		case model.PredNot, model.PredAnd, model.PredOr:
			return fmt.Sprintf("%v(%s)", t.Kind[r], strings.Join(kids(), ", "))
		case model.PredCompare:
			other := val(t.Other[r])
			if t.Lit[r] != model.NoLit {
				other = n.Lit(t.Lit[r])
			}
			return fmt.Sprintf("Compare %v %s %s", t.Op[r], subj(), other)
		case model.PredTypeTest:
			return fmt.Sprintf("TypeTest %s %s", subj(), n.Type(t.Type[r]))
		case model.PredUntyped:
			return fmt.Sprintf("Untyped %s %v", subj(), t.Reason[r])
		case model.PredInvalid, model.PredTruth, model.PredIsNil, model.PredCommaOk, model.PredIterMore, model.PredIsUndefined,
			model.PredIsNullish, model.PredTruthy:
		}
		if c := t.Covers[r]; c != model.CoverInvalid {
			return fmt.Sprintf("%v %s covers %v", t.Kind[r], subj(), c)
		}
		return fmt.Sprintf("%v %s", t.Kind[r], subj())
	}
	for v, r := range d.Preds.Root {
		if r != model.NoIndex {
			p("%-8s b%d: %s", "pred", v, pred(r))
		}
	}
	for m := range d.Merges.Block {
		sp := d.Merges.In[m]
		var ins []string
		for k := sp.Off; k < sp.Off+sp.N; k++ {
			ins = append(ins, fmt.Sprintf("b%d %s", d.In.From[k], val(d.In.Value[k])))
		}
		flags := ""
		if f := d.Merges.Flags[m]; f != 0 {
			flags = " [" + strings.ReplaceAll(f.String(), "|", " ") + "]"
		}
		p("%-8s m%d b%d L%d [%s]%s", "merge", m, d.Merges.Block[m], d.Merges.Local[m], strings.Join(ins, ", "), flags)
	}
	var du []string
	for i := range d.DefUse.To {
		s := fmt.Sprintf("%s→%s", val(d.DefUse.From[i]), n.val(d.DefUse.To[i]))
		if r := d.DefUse.Reason[i]; r != model.DefUseExact {
			s += " " + r.String()
		}
		du = append(du, s)
	}
	list("defuse", " · ", du)
	for i := range d.Returns.Exit {
		r := &d.Returns
		p("%-8s b%d #%d %v %s%s", "return", r.Exit[i], r.Slot[i], r.Origin[i], val(r.Value[i]), prov(r.Prov[i]))
	}
	for i := range d.Loops.Head {
		l := &d.Loops
		s := fmt.Sprintf("b%d", l.Head[i])
		if l.Merge[i] != model.NoIndex {
			s += fmt.Sprintf(" induction %s init %s step %s %v %s", val(l.Merge[i]), val(l.Init[i]), n.val(l.Step[i]),
				l.Dir[i], n.Lit(l.Delta[i]))
			if l.Test[i] != model.NoBlock {
				s += fmt.Sprintf(" test b%d", l.Test[i])
			}
		}
		p("%-8s %s", "loop", s)
	}
	list("exits", " · ", exits)
	for r, k := range d.Cuts.Kind {
		if k == model.LeaveHook { // a call that may never return: recorded, nothing cut
			p("%-8s b%d %s %v%s", "maycut", d.Cuts.Block[r], val(uint32(d.Cuts.Op[r])), k, prov(d.Cuts.Prov[r]))
		}
	}
	for i, l := range d.Captures.Local {
		p("%-8s L%d = v%d of body #%d (parent value space)", "capture", l, d.Captures.Parent[i], d.Captures.Ord[i])
	}
	for _, c := range cleanup {
		p("%-8s %s", "defer", c)
	}
	var us []string
	for i, v := range d.Uses.Value {
		if blk := d.Uses.Block[i]; blk != model.NoBlock {
			us = append(us, fmt.Sprintf("%s→b%d %v#%d", n.val(v), blk, b.Blocks.Exit[blk], d.Uses.Slot[i]))
			continue
		}
		us = append(us, fmt.Sprintf("%s→%s#%d", n.val(v), n.at(b, d.Uses.Op[i]), d.Uses.Slot[i]))
	}
	list("uses", " · ", us)
	_, err := io.WriteString(w, out.String())
	return err
}
