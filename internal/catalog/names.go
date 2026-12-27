package catalog

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// NameRule is a guessed entry (owner O21-1: kept, labelled a name guess, never exact): a function
// or method declared under Name, outside test files, in a part whose files import a package of one of Imports (a
// typed import fact, never a name scan of the repository), is an entry of kind Entry with basis name heuristic — a
// lead for a module repository whose wiring (SetBeginBlocker, a module manager) is elsewhere. A registration's row of
// the same callable, when the repository has one, is stored beside it with basis catalogue.
type NameRule struct {
	Name    string
	Imports []string // module or package paths: an import of the path or of a package below it qualifies
	Entry   model.EntryKind
	Source  string
	rule    uint32
	pkg     *Package
}

// NameOf is a name rule whose Source is the rule's definition.
func NameOf(name string, entry model.EntryKind, imports ...string) NameRule {
	return NameRule{Name: name, Imports: imports, Entry: entry, Source: Here()}
}

// RuleRef is the name rule's reference.
func (n *NameRule) RuleRef() model.RuleRef { return model.RuleRef{Framework: n.pkg.ID, Rule: n.rule} }

// Imported reports whether the import of package path qualifies a part for the rule.
func (n *NameRule) Imported(path string) bool { return importedBy(n.Imports, path) }

// importedBy reports whether package path is one of imports or a package below one.
func importedBy(imports []string, path string) bool {
	for _, p := range imports {
		if path == p || strings.HasPrefix(path, p+"/") {
			return true
		}
	}
	return false
}

func (n *NameRule) validate() error {
	var errs []error
	if n.Name == "" || len(n.Imports) == 0 || n.Source == "" {
		errs = append(errs, errors.New("a name rule names the declared name, the imports that qualify a part and its source"))
	}
	if !n.Entry.Valid() {
		errs = append(errs, fmt.Errorf("a name rule names a defined entry kind, not %d", n.Entry))
	}
	return errors.Join(errs...)
}

// NamesKey is the digest key of every name rule: derive across records it once per part (hit or miss), so a new or
// changed name rule redoes every part.
func NamesKey() model.KeyHash { return Key("names") }

// Names returns the name rules of a declared name, in catalogue order.
func (c *Catalog) Names(name string) []*NameRule { return c.names[name] }

// addNames numbers and checks a package's name rules after its other rules; the digest of all packages' name rules
// is NamesKey's (namesKey, once every package is added).
func (c *Catalog) addNames(p *Package, next uint32) error {
	var errs []error
	for i := range p.Names {
		n := &p.Names[i]
		n.rule, n.pkg = next+uint32(i), p
		if err := n.validate(); err != nil {
			errs = append(errs, fmt.Errorf("%s name rule %s: %w", p.Name, n.Name, err))
			continue
		}
		if slices.ContainsFunc(c.names[n.Name], func(o *NameRule) bool { return o.Entry == n.Entry }) {
			errs = append(errs, fmt.Errorf("%w: name rule %s of kind %s twice", ErrDuplicate, n.Name, n.Entry))
			continue
		}
		c.names[n.Name] = append(c.names[n.Name], n)
	}
	return errors.Join(errs...)
}

// namesKey digests every name rule, in catalogue order, under NamesKey.
func (c *Catalog) namesKey() error {
	type named struct {
		Pkg model.FrameworkID
		NameRule
	}
	var all []named
	for _, p := range c.pkgs {
		for _, n := range p.Names {
			all = append(all, named{p.ID, n})
		}
	}
	d, err := contentDigest(all)
	if err != nil {
		return fmt.Errorf("name rules: %w", err)
	}
	c.byKey[NamesKey()] = d
	return nil
}
