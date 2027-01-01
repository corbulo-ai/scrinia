package gql

import (
	"regexp"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

// textArgs are the arguments, and the fields of inputs, that say what a value is as the code writes it. Without a match such a text is the
// whole value; with one it is compared as that says, character by character: "*" and "." are themselves, as texts hold both.
var textArgs = []string{"literal", "value"}

// holding asks with w for the value that a gives as arg: as it is (attribute attr), or by a part or in any case (name source of). preds
// are the predicates on names w has besides; they are set with it.
func holding(w when, a map[string]any, arg, attr, of string, preds ...map[string]any) error {
	if err := caseOf(a, arg); err != nil {
		return err
	}
	text, given := a[arg].(string) // an empty one is a value too
	match, _ := a["match"].(string)
	switch {
	case !given:
	case (match == "" || match == "Exact") && !boolArg(a, "ignoreCase"):
		w[attr] = []any{literalValue(text)}
	default:
		preds = append(preds, nameOf(of, textRegex(text, match, boolArg(a, "ignoreCase"))))
	}
	names(w, preds...)
	return nil
}

// caseOf refuses an ignoreCase with no text of arg that it could be about.
func caseOf(a map[string]any, arg string) error {
	if _, given := a[arg].(string); boolArg(a, "ignoreCase") && !given {
		return refuse("ignoreCase is about %s, and none is given; names are compared in their case", arg)
	}
	return nil
}

// textRegex is the expression of the values that text means under match.
func textRegex(text, match string, anyCase bool) string {
	start, end, flags := "^", "$", "(?s)"
	switch match {
	case "Contains":
		start, end = "", ""
	case "StartsWith":
		end = ""
	case "EndsWith":
		start = ""
	}
	if anyCase {
		flags = "(?si)"
	}
	return flags + start + regexp.QuoteMeta(text) + end
}

// matchApplies refuses a match that stands beside nothing it is about: it would be dropped, and the answer read as one that it
// narrowed. An argument that is there and empty counts, as a stored question has one.
func (e *Engine) matchApplies(f *ast.Field) error {
	if f.Definition == nil {
		return nil
	}
	compared := func(n string) bool { return slices.Contains(nameArgs, n) || slices.Contains(textArgs, n) }
	said := func(of string, has func(string) bool, known []string) error {
		if !has("match") || slices.ContainsFunc(known, has) {
			return nil
		}
		return refuse("%s: match says how a name or a text is compared, and none is given; it goes with %s", of, strings.Join(known, ", "))
	}
	var known []string
	for _, d := range f.Definition.Arguments {
		if compared(d.Name) && d.Type.Name() == "String" {
			known = append(known, d.Name)
		}
		in, given := e.schema.Types[d.Type.Name()], f.Arguments.ForName(d.Name)
		if in == nil || given == nil || given.Value == nil || given.Value.Kind != ast.ObjectValue || in.Fields.ForName("match") == nil {
			continue
		}
		var of []string
		for _, x := range in.Fields {
			if compared(x.Name) && x.Type.Name() == "String" {
				of = append(of, x.Name)
			}
		}
		if err := said(f.Name+"("+d.Name+":)", func(n string) bool { return given.Value.Children.ForName(n) != nil }, of); err != nil {
			return err
		}
	}
	if f.Definition.Arguments.ForName("match") == nil {
		return nil
	}
	return said(f.Name, func(n string) bool { return f.Arguments.ForName(n) != nil }, known)
}
