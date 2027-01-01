package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/repofile"
	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/function"
)

// proofOf is the proof of the divisions of a program, in the language its files are in.
func proofOf(t *testing.T, language string, files map[string]string) *verification.Proof {
	t.Helper()
	e := keptEngines(t)
	h := hold(t, language, files)
	of := func(string) (verification.Ask, error) {
		sess, err := gql.OpenSession("")
		return func(ctx context.Context, document, operation string, variables []byte) ([]byte, error) {
			out, err := gql.Run(ctx, gql.Config{Reader: h.Reader, Session: sess,
				Request: &gql.Request{Operation: operation, Variables: json.RawMessage(variables)}}, document, gql.JSON)
			return []byte(out), err
		}, err
	}
	lim, err := capacity.Effective(1<<30, 2)
	ok(t, err)
	row, err := verification.ReadRow(t.Context(), lim, "1.3", of)
	ok(t, err)
	slow := &slowest{now: fixedNow}
	p, err := function.Prover{Asker: of, Engine: e, Cost: 1, Watch: slow.watch}.Prove(t.Context(), lim, row)
	ok(t, err)
	return p
}

// marks are what the lines of a program say after "= ", by their place. "No impact" says that nothing is verified there.
func marks(language string, files map[string]string) map[string]string {
	out := map[string]string{}
	comment := "// = "
	if slices.Contains([]string{"python", "ruby"}, language) {
		comment = "# = "
	}
	for file, text := range files {
		for i, line := range strings.Split(text, "\n") {
			if _, mark, marked := strings.Cut(line, comment); marked && mark != "No impact" {
				out[fmt.Sprintf("%s:%d", file, i+1)] = mark
			}
		}
	}
	return out
}

// TestCallers: each division of the programs is Safe, Broken or a Gap as its line says after "= ", with all who call the
// function asked what they pass; "No impact" is one the map does not have verified. A line without the mark has no
// division that is verified.
func TestCallers(t *testing.T) {
	engine(t)
	t.Setenv("CPATH", repofile.Path(t, "cmd/regulus/testdata/sysinclude"))
	for _, path := range heldfixture.Glob(t, repofile.Path(t, "cmd/regulus/testdata/callers"), "*.txtar") {
		name := heldfixture.Name(path)
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			language, _, _ := strings.Cut(name, "-")
			a := heldfixture.Read(t, path)
			want := marks(language, a.Files)
			for _, p := range proofOf(t, language, a.Files).Places {
				got := string(p.Status)
				if p.Reason != "" {
					got += ": " + p.Reason
				}
				if p.WithSure != "" {
					got += ", else " + string(p.WithSure)
				}
				if p.WithNoOutsideCaller != "" {
					got += ", with no outside caller " + string(p.WithNoOutsideCaller)
				}
				if p.NoCaller {
					got += ", for nobody calls"
				}
				said, err := json.Marshal(p)
				ok(t, err)
				if want[p.Place] != got {
					t.Errorf("%s is %q, want %q: %s", p.Place, got, want[p.Place], said)
				}
				delete(want, p.Place)
				t.Logf("%s", said)
			}
			for at, mark := range want {
				t.Errorf("%s is not verified, want %q", at, mark)
			}
		})
	}
}
