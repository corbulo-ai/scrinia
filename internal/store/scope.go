package store

import "github.com/corbulo-ai/scrinia/internal/model"

// ScopeTable is the scope the run read the checkout under: one row per entry, in the scope's canonical order
// (FileTable.ScopeEntry names a row). Digest identifies the scope; it is zero when the run was given none.
type ScopeTable struct {
	Digest     model.Hash
	Repository []model.StrIx // the repository the entry belongs to ("" for a checkout that is one repository)
	Pattern    []model.StrIx
	Component  []model.StrIx // the root of the component whose analysis stated the entry
	Kind       []model.FileScope
	Origin     []model.ScopeOrigin
	Refused    []model.ScopeRefusal // whether the entry decides files, and why not
}

// Census is the census as publication reads it: every file of the checkout, in path order, and the scope the run
// read the checkout under.
type Census struct {
	Files []CensusFile
	Scope Scope
}

// Scope is the scope a run read the checkout under, as publication stores it: its digest (zero: none given) and its
// entries in canonical order.
type Scope struct {
	Digest  model.Hash
	Entries []ScopeEntry
}

// ScopeEntry is one entry of a run's scope.
type ScopeEntry struct {
	Repository, Pattern, Component string
	Kind                           model.FileScope
	Origin                         model.ScopeOrigin
	Refused                        model.ScopeRefusal
}

// scopeTable writes the run's scope into the manifest.
func scopeTable(sc Scope, mi *model.Interner, t *ScopeTable) {
	t.Digest = sc.Digest
	for _, e := range sc.Entries {
		t.Repository, t.Pattern, t.Component = append(t.Repository, mi.Intern(e.Repository)), append(t.Pattern, mi.Intern(e.Pattern)), append(t.Component, mi.Intern(e.Component))
		t.Kind, t.Origin, t.Refused = append(t.Kind, e.Kind), append(t.Origin, e.Origin), append(t.Refused, e.Refused)
	}
}

// Scope is the scope the run that wrote the generation read the checkout under: its digest (zero when the run was
// given none, and for a generation written before scopes were stored) and its entries in canonical order, which
// FileEntry.ScopeEntry indexes.
func (g *Generation) Scope() (Scope, error) {
	t := &g.Manifest.Scope
	n := len(t.Pattern)
	if len(t.Repository) != n || len(t.Component) != n || len(t.Kind) != n || len(t.Origin) != n || len(t.Refused) != n {
		return Scope{}, corrupt("scope table columns differ")
	}
	out := Scope{Digest: t.Digest}
	for i := 0; i < n; i++ {
		out.Entries = append(out.Entries, ScopeEntry{Repository: g.Manifest.Strings.At(t.Repository[i]), Pattern: g.Manifest.Strings.At(t.Pattern[i]),
			Component: g.Manifest.Strings.At(t.Component[i]), Kind: t.Kind[i], Origin: t.Origin[i], Refused: t.Refused[i]})
	}
	return out, nil
}

// CensusFile is one row of the census as publication reads it: every file of the checkout, in path order.
type CensusFile struct {
	Path       string
	Lang       model.LanguageID
	Class      model.CodeClass
	Skip       model.FileSkip
	Size       int64
	Content    model.Hash
	Scope      model.FileScope // what the run's scope says the file is (Invalid: the run was given no scope)
	ScopeEntry uint32          // the scope entry that decided it (a row of Census.Scope; NoIndex: none)
	// Conventions are the roles the file's path states by convention (discover's path classifier).
	Conventions model.FileRoles
	// Dialect is the name of the dialect of its language the file is compiled as (lang.Dialects), "" where the
	// language says none for it.
	Dialect string
}
