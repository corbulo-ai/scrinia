package shellline

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// FuzzCommands: whatever a line holds, it is read, and each word stands in it where it says, after the one before it.
func FuzzCommands(f *testing.F) {
	for _, s := range []string{"a b && c", "a\r\n", "a \\\r\n b", "'", "\"$(a \"b\")\" c", "A=1 b > c 2>&1", "a; b | c &", "cd x && y", "if a; then b; fi", "\xff $", "a#b #c", "export A=1 && b", "`a` ${b:-c}", "a <<E\nb\nE\n"} {
		f.Add(s, "/w")
	}
	f.Fuzz(func(t *testing.T, line, dir string) {
		out, perhaps, _ := Commands(line, dir)
		for _, cs := range [][]Command{out, perhaps} {
			for _, c := range cs {
				last := 0
				for _, w := range c.Words {
					require.LessOrEqual(t, last, w.I, "%q", line)
					require.LessOrEqual(t, w.I, w.J)
					require.LessOrEqual(t, w.J, len(line))
					last = w.J
				}
			}
		}
	})
}
