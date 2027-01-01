package main

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/verification"
)

// mapMark begins what a line of a program says of the places there, with "; " between them: of the places of the checks
// each the number of the row and the status.
const mapMark = " MAP "

// mapRows begins the line of a program's heading that says which section the rows are of that it is about: "Rows: 5".
const mapRows = "Rows: "

// provedRows are the rows that the checks go through (verification/proofs).
var provedRows = []string{"1.3", "2.1", "5.4"}

// mapStatuses are what the programs of each language show between them, or mapCannot says why they do not.
var mapStatuses = []string{"To verify", "Gap", "No impact: test or generated code", "No impact: not reached", "No impact: only tests reach it"}

// mapLanguages are the names of a language's programs in testdata/proofs and testdata/kinds, by the language the index names. A program is
// <name>.txtar or <name>-<what it is about>.txtar.
var mapLanguages = map[string][]string{"C/C++": {"c", "c++"}, "Go": {"go"}, "Java": {"java"}, "Python": {"python"}, "Ruby": {"ruby"}, "Rust": {"rust"},
	"Solidity": {"solidity"}, "TypeScript/JavaScript": {"typescript"}}

// everyDivision is why no place of a language can be a Gap: only row 1.3 needs a fact, the numbers divided, and the graph
// lists no division without them, in any language.
//   - Only an operator may be marked as failing by a division by zero (internal/model/opschema_table.go, OpOperator; an op
//     with another mark is refused, validate_ops.go).
//   - An operator is written in one place for all languages, which refuses a division that lacks a number
//     (internal/model/builder.go, unsetValues).
//   - A use of a value is an edge wherever a function has its derived facts (internal/derive/uses.go, internal/memgraph/rows.go);
//     of a function that has not, the graph gives no mark either, so its divisions are not listed (internal/memgraph/held_n4.go,
//     mayPanic and fnAt).
//
// A program that shows a Gap all the same makes this test fail. That a Gap is told where a need is missing is TestVerdict's
// (package verification, status_test.go).
const everyDivision = "only row 1.3 needs a fact, the numbers divided, and the graph lists no division without them"

// mapCannot is, by language, the statuses its places cannot have and why.
var mapCannot = map[string]map[string]string{
	"C/C++":    {"Gap": everyDivision},
	"Go":       {"Gap": everyDivision},
	"Java":     {"Gap": everyDivision},
	"Python":   {"Gap": everyDivision},
	"Rust":     {"Gap": everyDivision},
	"Solidity": {"Gap": everyDivision},
	"Ruby": {
		"Gap":                            everyDivision,
		"No impact: not reached":         "the graph takes every method, a private one too, as one that code outside may call",
		"No impact: only tests reach it": "the graph takes every method, a private one too, as one that code outside may call",
	},
	"TypeScript/JavaScript": {
		"Gap":                            "only row 1.3 needs a fact, and the index marks no division of this language as failing: a number divided by zero is Infinity or NaN",
		"No impact: only tests reach it": "the module code of a test file is an entry of the graph like that of any module, and no test's",
	},
}

// TestVerificationPlaces reads the places of the checks in small programs of each language. The lines that hold places say
// so themselves, and no other line may hold one. A program is about the row whose section its heading names.
func TestVerificationPlaces(t *testing.T) {
	shown := map[string]map[string]bool{} // by name, the statuses its programs show
	placed := map[string]bool{}           // the rows that a program shows a place of
	for _, path := range heldfixture.Glob(t, "testdata/proofs", "*.txtar") {
		program := heldfixture.Name(path)
		name, _, _ := strings.Cut(program, "-")
		if shown[name] == nil {
			shown[name] = map[string]bool{}
		}
		t.Run(program, func(t *testing.T) {
			a := heldfixture.Read(t, path)
			if slices.Contains(mapLanguages["C/C++"], name) {
				// the headers of the libraries the programs call; Setenv refuses a test that runs beside others
				headers, err := filepath.Abs(filepath.Join("testdata", "sysinclude"))
				require.NoError(t, err)
				t.Setenv("CPATH", headers)
			}
			_, rest, ok := strings.Cut(a.Comment, "\n"+mapRows)
			require.True(t, ok, "the heading has no line %q", mapRows)
			section, _, _ := strings.Cut(rest, "\n")
			at := slices.IndexFunc(provedRows, func(row string) bool { return strings.HasPrefix(row, section+".") })
			require.GreaterOrEqual(t, at, 0, "no row is of the section %s", section)
			row := provedRows[at]
			var want []string
			for file, text := range a.Files {
				for i, line := range strings.Split(text, "\n") {
					if _, marks, ok := strings.Cut(line, mapMark); ok {
						for mark := range strings.SplitSeq(marks, "; ") {
							want = append(want, fmt.Sprintf("%s:%d %s", file, i+1, strings.TrimSpace(mark)))
						}
					}
				}
			}
			lim, err := capacity.Effective(1<<30, 1)
			require.NoError(t, err)
			m, err := verification.ReadRow(context.Background(), lim, row, askerOf(t, languageReader(t, name, a.Files)))
			require.NoError(t, err)
			var got []string
			for _, p := range m.Places {
				placed[row] = true
				got = append(got, p.Place+" "+row+" "+said(p.Verdict))
				shown[name][strings.TrimSuffix(string(p.Status)+": "+p.Reason, ": ")] = true
			}
			slices.Sort(want)
			slices.Sort(got)
			require.Equal(t, strings.Join(want, "\n"), strings.Join(got, "\n"))
		})
	}
	require.Len(t, placed, len(provedRows), "a program shows a place of each row")
	programs := 0
	for language, names := range mapLanguages {
		programs += len(names)
		for _, status := range mapStatuses {
			has := slices.ContainsFunc(names, func(name string) bool { return shown[name][status] })
			why := mapCannot[language][status]
			require.NotEqual(t, has, why != "", "%s: a place of the status %q is shown: %t; why there can be none: %q", language, status, has, why)
		}
	}
	require.Len(t, shown, programs, "each program of testdata/proofs is of a language")
}

// said is a verdict as the programs write it.
func said(v verification.Verdict) string {
	out := string(v.Status)
	switch v.Status {
	case verification.NoImpact, verification.Excluded:
		out += ": " + v.Reason
	case verification.Gap:
		out += ": " + strings.Join(v.Missing, ", ")
	case verification.ToVerify:
		if v.ReachNotKnown {
			out += ", reach not known"
		}
		for _, c := range v.RestsOn {
			out += ", rests on: " + c
		}
	}
	return out
}

// askerOf asks the schema a customer is served, over rd.
func askerOf(t *testing.T, rd query.Reader) func(string) (verification.Ask, error) {
	t.Helper()
	roles := testRoles(t)
	return func(string) (verification.Ask, error) {
		sess, err := gql.OpenSession("")
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, document, operation string, variables []byte) ([]byte, error) {
			out, err := gql.Run(ctx, gql.Config{Reader: rd, Session: sess, CallRoles: roles,
				Request: &gql.Request{Operation: operation, Variables: json.RawMessage(variables)}}, document, gql.JSON)
			return []byte(out), err
		}, nil
	}
}
