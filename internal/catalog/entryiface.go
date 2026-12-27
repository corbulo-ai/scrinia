package catalog

import (
	"errors"
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// EntryInterface is an entry by implementation (owners O21-2, O21-4: kept, labelled convention, never
// exact): a framework calls every method of the interface on the values handed to it, and the code handing them over
// is not in the repository. Two forms:
//   - by identity (Convention false): the interface Pkg.Name, a library's or the same path declared in the
//     repository; a conversion of a repository type's value to it (the assertion `var _ I = T{}`, any other
//     conversion) makes that type's methods of the interface entries, and, when the repository declares it, so does
//     every implementer by method set (old L4);
//   - by convention (Convention true): an interface named Name declared in any file of the repository, in any
//     package (protoc-gen-gogo's MsgServer, generated or hand-written), in a part whose files import a package of
//     one of Imports (a typed import fact, as a NameRule's: a name alone is no framework's); every repository type
//     of another package implementing it makes its methods of the interface entries (a type of the interface's own
//     package is the generator's stub).
//
// Two variants of the identity form:
//   - a fork's (Fork set): the interface of a framework a repository may be a fork of, at its package relative to the
//     framework's module root; a repository declaring every one of the framework's identity interfaces at the same
//     paths relative to one root is that framework or a fork of it, and the implementers by method set of its
//     declaration are entries;
//   - a handler type's (Func set): a named function type whose values the framework calls; a repository function
//     returning one hands over the function value it returns (owner O21-4: a convention-basis candidate).
//
// Methods, when set, are the interface's methods the framework calls, each with its own kind (Entry is then the
// first one's); its other methods are no entries. Without Methods every method is an entry of kind Entry.
type EntryInterface struct {
	Pkg        string // the interface's package (identity form); empty in the convention form
	Name       string
	Convention bool
	Imports    []string `json:",omitempty"` // convention form: module or package paths an import of which (or of a package below one) qualifies a part
	Entry      model.EntryKind
	Methods    []EntryMethod `json:",omitempty"`
	Fork       *Fork         `json:",omitempty"`
	Func       bool          `json:",omitempty"`
	Source     string
	rule       uint32
	pkg        *Package
}

// EntryMethod is a method of an entry interface the framework calls, and the kind of entry it is.
type EntryMethod struct {
	Name  string
	Entry model.EntryKind
}

// Fork is the framework an entry interface of a fork is the framework's own interface of: the framework's module
// path, the interface's package relative to it, and the interfaces (at module-relative packages) every repository
// that is the framework or a fork of it declares. Unread: the framework's source is not in the module cache, so no
// rule of its methods is read: a declaration's rows name no callable and are Open NotBuilt, one per kind Methods
// state (the old index's kinds, kept as the shape of what is not built).
type Fork struct {
	Framework string
	Module    string
	Rel       string
	Identity  []ForkIdentity
	Unread    bool `json:",omitempty"`
}

// ForkIdentity is an interface of a framework at its package relative to the module root.
type ForkIdentity struct{ Rel, Name string }

// ForkMatch is a fork's entry interface whose package a repository package is relative to Root.
type ForkMatch struct {
	Rule *EntryInterface
	Root string
}

// InterfaceOf is an entry interface by identity whose Source is the rule's definition.
func InterfaceOf(pkg, name string, entry model.EntryKind) EntryInterface {
	return EntryInterface{Pkg: pkg, Name: name, Entry: entry, Source: Here()}
}

// ForkInterfaceOf is the entry interface rel.name of framework f (f.Module + "/" + rel), whose Source is the rule's
// definition; methods are the ones the framework calls.
func ForkInterfaceOf(f Fork, rel, name string, methods ...EntryMethod) EntryInterface {
	f.Rel = rel
	e := EntryInterface{Pkg: f.Module + "/" + rel, Name: name, Methods: methods, Fork: &f, Source: Here()}
	if len(methods) > 0 {
		e.Entry = methods[0].Entry
	}
	return e
}

// HandlerTypeOf is the handler type pkg.name (a named function type) whose Source is the rule's definition: the
// function values a repository function returns as one are entries of kind entry.
func HandlerTypeOf(pkg, name string, entry model.EntryKind) EntryInterface {
	return EntryInterface{Pkg: pkg, Name: name, Entry: entry, Func: true, Source: Here()}
}

// MethodEntry is the kind of entry the framework calls method name of the interface as; ok false when it calls no
// method of that name.
func (e *EntryInterface) MethodEntry(name string) (model.EntryKind, bool) {
	if len(e.Methods) == 0 {
		return e.Entry, true
	}
	for _, m := range e.Methods {
		if m.Name == name {
			return m.Entry, true
		}
	}
	return model.EntryInvalid, false
}

// Kinds are the kinds of entry the interface's methods are, distinct, in Methods order (Entry when none are listed).
func (e *EntryInterface) Kinds() []model.EntryKind {
	if len(e.Methods) == 0 {
		return []model.EntryKind{e.Entry}
	}
	var out []model.EntryKind
	for _, m := range e.Methods {
		dup := false
		for _, k := range out {
			dup = dup || k == m.Entry
		}
		if !dup {
			out = append(out, m.Entry)
		}
	}
	return out
}

// ConventionInterface is an entry interface by convention: an interface named name, declared in any repository file
// of a part that imports a package of one of imports.
func ConventionInterface(name string, entry model.EntryKind, imports ...string) EntryInterface {
	return EntryInterface{Name: name, Convention: true, Imports: imports, Entry: entry, Source: Here()}
}

// Imported reports whether the import of package path qualifies a part for the convention interface.
func (e *EntryInterface) Imported(path string) bool { return importedBy(e.Imports, path) }

// RuleRef is the entry interface's reference.
func (e *EntryInterface) RuleRef() model.RuleRef {
	return model.RuleRef{Framework: e.pkg.ID, Rule: e.rule}
}

func (e *EntryInterface) validate() error {
	var errs []error
	if e.Name == "" || e.Source == "" || e.Convention != (e.Pkg == "") {
		errs = append(errs, errors.New("an entry interface names its interface, its source, and a package exactly when it is no convention"))
	}
	if e.Convention != (len(e.Imports) > 0) {
		errs = append(errs, errors.New("an entry interface names the imports that qualify a part exactly when it is a convention"))
	}
	if !e.Entry.Valid() {
		errs = append(errs, fmt.Errorf("an entry interface names a defined entry kind, not %d", e.Entry))
	}
	for _, m := range e.Methods {
		if m.Name == "" || !m.Entry.Valid() {
			errs = append(errs, fmt.Errorf("an entry interface's method names itself and a defined entry kind, not %q %d", m.Name, m.Entry))
		}
	}
	if f := e.Fork; f != nil && (f.Module == "" || f.Rel == "" || e.Pkg != f.Module+"/"+f.Rel || len(f.Identity) == 0 || len(e.Methods) == 0) {
		errs = append(errs, errors.New("a fork's entry interface is at its module-relative package, names its methods and the framework's identity"))
	}
	if e.Func && (e.Convention || e.Fork != nil || len(e.Methods) > 0) {
		errs = append(errs, errors.New("a handler type is named by identity and has no methods"))
	}
	return errors.Join(errs...)
}

// majorless is import path p without its first major-version element (/v2, /v10: Go's semantic import versioning),
// so the paths of one package at every major version are one.
func majorless(p string) string {
	parts := strings.Split(p, "/")
	for i, x := range parts {
		if i > 0 && len(x) > 1 && x[0] == 'v' && x[1] != '0' && x != "v1" && strings.Trim(x[1:], "0123456789") == "" {
			return strings.Join(append(parts[:i:i], parts[i+1:]...), "/")
		}
	}
	return p
}

// OtherMajor is the identity entry interface (no fork's, no handler type's) whose package is pkg at another major
// version of its module (ibc-go/v10's for ibc-go/v8's); nil when none. The rule was read at its own major version
// only: what the other version's interface states is not read.
func (c *Catalog) OtherMajor(pkg, name string) *EntryInterface {
	e := c.majors[[2]string{majorless(pkg), name}]
	if e == nil || e.Pkg == pkg {
		return nil
	}
	return e
}

// PackageInterfaces are the identity entry interfaces and handler types (no fork's) of package pkg at any major
// version of its module, in catalogue order.
func (c *Catalog) PackageInterfaces(pkg string) []*EntryInterface { return c.byPkg[majorless(pkg)] }

// Forks are the fork entry interfaces named name whose module-relative package pkg is at, each with the module root
// pkg is relative to (the framework's own module path included).
func (c *Catalog) Forks(pkg, name string) []ForkMatch {
	var out []ForkMatch
	for _, e := range c.forks[name] {
		if root, ok := strings.CutSuffix(pkg, "/"+e.Fork.Rel); ok && root != "" {
			out = append(out, ForkMatch{Rule: e, Root: root})
		}
	}
	return out
}

// InterfacesKey is the digest key of every entry interface: derive across records it once per part (hit or miss),
// so a new or changed entry interface redoes every part.
func InterfacesKey() model.KeyHash { return Key("entry interfaces") }

// Interface is the entry interface of identity pkg.name; nil when none is catalogued.
func (c *Catalog) Interface(pkg, name string) *EntryInterface { return c.ifaces[[2]string{pkg, name}] }

// Convention is the convention entry interface of an interface named name; nil when none.
func (c *Catalog) Convention(name string) *EntryInterface { return c.ifaces[[2]string{"", name}] }

// addInterfaces numbers and checks a package's entry interfaces after its other rules.
func (c *Catalog) addInterfaces(p *Package, next uint32) error {
	var errs []error
	for i := range p.Interfaces {
		e := &p.Interfaces[i]
		e.rule, e.pkg = next+uint32(i), p
		if err := e.validate(); err != nil {
			errs = append(errs, fmt.Errorf("%s entry interface %s: %w", p.Name, e.Name, err))
			continue
		}
		k := [2]string{e.Pkg, e.Name}
		if _, ok := c.ifaces[k]; ok {
			errs = append(errs, fmt.Errorf("%w: entry interface %s.%s twice", ErrDuplicate, e.Pkg, e.Name))
			continue
		}
		c.ifaces[k] = e
		if !e.Convention && e.Fork == nil {
			c.byPkg[majorless(e.Pkg)] = append(c.byPkg[majorless(e.Pkg)], e)
		}
		switch {
		case e.Fork != nil:
			c.forks[e.Name] = append(c.forks[e.Name], e)
		case !e.Convention && !e.Func:
			mk := [2]string{majorless(e.Pkg), e.Name}
			if x, ok := c.majors[mk]; ok {
				errs = append(errs, fmt.Errorf("%w: entry interface %s.%s and %s.%s at two major versions", ErrDuplicate, x.Pkg, x.Name, e.Pkg, e.Name))
				continue
			}
			c.majors[mk] = e
		}
	}
	return errors.Join(errs...)
}

// interfacesKey digests every entry interface, in catalogue order, under InterfacesKey.
func (c *Catalog) interfacesKey() error {
	type iface struct {
		Pkg model.FrameworkID
		EntryInterface
	}
	var all []iface
	for _, p := range c.pkgs {
		for _, e := range p.Interfaces {
			all = append(all, iface{p.ID, e})
		}
	}
	d, err := contentDigest(all)
	if err != nil {
		return fmt.Errorf("entry interfaces: %w", err)
	}
	c.byKey[InterfacesKey()] = d
	return nil
}
