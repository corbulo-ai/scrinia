package gql

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/formatter"
)

// The names that an identified document asks an object's identity under. A document of its author's asks by none of them.
const (
	IdentityType  = "identityType"  // the name of its type in the schema
	IdentityID    = "identityID"    // its id, within the generation
	IdentityName  = "identityName"  // its name; of what has none, its path
	IdentityPlace = "identityPlace" // its place
	IdentityKey   = "identityKey"   // of a function: its stable key
	// IdentityIn is the function that it is in, or that serves it; of what decides a block that block, which has its own.
	IdentityIn = "identityIn"
)

const inFunction = "Function"

// Identified is the document with what each object is found by again asked beside what it asks: its arguments, rows and
// names stay as they are, so whoever reads its answer finds what the author asked for. What has neither an id nor a place
// is no object of its own, and nothing is added to it.
// Each rule of the document is marked at the object that it is asked of, and asked for what decides it (Rules).
func Identified(document string) (string, error) {
	out, _, err := identified(document)
	return out, err
}

func identified(document string) (string, []Rule, error) {
	schema, err := loadSchema()
	if err != nil {
		return "", nil, err
	}
	doc, errs := gqlparser.LoadQuery(schema, document)
	if len(errs) > 0 {
		return "", nil, fmt.Errorf("%w: %w", ErrInvalid, errs)
	}
	id := identifying{schema: schema}
	for _, op := range doc.Operations {
		op.SelectionSet = id.below(op.SelectionSet)
	}
	for _, f := range doc.Fragments { // what a fragment is of has its own beside the spread
		f.SelectionSet = id.below(f.SelectionSet)
	}
	if id.failed != nil {
		return "", nil, id.failed
	}
	var b strings.Builder
	formatter.NewFormatter(&b).FormatQueryDocument(doc)
	return b.String(), id.rules, nil
}

type identifying struct {
	schema *ast.Schema
	rules  []Rule
	failed error
}

// below is ss with what is added to it and to every selection below it.
func (id *identifying) below(ss ast.SelectionSet) ast.SelectionSet {
	for _, s := range ss {
		switch s := s.(type) {
		case *ast.Field:
			mark, decided := id.rule(s)
			if s.SelectionSet = id.below(s.SelectionSet); len(s.SelectionSet) > 0 {
				s.SelectionSet = slices.Concat(s.SelectionSet, id.of(s.Definition.Type.Name()), decided)
			}
			ss = append(ss, mark...)
		case *ast.InlineFragment:
			s.SelectionSet = id.below(s.SelectionSet)
		}
	}
	return ss
}

// rule is of a field that is a rule what marks it at the object that it is asked of, and what is asked of its answer.
func (id *identifying) rule(f *ast.Field) (mark, decided ast.SelectionSet) {
	r, err := ruleOf(f)
	if err == nil && r != nil {
		decided, err = r.decided()
	}
	if err != nil {
		id.failed = cmp.Or(id.failed, err)
	}
	if err != nil || r == nil {
		return nil, nil
	}
	id.rules = append(id.rules, *r)
	return ast.SelectionSet{&ast.Field{Alias: fmt.Sprint(IdentityRule, len(id.rules)-1), Name: "__typename"}}, decided
}

// of is what an object of the type is found by.
func (id identifying) of(name string) ast.SelectionSet {
	t := id.schema.Types[name]
	if t == nil || t.Kind != ast.Object || t.Fields.ForName("id") == nil && t.Fields.ForName("place") == nil {
		return nil
	}
	return append(id.itself(t), id.in(t)...)
}

func (id identifying) itself(t *ast.Definition) ast.SelectionSet {
	out := ast.SelectionSet{&ast.Field{Alias: IdentityType, Name: "__typename"}}
	for _, of := range []struct {
		as    string
		names []string
	}{{IdentityID, []string{"id"}}, {IdentityName, []string{"name", "path"}}, {IdentityPlace, []string{"place"}}, {IdentityKey, []string{"stableKey"}}} {
		i := slices.IndexFunc(of.names, func(n string) bool {
			f := t.Fields.ForName(n) // an operation's path is no text
			return f != nil && id.schema.Types[f.Type.Name()].IsLeafType()
		})
		if i >= 0 {
			out = append(out, &ast.Field{Alias: of.as, Name: of.names[i]})
		}
	}
	return out
}

// in is the function that an object of the type is in, or the block that is in one; of a function nothing.
func (id identifying) in(t *ast.Definition) ast.SelectionSet {
	if t.Name == inFunction {
		return nil
	}
	for _, name := range []string{inFunction, "Block"} {
		for _, f := range t.Fields {
			if f.Type.NamedType == name && len(f.Arguments) == 0 {
				of := id.schema.Types[name]
				return ast.SelectionSet{&ast.Field{Alias: IdentityIn, Name: f.Name, SelectionSet: append(id.itself(of), id.in(of)...)}}
			}
		}
	}
	return nil
}

// Claims are the fields of the document that answer whether something holds and are no rule, by the names it gives them: they are no
// objects of the graph.
func Claims(document string) ([]string, error) {
	schema, err := loadSchema()
	if err != nil {
		return nil, err
	}
	doc, errs := gqlparser.LoadQuery(schema, document)
	if len(errs) > 0 {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, errs)
	}
	var out []string
	var below func(ss ast.SelectionSet)
	below = func(ss ast.SelectionSet) {
		for _, s := range ss {
			switch s := s.(type) {
			case *ast.Field:
				if s.Definition.Type.Name() == "Verdict" && wordOf(s.Alias) == "" && !slices.Contains(out, s.Alias) {
					out = append(out, s.Alias)
				}
				below(s.SelectionSet)
			case *ast.InlineFragment:
				below(s.SelectionSet)
			case *ast.FragmentSpread:
				below(s.Definition.SelectionSet)
			}
		}
	}
	for _, op := range doc.Operations {
		below(op.SelectionSet)
	}
	return out, nil
}
