package treesitter

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
)

// Kind is a node kind's numeric id in its grammar. Rows switch on kinds resolved once per grammar.
type Kind uint16

// KindError is the kind of an ERROR node, which every grammar has.
const KindError Kind = math.MaxUint16

// Field is a field's numeric id in its grammar; 0 is no field.
type Field uint16

// KindClass is what a node kind is.
type KindClass uint8

// Kind classes.
const (
	ClassInvalid   KindClass = iota // zero value
	ClassNamed                      // a named node that appears in trees
	ClassToken                      // an anonymous token that appears in trees ("(", "if")
	ClassSupertype                  // a hidden supertype ("_expression"): never in trees, named by node types
	ClassHidden                     // a hidden auxiliary rule: never in trees
)

// KindInfo is one canonical kind of a grammar.
type KindInfo struct {
	ID    Kind      // its id
	Name  string    // its name (the token's text for a token)
	Class KindClass // what it is
}

// kindKey looks a kind up by name within the named family (named, supertype, hidden) or the token family.
type kindKey struct {
	name  string
	token bool
}

// loadKinds enumerates the grammar's kinds and fields. Several ids can share a name and class (aliases and
// duplicated rules); nodes report the one tree-sitter maps them to (its public symbol), which is the canonical kind
// kept here.
func (g *Grammar) loadKinds() error {
	count := g.lang.NodeKindCount()
	if count > math.MaxUint16 {
		return fmt.Errorf("%d node kinds exceed the 16-bit kind ids", count)
	}
	g.byID, g.byName = map[Kind]int{}, map[kindKey]Kind{}
	for i := range count {
		id := uint16(i)
		name := g.lang.NodeKindForId(id)
		class := ClassHidden
		switch {
		case g.lang.NodeKindIsSupertype(id):
			class = ClassSupertype
		case g.lang.NodeKindIsVisible(id) && g.lang.NodeKindIsNamed(id):
			class = ClassNamed
		case g.lang.NodeKindIsVisible(id):
			class = ClassToken
		}
		if g.lang.PublicNodeKindId(id) != id {
			continue // an alias of the id its nodes report, which is enumerated in its own right
		}
		key := kindKey{name: name, token: class == ClassToken}
		if prev, dup := g.byName[key]; dup {
			if class != ClassHidden {
				return fmt.Errorf("kinds %d and %d are both public and both named %q", prev, id, name)
			}
			continue // hidden rules never appear in trees; the first of a name stands for them
		}
		g.byName[key] = Kind(id)
		g.byID[Kind(id)] = len(g.kinds)
		g.kinds = append(g.kinds, KindInfo{ID: Kind(id), Name: name, Class: class})
	}
	errInfo := KindInfo{ID: KindError, Name: "ERROR", Class: ClassNamed}
	g.byName[kindKey{name: errInfo.Name}] = KindError
	g.byID[KindError] = len(g.kinds)
	g.kinds = append(g.kinds, errInfo)
	fields := g.lang.FieldCount()
	if fields > math.MaxUint16 {
		return fmt.Errorf("%d fields exceed the 16-bit field ids", fields)
	}
	g.fields, g.fieldByName = []string{""}, map[string]Field{}
	for i := uint32(1); i <= fields; i++ {
		name := g.lang.FieldNameForId(uint16(i))
		if name == "" {
			return fmt.Errorf("field %d has no name", i)
		}
		g.fields = append(g.fields, name)
		g.fieldByName[name] = Field(i)
	}
	return nil
}

// Kinds returns the grammar's canonical kinds in id order, ERROR last.
func (g *Grammar) Kinds() []KindInfo { return slices.Clone(g.kinds) }

// KindName returns the name of kind k, or "" if the grammar has no such canonical kind.
func (g *Grammar) KindName(k Kind) string {
	if i, ok := g.byID[k]; ok {
		return g.kinds[i].Name
	}
	return ""
}

// Named resolves a named kind (a named node, a supertype or a hidden rule) by name.
func (g *Grammar) Named(name string) (Kind, error) {
	if k, ok := g.byName[kindKey{name: name}]; ok {
		return k, nil
	}
	return 0, fmt.Errorf("tree-sitter grammar %s has no named kind %q", g.name, name)
}

// Token resolves an anonymous token kind by its text.
func (g *Grammar) Token(text string) (Kind, error) {
	if k, ok := g.byName[kindKey{name: text, token: true}]; ok {
		return k, nil
	}
	return 0, fmt.Errorf("tree-sitter grammar %s has no token %q", g.name, text)
}

// Field resolves a field by name.
func (g *Grammar) Field(name string) (Field, error) {
	if f, ok := g.fieldByName[name]; ok {
		return f, nil
	}
	return 0, fmt.Errorf("tree-sitter grammar %s has no field %q", g.name, name)
}

// FieldName returns the name of field f, or "" for no field or an unknown id.
func (g *Grammar) FieldName(f Field) string {
	if int(f) < len(g.fields) {
		return g.fields[f]
	}
	return ""
}

// TableCheck is the result of checking a language's table against a grammar.
type TableCheck struct {
	Missing []string // kinds of the checked classes the table does not name, sorted
	Unknown []string // names in the table that are no kind of the checked classes, sorted
}

// Err returns nil when the table names exactly the grammar's kinds of the checked classes.
func (c TableCheck) Err() error {
	var parts []string
	if len(c.Missing) > 0 {
		parts = append(parts, "kinds without a row: "+strings.Join(c.Missing, ", "))
	}
	if len(c.Unknown) > 0 {
		parts = append(parts, "rows naming no kind of the grammar: "+strings.Join(c.Unknown, ", "))
	}
	if len(parts) == 0 {
		return nil
	}
	return errors.New(strings.Join(parts, "; "))
}

// CheckTable compares the kind names a language's table covers with the grammar's kinds of the given classes (the
// exhaustiveness check of a language's table test). ERROR is never required: syntax gaps are recorded by Parse.
func (g *Grammar) CheckTable(classes []KindClass, names []string) TableCheck {
	want := map[string]bool{}
	for _, k := range g.kinds {
		if k.ID != KindError && slices.Contains(classes, k.Class) {
			want[k.Name] = true
		}
	}
	named := map[string]bool{}
	var c TableCheck
	for _, n := range names {
		named[n] = true
		if !want[n] {
			c.Unknown = append(c.Unknown, n)
		}
	}
	for n := range want {
		if !named[n] {
			c.Missing = append(c.Missing, n)
		}
	}
	slices.Sort(c.Missing)
	slices.Sort(c.Unknown)
	c.Unknown = slices.Compact(c.Unknown)
	return c
}
