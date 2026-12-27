package docker

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/shellline"
)

// FuzzReadCommands: whatever words a command holds, each rule reads it, the same each time, and what is left for another
// tool is shorter than the command, so that following it ends.
func FuzzReadCommands(f *testing.F) {
	for i := range programs {
		line := ""
		for _, w := range programs[i].Words {
			line += w + " "
		}
		for _, end := range []string{"", "x", "run x -- y", "-m a.b", "--", "-", "--=", "-p", "A=1 x", "$X x", "x\r", "--sig 'f(a)' F:C"} {
			f.Add(line + end)
		}
	}
	f.Fuzz(func(t *testing.T, line string) {
		out, perhaps, _ := shellline.Commands(line, "/w")
		for _, c := range append(out, perhaps...) {
			words := make([]catalog.CommandWord, len(c.Words))
			for i, w := range c.Words {
				words[i] = catalog.CommandWord{Text: w.Text, Exact: w.Exact}
			}
			p, ok := catalog.ReadProgram(programs, words)
			again, same := catalog.ReadProgram(programs, words)
			require.Equal(t, ok, same)
			require.Equal(t, p, again)
			require.True(t, p.Rest == nil || len(p.Rest) < len(words))
			_, _ = catalog.ReadCommand(commands, words)
		}
	})
}
