package link

import (
	"bytes"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// constRow is one constant posting row of the unit being linked.
type constRow struct {
	typ, decl model.KeyHash
	kind      model.ConstPostingKind
	compl     model.Completeness
	reason    model.Reason
}

// consts collects the unit's constant postings from its declarations (model.ConstPostings): per constant whose
// declared type is a named top-level type — the constant declared at top level or inside a function, a member of
// the type's set either way — a member row keyed by that type's key (the key of the type's symbol, without a
// presence condition); per top-level named type of the unit whose underlying type is basic (the only types a
// constant can have) and that has no presence condition of its own, the type's own row: ClosedSet when no code
// outside the repository can name the type (the language's visibility and package rules, DeclOutside), Open
// (OutsideCode) otherwise.
func (l *linker) consts(parts []*partView) {
	for _, pv := range parts {
		for _, fr := range pv.files {
			d := &fr.Decls
			for i, kind := range d.Kind {
				switch {
				case kind == model.DeclVariable && model.VariableKind(d.Sub[i]) == model.VariableConstant:
					t := d.Type[i]
					if t == model.NoType || int(t) >= len(fr.Types.Kind) || fr.Types.Kind[t] != model.TypeNamed {
						continue
					}
					s := fr.Types.Sym[t]
					if s == model.NoSym || int(s) >= len(fr.Syms.Kind) || fr.Syms.Pkg[s] == model.NoStr || fr.Syms.Name[s] == model.NoStr {
						continue
					}
					if fr.Syms.Recv[s] != model.NoStr {
						// a type declared inside a function (its symbol names its owner): another type than any
						// top-level one of its name, and one with no constant set of its own (no ConstType row)
						continue
					}
					typ := model.StableKey{Package: fr.Strings.At(fr.Syms.Pkg[s]), Name: fr.Strings.At(fr.Syms.Name[s])}.Hash()
					l.constRows = append(l.constRows, constRow{typ: typ, decl: d.Key[i], kind: model.ConstMember, compl: model.CompletenessExact})
				case kind == model.DeclTypeDecl && d.Parent[i] == model.NoDecl && d.Cond[i] == model.NoCond:
					if t := d.Type[i]; t == model.NoType || int(t) >= len(fr.Types.Kind) || fr.Types.Kind[t] != model.TypeBasic {
						continue
					}
					r := constRow{typ: d.Key[i], decl: d.Key[i], kind: model.ConstType, compl: model.CompletenessClosedSet}
					if d.Flags[i]&model.DeclOutside != 0 {
						r.compl, r.reason = model.CompletenessOpen, model.ReasonOutsideCode
					}
					l.constRows = append(l.constRows, r)
				}
			}
		}
	}
}

// constPostings is the unit's constant-posting portion: its rows sorted by type, the type's own row first, then
// by declaration key.
func (l *linker) constPostings() *model.ConstPostings {
	rows := l.constRows
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if c := bytes.Compare(a.typ[:], b.typ[:]); c != 0 {
			return c < 0
		}
		if a.kind != b.kind {
			return a.kind < b.kind
		}
		return bytes.Compare(a.decl[:], b.decl[:]) < 0
	})
	p := &model.ConstPostings{}
	in := model.NewInterner(&p.Strings)
	ut := newUnitTable(&p.Units, in)
	self := ut.row(l.lk.unitID(l.self))
	for _, r := range rows {
		p.Type, p.Kind, p.Unit = append(p.Type, r.typ), append(p.Kind, r.kind), append(p.Unit, self)
		p.Const, p.Compl, p.Reason = append(p.Const, r.decl), append(p.Compl, r.compl), append(p.Reason, r.reason)
	}
	return p
}
