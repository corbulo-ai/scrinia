package model

import "fmt"

// UnitBuilder assembles one UnitFragment. It is a builder helper, never stored.
type UnitBuilder struct {
	u       UnitFragment
	strings *Interner
}

// NewUnitBuilder returns a builder for one build unit's own facts.
func NewUnitBuilder(lang LanguageID) *UnitBuilder {
	b := &UnitBuilder{}
	b.u.Header.Lang = lang
	b.strings = NewInterner(&b.u.Strings)
	return b
}

// String interns s in the fragment's string pool.
func (b *UnitBuilder) String(s string) StrIx { return b.strings.Intern(s) }

// SetPath sets the unit's import path and package name.
func (b *UnitBuilder) SetPath(path, name string) {
	b.u.Header.Path, b.u.Header.Name = b.String(path), b.String(name)
}

// AddSym appends a symbolic reference.
func (b *UnitBuilder) AddSym(kind SymKind, pkg, name, recv StrIx, ord uint32, match, seal, overload StrIx, flags SymFlags) SymIx {
	return appendSym(&b.u.Syms, kind, pkg, name, recv, ord, match, seal, overload, flags)
}

// AddInit appends an initialisation step.
func (b *UnitBuilder) AddInit(kind InitStep, sym SymIx) {
	b.u.Init.Sym = append(b.u.Init.Sym, sym)
	b.u.Init.Kind = append(b.u.Init.Kind, kind)
}

// AddLayout appends a type's layout row: the keys and spellings of the types it holds in place, and why they are
// not all of them (ReasonInvalid when they are). Rows are added in the order stored.
func (b *UnitBuilder) AddLayout(key KeyHash, name string, why Reason, members []KeyHash, names []string) {
	l := &b.u.Layouts
	l.Type, l.Name, l.Reason = append(l.Type, key), append(l.Name, b.String(name)), append(l.Reason, why)
	l.Inside = append(l.Inside, Span{Off: uint32(len(l.Member)), N: uint32(len(members))})
	for i, m := range members {
		l.Member, l.MemberName = append(l.Member, m), append(l.MemberName, b.String(names[i]))
	}
}

// Finish validates and returns the fragment.
func (b *UnitBuilder) Finish() (*UnitFragment, error) {
	for i, s := range b.u.Init.Sym {
		if int(s) >= len(b.u.Syms.Kind) {
			return nil, fmt.Errorf("init step %d names symbol %d of %d", i, s, len(b.u.Syms.Kind))
		}
		if k := b.u.Init.Kind[i]; k != InitVariable && k != InitFunction {
			return nil, fmt.Errorf("init step %d has kind %v", i, k)
		}
	}
	return &b.u, nil
}
