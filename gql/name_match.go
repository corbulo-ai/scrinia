package gql

import (
	"regexp"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

// How a name asked is compared with the full names the graph holds (schema NameMatch). The names of a field with a
// match argument, or of an input with a match field, are marked with their comparison as the field's arguments are
// read (markNames), so it goes with the name through every recipe made of it; nameRegex and anyRegex read it. A name
// with no mark is compared as EndsWith.
//
// A full name may start with the language of a library ("java:java.io.File.delete()"), which no name needs to say,
// and may end with its parameter types: a name asked without "(" is compared with the name before them, except under
// Exact, one asked with "(" with the types too.

// The marks. They are control characters: no name of a source holds one.
const (
	markContains = "\x01"
	markStarts   = "\x02"
	markExact    = "\x03"
)

var nameMarks = map[string]string{"Contains": markContains, "StartsWith": markStarts, "EndsWith": "", "Exact": markExact}

// nameArgs are the arguments, and the fields of inputs, that name functions, types or fields.
var nameArgs = []string{"named", "name", "calls", "notCalls", "reads", "notReads", "passedTo", "implements", "callee", "field", "owner", "of"}

const (
	langPrefix = `^[a-z+]+:`  // the language of a library a full name starts with
	paramTypes = `(\(.*\))?$` // the parameter types a full name ends with
	// beforeTypes: a full name up to a place that is not in its parameter types. A parenthesis that the name goes on
	// after ("(anonymous namespace)::f") is no parameter list.
	beforeTypes = `^([^(]|\([^()]*\)[.:>])*`
)

// markNames marks the names among args, the arguments of f: as its match says, or where none is given as Contains
// in what finds and lists, and as EndsWith where a match decides a verdict or leaves rows out, and in function(name:).
func (e *Engine) markNames(f *ast.Field, args map[string]any) {
	if f.Definition == nil {
		return
	}
	verdict := f.Name == "then" || f.Name == "happensBefore" || f.Name == "function"
	matched := f.Definition.Arguments.ForName("match") != nil
	for _, d := range f.Definition.Arguments {
		if matched && d.Type.Name() == "String" && slices.Contains(nameArgs, d.Name) {
			mark(args, d.Name, verdict || d.Name == "notCalls" || d.Name == "notReads")
		}
		in := e.schema.Types[d.Type.Name()]
		m, ok := args[d.Name].(map[string]any)
		if !ok || in == nil || in.Fields.ForName("match") == nil {
			continue
		}
		for _, x := range in.Fields {
			if x.Type.Name() == "String" && slices.Contains(nameArgs, x.Name) {
				mark(m, x.Name, in.Name != "OpMatch")
			}
		}
	}
}

// mark marks the names args gives as arg; with ends they are compared as EndsWith where args gives no match, else as
// Contains.
func mark(args map[string]any, arg string, ends bool) {
	given, _ := args["match"].(string)
	m := nameMarks[given]
	if given == "" && !ends {
		m = markContains
	}
	switch v := args[arg].(type) {
	case string:
		if v != "" {
			args[arg] = m + v
		}
	case []any:
		marked := slices.Clone(v)
		for i, x := range marked {
			if s, ok := x.(string); ok {
				marked[i] = m + s
			}
		}
		args[arg] = marked
	}
}

// askedName is name as it was asked, and its mark.
func askedName(name string) (text, mark string) {
	if name == "" {
		return "", ""
	}
	switch first := name[:1]; first {
	case markContains, markStarts, markExact:
		return name[1:], first
	}
	return name, ""
}

// oneOfNames are the names of a text that gives several, "a|b", each with the mark of the text.
func oneOfNames(names string) []string {
	text, mark := askedName(names)
	out := strings.Split(text, "|")
	for i := range out {
		out[i] = mark + out[i]
	}
	return out
}

// nameStart and nameEnd are what stands before and after the pattern of a name in the expression of the full names it
// means; whole is the name's text.
func nameStart(mark, whole string) string {
	switch mark {
	case markContains:
		if typed(whole) {
			return ""
		}
		return beforeTypes
	case markStarts, markExact:
		return `(^|` + langPrefix + `)`
	}
	return `(^|` + langPrefix + `|[/.])`
}

func nameEnd(mark, whole string) string {
	switch {
	case mark == markContains || mark == markStarts:
		return ""
	case mark == markExact || typed(whole):
		return "$"
	}
	return paramTypes
}

// typed reports whether a name asked says parameter types.
func typed(name string) bool { return strings.ContainsAny(name, "()") }

// nameRegex is the expression of the full names that name means.
func nameRegex(name string) string {
	text, mark := askedName(name)
	re := nameStart(mark, text) + namePattern(text, mark) + nameEnd(mark, text)
	if bare, ok := withoutOwner(text, mark); ok {
		re += `|^(` + langPrefix[1:] + `)?` + pattern(bare) + nameEnd(mark, bare)
	}
	return re
}

// withoutOwner is what follows "*." or "." at the start of a name: whoever asks for a method of any owner asks for the calls too of which
// the owner is not known, whose callee has the method's name alone (x.find_by of an x without a type). ok is false for other names.
func withoutOwner(text, mark string) (bare string, ok bool) {
	if mark == markExact {
		return "", false
	}
	bare = strings.TrimPrefix(strings.TrimPrefix(text, "*"), ".")
	return bare, bare != "" && strings.HasSuffix(text, "."+bare)
}

// anyRegex is nameRegex of any of names; one marked exactName is a whole name.
func anyRegex(names []string) string {
	var ends, whole, alts []string
	for _, n := range names {
		if x, ok := strings.CutPrefix(n, exactName); ok {
			whole = append(whole, regexp.QuoteMeta(x))
			continue
		}
		if text, mark := askedName(n); mark == "" && !typed(text) {
			if bare, ok := withoutOwner(text, mark); ok {
				ends = append(ends, pattern(bare))
			}
			ends = append(ends, pattern(text)) // the names stored questions ask: one expression, whose endings are looked up
			continue
		}
		alts = append(alts, nameRegex(n))
	}
	if len(ends) > 0 {
		alts = append(alts, nameStart("", "")+`(`+strings.Join(ends, "|")+`)`+nameEnd("", ""))
	}
	if len(whole) > 0 {
		alts = append(alts, `^(`+strings.Join(whole, "|")+`)$`)
	}
	return strings.Join(alts, "|")
}

// membersRegex is the expression of the fields and variables of the types that name means.
func membersRegex(name string) string {
	text, mark := askedName(name)
	between := ""
	if mark == markContains || mark == markStarts {
		between = `.*`
	}
	return nameStart(mark, text) + namePattern(text, mark) + between + `\.[^/]*$`
}

// memberOf splits a name asked, without its mark, at the function's own name: "a.T" and "f(x.Y)" of "a.T.f(x.Y)".
// ok is false where it names no type.
func memberOf(text string) (of, member string, ok bool) {
	name, _, _ := strings.Cut(text, "(")
	at := strings.LastIndexByte(name, '.')
	if at <= 0 {
		return "", text, false
	}
	return text[:at], text[at+1:], true
}

// namePattern is the text of a name as an expression: "*" is any text of one path element, except under Exact.
func namePattern(text, mark string) string {
	if mark == markExact {
		return regexp.QuoteMeta(text)
	}
	return pattern(text)
}

func pattern(name string) string {
	return strings.ReplaceAll(regexp.QuoteMeta(name), `\*`, `[^/]*`)
}
