package across

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// writtenMember is the library member member write op i writes (its field symbol's package, owner type and name);
// ok false for any other op, a field with no owner or one with no name (a member keyed by a symbol or computed key:
// no catalogue rule names it).
func writtenMember(b *model.Body, i int) (catalog.Member, bool) {
	o := &b.Ops
	if o.Kind[i] != model.OpFieldWrite {
		return catalog.Member{}, false
	}
	s := model.SymIx(o.B[i])
	if s == model.NoSym || int(s) >= len(b.Syms.Kind) || b.Syms.Pkg[s] == model.NoStr || b.Syms.Recv[s] == model.NoStr ||
		b.Syms.Name[s] == model.NoStr {
		return catalog.Member{}, false
	}
	return catalog.Member{Pkg: b.Strings.At(b.Syms.Pkg[s]), Type: b.Strings.At(b.Syms.Recv[s]), Name: b.Strings.At(b.Syms.Name[s])}, true
}

// tableSyms marks the body's symbols whose member a catalogue table rule may type: those of a package some table
// rule names (Library.tablePkgs). A member write of an unmarked symbol matches no table rule, so wiringItems looks
// up only the marked: the decision is per symbol, from the rules' keys, never a lookup per write.
func (a *fn) tableSyms(lib *Library) []bool {
	sy := &a.b.Syms
	if len(lib.tablePkgs) == 0 {
		return nil
	}
	byPkg := map[model.StrIx]bool{} // per package string of the body: whether a table rule names it
	out := make([]bool, len(sy.Kind))
	for s, p := range sy.Pkg {
		a.w.Add(1)
		if p == model.NoStr {
			continue
		}
		named, ok := byPkg[p]
		if !ok {
			named = lib.tablePkgs[a.b.Strings.At(p)]
			byPkg[p] = named
		}
		out[s] = named
	}
	return out
}

// tableItems adds the table row member write op i makes when a catalogue table rule types its member:
// a callable listed under a key (Handler the written value, Path the constant the rule's key member of the same
// object holds in this body: one write of a string constant, else no path and the row Open, DynamicName), or the
// table's name (no Handler, Path the constant written, else Open). Router is the row object (the write's base).
// Completeness: Exact when the object is one and the value one function, closure or bound method; Open with a set's
// reason or a key that is no constant; ClosedSet otherwise (a value a caller or a callee gives, continued by hops).
func (a *fn) tableItems(i int, lib *Library, out []wiringItem) []wiringItem {
	m, ok := writtenMember(a.b, i)
	if !ok {
		return out
	}
	rule, _ := lib.Table(m)
	if rule == nil {
		return out
	}
	o := &a.b.Ops
	if a.tableOps == nil {
		a.tableOps = map[int]bool{}
	}
	a.tableOps[i] = true
	it := wiringItem{op: i, kind: model.ItemTableRow, method: model.MethodNone, sub: model.WiringSubNone,
		rule: WiringRule{Ref: rule.RuleRef()}}
	open := model.ReasonInvalid
	raw, isConst := "", false
	if rule.Name {
		raw, isConst = a.constString(o.C[i])
	} else {
		raw, isConst = a.keyWritten(i, rule.Key)
		it.handler = 2
	}
	switch {
	case !isConst:
		open = model.ReasonDynamicName
	case rule.KeyWord:
		it.hasPath, it.raw, it.path = true, raw, strings.Fields(raw + " ")[0]
	default:
		it.hasPath, it.raw, it.path = true, raw, raw
	}
	it.compl, it.reason, it.callable = a.itemCompleteness(i, 0, i, it.handler, open)
	if base := a.of(o.A[i]); it.compl == model.CompletenessExact {
		if r, isOpen := a.org.ss.isOpen(base); isOpen {
			it.compl, it.reason = model.CompletenessOpen, r
		} else if len(a.org.ss.at(base)) != 1 {
			it.compl = model.CompletenessClosedSet
		}
	}
	return append(out, it)
}

// keyWritten is the string constant member write op i's object gets in its member named key: the one write of that
// member on the same base operand in the body; ok false when there is none, several, or the value is no constant.
func (a *fn) keyWritten(i int, key string) (string, bool) {
	o := &a.b.Ops
	sy := &a.b.Syms
	field := model.SymIx(o.B[i])
	var val string
	found := 0
	for j, k := range o.Kind {
		a.w.Add(1)
		if k != model.OpFieldWrite || o.A[j] != o.A[i] {
			continue
		}
		s := model.SymIx(o.B[j])
		if s == model.NoSym || int(s) >= len(sy.Kind) || sy.Pkg[s] != sy.Pkg[field] || sy.Recv[s] != sy.Recv[field] || a.str(sy.Name[s]) != key {
			continue
		}
		found++
		v, ok := a.constString(o.C[j])
		if !ok {
			return "", false
		}
		val = v
	}
	return val, found == 1
}

// constString is the string operand x holds when it is a string literal at the call; ok false for anything else (a
// variable, a concatenation: the path is not a constant here).
func (a *fn) constString(x model.Operand) (string, bool) {
	o := &a.b.Ops
	if !a.valid(x) || o.Kind[x] != model.OpLiteral {
		return "", false
	}
	l := model.LitIx(o.A[x])
	if int(l) >= len(a.b.Lits.Kind) || a.b.Lits.Kind[l] != model.LitString || a.b.Lits.Text[l] == model.NoStr {
		return "", false
	}
	return a.b.Strings.At(a.b.Lits.Text[l]), true
}
