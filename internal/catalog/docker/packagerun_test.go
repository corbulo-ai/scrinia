package docker

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog"
)

// TestReadPackageRun: what the words of go run name, by go help run and runRun of go 1.25.7: want is the directory, the files or the package,
// the words of the program, and what a variable decides; "" is a call the rule does not read.
func TestReadPackageRun(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ line, want string }{
		{"go run .", "of ."},
		{"go run ./cmd/x -v ./y", "of ./cmd/x; args -v ./y"},
		{"go run a.go b.go c", "files a.go b.go; args c"},
		{"go run -mod=mod -ldflags -s -race --tags t x/y", "of x/y"},
		{"go run -C d -- .", "in d; of ."},
		{"go run -exec wrap .", "of .; by wrap"},
		{"go run -n .", "of .; not run"},
		{"go run -n=false .", "of ."},
		{"go run x/y@latest", "of x/y@latest; outside"},
		{"go run ./x@y", "of ./x@y"},
		{"go run ?$F? ./x", "of ./x; unsaid $F"},
		{"go run ?$F? x", "unsaid $F"}, // x is the package, or the program's word
		{"go run ?./$X? ./y", "unsaid ./$X"},
		{"go run -ldflags ?$L? ./x", "of ./x; unsaid $L"},
		{"go run", ""},
		{"go run -tags", ""},
		{"go run -unknown ./x", ""},
		{"go run x_test.go", ""}, // refused by the tool
	} {
		p, ok := catalog.ReadProgram(commands, wordsOf(tc.line))
		require.Equal(t, tc.want != "", ok, tc.line)
		if !ok {
			continue
		}
		var told []string
		say := func(is bool, what string, words ...string) {
			if is {
				told = append(told, strings.TrimSpace(what+" "+strings.Join(words, " ")))
			}
		}
		var args []string
		for _, w := range p.Args {
			args = append(args, w.Text)
		}
		say(p.Dir != "", "in", p.Dir)
		say(len(p.Run.Files) > 0, "files", p.Run.Files...)
		say(p.Run.Package != "", "of", p.Run.Package)
		say(p.Run.Runner != "", "by", p.Run.Runner)
		say(p.Run.Nothing, "not run")
		say(p.Run.Outside(), "outside")
		say(len(args) > 0, "args", args...)
		say(len(p.Run.Unsaid) > 0, "unsaid", p.Run.Unsaid...)
		require.Equal(t, tc.want, strings.Join(told, "; "), tc.line)
	}
}
