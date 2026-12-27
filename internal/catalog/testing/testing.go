// Package testing is the catalogue of the testing package: subtests as registered entries, failure reports as
// assertions, cleanups as teardown.
package testing

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "testing"

// Package is the testing catalogue package.
var Package = &c.Package{ID: 6, Name: "testing", Entries: entries()}

// A Go call names a method by the type that declares it (go/types): T, B and F promote most of their methods from the
// unexported common type, so t.Fatal() is testing.common's Fatal, and a rule keyed on T, B or F names only a method
// that type declares itself (e2e TestTestingCatalogKeysResolve holds every key to the library's source).
func entries() []c.Entry {
	a0, a1 := c.Arg(0), c.Arg(1)
	var out []c.Entry
	for _, recv := range []string{"T", "B"} {
		out = append(out, c.Rule(c.M(pkg, recv, "Run"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRegister, Path: &a0, Handler: &a1, Entry: model.EntryTest,
			// testing@go1.25.7 src/testing/testing.go:1948-2010 Run: go tRunner(t, f), then it waits for the subtest's
			// signal: a subtest runs in turn (until it calls t.Parallel: that call's own event).
			Runs: model.RunsInTurn}},
			Summary: &c.Summary{Params: 2, NResults: 1, Invokes: []c.Endpoint{a1}}}))
	}
	out = append(out,
		// Cleanup is common's (testing@go1.25.7 src/testing/testing.go:1287): it registers test teardown.
		c.Rule(c.M(pkg, "common", "Cleanup"), c.Entry{Labels: []model.LabelKind{model.LabelTestTeardown}}),
		// F declares its own Fail (testing@go1.25.7 src/testing/fuzz.go:129-137: it refuses a call inside the fuzz
		// target, then fails the test): an assertion.
		c.Rule(c.M(pkg, "F", "Fail"), c.Entry{Labels: []model.LabelKind{model.LabelAssert}}))
	// These are common's. They end the test's goroutine (runtime.Goexit): deferred calls run, nothing after the call
	// does.
	// Of them, the failing ones are assertions; so are the ones that fail the test and return (Error, Errorf, Fail).
	asserts := map[string]bool{"FailNow": true, "Fatal": true, "Fatalf": true}
	for _, m := range []string{"FailNow", "Fatal", "Fatalf", "SkipNow", "Skip", "Skipf"} {
		e := c.Entry{Exit: model.LeaveGoroutineExit}
		if asserts[m] {
			e.Labels = []model.LabelKind{model.LabelAssert}
		}
		out = append(out, c.Rule(c.M(pkg, "common", m), e))
	}
	for _, m := range []string{"Error", "Errorf", "Fail"} {
		out = append(out, c.Rule(c.M(pkg, "common", m), c.Entry{Labels: []model.LabelKind{model.LabelAssert}}))
	}
	out = append(out, c.Rule(c.M(pkg, "F", "Fuzz"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRegister, Handler: &a0, Entry: model.EntryFuzz}}}))
	return out
}
