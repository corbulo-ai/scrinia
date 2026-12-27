package gql

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// The schema's description of itself (GraphQL, October 2021, 4): Query.__schema and Query.__type, answered from the schema the document was
// validated against (Engine.schema) and from nothing else. The parser's prelude declares the types answered here, so what it does not declare
// (deprecated arguments) cannot be asked.

// AnswerOfSchema answers a document whose operation asks at its root for nothing but __schema, __type and __typename, itself or through fragments.
// Such a document needs no generation, so it is answered wherever the schema is held, as Run answers it: the same validation, execution and writing.
// answered is false for a document that is Run's to answer: one that asks anything else, and one whose description of the schema passes answerBytes
// (as Config.AnswerBytes; 0: no bound), which has no answer here that a larger bound might not give.
//
// What is asked is what @skip, @include and the variables leave. Of a document that does not validate that is not known, so it is taken by what its
// operation writes: the validator's messages and ErrInvalid where that is of the schema alone, answered false where it is not, or where there is no
// telling (it does not parse, or names no operation).
func AnswerOfSchema(ctx context.Context, document string, request *Request, answerBytes int64, f Format) (answer string, answered bool, err error) {
	schema, err := loadSchema()
	if err != nil {
		return "", false, fmt.Errorf("gql: the schema: %w", err)
	}
	doc, errs := LoadRequest(schema, document, request)
	if len(errs) > 0 {
		if !writtenOfSchema(document, request) {
			return "", false, nil
		}
		answer, err = invalid(schema, document, errs, f)
		return answer, true, err
	}
	op := doc.Operations[0]
	if slices.ContainsFunc(Fields(op.SelectionSet), func(f *ast.Field) bool { return !ofSchema(f) }) {
		return "", false, nil
	}
	sess, err := OpenSession("")
	if err != nil {
		return "", false, err
	}
	var stats Stats
	// no runner: it reads the generation, and no field asked here does
	e := &Engine{cfg: Config{AnswerBytes: answerBytes, Stats: &stats}, schema: schema, sess: sess, format: f, views: map[string]view{}}
	if answer, err = e.run(ctx, op, f); err != nil {
		return "", false, err
	}
	if stats.FieldErrors > 0 { // describe's refusal: no other field of the schema fails
		return "", false, nil
	}
	return answer, true, nil
}

// ofSchema reports whether f, a field of Query, is answered from the schema alone. A name that begins with two underscores is GraphQL's own, so no
// field of the graph has one.
func ofSchema(f *ast.Field) bool {
	return f.Name == "__schema" || f.Name == "__type" || f.Name == "__typename"
}

// writtenOfSchema reports whether the operation request asks of a document that did not validate has only fields of the schema written at its root,
// whatever their directives.
func writtenOfSchema(document string, request *Request) bool {
	doc, err := parser.ParseQuery(&ast.Source{Input: document})
	if err != nil {
		return false
	}
	op, refused := request.operation(doc)
	if refused != nil {
		return false
	}
	seen := map[string]bool{} // a fragment may lead back to itself: that is one of the things the validator refuses
	var only func(ast.SelectionSet) bool
	only = func(ss ast.SelectionSet) bool {
		return !slices.ContainsFunc(ss, func(s ast.Selection) bool {
			switch t := s.(type) {
			case *ast.Field:
				return !ofSchema(t)
			case *ast.InlineFragment:
				return !only(t.SelectionSet)
			case *ast.FragmentSpread:
				if seen[t.Name] {
					return false
				}
				seen[t.Name] = true
				of := doc.Fragments.ForName(t.Name)
				return of == nil || !only(of.SelectionSet)
			}
			return true
		})
	}
	return only(op.SelectionSet)
}

// errSchemaPastBound ends __schema or __type where what the document asks of the schema passes the answer's bound. It is no field's answer: describe
// makes it one's refusal.
var errSchemaPastBound = errors.New("the schema's description passed the answer's bound")

// describe completes f, which is __schema or __type. The schema's types lead back to each other and their lists are no pages, so a short document
// can ask any number of them: past the answer's bound (Config.AnswerBytes) f is refused whole, never cut, and what it held is given back, so the
// document's other fields are answered as if it had not been asked. All such fields of a document count together, a refused one's bytes too: the
// same question under many names is refused at once from the second on.
func (x *executor) describe(ctx context.Context, f *ast.Field, v any, path []any) (any, error) {
	held, over, rows, errs := x.held, x.over, x.rows, len(x.errs)
	x.ofSchema = true
	v, err := x.complete(ctx, f, v, path, false, false)
	x.ofSchema = false
	if errors.Is(err, errSchemaPastBound) {
		x.held, x.over, x.rows, x.errs = held, over, rows, x.errs[:errs]
		return nil, refuse("%s: what the document asks of the schema passed the answer's bound of %d bytes: ask fewer types, or less of each",
			pathText(path), x.limit)
	}
	return v, err
}

// schemaObj is __schema. Types and directives are listed by name: the loaded schema holds them in maps.
func (e *Engine) schemaObj() *obj {
	o := newObj("__Schema")
	o.vals["description"] = textOrNull(e.schema.Description)
	for name, def := range map[string]*ast.Definition{"queryType": e.schema.Query, "mutationType": e.schema.Mutation, "subscriptionType": e.schema.Subscription} {
		o.lazy[name] = func(context.Context, call) (any, error) { return e.namedType(def), nil }
	}
	o.lazy["types"] = func(context.Context, call) (any, error) {
		return e.namedTypes(slices.Sorted(maps.Keys(e.schema.Types))), nil
	}
	o.lazy["directives"] = func(context.Context, call) (any, error) {
		ds := make([]*obj, 0, len(e.schema.Directives))
		for _, name := range slices.Sorted(maps.Keys(e.schema.Directives)) {
			ds = append(ds, e.directive(e.schema.Directives[name]))
		}
		return ds, nil
	}
	return o
}

// typeObj is a __Type of kind whose every other field is null: the kinds answer the fields that apply to them.
func typeObj(kind string) *obj {
	o := newObj("__Type")
	o.vals["kind"] = kind
	for _, f := range []string{"name", "description", "fields", "interfaces", "possibleTypes", "enumValues", "inputFields", "ofType", "specifiedByURL"} {
		o.lazy[f] = func(context.Context, call) (any, error) { return nil, nil }
	}
	return o
}

// typeOf is a field's or an argument's type: NON_NULL and LIST around the type it names.
func (e *Engine) typeOf(t *ast.Type) *obj {
	if !t.NonNull && t.Elem == nil {
		return e.namedType(e.schema.Types[t.NamedType])
	}
	kind, of := "LIST", t.Elem
	if t.NonNull {
		nullable := *t
		nullable.NonNull = false
		kind, of = "NON_NULL", &nullable
	}
	o := typeObj(kind)
	o.lazy["ofType"] = func(context.Context, call) (any, error) { return e.typeOf(of), nil }
	return o
}

// namedType is the type def declares; nil for none.
func (e *Engine) namedType(def *ast.Definition) *obj {
	if def == nil {
		return nil
	}
	o := typeObj(string(def.Kind))
	o.vals["name"], o.vals["description"] = def.Name, textOrNull(def.Description)
	switch def.Kind {
	case ast.Object, ast.Interface:
		o.lazy["fields"] = func(_ context.Context, c call) (any, error) {
			return e.fieldsOf(def, boolArg(c.args, "includeDeprecated")), nil
		}
		o.lazy["interfaces"] = func(context.Context, call) (any, error) { return e.namedTypes(def.Interfaces), nil }
	case ast.Enum:
		o.lazy["enumValues"] = func(_ context.Context, c call) (any, error) {
			return enumValuesOf(def, boolArg(c.args, "includeDeprecated")), nil
		}
	case ast.InputObject:
		o.lazy["inputFields"] = func(context.Context, call) (any, error) {
			fs := make([]*obj, len(def.Fields))
			for i, f := range def.Fields {
				fs[i] = e.inputValue(f.Name, f.Description, f.Type, f.DefaultValue)
			}
			return fs, nil
		}
	case ast.Scalar:
		if d := def.Directives.ForName("specifiedBy"); d != nil {
			o.vals["specifiedByURL"] = d.ArgumentMap(nil)["url"]
		}
	}
	if def.IsAbstractType() {
		o.lazy["possibleTypes"] = func(context.Context, call) (any, error) {
			ts := []*obj{}
			for _, d := range e.schema.PossibleTypes[def.Name] {
				if d.Kind == ast.Object { // the parser lists the interfaces that extend an interface too
					ts = append(ts, e.namedType(d))
				}
			}
			return ts, nil
		}
	}
	return o
}

func (e *Engine) namedTypes(names []string) []*obj {
	ts := make([]*obj, len(names))
	for i, name := range names {
		ts[i] = e.namedType(e.schema.Types[name])
	}
	return ts
}

// fieldsOf are the fields def declares. The parser adds __schema and __type to Query's; they are no part of the schema.
func (e *Engine) fieldsOf(def *ast.Definition, deprecated bool) []*obj {
	fs := make([]*obj, 0, len(def.Fields))
	for _, f := range def.Fields {
		if strings.HasPrefix(f.Name, "__") || !deprecated && f.Directives.ForName("deprecated") != nil {
			continue
		}
		o := described("__Field", f.Name, f.Description)
		deprecation(o, f.Directives)
		o.lazy["args"] = func(context.Context, call) (any, error) { return e.inputValues(f.Arguments), nil }
		o.lazy["type"] = func(context.Context, call) (any, error) { return e.typeOf(f.Type), nil }
		fs = append(fs, o)
	}
	return fs
}

func enumValuesOf(def *ast.Definition, deprecated bool) []*obj {
	vs := make([]*obj, 0, len(def.EnumValues))
	for _, v := range def.EnumValues {
		if !deprecated && v.Directives.ForName("deprecated") != nil {
			continue
		}
		o := described("__EnumValue", v.Name, v.Description)
		deprecation(o, v.Directives)
		vs = append(vs, o)
	}
	return vs
}

func (e *Engine) inputValues(as ast.ArgumentDefinitionList) []*obj {
	vs := make([]*obj, len(as))
	for i, a := range as {
		vs[i] = e.inputValue(a.Name, a.Description, a.Type, a.DefaultValue)
	}
	return vs
}

// inputValue is an argument or an input object's field. Its default is GraphQL text (valueText, which the standard document's test reads back as the
// value declared), null where it has none; a default of null is the text null.
func (e *Engine) inputValue(name, description string, t *ast.Type, byDefault *ast.Value) *obj {
	o := described("__InputValue", name, description)
	o.vals["defaultValue"] = nil
	if byDefault != nil {
		o.vals["defaultValue"] = valueText(byDefault)
	}
	o.lazy["type"] = func(context.Context, call) (any, error) { return e.typeOf(t), nil }
	return o
}

func (e *Engine) directive(d *ast.DirectiveDefinition) *obj {
	o := described("__Directive", d.Name, d.Description)
	at := make([]string, len(d.Locations))
	for i, l := range d.Locations {
		at[i] = string(l)
	}
	o.vals["locations"], o.vals["isRepeatable"] = at, d.IsRepeatable
	o.lazy["args"] = func(context.Context, call) (any, error) { return e.inputValues(d.Arguments), nil }
	return o
}

func described(typ, name, description string) *obj {
	o := newObj(typ)
	o.vals["name"], o.vals["description"] = name, textOrNull(description)
	return o
}

// deprecation answers whether ds deprecate o and why; the reason has a default, which @deprecated's own declaration states.
func deprecation(o *obj, ds ast.DirectiveList) {
	o.vals["isDeprecated"], o.vals["deprecationReason"] = false, nil
	if d := ds.ForName("deprecated"); d != nil {
		o.vals["isDeprecated"], o.vals["deprecationReason"] = true, d.ArgumentMap(nil)["reason"]
	}
}

// textOrNull is a description, null where the schema gives none.
func textOrNull(s string) any {
	if s == "" {
		return nil
	}
	return s
}
