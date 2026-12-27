package gql

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
	"github.com/vektah/gqlparser/v2/validator"
)

// LoadDocument parses and validates text, which holds one query, and settles what does not depend on the generation: each variable is put in as
// the value it has, what @skip and @include leave out is taken out, and what is selected under one name is one field (merging). The query's selections
// are then fields alone (Fields), its fragments' among them. So whoever reads the document's selections, to answer a field, to look at
// what is asked below it or to read its answer, sees what is asked and no more (GraphQL, October 2021, 6.1.2, 6.3.2 and 6.4.3).
//
// The document is sent without values for its variables: one has its default or none (LoadRequest takes values). Without a value it is refused
// where its type needs one; where it does not, the argument it is given for counts as not written, which is not the same as null.
func LoadDocument(schema *ast.Schema, text string) (*ast.QueryDocument, gqlerror.List) {
	return LoadRequest(schema, text, nil)
}

// LoadRequest is LoadDocument for a client's request: text may hold several operations, of which the request names one, and the variables have the
// values the request gives. The document returned holds that operation alone. Without a request (nil) it is LoadDocument.
func LoadRequest(schema *ast.Schema, text string, request *Request) (*ast.QueryDocument, gqlerror.List) {
	doc, errs := gqlparser.LoadQuery(schema, text)
	if len(errs) > 0 {
		return nil, errs
	}
	op, err := request.operation(doc)
	if err != nil {
		return nil, gqlerror.List{err}
	}
	given, err := request.variables()
	if err != nil {
		return nil, gqlerror.List{err}
	}
	doc.Operations = ast.OperationList{op}
	settling := &settling{values: map[string]*ast.Value{}, done: map[*ast.FragmentDefinition]bool{}}
	for _, v := range op.VariableDefinitions {
		var err *gqlerror.Error
		if value, ok := given[v.Variable]; ok {
			settling.values[v.Variable], err = variableGiven(schema, op, v, value)
		} else if err = variableRefused(schema, op, v, request != nil); err == nil && v.DefaultValue != nil {
			settling.values[v.Variable] = v.DefaultValue
		}
		if err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}
	op.SelectionSet = settling.selections(op.SelectionSet)
	if len(settling.errs) > 0 {
		return nil, settling.errs
	}
	m := &merging{made: map[string]*ast.Field{}}
	op.SelectionSet = m.merged([]ast.SelectionSet{op.SelectionSet})
	if len(m.errs) > 0 {
		return nil, m.errs
	}
	return doc, nil
}

// variableRefused is why variable v of op, which is given no value, has none of its type; nil where it has one, or needs none. valued says whether
// the document was sent with values for its variables.
func variableRefused(schema *ast.Schema, op *ast.OperationDefinition, v *ast.VariableDefinition, valued bool) *gqlerror.Error {
	if v.Type.NonNull && v.DefaultValue == nil {
		if valued {
			return gqlerror.ErrorPosf(v.Position, `Variable "$%s" of type "%s" has no value.`, v.Variable, v.Type.String())
		}
		return gqlerror.ErrorPosf(v.Position, `Variable "$%s" of type "%s" has no value: a document is sent without values, so its variables need a default.`,
			v.Variable, v.Type.String())
	}
	alone := *op
	alone.VariableDefinitions = ast.VariableDefinitionList{v}
	_, err := validator.VariableValues(schema, &alone, nil)
	if err == nil {
		return nil
	}
	said := err.Error()
	var ge *gqlerror.Error
	if errors.As(err, &ge) {
		said = ge.Message
	}
	return gqlerror.ErrorPosf(v.Position, `The default of variable "$%s" of type "%s" is refused: %s.`, v.Variable, v.Type.String(), said)
}

// settling puts the variables' values into an operation and takes out what its directives leave out. Fields and fragments are changed in place.
type settling struct {
	values map[string]*ast.Value
	done   map[*ast.FragmentDefinition]bool // a fragment is settled once, however often it is spread, and not at all where the operation spreads none
	errs   gqlerror.List
}

// selections is ss settled.
func (s *settling) selections(ss ast.SelectionSet) ast.SelectionSet {
	kept := make(ast.SelectionSet, 0, len(ss))
	for _, sel := range ss {
		switch t := sel.(type) {
		case *ast.Field:
			if s.leftOut(t.Directives) {
				continue
			}
			t.Arguments = s.arguments(t.Arguments)
			t.SelectionSet = s.selections(t.SelectionSet)
		case *ast.InlineFragment:
			if s.leftOut(t.Directives) {
				continue
			}
			t.SelectionSet = s.selections(t.SelectionSet)
		case *ast.FragmentSpread:
			if s.leftOut(t.Directives) {
				continue
			}
			if !s.done[t.Definition] {
				s.done[t.Definition] = true
				t.Definition.SelectionSet = s.selections(t.Definition.SelectionSet)
			}
		}
		kept = append(kept, sel)
	}
	return kept
}

// leftOut reports whether a selection with the directives ds is not asked. Neither directive goes before the other: one that leaves it out is enough.
func (s *settling) leftOut(ds ast.DirectiveList) bool {
	is := func(name string) (given, yes bool) {
		d := ds.ForName(name)
		if d == nil {
			return false, false
		}
		v := s.value(d.Arguments.ForName("if").Value) // validated: the argument is there, a Boolean
		return true, v != nil && v.Kind == ast.BooleanValue && v.Raw == "true"
	}
	_, skipped := is("skip")
	conditional, included := is("include")
	return skipped || conditional && !included
}

func (s *settling) arguments(as ast.ArgumentList) ast.ArgumentList {
	kept := make(ast.ArgumentList, 0, len(as))
	for _, a := range as {
		if a.Value = s.value(a.Value); a.Value != nil {
			kept = append(kept, a)
		}
	}
	return kept
}

// value is v with the variables' values put in; nil where v is a variable without one. In an object such a member is not written, in a list
// it is null (GraphQL, October 2021, 3.10 and 3.11).
func (s *settling) value(v *ast.Value) *ast.Value {
	switch v.Kind {
	case ast.Variable:
		// a variable that may be null is allowed where null is not, if it has a default: given null, it has no value there (GraphQL, October 2021, 6.4.1)
		of := s.values[v.Raw]
		if of != nil && of.Kind == ast.NullValue && v.ExpectedType != nil && v.ExpectedType.NonNull {
			s.errs = append(s.errs, gqlerror.ErrorPosf(v.Position, `Variable "$%s" is null where a value of type "%s" is needed.`, v.Raw, v.ExpectedType.String()))
		}
		return of
	case ast.ListValue:
		for _, c := range v.Children {
			of := c.Value
			if c.Value = s.value(of); c.Value == nil {
				c.Value = &ast.Value{Kind: ast.NullValue, Raw: "null", Position: of.Position, Definition: of.Definition, ExpectedType: of.ExpectedType}
			}
		}
	case ast.ObjectValue:
		kept := make(ast.ChildValueList, 0, len(v.Children))
		for _, c := range v.Children {
			if c.Value = s.value(c.Value); c.Value != nil {
				kept = append(kept, c)
			}
		}
		v.Children = kept
	}
	return v
}

// Fields are the fields of a selection set of a loaded document, which holds nothing else (merging).
func Fields(ss ast.SelectionSet) []*ast.Field {
	fs := make([]*ast.Field, len(ss))
	for i, s := range ss {
		fs[i] = s.(*ast.Field)
	}
	return fs
}

// merging makes the selections an answer has: at every depth each response name once, where it first stands, with all that is selected under that name,
// in the document itself, in its fragments or in both (GraphQL, October 2021, 6.3.2 CollectFields and 6.4.3 MergeSelectionSets). No type of the
// schema is an interface or a union, so a fragment's selections hold wherever it may stand.
type merging struct {
	// made are the merged fields by the fields they are made of. What a fragment selects is made once, however many ways lead to it.
	made map[string]*ast.Field
	errs gqlerror.List
}

// merged is the selection of all of sets together: fields alone.
func (m *merging) merged(sets []ast.SelectionSet) ast.SelectionSet {
	var names []string
	under, spread := map[string][]*ast.Field{}, map[*ast.FragmentDefinition]bool{}
	var collect func(ast.SelectionSet)
	collect = func(ss ast.SelectionSet) {
		for _, s := range ss {
			switch t := s.(type) {
			case *ast.Field:
				if under[t.Alias] == nil { // the parser gives a field without an alias its own name as one
					names = append(names, t.Alias)
				}
				under[t.Alias] = append(under[t.Alias], t)
			case *ast.InlineFragment:
				collect(t.SelectionSet)
			case *ast.FragmentSpread:
				if !spread[t.Definition] {
					spread[t.Definition] = true
					collect(t.Definition.SelectionSet)
				}
			}
		}
	}
	for _, ss := range sets {
		collect(ss)
	}
	out := make(ast.SelectionSet, len(names))
	for i, name := range names {
		out[i] = m.field(under[name])
	}
	return out
}

// field is the one field that fs, all of one response name, are.
func (m *merging) field(fs []*ast.Field) *ast.Field {
	var of strings.Builder
	for _, f := range fs {
		fmt.Fprintf(&of, "%p ", f)
	}
	if f, ok := m.made[of.String()]; ok {
		return f
	}
	one, sets := *fs[0], make([]ast.SelectionSet, len(fs))
	for i, f := range fs {
		sets[i] = f.SelectionSet
		// the validator's rule OverlappingFieldsCanBeMerged refuses these, but takes any two lists and any two objects for the same value
		if f.Name != one.Name || !sameArguments(f.Arguments, one.Arguments) {
			m.errs = append(m.errs, gqlerror.ErrorPosf(f.Position, `Fields "%s" conflict because they have differing arguments. Use different aliases on the fields to fetch both.`, one.Alias))
		}
	}
	one.SelectionSet = m.merged(sets)
	m.made[of.String()] = &one
	return &one
}

func sameArguments(a, b ast.ArgumentList) bool {
	return len(a) == len(b) && !slices.ContainsFunc(a, func(x *ast.Argument) bool {
		y := b.ForName(x.Name)
		return y == nil || !sameValue(x.Value, y.Value)
	})
}

// sameValue reports whether a and b are one value; the members of an object may stand in any order.
func sameValue(a, b *ast.Value) bool {
	if a.Kind != b.Kind || a.Raw != b.Raw || len(a.Children) != len(b.Children) {
		return false
	}
	for i, x := range a.Children {
		y := b.Children[i].Value
		if a.Kind == ast.ObjectValue {
			y = b.Children.ForName(x.Name)
		}
		if y == nil || !sameValue(x.Value, y) {
			return false
		}
	}
	return true
}
