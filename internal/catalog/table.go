package catalog

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TableRule types a member of a library table type: a write of the Row member in a literal lists a
// callable under the key the Key member of the same object holds (gRPC's MethodDesc{MethodName, Handler}), or, with
// Name, the Row member holds the table's own name (ServiceDesc.ServiceName). A row is no entry by itself: the
// registration that hands the table to the framework (Wiring.Table) is, of that wiring's kind.
type TableRule struct {
	Row Member // the member written: the callable listed, or the table's name (Name)
	// Key is the member of the same object holding the row's key; its value is a constant written in the same
	// literal, else the row's key is absent and the row Open (DynamicName). "" for a name row.
	Key string `json:",omitempty"`
	// KeyWord: the key is the constant up to its first space (cobra's Use: "serve [flags]" is the command "serve").
	KeyWord bool `json:",omitempty"`
	Name    bool `json:",omitempty"`
	Basis   model.Basis
	Source  string
	rule    uint32
	pkg     *Package
}

// TableOf is a table rule whose Source is the rule's definition.
func TableOf(row Member, r TableRule) TableRule {
	r.Row, r.Source = row, Here()
	return r
}

// RuleRef is the table rule's reference.
func (t *TableRule) RuleRef() model.RuleRef { return model.RuleRef{Framework: t.pkg.ID, Rule: t.rule} }

func (t *TableRule) validate() error {
	var errs []error
	if t.Row.Pkg == "" || t.Row.Type == "" || t.Row.Name == "" {
		errs = append(errs, errors.New("a table rule names its member's package, type and name"))
	}
	if t.Source == "" {
		errs = append(errs, errors.New("a table rule names its source"))
	}
	if t.Name == (t.Key != "") {
		errs = append(errs, errors.New("a table rule is a callable listed under a key member, or the table's name"))
	}
	if t.KeyWord && t.Key == "" {
		errs = append(errs, errors.New("a key word needs a key member"))
	}
	if err := validBasis(t.Basis, nil); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// TablesKey is the digest key of the table rules of the types of package pkg: derive across records one lookup per
// package whose members a body writes, a miss included, so a new or changed table rule redoes the bodies that wrote
// a member of that package.
func TablesKey(pkg string) model.KeyHash { return Key("tables:" + pkg) }

// Table returns the table rule of member m, or nil.
func (c *Catalog) Table(m Member) *TableRule { return c.tables[m] }

// addTables numbers, checks and digests a package's table rules; the digest of a package's rules is one key per
// declaring package (TablesKey).
func (c *Catalog) addTables(p *Package, next uint32) (uint32, error) {
	var errs []error
	byPkg := map[string][]TableRule{}
	for i := range p.Tables {
		t := &p.Tables[i]
		t.rule, t.pkg, next = next, p, next+1
		if err := t.validate(); err != nil {
			errs = append(errs, fmt.Errorf("%s table rule %s: %w", p.Name, t.Row, err))
			continue
		}
		if _, dup := c.tables[t.Row]; dup {
			errs = append(errs, fmt.Errorf("%w: %s", ErrDuplicate, t.Row))
			continue
		}
		c.tables[t.Row] = t
		byPkg[t.Row.Pkg] = append(byPkg[t.Row.Pkg], *t)
	}
	for _, pkg := range slices.Sorted(maps.Keys(byPkg)) {
		rules := byPkg[pkg]
		if _, dup := c.byKey[TablesKey(pkg)]; dup {
			errs = append(errs, fmt.Errorf("%w: table rules of %s in two catalogue packages", ErrDuplicate, pkg))
			continue
		}
		d, err := contentDigest(struct {
			Pkg   model.FrameworkID
			Rules []TableRule
		}{p.ID, rules})
		if err != nil {
			return next, fmt.Errorf("table rules of %s: %w", pkg, err)
		}
		c.byKey[TablesKey(pkg)] = d
	}
	return next, errors.Join(errs...)
}
