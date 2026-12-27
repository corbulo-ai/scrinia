package record

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A field the record does not have, and data after a record, are errors: nothing a rule file says is ignored.
func TestDecode_strict(t *testing.T) {
	recs, err := Decode(strings.NewReader("{\"pkg\": \"p\", \"name\": \"F\"}\n\n{\"pkg\": \"p\", \"name\": \"G\"}\n"))
	require.NoError(t, err)
	require.Len(t, recs, 2)
	_, err = Decode(strings.NewReader("{\"pkg\": \"p\", \"name\": \"F\"}\n{\"pkg\": \"p\", \"name\": \"G\", \"when\": []}\n"))
	require.ErrorContains(t, err, `line 2: json: unknown field "when"`)
	_, err = Line([]byte(`{"pkg": "p", "name": "F"} {}`))
	require.ErrorContains(t, err, "trailing data")
}

// Convert states exactly what the record states: a complete rule writing memory with no source keeps the write and
// gains no flow; a never-returning rule gets no exit kind it does not state; a callback is converted as written.
func TestConvert_statesOnlyTheRecord(t *testing.T) {
	rec, err := Line([]byte(`{"pkg": "example.com/lib", "recv": "Buf", "name": "Reset", "module": "example.com/lib",
		"versions": {"min": "v1.0.0", "max": "v1.0.0"}, "summary": {"params": 1, "results": 0, "complete": true,
		"writes": [{"kind": "recv"}], "no_return": true, "callbacks": [{"function": {"kind": "arg", "index": 0}}]},
		"labels": ["TimeRead"], "sources": ["a", "b"]}`))
	require.NoError(t, err)
	e, err := Convert(rec)
	require.NoError(t, err)
	require.Equal(t, c.M("example.com/lib", "Buf", "Reset"), e.Callee)
	require.Equal(t, "a; b", e.Source)
	require.Equal(t, c.Versions{Min: "v1.0.0", Max: "v1.0.0"}, e.Versions)
	require.Equal(t, []model.LabelKind{model.LabelTimeRead}, e.Labels)
	require.Equal(t, []c.Endpoint{c.Recv()}, e.Summary.Writes)
	require.Empty(t, e.Summary.Flows)
	require.Equal(t, model.LeaveInvalid, e.Exit)
	require.Equal(t, []c.Callback{{Function: c.Arg(0), When: c.WhenEach}}, e.Summary.Callbacks)
	rec.Labels = []string{"no_such_label"}
	_, err = Convert(rec)
	require.ErrorContains(t, err, `label "no_such_label"`)
}

func TestKnown(t *testing.T) {
	require.True(t, Known("how", "copy"))
	require.False(t, Known("how", "moved"))
	require.False(t, Known("colour", "copy"))
}

// convert puts a record's fields onto the catalogue fields they name: an interface method's contract, a
// never-returning callee's exit, operand roles, a configuration read, an aliased, a bound and a maybe-nil result.
func TestConvert_contractExitRolesConfigResults(t *testing.T) {
	rec, err := Line([]byte(`{"pkg": "example.com/db", "recv": "Querier", "name": "Query", "contract": true,
		"summary": {"params": 3, "variadic": true, "results": 3, "no_return": false,
		"result": [{"slot": 0, "alias": {"kind": "recv"}}, {"slot": 1, "bound": 0}, {"slot": 2, "nil": "maybe"}]},
		"roles": [{"role": "query", "at": {"kind": "arg", "index": 1}}, {"role": "query_param", "at": {"kind": "arg", "index": 2}}],
		"roles_complete": true, "roles_variadic": true,
		"config": [{"kind": "env", "path": {"kind": "arg", "index": 0}, "default": ".env", "source": "Env"}],
		"labels": ["Store"], "sources": ["s"]}`))
	require.NoError(t, err)
	e, err := Convert(rec)
	require.NoError(t, err)
	require.True(t, e.Contract)
	require.Equal(t, []c.OperandRole{{Role: model.EffectQuery, At: c.Arg(1)}, {Role: model.EffectQueryParam, At: c.Arg(2)}}, e.Roles)
	require.True(t, e.RolesComplete)
	require.True(t, e.RolesVariadic)
	path := c.Arg(0)
	require.Equal(t, []c.Wiring{{Kind: c.WireConfigEnv, Path: &path, Default: ".env", Source: model.InputEnv}}, e.Wiring)
	recv, zero := c.Recv(), uint8(0)
	require.Equal(t, []c.Result{{Slot: 0, Alias: &recv}, {Slot: 1, Bound: &zero}, {Slot: 2, Nil: c.NilMaybe}}, e.Summary.Results)

	exit, err := Line([]byte(`{"pkg": "example.com/log", "name": "Fatal", "exit": "hook", "summary": {"params": 1, "results": 0, "no_return": true}, "sources": ["s"]}`))
	require.NoError(t, err)
	e, err = Convert(exit)
	require.NoError(t, err)
	require.Equal(t, model.LeaveHook, e.Exit)

	for field, bad := range map[string]string{
		`exit "leap"`:                `"exit": "leap"`,
		`role "colour"`:              `"roles": [{"role": "colour", "at": {"kind": "arg"}}]`,
		`configuration kind "route"`: `"config": [{"kind": "route"}]`,
		`input source "Moon"`:        `"config": [{"kind": "env", "source": "Moon"}]`,
		`nil contract "sometimes"`:   `"summary": {"result": [{"slot": 0, "nil": "sometimes"}]}`,
		`endpoint kind "global"`:     `"summary": {"result": [{"slot": 0, "alias": {"kind": "global"}}]}`,
		"a tag line is a tag rule":   `"tag": {"key": "env", "config": "env"}`,
	} {
		r, err := Line([]byte(`{"pkg": "p", "name": "F", ` + bad + `, "sources": ["s"]}`))
		require.NoError(t, err, field)
		_, err = Convert(r)
		require.ErrorContains(t, err, field)
	}
}

// A tag line converts to a tag rule keyed by its key; it states a format or a configuration source, never both,
// and nothing a callee's rule states.
func TestConvertTag(t *testing.T) {
	rec, err := Line([]byte(`{"tag": {"key": "envconfig", "role": "name", "config": "env"}, "module": "github.com/kelseyhightower/envconfig",
		"versions": {"min": "v1.4.0", "max": "v1.4.0"}, "sources": ["s"]}`))
	require.NoError(t, err)
	tr, err := ConvertTag(rec)
	require.NoError(t, err)
	require.Equal(t, c.TagRule{Key: "envconfig", Role: model.TagName, Config: model.ConfigEnv, Source: "s"}, tr)
	for want, line := range map[string]string{
		"exactly one of format and config":  `{"tag": {"key": "k", "format": "json", "config": "env"}}`,
		"exactly one of format and config ": `{"tag": {"key": "k"}}`,
		"a tag line names its key":          `{"tag": {"format": "json"}}`,
		`tag role "colour"`:                 `{"tag": {"key": "k", "role": "colour", "format": "json"}}`,
		`tag format "csv"`:                  `{"tag": {"key": "k", "format": "csv"}}`,
		"states a tag key's meaning only":   `{"pkg": "p", "name": "F", "tag": {"key": "k", "format": "json"}}`,
		"not a tag line":                    `{"pkg": "p", "name": "F"}`,
	} {
		r, err := Line([]byte(line))
		require.NoError(t, err, want)
		_, err = ConvertTag(r)
		require.ErrorContains(t, err, strings.TrimSpace(want))
	}
}

// A cell line converts into the cell it declares, a real field with its owner; a callee's rule converts no cell
// line, a cell line states nothing else, a real field is never element-like, and a result contract keeps its cell.
func TestConvertCell(t *testing.T) {
	rec, err := Line([]byte(`{"cell": {"name": "core.option::Option#some", "field": {"pkg": "core", "type": "option::Option.Some", "name": "0"}},
		"module": "std", "versions": {"min": "1.99.1", "max": "1.99.1"}, "sources": ["core@1.99.1 core/src/option.rs:598-606: Some(T)"]}`))
	require.NoError(t, err)
	cl, err := ConvertCell(rec)
	require.NoError(t, err)
	require.Equal(t, c.Cell{Name: "core.option::Option#some", Source: "core@1.99.1 core/src/option.rs:598-606: Some(T)",
		Field: &c.FieldRef{Pkg: "core", Type: "option::Option.Some", Name: "0"}}, cl)
	_, err = Convert(rec)
	require.ErrorContains(t, err, "ConvertCell converts it")
	for _, tt := range []struct{ line, want string }{
		{`{"cell": {"name": "core.option::Option#some"}, "pkg": "core"}`, "declares a cell only"},
		{`{"cell": {"name": "Option#some"}}`, "is not <package>.<Type>#<cell>"},
		{`{"cell": {"name": "core.Option#some", "element": true, "field": {"pkg": "core", "type": "Option.Some", "name": "0"}}}`, "never element-like"},
		{`{"cell": {"name": "core.Option#some", "field": {"pkg": "core", "name": "0"}}}`, "names its package, type and name"},
	} {
		r, err := Line([]byte(tt.line))
		require.NoError(t, err)
		_, err = ConvertCell(r)
		require.ErrorContains(t, err, tt.want, tt.line)
	}
	rec, err = Line([]byte(`{"pkg": "std", "recv": "M", "name": "lock", "summary": {"params": 0, "results": 1,
		"result": [{"slot": 0, "cell": "core.result::Result#ok", "alias": {"kind": "recv"}}]}}`))
	require.NoError(t, err)
	e, err := Convert(rec)
	require.NoError(t, err)
	require.Equal(t, []c.Result{{Slot: 0, Cell: "core.result::Result#ok", Alias: &c.Endpoint{Kind: model.PositionReceiver}}}, e.Summary.Results)
}

// TestConvertCellForms: a depth on a cell below an input, a result that points at a cell, a shared-object result
// (catalog.Endpoint.Depth, Result.Points, Result.Shared) convert as written.
func TestConvertCellForms(t *testing.T) {
	rec, err := Line([]byte(`{"pkg": "std", "recv": "G", "name": "deref", "summary": {"params": 0, "results": 1,
		"flows": [{"from": {"kind": "arg", "index": 0}, "to": {"kind": "recv", "below": true, "field": "std.m::M#msg", "depth": 2}, "how": "copy"}],
		"result": [{"slot": 0, "points": {"kind": "recv", "below": true, "field": "std.m::M#data", "depth": 2}}]}}`))
	require.NoError(t, err)
	e, err := Convert(rec)
	require.NoError(t, err)
	require.Equal(t, uint8(2), e.Summary.Flows[0].To.Depth)
	require.Equal(t, &c.Endpoint{Kind: model.PositionReceiver, Below: true, Field: "std.m::M#data", Depth: 2}, e.Summary.Results[0].Points)
	rec, err = Line([]byte(`{"pkg": "std", "name": "channel", "summary": {"params": 0, "results": 1,
		"result": [{"slot": 0, "shared": {"elems": [0, 1], "cell": "std.m#chan"}}]}}`))
	require.NoError(t, err)
	e, err = Convert(rec)
	require.NoError(t, err)
	require.Equal(t, &c.Shared{Elems: []uint8{0, 1}, Cell: "std.m#chan"}, e.Summary.Results[0].Shared)
}
