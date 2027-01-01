package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/readcmd"
	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/bindings"
)

// The rules are printed without a store: a line for each, and one of them as its file has it.
func TestPrintRules(t *testing.T) {
	t.Parallel()
	all, err := verification.MapRules()
	ok(t, err)
	printed := func(args ...string) string {
		t.Helper()
		o, command, err := parseOptions(args)
		ok(t, err)
		var to strings.Builder
		if code := printRules(o, command, &to); code != readcmd.ExitAnswered {
			t.Fatalf("%q: exit %d", args, code)
		}
		return to.String()
	}

	lines := strings.Split(strings.TrimSuffix(printed("rules"), "\n"), "\n")
	if len(lines) != len(all) {
		t.Fatalf("%d lines, and there are %d rules", len(lines), len(all))
	}
	kinds := map[verification.RuleKind]int{}
	for i, r := range all {
		kinds[r.Kind]++
		if !strings.HasPrefix(lines[i], fmt.Sprintf("%d %s", i+1, r.Kind)) || !strings.HasSuffix(lines[i], "]: "+r.Text) {
			t.Errorf("rule %d is %q", i+1, lines[i])
		}
	}
	files, err := verification.RuleFiles()
	ok(t, err)
	if kinds[verification.BuiltIn] == 0 || kinds[verification.ByProof]+kinds[verification.ByGraph] != len(files) {
		t.Errorf("by kind: %v, and %d have a file", kinds, len(files))
	}
	for number, want := range map[int]string{59: "59 built in (prove function) [The rest of the code]: Nothing is divided by zero.",
		135: "135 proof [State]: All statements meant for a transaction run inside it, none beside it."} {
		if lines[number-1] != want {
			t.Errorf("got %q, want %q", lines[number-1], want)
		}
	}
	if _, _, err := parseOptions([]string{"rule", "59"}); err == nil || !strings.Contains(err.Error(), "rule 59 is built in and has no file: prove function runs it") {
		t.Errorf("one that has no file: %v", err)
	}
	if got := printed("rule", "135"); !strings.HasPrefix(got, "# rule 135: ") || !strings.Contains(got, "never_beside:") {
		t.Errorf("rule 135 is printed as\n%s", got)
	}
	var one struct {
		Rule     int
		Document string
	}
	ok(t, json.Unmarshal([]byte(printed("-json", "rule", "135")), &one))
	if one.Rule != 135 || !strings.HasPrefix(one.Document, "# rule 135: ") {
		t.Errorf("as JSON it is %+v", one)
	}
}

// What is no command is refused before a generation is held, and what reads one needs its name.
func TestParseOptions_refuses(t *testing.T) {
	t.Parallel()
	store := []string{"-store", "/s", "-project", "p", "-repository", "r"}
	for _, args := range [][]string{store, append(store[:6:6], "gql", "{ files { total } }"), append(store[:6:6], "model"),
		{"map"}, {"model", "op"}, {"rule"}, {"rule", "100000"}, {"rules", "135"}, {"-z3", "/z3", "rules"}, {"-place-time", "1s", "rules"}} {
		if _, command, err := parseOptions(args); readcmd.ExitCode(err) != readcmd.ExitRefused {
			t.Errorf("%q is taken as %q: %v", args, command, err)
		}
	}
}

// Every rule file asks only what a model can follow: none has a rule that would be refused at its rows.
func TestRuleFiles_areFollowed(t *testing.T) {
	t.Parallel()
	all, err := verification.RuleFiles()
	ok(t, err)
	asked := 0
	for _, f := range all {
		if f.Kind != verification.ByProof {
			continue
		}
		of, err := gql.Rules(f.Document)
		ok(t, err)
		for _, r := range of {
			asked++
			answer := fmt.Sprintf(`{"data": {"rows": [{%q: %q, %q: "1", %q: "a:1", "rule0": %q, %q: {"result": "Holds"}}]}}`,
				identity.Type, r.On, identity.ID, identity.Place, r.On, r.Name)
			ask := func(context.Context, string, string, []byte) ([]byte, error) { return []byte(answer), nil }
			_, _, is, err := bindings.RowsOf(t.Context(), ask, "{}", "document", identity,
				bindings.Rules{Of: []bindings.Rule{bindings.Rule(r)}, Mark: "rule", Result: "result", Witness: "witness", Gaps: "gaps", Assumed: "assumed"})
			if err != nil || len(is) != 1 || is[0].Not != "" {
				t.Errorf("rule %d, %s: %+v, %v", f.Number, r.Text, is, err)
			}
		}
	}
	if asked == 0 {
		t.Error("no file has a rule")
	}
}

// TestAbsentLanguage: the program's own documents are asked of every repository, so one about a language that this one does not have has
// no rows; a document that was typed is refused it.
func TestAbsentLanguage(t *testing.T) {
	t.Parallel()
	pin := pinnedOf(t, transactions)
	for command, want := range map[string]string{
		"map": `"total":0`,
		`model { functions(language: "Solidity") { total } }`: "this graph has no Solidity. It has Go",
	} {
		o, _, err := parseOptions([]string{"-store", t.TempDir(), "-project", "p", "-repository", "r", "-claim", "1073741824", "-width", "2", command})
		ok(t, err)
		ask, err := o.asker("test", pin)("")
		ok(t, err)
		got, err := ask(t.Context(), `query q { functions(language: "Solidity") { total } }`, "q", []byte("{}"))
		ok(t, err)
		if !strings.Contains(string(got), want) {
			t.Errorf("%s: %s, want %s", command, got, want)
		}
	}
}
