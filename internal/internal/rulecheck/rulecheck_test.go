package main

import (
	"bytes"
	"go/build"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeOptions checks rules against testdata/lib, the source of example.com/lib at v1.0.0.
func fakeOptions(rules ...string) options {
	return options{rules: rules, src: "testdata/lib", module: "example.com/lib", version: "v1.0.0"}
}

// stdOptions checks rules against the Go source tree, at the release its VERSION file names.
func stdOptions(t *testing.T, rules ...string) options {
	return options{rules: rules, src: filepath.Join(build.Default.GOROOT, "src"), module: "std", version: goRelease(t)}
}

// goRelease is the release of the Go source tree: the first line of GOROOT/VERSION.
func goRelease(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(build.Default.GOROOT, "VERSION"))
	require.NoError(t, err)
	release, _, _ := strings.Cut(string(b), "\n")
	require.NotEmpty(t, release)
	return release
}

// lib2Options checks rules against testdata/lib2, the source of example.com/lib2 at v1.0.0, which imports context;
// with std, its standard-library imports are read from the Go source tree.
func lib2Options(std bool, rules ...string) options {
	o := options{rules: rules, src: "testdata/lib2", module: "example.com/lib2", version: "v1.0.0", deps: []string{"testdata/modcache"}}
	if std {
		o.std = filepath.Join(build.Default.GOROOT, "src")
	}
	return o
}

func findings(t *testing.T, o options) []string {
	t.Helper()
	rep, err := run(o)
	require.NoError(t, err)
	out := []string{}
	for _, f := range rep.findings {
		out = append(out, f.String())
	}
	return out
}

// TestRulecheck_passingRules: every rule of the fixture library stated truly, the same with the oracle table, and a
// method of an unexported standard-library type that an exported variable reaches (encoding/binary.bigEndian,
// through BigEndian) and a true encoding/json.Unmarshal rule — no finding. Two files of one callee with disjoint ranges are no duplicate: checked at v1.0.0,
// the only finding is that b.jsonl's range (v1.1.0..v1.3.0) does not hold the version of the source checked.
func TestRulecheck_passingRules(t *testing.T) {
	o := fakeOptions("testdata/rules/pass.jsonl")
	assert.Equal(t, []string{}, findings(t, o))
	o.oracles = "testdata/oracles_pass.txt"
	assert.Equal(t, []string{}, findings(t, o))
	assert.Equal(t, []string{"example.com/lib#.Join: version: versions v1.1.0..v1.3.0 do not hold v1.0.0, the version of the source checked"},
		findings(t, fakeOptions("testdata/rules/ranges/a.jsonl", "testdata/rules/ranges/b.jsonl")))
	assert.Equal(t, []string{}, findings(t, stdOptions(t, "testdata/rules/receiver_unexported_reachable.jsonl")))
	// A true rule of encoding/json.Unmarshal stating the UnmarshalJSON callback is checked as it states it: the ported
	// repair that adds that callback to the old table's record is not applied (it made this rule a duplicate callback).
	assert.Equal(t, []string{}, findings(t, stdOptions(t, "testdata/rules/std/json_unmarshal.jsonl")))
}

// TestRulecheck_findings: each bad file is one true rule of pass.jsonl with one thing made wrong; the validator
// reports exactly that one finding.
func TestRulecheck_findings(t *testing.T) {
	tests := []struct {
		file string
		want string
	}{
		{"format_unknown_field", `format_unknown_field.jsonl line 1: format: json: unknown field "bogus"`},
		{"format_label", `example.com/lib#.Join: format: label "nonsense" is not a known label`},
		{"format_sources", "example.com/lib#.Join: format: sources is empty"},
		{"format_how", `example.com/lib#.Join: format: flow 0: how "teleport" is not copy, derived or transformed`},
		{"identity_type_in_pkg", "example.com/lib.Buffer#.String: identity: package example.com/lib.Buffer names type Buffer of package example.com/lib: the type is the receiver"},
		{"identity_promoted", "example.com/lib#Reader.String: identity: method String of Reader is promoted from embedded example.com/lib.Buffer: the declaring type is the receiver"},
		{"declaration_missing", "example.com/lib#.Nope: declaration: no function or method Nope in package example.com/lib"},
		{"declaration_unexported", "example.com/lib#.internal: declaration: not exported"},
		{"declaration_method_missing", "example.com/lib#Nobody.Write: declaration: no function or method Nobody.Write in package example.com/lib"},
		{"declaration_unreachable", "example.com/lib#hidden.Leak: declaration: method of unexported type hidden, which nothing exported from example.com/lib reaches"},
		{"signature_params", "example.com/lib#.Join: signature: params is 3, the declaration has 2"},
		{"signature_variadic", "example.com/lib#.Join: signature: variadic is false, the declaration says true"},
		{"signature_results", "example.com/lib#Buffer.String: signature: results is 2, the declaration has 1"},
		{"endpoints_arg", "example.com/lib#Buffer.String: endpoints: flow 1 from: argument 5 outside 0 parameters"},
		{"endpoints_res", "example.com/lib#Buffer.String: endpoints: flow 1 to: result 3 outside 1 results"},
		{"endpoints_recv", "example.com/lib#.Join: endpoints: flow 2 from: receiver of a function that has none"},
		{"endpoints_callback", "example.com/lib#.Each: endpoints: callback 0 parameter 0 from: argument 4 outside 2 parameters"},
		{"endpoints_fact", "example.com/lib#.Join: endpoints: fact 0 of: result 3 outside 1 results"},
		{"invokes_struct", "example.com/lib#.Use: invokes: cannot confirm a callable type (argument 1)"},
		{"invokes_any", "example.com/lib#.Use: invokes: cannot confirm a callable type (argument 0)"},
		{"nil_unguarded", "example.com/lib#Counter.Inc: nil: dereferences the receiver c with no nil comparison before it (d.go:7): a complete rule states panics"},
		{"contents_missing", "example.com/lib#.First: contents: result 0 is built from what argument 0 (xs) points at (d.go:22): a flow from below it is required"},
		// Sum returns total(xs), a function of the same package: the check reads it (it ranges over xs) and decides.
		{"contents_unread", "example.com/lib#.Sum: contents: result 0 is built from what argument 0 (xs) points at (d.go:29): a flow from below it is required"},
		{"reslice_copy", "example.com/lib#.Drop: reslice: result 0 is argument 0 (xs) re-sliced or appended to (d.go:26): the flow is derived, never copy"},
		{"reslice_bound", "example.com/lib#.Drop: reslice: result 0's bounds or appended values use argument 1 (n) (d.go:26): a flow from it is required"},
		{"invokes_field", "example.com/lib#Server.Serve: invokes: cannot confirm a callable type (the receiver field Name)"},
		{"callback_not_function", "example.com/lib#.Use: invokes: callback 0: argument 1 (Other) is not a function; a method of it is a callback with method"},
		{"callback_method_not_interface", "example.com/lib#.Print: invokes: callback 0: example.com/lib.Buffer#String is no interface method"},
		{"callback_method_missing", "example.com/lib#.Walk: invokes: callback 0: argument 1 (Visitor) has no method String; a method called only where the operand has it is optional"},
		{"callback_arity", "example.com/lib#.Each: assembly: rules rule example.com/lib#Each callback 0: passes 2 values, the invoked function has 1 parameters"},
		{"field_unknown", `example.com/lib#.Label: fields: flow 0 to: argument 0 (*Item) has no field "Meta.Nope"`},
		{"write_into_string", "example.com/lib#.Join: types: flow 2 to: memory below argument 0, whose type string holds no pointer"},
		{"write_into_value_receiver", "example.com/lib#Count.Value: types: write 0: memory below the receiver, whose type Count holds no pointer"},
		{"fresh_basic_result", "example.com/lib#.Join: types: result row 0: fresh, and result 0 (string) holds no pointer"},
		{"nil_on_basic", `example.com/lib#.Join: types: result row 0: nil contract "never", and result 0 (string) cannot be nil`},
		{"fact_two_sides", "example.com/lib#.Join: assembly: rules rule example.com/lib#Join: fact 0: compares with exactly one of a literal and a term"},
		{"completeness", "example.com/lib#.Copy: completeness: complete rule leaves result 1 unstated"},
		{"conditions_both", "example.com/lib#.Copy: conditions: conditional 0: must have exactly one of write and result"},
		{"conditions_operator", `example.com/lib#.Copy: conditions: conditional 0: unknown operator "~="`},
		{"conditions_measure", `example.com/lib#.Copy: conditions: conditional 0: unknown measure "size"`},
		{"conditions_nil_text", "example.com/lib#.Copy: conditions: conditional 0: nil is compared with a value, by == or !=, and has no text"},
		{"sources_form", `example.com/lib#.Join: sources: source "a.go:6" is not ` + sourceForm},
		{"sources_noline", `example.com/lib#.Join: sources: source "example.com/lib@v1.0.0 a.go: Join joins" is not ` + sourceForm},
		{"sources_no_claim", `example.com/lib#.Join: sources: source "example.com/lib@v1.0.0 a.go:6: " is not ` + sourceForm},
		{"sources_nofile", `example.com/lib#.Join: sources: source "example.com/lib@v1.0.0 zz.go:3: Join joins": zz.go does not exist under -src`},
		{"sources_beyond", `example.com/lib#.Join: sources: source "example.com/lib@v1.0.0 a.go:6-300: Join joins": line 300 is beyond the 53 lines of a.go`},
		{"sources_other_module", `example.com/lib#.Join: sources: source "example.com/other@v1.0.0 a.go:6: Join joins": example.com/other is not module example.com/lib: a source names the module path`},
		{"sources_package_of_module", `example.com/lib#.Join: sources: source "example.com/lib/sub@v1.0.0 sub/sub.go:4: Tag holds a text": example.com/lib/sub is not module example.com/lib: a source names the module path`},
		{"source_version_mismatch", `example.com/lib#.Join: sources: source "example.com/lib@v1.1.0 a.go:6: Join joins": read at v1.1.0, but the rule's range starts at v1.0.0`},
		{"version_absent", "example.com/lib#.Join: version: no version range: a rule states the versions it was read from"},
		{"version_no_module", "example.com/lib#.Join: version: no module: a rule names the module it was read from"},
		{"version_module", "example.com/lib#.Join: version: module example.com/other, but the source checked is of module example.com/lib"},
		{"version_outside", "example.com/lib#.Join: version: versions v1.1.0..v1.3.0 do not hold v1.0.0, the version of the source checked"},
		{"version_form", "example.com/lib#.Join: version: versions v1.2.0..v1.0.0: the first is above the last"},
		{"version_prefix", "example.com/lib#.Join: version: versions v1.0.0..go1.2.0: the two ends are spelled with different prefixes"},
		{"duplicates", "example.com/lib#.Join: duplicates: duplicates.jsonl line 2 repeats the rule of duplicates.jsonl line 1"},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			assert.Equal(t, []string{tt.want}, findings(t, fakeOptions("testdata/bad/"+tt.file+".jsonl")))
		})
	}
	t.Run("overlap_two_files", func(t *testing.T) {
		o := fakeOptions("testdata/bad/overlap/a.jsonl", "testdata/bad/overlap/b.jsonl")
		o.version = "v1.1.0" // both ranges (v1.0.0..v1.2.0, v1.1.0..v1.3.0) hold it
		assert.Equal(t, []string{"example.com/lib#.Join: duplicates: b.jsonl line 1 repeats the rule of a.jsonl line 1"}, findings(t, o))
	})
	t.Run("receiver_is_variable", func(t *testing.T) {
		assert.Equal(t, []string{"encoding/binary#BigEndian.Uint16: identity: receiver BigEndian is a variable of package encoding/binary, not a type: the receiver is the variable's type"},
			findings(t, stdOptions(t, "testdata/bad/std/receiver_is_variable.jsonl")))
	})
	t.Run("source_names_std", func(t *testing.T) {
		assert.Equal(t, []string{`encoding/binary#bigEndian.Uint16: sources: source "std@go1.25.7 src/encoding/binary/binary.go:155-158: Uint16 reads the first two bytes of b, big-endian, and panics when b is shorter": std is not the standard-library package of src/encoding/binary/binary.go, encoding/binary: a source of the standard library names the package of the file it cites`},
			findings(t, stdOptions(t, "testdata/bad/std/source_names_std.jsonl")))
	})
}

// TestRulecheck_lib2: what the checks decide beyond the declaration's own body and module, and the record's fields (an interface method's contract with key/value roles, a variadic query with roles, a
// panicking exit, an aliased and a bound result, a configuration read, a tag line). Passing: a library value
// made from no input stated by its nil contract (Unit), a string stated by a bare row (Name, which can be neither nil
// nor fresh), a result read through a method of the same type (Self returns b.self, b; Next returns b.after,
// b.next, with the flow from below b), a callback naming context.Context#Value with -std. Each bad file fails on the
// one thing made wrong; without -std the standard-library interface cannot be confirmed.
func TestRulecheck_lib2(t *testing.T) {
	assert.Equal(t, []string{}, findings(t, lib2Options(true, "testdata/rules/lib2/pass.jsonl")))
	assert.Equal(t, []string{}, findings(t, lib2Options(true, "testdata/rules/lib2/deps.jsonl")))
	assert.Equal(t, []string{
		"example.com/lib2#.FromContext: invokes: callback 0: cannot confirm context.Context#Value is an interface method",
		"example.com/lib2#.FromContext: invokes: callback 0: cannot confirm argument 0 has method Value",
	}, findings(t, lib2Options(false, "testdata/rules/lib2/pass.jsonl")))
	tests := []struct {
		file string
		want string
	}{
		{"completeness_bare_row", "example.com/lib2#.Unit: completeness: complete rule leaves result 0 unstated"},
		{"contents_through_method", "example.com/lib2#Box.Next: contents: result 0 is built from what the receiver b points at (e.go:30): a flow from below it is required"},
		{"contents_unread_function", "example.com/lib2#.Apply: contents: cannot confirm whether result 0 reads what argument 0 (xs) points at: a call this check does not read is handed it (e.go:35); a complete rule needs it decided"},
		{"callback_std_not_interface", "example.com/lib2#.FromContext: invokes: callback 0: context.CancelFunc#Value is no interface method"},
		// contract, exit, roles, configuration reads, alias, bound, nil maybe, tag lines.
		{"contract_on_function", "example.com/lib2#.Lookup: additions: contract on a declaration with a body: only an interface method's rule holds for every implementation"},
		{"exit_missing", "example.com/lib2#.Fail: additions: never returns, and states no exit: how it leaves is stated, never assumed"},
		{"exit_without_no_return", `example.com/lib2#.Lookup: additions: exit "process", and the rule does not say no_return`},
		{"exit_unknown", `example.com/lib2#.Fail: format: exit "leap" is not process, goroutine, panic or hook`},
		{"role_unknown", `example.com/lib2#.Exec: format: role 0: "colour" is not a known operand role`},
		{"role_out_of_range", "example.com/lib2#.Exec: endpoints: role 0 at: argument 5 outside 2 parameters"},
		{"role_on_result", "example.com/lib2#.Exec: endpoints: role 0 at: a result, not a parameter or the receiver"},
		{"roles_variadic_not_last", "example.com/lib2#.Exec: additions: roles_variadic: the last role is not on the variadic parameter"},
		{"roles_without_summary", "example.com/lib2#Store.Set: additions: roles or configuration reads name positions: the rule states its summary's counts"},
		{"config_route", `example.com/lib2#.Lookup: format: config 0: kind "route" is not env, struct, file, flag or request_param (routing and registration are never hunted)`},
		{"config_missing_path", "example.com/lib2#.Lookup: additions: config 0 (env): names the argument holding the name read"},
		{"alias_result", "example.com/lib2#.WithStop: endpoints: result row 0 alias: a result, not a parameter or the receiver"},
		{"bound_not_function", "example.com/lib2#.WithStop: additions: result row 0: bound, and result 0 (*Box) is not a function"},
		{"bound_self", "example.com/lib2#.WithStop: additions: result row 1: bound to itself"},
		{"nil_maybe_basic", `example.com/lib2#.Lookup: types: result row 0: nil contract "maybe", and result 0 (string) cannot be nil`},
		{"tag_both", `tag lib2: tag: tag "lib2": exactly one of format and config`},
		{"tag_no_key", "tag : tag: a tag line names its key"},
		// A dependency the library's go.mod requires is cited at exactly that version (-deps); any other module is not.
		{"deps_wrong_version", `example.com/lib2#.Lookup: sources: source "example.com/dep@v1.1.0 dep.go:3-4: Name returns its argument": example.com/dep is required at v1.2.0 by the library's go.mod, not v1.1.0: a dependency is cited at the version required`},
		{"deps_not_required", `example.com/lib2#.Lookup: sources: source "example.com/other@v1.0.0 dep.go:3-4: Name returns its argument": example.com/other is neither module example.com/lib2 nor a module its go.mod requires`},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			assert.Equal(t, []string{tt.want}, findings(t, lib2Options(true, "testdata/bad/lib2/"+tt.file+".jsonl")))
		})
	}
}

func TestRulecheck_oracles(t *testing.T) {
	o := fakeOptions("testdata/rules/pass.jsonl")
	o.oracles = "testdata/oracles_bad.txt"
	assert.ElementsMatch(t, []string{
		"go:import:example.com/lib#Copy: oracles: carries 0→0",
		"go:import:example.com/lib#Missing: oracles: no rule for this oracle target",
	}, findings(t, o))
}

func TestRulecheck_command(t *testing.T) {
	var out, errOut bytes.Buffer
	code := realMain([]string{"-rules", "testdata/rules/pass.jsonl", "-src", "testdata/lib", "-module", "example.com/lib@v1.0.0"}, &out, &errOut)
	assert.Equal(t, 0, code)
	assert.Equal(t, "21 rules, 0 findings\nrules complete: 17, incomplete: 4\n", out.String())

	out.Reset()
	code = realMain([]string{"-rules", "testdata/bad/duplicates.jsonl", "-src", "testdata/lib", "-module", "example.com/lib@v1.0.0"}, &out, &errOut)
	assert.Equal(t, 1, code)
	assert.Contains(t, out.String(), "2 rules, 1 findings\n")

	out.Reset()
	code = realMain([]string{"-rules", "testdata/bad/overlap/a.jsonl", "-rules", "testdata/bad/overlap/b.jsonl", "-src", "testdata/lib",
		"-module", "example.com/lib@v1.1.0"}, &out, &errOut)
	assert.Equal(t, 1, code)
	assert.Contains(t, out.String(), "2 rules, 1 findings\n")

	assert.Equal(t, 2, realMain([]string{"-rules", "x"}, &out, &errOut))

	for _, module := range []string{"example.com/lib", "example.com/lib@", "@v1.0.0", "example.com/lib@latest"} {
		errOut.Reset()
		assert.Equal(t, 2, realMain([]string{"-rules", "testdata/rules/pass.jsonl", "-src", "testdata/lib", "-module", module}, &out, &errOut), module)
		assert.Equal(t, "rulecheck: -module \""+module+"\" is not <module path>@<version>\n", errOut.String())
	}
}

// TestRulecheck_cells: a cell line declares a cell the rules of the checked files (or of -cells files) may name as
// the field of an endpoint below a position, or as the cell a result contract is about; a cell no line declares, a
// cell named at a position rather than below it, and a real field Go declarations here do not decide are findings.
func TestRulecheck_cells(t *testing.T) {
	assert.Equal(t, []string{}, findings(t, fakeOptions("testdata/cells/pass.jsonl")))
	o := fakeOptions("testdata/cells/undeclared.jsonl")
	o.cellFiles = []string{"testdata/cells/pass.jsonl"}
	assert.Equal(t, []string{}, findings(t, o), "a -cells file declares it")
	for file, want := range map[string]string{
		"undeclared":        `example.com/lib#Buffer.String: fields: flow 0 from: cannot confirm cell "example.com/lib.Buffer#data" (no cell line of the checked files declares it)`,
		"not_below":         `example.com/lib#Buffer.String: fields: flow 0 from: cell "example.com/lib.Buffer#data" is the memory below its position: below must be set`,
		"field_go":          `cell example.com/lib.Buffer#data: cell: cannot confirm field "b" of example.com/lib.Buffer from this language's declarations`,
		"result_undeclared": `example.com/lib#Buffer.String: fields: result row 0: cell "example.com/lib.Buffer#data" is declared by no cell line of the checked files`,
	} {
		t.Run(file, func(t *testing.T) {
			assert.Equal(t, []string{want}, findings(t, fakeOptions("testdata/cells/"+file+".jsonl")))
		})
	}
}
