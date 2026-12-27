package testexec

import (
	"bytes"
	"flag"
	"os"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/require"
)

// aloneTest names the test a child process of the test binary runs alone (RanAlone); the test's body runs only there.
var aloneTest = flag.String("alone", "", "the test this process runs alone, as RanAlone's child")

// RanAlone runs the calling test alone in a child process of its test binary and reports whether it did (in the
// parent): a test that reads the process's heap (its live bytes after a collection, its allocations) measures what only
// it holds when no other test runs in its process. In the child (-alone names the test) it reports false and the test's
// body runs there; in the parent the child is started first, then the test is parallel to the package's other tests
// while it waits, and the child's exit, its log and its pass line are the test's result. Such tests in their package's
// serial phase made every parallel test wait for them (forced collections under a loaded box), and among parallel
// tests their readings took in other tests' allocations; in their own process they overlap the parallel tests and
// share their heap with nothing.
func RanAlone(t *testing.T) bool {
	t.Helper()
	if *aloneTest == t.Name() {
		return false
	}
	args := []string{"-test.run=^" + t.Name() + "$", "-test.count=1", "-test.v", "-alone=" + t.Name()}
	if f := flag.Lookup("test.timeout"); f != nil {
		args = append(args, "-test.timeout="+f.Value.String())
	}
	cmd := exec.Command(os.Args[0], args...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	require.NoError(t, cmd.Start())
	t.Parallel()
	err := cmd.Wait()
	t.Logf("child process:\n%s", out.String())
	require.NoError(t, err, "the child process running %s alone failed", t.Name())
	require.Contains(t, out.String(), "--- PASS: "+t.Name()+" ", "the child process ran %s and it passed", t.Name())
	return true
}
