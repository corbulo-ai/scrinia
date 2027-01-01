package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/repofile"
	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/function"
)

// wholeResults are the results of some of the programs' lines, by program and place: what a Safe or a Broken rests on, the
// way, and what a Gap lacks.
var wholeResults = map[string]string{
	"go-decided main.go:23":                     `{"status":"Broken","restsOn":[{"text":"the operations before it do not fail"}],"way":["main.go:21","main.go:23"],"bits":[32]}`,
	"go main.go:96":                             `{"status":"Gap","way":["main.go:92","main.go:94","main.go:96"],"missing":[{"kind":"what the callers pass","what":"what the callers pass: no test on the way keeps this value out","with":{"name":"n","is":"0"},"places":["main.go:92"]},{"kind":"which assignment gives a variable its value, which is not published","what":"which assignment gives n its value is not published","places":["main.go:94"]}],"withSure":"Safe"}`,
	"go-passed main.go:45":                      `{"status":"Safe","restsOn":[{"text":"nothing else changes items between its reads","places":["main.go:40","main.go:42","main.go:45"]}]}`,
	"go-passed main.go:113":                     `{"status":"Safe","restsOn":[{"text":"nothing else changes n between its reads","places":["main.go:110","main.go:113"]}]}`,
	"java src/main/java/m/Main.java:31":         `{"status":"Safe","restsOn":[{"text":"nothing else changes wide between its reads","places":["src/main/java/m/Main.java:30","src/main/java/m/Main.java:31"]}]}`,
	"java-decided src/main/java/m/Main.java:18": `{"status":"Gap","way":["src/main/java/m/Main.java:13","src/main/java/m/Main.java:16","src/main/java/m/Main.java:17","src/main/java/m/Main.java:18"],"missing":[{"kind":"how control comes there","what":"whether something fails in this block","places":["src/main/java/m/Main.java:16"],"onWay":true}]}`,
	"python main.py:23":                         `{"status":"Safe","reason":"it divides by no number"}`,
	"python main.py:63":                         `{"status":"Safe","restsOn":[{"text":"the first assignment to n is one to the variable that is read","places":["main.py:60"]},{"text":"the first assignment to n is one to the variable that is read","places":["main.py:62"]},{"text":"y is a number","places":["main.py:58"]}]}`,
	"ruby main.rb:77":                           `{"status":"Safe","restsOn":[{"text":"nothing else changes ruby/program.$size between its reads","places":["main.rb:76","main.rb:77"]},{"text":"ruby/program.$size is a number","places":["main.rb:76","main.rb:77"]}]}`,
	"rust src/main.rs:25":                       `{"status":"Gap","way":["src/main.rs:20","src/main.rs:21","src/main.rs:22","src/main.rs:25"],"missing":[{"kind":"the result of another operation","what":"whether the build stops where the operation overflows","with":{"name":"the result of Add","is":"0"},"places":["src/main.rs:20"]}]}`,
	"solidity src/Main.sol:35":                  `{"status":"Safe","reason":"control never comes to it","restsOn":[{"text":"nothing else changes n between its reads","places":["src/Main.sol:29","src/Main.sol:33"]}]}`,
}

// TestPrograms: each division of the programs of the function model (TestVerificationFunction) is Safe, Broken or a Gap, as
// its line says before " MODEL ". "Gap, else Safe" is a Gap that would be Safe if it were known which assignment gives a
// variable its value.
func TestPrograms(t *testing.T) {
	engine(t)
	t.Setenv("CPATH", repofile.Path(t, "cmd/regulus/testdata/sysinclude"))
	for _, path := range heldfixture.Glob(t, repofile.Path(t, "cmd/regulus/testdata/function"), "*.txtar") {
		name := heldfixture.Name(path)
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			language, _, _ := strings.Cut(name, "-")
			a, e := heldfixture.Read(t, path), keptEngine(t)
			h := hold(t, language, a.Files)
			sess, err := gql.OpenSession("")
			ok(t, err)
			ask := func(ctx context.Context, document, operation string, variables []byte) ([]byte, error) {
				out, err := gql.Run(ctx, gql.Config{Reader: h.Reader, Session: sess,
					Request: &gql.Request{Operation: operation, Variables: json.RawMessage(variables)}}, document, gql.JSON)
				return []byte(out), err
			}
			says, err := function.ReadLanguages(t.Context(), ask)
			ok(t, err)
			fails := "DivideByZero"
			if language == "typescript" {
				fails = "NilDeref" // no division fails there
			}
			for file, text := range a.Files {
				for i, line := range strings.Split(text, "\n") {
					before, _, marked := strings.Cut(line, " MODEL ")
					if !marked {
						continue
					}
					at := fmt.Sprintf("%s:%d", file, i+1)
					fs, err := says.At(t.Context(), ask, at, []string{fails})
					ok(t, err)
					var found []verification.Found
					for _, f := range fs {
						for _, p := range f.Places {
							if p.Place != at {
								continue
							}
							of, err := function.Examine(t.Context(), e, f, p)
							ok(t, err)
							found = append(found, of...)
						}
					}
					r := verification.Decide(verification.Verdict{Status: verification.ToVerify}, found)
					got := string(r.Status)
					if r.WithSure != "" {
						got += ", else " + string(r.WithSure)
					}
					_, want, _ := strings.Cut(before, map[bool]string{true: "# ", false: "// "}[slices.Contains([]string{"python", "ruby"}, language)])
					if _, comment, isC := strings.Cut(before, "/* "); isC {
						want = comment
					}
					if got != want {
						t.Errorf("%s is %q, want %q", at, got, want)
					}
					said, err := json.Marshal(r)
					ok(t, err)
					if whole, is := wholeResults[name+" "+at]; is && string(said) != whole {
						t.Errorf("%s is\n%s\nwant\n%s", at, said, whole)
					}
					t.Logf("%s: %s", at, said)
				}
			}
		})
	}
}
