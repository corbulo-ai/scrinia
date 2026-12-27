package gql_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"

	"github.com/corbulo-ai/scrinia/gql"
)

// introspectionDocument is what clients send to read a schema: graphql-js's getIntrospectionQuery with descriptions, specifiedByUrl,
// directiveIsRepeatable and schemaDescription. Its inputValueDeprecation is left out: the parser's prelude declares no such fields.
const introspectionDocument = `
    query IntrospectionQuery {
      __schema {
        description
        queryType { name }
        mutationType { name }
        subscriptionType { name }
        types {
          ...FullType
        }
        directives {
          name
          description
          isRepeatable
          locations
          args {
            ...InputValue
          }
        }
      }
    }

    fragment FullType on __Type {
      kind
      name
      description
      specifiedByURL
      fields(includeDeprecated: true) {
        name
        description
        args {
          ...InputValue
        }
        type {
          ...TypeRef
        }
        isDeprecated
        deprecationReason
      }
      inputFields {
        ...InputValue
      }
      interfaces {
        ...TypeRef
      }
      enumValues(includeDeprecated: true) {
        name
        description
        isDeprecated
        deprecationReason
      }
      possibleTypes {
        ...TypeRef
      }
    }

    fragment InputValue on __InputValue {
      name
      description
      type { ...TypeRef }
      defaultValue
    }

    fragment TypeRef on __Type {
      kind
      name
      ofType {
        kind
        name
        ofType {
          kind
          name
          ofType {
            kind
            name
            ofType {
              kind
              name
              ofType {
                kind
                name
                ofType {
                  kind
                  name
                  ofType {
                    kind
                    name
                    ofType {
                      kind
                      name
                      ofType {
                        kind
                        name
                      }
                    }
                  }
                }
              }
            }
          }
        }
      }
    }
`

// The answer to introspectionDocument.
type (
	shownType struct {
		Kind           string       `json:"kind"`
		Name           *string      `json:"name"`
		Description    *string      `json:"description"`
		SpecifiedByURL *string      `json:"specifiedByURL"`
		Fields         []shownField `json:"fields"`
		InputFields    []shownInput `json:"inputFields"`
		Interfaces     []shownType  `json:"interfaces"`
		EnumValues     []shownField `json:"enumValues"`
		PossibleTypes  []shownType  `json:"possibleTypes"`
		OfType         *shownType   `json:"ofType"`
	}
	shownField struct {
		Name              string       `json:"name"`
		Description       *string      `json:"description"`
		Args              []shownInput `json:"args"`
		Type              *shownType   `json:"type"`
		IsDeprecated      bool         `json:"isDeprecated"`
		DeprecationReason *string      `json:"deprecationReason"`
	}
	shownInput struct {
		Name         string    `json:"name"`
		Description  *string   `json:"description"`
		Type         shownType `json:"type"`
		DefaultValue *string   `json:"defaultValue"`
	}
	shownDirective struct {
		Name         string                  `json:"name"`
		Description  *string                 `json:"description"`
		IsRepeatable bool                    `json:"isRepeatable"`
		Locations    []ast.DirectiveLocation `json:"locations"`
		Args         []shownInput            `json:"args"`
	}
	shownSchema struct {
		Description      *string          `json:"description"`
		QueryType        *shownType       `json:"queryType"`
		MutationType     *shownType       `json:"mutationType"`
		SubscriptionType *shownType       `json:"subscriptionType"`
		Types            []shownType      `json:"types"`
		Directives       []shownDirective `json:"directives"`
	}
)

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// typeRef is the type a chain of NON_NULL, LIST and a named type describes.
func (s *shownType) typeRef(t *testing.T) *ast.Type {
	t.Helper()
	require.NotNil(t, s, "a type ends without its name")
	switch s.Kind {
	case "NON_NULL":
		require.Nil(t, s.Name)
		of := s.OfType.typeRef(t)
		require.False(t, of.NonNull, "NON_NULL of NON_NULL")
		of.NonNull = true
		return of
	case "LIST":
		require.Nil(t, s.Name)
		return ast.ListType(s.OfType.typeRef(t), nil)
	}
	require.Nil(t, s.OfType)
	require.NotNil(t, s.Name)
	return ast.NamedType(*s.Name, nil)
}

// value is the value s writes as GraphQL text; nil for none.
func value(t *testing.T, s *string) *ast.Value {
	t.Helper()
	if s == nil {
		return nil
	}
	doc, err := parser.ParseQuery(&ast.Source{Input: "{ f(a: " + *s + ") }"})
	require.NoError(t, err, *s)
	return doc.Operations[0].SelectionSet[0].(*ast.Field).Arguments[0].Value
}

func arguments(t *testing.T, in []shownInput) ast.ArgumentDefinitionList {
	t.Helper()
	require.NotNil(t, in, "args is a list, empty where there are none")
	var out ast.ArgumentDefinitionList
	for _, a := range in {
		out = append(out, &ast.ArgumentDefinition{Name: a.Name, Description: text(a.Description), Type: a.Type.typeRef(t), DefaultValue: value(t, a.DefaultValue)})
	}
	return out
}

// definition is the type s describes. A field that does not apply to its kind is null, and one that does is not.
func (s *shownType) definition(t *testing.T) *ast.Definition {
	t.Helper()
	d := &ast.Definition{Kind: ast.DefinitionKind(s.Kind), Name: text(s.Name), Description: text(s.Description)}
	fielded := d.Kind == ast.Object || d.Kind == ast.Interface
	require.Equal(t, fielded, s.Fields != nil, "%s.fields", d.Name)
	require.Equal(t, fielded, s.Interfaces != nil, "%s.interfaces", d.Name)
	require.Equal(t, d.IsAbstractType(), s.PossibleTypes != nil, "%s.possibleTypes", d.Name)
	require.Equal(t, d.Kind == ast.Enum, s.EnumValues != nil, "%s.enumValues", d.Name)
	require.Equal(t, d.Kind == ast.InputObject, s.InputFields != nil, "%s.inputFields", d.Name)
	require.Nil(t, s.OfType, "%s.ofType", d.Name)
	for _, i := range s.Interfaces {
		d.Interfaces = append(d.Interfaces, text(i.Name))
	}
	for _, f := range s.Fields {
		require.False(t, f.IsDeprecated, f.Name)
		d.Fields = append(d.Fields, &ast.FieldDefinition{Name: f.Name, Description: text(f.Description), Arguments: arguments(t, f.Args), Type: f.Type.typeRef(t)})
	}
	for _, f := range s.InputFields {
		d.Fields = append(d.Fields, &ast.FieldDefinition{Name: f.Name, Description: text(f.Description), Type: f.Type.typeRef(t), DefaultValue: value(t, f.DefaultValue)})
	}
	for _, v := range s.EnumValues {
		require.False(t, v.IsDeprecated, v.Name)
		d.EnumValues = append(d.EnumValues, &ast.EnumValueDefinition{Name: v.Name, Description: text(v.Description)})
	}
	return d
}

func printedArguments(b *strings.Builder, as ast.ArgumentDefinitionList) {
	for _, a := range as {
		fmt.Fprintf(b, "    (%s: %s = %s) %q\n", a.Name, a.Type, a.DefaultValue, a.Description)
	}
}

// printed is all of d that introspection shows, a line for each part. Query's own __schema and __type are no part of it (GraphQL, October 2021, 4).
func printed(d *ast.Definition) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s %q implements %q\n", d.Kind, d.Name, d.Description, strings.Join(d.Interfaces, " "))
	for _, f := range d.Fields {
		if strings.HasPrefix(f.Name, "__") {
			continue
		}
		fmt.Fprintf(&b, "  %s: %s = %s %q\n", f.Name, f.Type, f.DefaultValue, f.Description)
		printedArguments(&b, f.Arguments)
	}
	for _, v := range d.EnumValues {
		fmt.Fprintf(&b, "  %s %q\n", v.Name, v.Description)
	}
	return b.String()
}

func printedDirective(d *ast.DirectiveDefinition) string {
	var b strings.Builder
	fmt.Fprintf(&b, "@%s %q repeatable %v on %v\n", d.Name, d.Description, d.IsRepeatable, d.Locations)
	printedArguments(&b, d.Arguments)
	return b.String()
}

// TestIntrospection_standardDocument: the document every client sends to read a schema is answered, and the schema rebuilt from the answer is the
// one the engine loaded, with the written part where the configuration adds it.
func TestIntrospection_standardDocument(t *testing.T) {
	t.Parallel()
	pin := pinned(t, chainFiles)
	base := &ast.Source{Name: "schema.graphql", Input: gql.SchemaText()}
	for name, sources := range map[string][]*ast.Source{
		"schema":  {base},
		"written": {base, {Name: "written.graphql", Input: gql.WrittenSchemaText()}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			want, err := gqlparser.LoadSchema(sources...)
			require.NoError(t, err)
			sess, err := gql.OpenSession("")
			require.NoError(t, err)
			out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess, Written: len(sources) > 1}, introspectionDocument, gql.JSON)
			require.NoError(t, err)
			var answer struct {
				Data struct {
					Schema shownSchema `json:"__schema"`
				} `json:"data"`
				Errors []json.RawMessage `json:"errors"`
			}
			require.NoError(t, json.Unmarshal([]byte(out), &answer))
			require.Empty(t, answer.Errors)
			got := answer.Data.Schema

			require.Equal(t, want.Description, text(got.Description))
			require.NotNil(t, got.QueryType)
			require.Equal(t, want.Query.Name, text(got.QueryType.Name))
			require.Nil(t, got.MutationType)
			require.Nil(t, got.SubscriptionType)

			require.Len(t, got.Types, len(want.Types))
			for _, s := range got.Types {
				d := want.Types[text(s.Name)]
				require.NotNil(t, d, "the schema has no type %s", text(s.Name))
				require.Equal(t, printed(d), printed(s.definition(t)))
				delete(want.Types, d.Name)
			}
			require.Empty(t, want.Types, "types not answered")

			require.Len(t, got.Directives, len(want.Directives))
			for _, s := range got.Directives {
				d := want.Directives[s.Name]
				require.NotNil(t, d, "the schema has no directive %s", s.Name)
				require.Equal(t, printedDirective(d), printedDirective(&ast.DirectiveDefinition{Name: s.Name, Description: text(s.Description),
					IsRepeatable: s.IsRepeatable, Locations: s.Locations, Arguments: arguments(t, s.Args)}))
				delete(want.Directives, d.Name)
			}
			require.Empty(t, want.Directives, "directives not answered")
		})
	}
}

// TestIntrospection_type: one type is asked by its name, and a name the schema does not have is null, which is no error.
func TestIntrospection_type(t *testing.T) {
	t.Parallel()
	pin := pinned(t, chainFiles)
	schema, err := gqlparser.LoadSchema(&ast.Source{Name: "schema.graphql", Input: gql.SchemaText()})
	require.NoError(t, err)

	out, _ := answered(t, pin, `{ __type(name: "Function") { name kind fields { name type { kind name ofType { name } } } } }`, gql.JSON)
	var answer struct {
		Data struct {
			Type shownType `json:"__type"`
		} `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &answer))
	require.Empty(t, answer.Errors)
	require.Equal(t, "Function", text(answer.Data.Type.Name))
	require.Equal(t, "OBJECT", answer.Data.Type.Kind)
	declared := schema.Types["Function"].Fields
	require.Len(t, answer.Data.Type.Fields, len(declared))
	for i, f := range answer.Data.Type.Fields {
		of := declared[i].Type
		require.Equal(t, declared[i].Name, f.Name)
		switch {
		case of.NonNull:
			require.Equal(t, "NON_NULL", f.Type.Kind, f.Name)
			require.Nil(t, f.Type.Name, f.Name)
			require.Equal(t, of.NamedType, text(f.Type.OfType.Name), "%s: a list has no name", f.Name)
		case of.Elem != nil:
			require.Equal(t, "LIST", f.Type.Kind, f.Name)
			require.Nil(t, f.Type.Name, f.Name)
		default:
			require.Equal(t, string(schema.Types[of.NamedType].Kind), f.Type.Kind, f.Name)
			require.Equal(t, of.NamedType, text(f.Type.Name), f.Name)
			require.Nil(t, f.Type.OfType, f.Name)
		}
	}

	for doc, want := range map[string]string{
		`{ __type(name: "NoSuchType") { name kind } }`: `{"data":{"__type":null}}`,
		`{ __type(name: "") { name } }`:                `{"data":{"__type":null}}`,
		// a wrapping type is no named type
		`{ __type(name: "[Function]") { name } }`:                                      `{"data":{"__type":null}}`,
		`query ($n: String! = "ExitKind") { __type(name: $n) { __typename name } }`:    `{"data":{"__type":{"__typename":"__Type","name":"ExitKind"}}}`,
		`{ __type(name: "__TypeKind") { kind name fields { name } ofType { name } } }`: `{"data":{"__type":{"kind":"ENUM","name":"__TypeKind","fields":null,"ofType":null}}}`,
	} {
		out, _ := answered(t, pin, doc, gql.JSON)
		require.Equal(t, want, out, doc)
	}
}

// TestIntrospection_besideOtherFields: the schema is asked beside the graph in one document, under names of its own and through a fragment, and
// asking it asks nothing of the graph's reader.
func TestIntrospection_besideOtherFields(t *testing.T) {
	t.Parallel()
	pin := pinned(t, chainFiles)
	out, _ := answered(t, pin, `{ __typename functions(named: "F") { total } shape: __schema { __typename queryType { ...named } } ...exits }
		fragment named on __Type { name kind }
		fragment exits on Query { exits: __type(name: "ExitKind") { ...named enumValues { name } } __schema { mutationType { name } } }`, gql.JSON)
	require.Equal(t, `{"data":{"__typename":"Query","functions":{"total":1},`+
		`"shape":{"__typename":"__Schema","queryType":{"name":"Query","kind":"OBJECT"}},`+
		`"exits":{"name":"ExitKind","kind":"ENUM","enumValues":[{"name":"Return"},{"name":"Panic"},{"name":"NoReturn"}]},`+
		`"__schema":{"mutationType":null}}}`, out)

	_, queries := answered(t, pin, introspectionDocument, gql.JSON)
	require.Zero(t, queries)
}

// TestIntrospection_text: the text format answers the same documents.
func TestIntrospection_text(t *testing.T) {
	t.Parallel()
	pin := pinned(t, chainFiles)
	out, _ := answered(t, pin, introspectionDocument, gql.Text)
	require.NotContains(t, out, "error:")
	require.Contains(t, out, "queryType: Query")

	out, _ = answered(t, pin, `{ functions(named: "F") { total } __type(name: "ExitKind") { name kind enumValues { name } ofType { name } } none: __type(name: "NoSuchType") { name } }`, gql.Text)
	require.NotContains(t, out, "error:")
	for _, line := range []string{`__type(name: "ExitKind"): ExitKind`, "  kind: ENUM  ofType: —", "    - NoReturn", `none: __type(name: "NoSuchType") → no answer`} {
		require.True(t, slices.Contains(strings.Split(out, "\n"), line), "no line %q in:\n%s", line, out)
	}
}

// nestedTypes selects, of each type, the types of its fields, and of each of those the types of its fields, rounds times over.
func nestedTypes(rounds int) (fragments string) {
	for i := range rounds {
		next := fmt.Sprintf("...t%d", i+1)
		fragments += fmt.Sprintf(" fragment t%d on __Type { name fields { type { %s ofType { %s ofType { %s ofType { %s } } } } } }", i, next, next, next, next)
	}
	return fragments + fmt.Sprintf(" fragment t%d on __Type { name }", rounds)
}

// TestIntrospection_answerBound: the schema's types lead back to each other, so a short document can ask any number of them, and their lists have no
// pages to end. A document whose introspection passes the answer's bound (Config.AnswerBytes) has no answer there, with an error at the field, and
// the lists beside it are answered as if it had not been asked. The standard document is whole under the same bound.
func TestIntrospection_answerBound(t *testing.T) {
	t.Parallel()
	pin := pinned(t, chainFiles)
	const bound = 8 << 20
	type fieldErr struct {
		Message    string          `json:"message"`
		Path       []any           `json:"path"`
		Extensions json.RawMessage `json:"extensions"`
	}
	run := func(doc string, f gql.Format) (string, gql.Stats) {
		sess, err := gql.OpenSession("")
		require.NoError(t, err)
		var stats gql.Stats
		out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess, AnswerBytes: bound, Stats: &stats}, doc, f)
		require.NoError(t, err)
		return out, stats
	}
	const names = `functions { total rows { name } }`
	all := `{"total":3,"rows":[{"name":"example.com/m.H"},{"name":"example.com/m.G"},{"name":"example.com/m.F"}]}`
	refused := func(doc, data string, paths ...string) {
		t.Helper()
		out, stats := run(doc, gql.JSON)
		require.Less(t, len(out), bound, "%.300s", out)
		var answer struct {
			Data   json.RawMessage `json:"data"`
			Errors []fieldErr      `json:"errors"`
		}
		require.NoError(t, json.Unmarshal([]byte(out), &answer))
		require.Equal(t, data, string(answer.Data))
		require.Len(t, answer.Errors, len(paths))
		for i, p := range paths {
			require.Equal(t, []any{p}, answer.Errors[i].Path)
			require.Contains(t, answer.Errors[i].Message, fmt.Sprintf("%s: ", p))
			require.Contains(t, answer.Errors[i].Message, fmt.Sprintf("%d bytes", bound))
			require.Empty(t, answer.Errors[i].Extensions, "a refusal has no code: the document is to ask less")
		}
		require.Equal(t, len(paths), stats.FieldErrors)
	}
	refused(`{ before: `+names+` __schema { types { ...t0 } } after: `+names+` }`+nestedTypes(4),
		`{"before":`+all+`,"__schema":null,"after":`+all+`}`, "__schema")
	refused(`{ __type(name: "Query") { ...t0 } `+names+` }`+nestedTypes(8), `{"__type":null,"functions":`+all+`}`, "__type")
	// what a document asks of the schema is counted together: the same question under many names is no way past the bound
	refused(`{ a: __schema { types { ...t0 } } b: __schema { types { ...t0 } } }`+nestedTypes(4), `{"a":null,"b":null}`, "a", "b")

	out, _ := run(`{ __schema { types { ...t0 } } `+names+` }`+nestedTypes(4), gql.Text)
	require.Contains(t, out, "__schema → no answer")
	require.Contains(t, out, "example.com/m.H")

	whole, _ := answered(t, pin, introspectionDocument, gql.JSON)
	out, stats := run(introspectionDocument, gql.JSON)
	require.Equal(t, whole, out)
	require.Zero(t, stats.FieldErrors)
}

// TestAnswerOfSchema: a document whose operation asks the schema alone is answered without a generation, exactly as Run answers it on one, and so is
// one that asks it wrongly. What is asked is what the operation chosen, the fragments, the values and the directives make it.
func TestAnswerOfSchema(t *testing.T) {
	t.Parallel()
	pin := pinned(t, chainFiles)
	values := func(operation, variables string) *gql.Request {
		return &gql.Request{Operation: operation, Variables: json.RawMessage(variables)}
	}
	const (
		two         = `query Shape { __schema { queryType { name } } } query Code { overview { functions } }`
		conditional = `query($code: Boolean = false) { __typename overview @include(if: $code) { functions } ... @include(if: $code) { files { total } } }`
		throughOne  = `{ ...a } fragment a on Query { ...b ... on Query { __typename } } fragment b on Query { __type(name: "ExitKind") { kind } `
	)
	for _, tt := range []struct {
		name     string
		document string
		request  *gql.Request
		answered bool
		data     string // of one that is answered; "" for one that is refused
	}{
		{name: "the standard document", document: introspectionDocument, answered: true, data: `{"data":{"__schema":{`},
		{name: "the name alone", document: `{ __typename }`, answered: true, data: `{"data":{"__typename":"Query"}}`},
		{name: "a type under another name", document: `query($n: String!) { functions: __type(name: $n) { name } }`, request: values("", `{"n":"FunctionList"}`),
			answered: true, data: `{"data":{"functions":{"name":"FunctionList"}}}`},
		{name: "a type there is not", document: `{ __type(name: "NoSuchType") { name } }`, answered: true, data: `{"data":{"__type":null}}`},
		{name: "the operation chosen", document: two, request: values("Shape", ""), answered: true, data: `{"data":{"__schema":{"queryType":{"name":"Query"}}}}`},
		{name: "fragments", document: throughOne + `}`, answered: true, data: `{"data":{"__type":{"kind":"ENUM"},"__typename":"Query"}}`},
		{name: "the rest left out", document: conditional, answered: true, data: `{"data":{"__typename":"Query"}}`},
		{name: "everything left out", document: `{ overview @skip(if: true) { functions } }`, answered: true, data: `{"data":{}}`},
		{name: "a field no type has", document: `{ __schema { nothing } }`, answered: true},
		{name: "an argument that is missing", document: `{ ...a } fragment a on Query { __type { name } }`, answered: true},
		{name: "a value that is missing", document: `query($n: String!) { __type(name: $n) { name } }`, request: values("", ""), answered: true},
		{name: "a fragment within itself", document: `{ ...a } fragment a on Query { __typename ...a }`, answered: true},

		{name: "beside a field of the graph", document: `{ __schema { queryType { name } } overview { functions } }`},
		{name: "a field of the graph under the schema's name", document: `{ __typename: overview { functions } }`},
		{name: "the schema's name in a value", document: `{ functions(named: "__schema") { total } }`},
		{name: "the other operation", document: two, request: values("Code", "")},
		{name: "a field of the graph in a fragment", document: throughOne + ` overview { functions } }`},
		{name: "the rest asked", document: conditional, request: values("", `{"code":true}`)},
		{name: "refused, beside a field of the graph", document: `{ __schema { nothing } overview { functions } }`},
		{name: "refused, a fragment there is not", document: `{ __typename ...a }`},
		{name: "several operations and none chosen", document: two, request: values("", "")},
		{name: "an operation there is not", document: two, request: values("Third", "")},
		{name: "a mutation", document: `mutation { __typename }`},
		{name: "no GraphQL", document: `{ __schema { `},
	} {
		for _, format := range []gql.Format{gql.JSON, gql.Text} {
			got, answered, err := gql.AnswerOfSchema(context.Background(), tt.document, tt.request, 0, format)
			require.Equal(t, tt.answered, answered, "%s: %v", tt.name, err)
			if !tt.answered {
				require.NoError(t, err, tt.name)
				require.Empty(t, got, tt.name)
				continue
			}
			sess, serr := gql.OpenSession("")
			require.NoError(t, serr)
			want, werr := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess, Request: tt.request}, tt.document, format)
			require.Equal(t, want, got, tt.name)
			require.Equal(t, werr, err, tt.name)
			if tt.data == "" {
				require.ErrorIs(t, err, gql.ErrInvalid, tt.name)
			} else if format == gql.JSON {
				require.Contains(t, got, tt.data, tt.name)
			}
		}
	}
}

// TestAnswerOfSchema_bound: a description past the bound has no answer here, whole or in part, whichever field passes it; under it, one has.
func TestAnswerOfSchema_bound(t *testing.T) {
	t.Parallel()
	const bound = 8 << 20
	for document, answered := range map[string]bool{
		introspectionDocument:                               true,
		`{ __schema { types { ...t0 } } }` + nestedTypes(4): false,
		`{ __typename __type(name: "Int") { name } __schema { types { ...t0 } } }` + nestedTypes(4): false,
	} {
		got, ok, err := gql.AnswerOfSchema(context.Background(), document, nil, bound, gql.JSON)
		require.NoError(t, err)
		require.Equal(t, answered, ok, "%.80s", document)
		require.Equal(t, answered, got != "", "%.80s", document)
	}
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	_, ok, err := gql.AnswerOfSchema(ended, introspectionDocument, nil, bound, gql.JSON)
	require.ErrorIs(t, err, context.Canceled)
	require.False(t, ok)
}
