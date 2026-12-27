package gql

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
	"github.com/vektah/gqlparser/v2/validator"
)

// Request is what a client sends beside its document (the GraphQL over HTTP request's operationName and variables).
type Request struct {
	// Operation is the name of the operation to answer; "" is the document's only one.
	Operation string
	// Variables is a JSON object, the variables' values by name; empty or null gives none.
	Variables json.RawMessage
}

// operation is the one operation of doc that r asks; a document sent without a request holds one.
func (r *Request) operation(doc *ast.QueryDocument) (*ast.OperationDefinition, *gqlerror.Error) {
	ops := doc.Operations
	if r != nil {
		names := make([]string, len(ops))
		for i, op := range ops {
			names[i] = op.Name
		}
		switch {
		case r.Operation != "":
			op := ops.ForName(r.Operation)
			if op == nil {
				return nil, gqlerror.Errorf("The document has no operation %s; its operations: %s.", shown(r.Operation), orNone(strings.Join(names, ", ")))
			}
			ops = ast.OperationList{op}
		case len(ops) > 1:
			return nil, gqlerror.Errorf("The document has several operations: %s. Name the one to answer (operationName).", strings.Join(names, ", "))
		}
	}
	if len(ops) != 1 || ops[0].Operation != ast.Query {
		return nil, gqlerror.Errorf("a document holds one query operation")
	}
	return ops[0], nil
}

func orNone(names string) string {
	if names == "" {
		return "none with a name"
	}
	return names
}

// variables are the values r gives, by name. A name the operation does not declare is no error (GraphQL, October 2021, 6.1.2).
func (r *Request) variables() (map[string]any, *gqlerror.Error) {
	if r == nil || len(r.Variables) == 0 {
		return nil, nil
	}
	var given map[string]any
	dec := json.NewDecoder(bytes.NewReader(r.Variables))
	dec.UseNumber() // a number is read by the type of its variable
	if err := dec.Decode(&given); err != nil {
		return nil, gqlerror.Errorf("The variables are no JSON object.")
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, gqlerror.Errorf("The variables are no JSON object.")
	}
	return given, nil
}

// variableGiven is value, given for variable v of op, as the document would write it, or why it is none of v's type. validator.VariableValues says
// where null may stand, which members an input object needs and which it has; of a scalar and an enum it takes more than the specification does
// (1.5 and "1" for an Int, a number for a String, an enum's name in any case), so those are settled first (coerced).
func variableGiven(schema *ast.Schema, op *ast.OperationDefinition, v *ast.VariableDefinition, value any) (*ast.Value, *gqlerror.Error) {
	value, wrong := coerced(schema, v.Type, value, nil)
	if wrong == nil {
		alone := *op
		alone.VariableDefinitions = ast.VariableDefinitionList{v}
		if _, err := validator.VariableValues(schema, &alone, map[string]any{v.Variable: value}); err != nil {
			if !errors.As(err, &wrong) {
				wrong = gqlerror.Wrap(err)
			}
			if len(wrong.Path) >= 2 {
				wrong.Path = wrong.Path[2:] // the validator's begins "variable", then the variable's name
			}
		}
	}
	if wrong != nil {
		at := ""
		if len(wrong.Path) > 0 {
			at = " at " + pathWithin(wrong.Path)
		}
		return nil, gqlerror.ErrorPosf(v.Position, `Variable "$%s" of type "%s" is refused%s: %s.`, v.Variable, v.Type.String(), at, wrong.Message)
	}
	return written(schema, v.Type, value, v.Position), nil
}

// coerced is the JSON value v as a value of type t (GraphQL, October 2021, 3.5 to 3.12): one value given for a list is a list of it, a number is
// an int64 or a float64, an ID is text. Null, a member that is missing and one that is unknown are left for validator.VariableValues.
func coerced(schema *ast.Schema, t *ast.Type, v any, path ast.Path) (any, *gqlerror.Error) {
	if v == nil {
		return nil, nil
	}
	below := func(e ast.PathElement) ast.Path { return append(path[:len(path):len(path)], e) }
	if t.Elem != nil {
		vs, ok := v.([]any)
		if !ok {
			one, err := coerced(schema, t.Elem, v, path)
			return []any{one}, err
		}
		out := make([]any, len(vs))
		for i, x := range vs {
			if x == nil && t.Elem.Elem != nil { // validator.VariableValues panics on it; no input of the graph's schema is a list of lists
				return nil, gqlerror.ErrorPathf(below(ast.PathIndex(i)), "null is not taken for a list within a list")
			}
			var err *gqlerror.Error
			if out[i], err = coerced(schema, t.Elem, x, below(ast.PathIndex(i))); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	wrong := gqlerror.ErrorPathf(path, "%s is no %s", shown(v), t.NamedType)
	def := schema.Types[t.NamedType]
	switch def.Kind {
	case ast.InputObject:
		members, ok := v.(map[string]any)
		if !ok {
			return nil, wrong
		}
		out := make(map[string]any, len(members))
		for name, x := range members {
			out[name] = x
			if f := def.Fields.ForName(name); f != nil {
				var err *gqlerror.Error
				if out[name], err = coerced(schema, f.Type, x, below(ast.PathName(name))); err != nil {
					return nil, err
				}
			}
		}
		return out, nil
	case ast.Enum:
		if name, ok := v.(string); ok && def.EnumValues.ForName(name) != nil {
			return name, nil
		}
		return nil, wrong
	}
	if x, ok := scalar(t.NamedType, v); ok {
		return x, nil
	}
	return nil, wrong
}

// scalar is the JSON value v as a value of the scalar type named, and whether it is one.
func scalar(typ string, v any) (any, bool) {
	switch x := v.(type) {
	case string:
		return x, typ == "String" || typ == "ID"
	case bool:
		return x, typ == "Boolean"
	case json.Number:
		whole, wholeErr := x.Int64()
		f, err := x.Float64()
		switch typ {
		case "Int": // of 32 bits; JSON writes a whole number as 7.0 too
			return int64(f), err == nil && f == math.Trunc(f) && f >= math.MinInt32 && f <= math.MaxInt32
		case "Float":
			if wholeErr == nil {
				return whole, true
			}
			return f, err == nil
		case "ID":
			return x.String(), wholeErr == nil
		}
	}
	return nil, false
}

// written is v, a value coerced for type t, as a document writes it.
func written(schema *ast.Schema, t *ast.Type, v any, at *ast.Position) *ast.Value {
	out := &ast.Value{Position: at, Definition: schema.Types[t.Name()], ExpectedType: t}
	switch x := v.(type) {
	case nil:
		out.Kind, out.Raw = ast.NullValue, "null"
	case []any:
		out.Kind = ast.ListValue
		for _, e := range x {
			out.Children = append(out.Children, &ast.ChildValue{Value: written(schema, t.Elem, e, at), Position: at})
		}
	case map[string]any:
		out.Kind = ast.ObjectValue
		for _, f := range out.Definition.Fields {
			if m, ok := x[f.Name]; ok {
				out.Children = append(out.Children, &ast.ChildValue{Name: f.Name, Value: written(schema, f.Type, m, at), Position: at})
			}
		}
	case bool:
		out.Kind, out.Raw = ast.BooleanValue, strconv.FormatBool(x)
	case int64:
		out.Kind, out.Raw = ast.IntValue, strconv.FormatInt(x, 10)
	case float64:
		out.Kind, out.Raw = ast.FloatValue, strconv.FormatFloat(x, 'g', -1, 64)
	case string:
		out.Kind, out.Raw = ast.StringValue, x
		if out.Definition.Kind == ast.Enum {
			out.Kind = ast.EnumValue
		}
	}
	return out
}

// excerptRunes is how much of what a client sent an error repeats: enough to know it by.
const excerptRunes = 40

func excerpt(s string) string {
	n := 0
	for i := range s {
		if n == excerptRunes {
			return s[:i] + "…"
		}
		n++
	}
	return s
}

// shown is an excerpt of v as JSON.
func shown(v any) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "the value" // v was decoded from JSON, so it is written as JSON
	}
	return excerpt(strings.TrimSuffix(b.String(), "\n"))
}

// pathWithin is where in a variable's value an error is: "below.kinds[1]".
func pathWithin(path ast.Path) string {
	var b strings.Builder
	for _, e := range path {
		switch e := e.(type) {
		case ast.PathIndex:
			fmt.Fprintf(&b, "[%d]", int(e))
		case ast.PathName:
			if b.Len() > 0 {
				b.WriteString(".")
			}
			b.WriteString(excerpt(string(e)))
		}
	}
	return b.String()
}
