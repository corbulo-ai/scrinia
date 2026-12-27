package memgraph

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
)

// The shapes a written query's JSON values take, as a refusal names them: the shape a field expects and the one it
// was given, with how the expected one is written.

// listShape refuses a value of field that is neither a list nor a reference, saying the shape a list is written in
// (and, for a field a name predicate also reads, how a pattern is matched instead).
func (s scope) listShape(raw json.RawMessage, field string) error {
	t := bytes.TrimSpace(raw)
	if _, ref := refOf(raw); len(t) == 0 || t[0] == '[' || ref || string(t) == "null" {
		return nil
	}
	hint := ""
	if _, ok := nameSources[field]; ok {
		hint = fmt.Sprintf(`; a pattern is matched by "name": {"of": %q, "match": "regex", "text": "…"}`, field)
	}
	return s.errf(`%s: a list expected, got %s; write "%s": ["…", "…"]%s`, field, jsonShape(raw), field, hint)
}

// jsonShape names the kind of JSON value raw holds.
func jsonShape(raw json.RawMessage) string {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 {
		return "nothing"
	}
	switch t[0] {
	case '{':
		return "an object"
	case '[':
		return "a list"
	case '"':
		return "a string"
	case 't', 'f':
		return "a boolean"
	case 'n':
		return "null"
	}
	return "a number"
}

// fieldShape names the JSON value a field of Go type t is written as.
func fieldShape(t reflect.Type) string {
	switch t.Kind() {
	case reflect.String:
		return "a string"
	case reflect.Bool:
		return "a boolean"
	case reflect.Slice, reflect.Array:
		if t == reflect.TypeFor[json.RawMessage]() {
			return "a JSON value"
		}
		return "a list"
	case reflect.Struct, reflect.Map, reflect.Pointer:
		return "an object"
	}
	return "a number"
}

// vocabNames are a vocabulary's names, sorted and listed, as an unknown name's refusal gives them.
func vocabNames[T any](voc map[string]T) string {
	return strings.Join(slices.Sorted(maps.Keys(voc)), ", ")
}

// predHint is what a node predicate that does not decode is written as: an object of fields, which the schema lists
// per kind.
func predHint(raw json.RawMessage, err error) string {
	switch {
	case jsonShape(raw) != "an object":
		return `; it is an object of fields, e.g. {"ops": ["Call"], "repo": "yes"}`
	case strings.Contains(err.Error(), "unknown field"):
		return "; schema lists the fields each kind carries"
	}
	return ""
}
