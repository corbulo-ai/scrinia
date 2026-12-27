package procfile

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// FuzzParse: whatever the file holds, each process type is a line of it: its site starts where the line does and ends where
// the command does, and name and command are the text there.
func FuzzParse(f *testing.F) {
	for _, s := range []string{"web: x\r\nworker: y", "web: x \t\r\r\n", "\r\nweb:x", "web: a\rb: c\n", "\ufeffweb: x", "web:\u00a0x", "a:\n b: c", "web: \xff\x00", ":", "a: b\n\n\n"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, content []byte) {
		last := 0
		for _, m := range Parse(content).Members {
			start, end := int(m.Site.Start), int(m.Site.End)
			require.LessOrEqual(t, last, start)
			require.Less(t, start, end)
			require.LessOrEqual(t, end, len(content))
			require.True(t, start == 0 || content[start-1] == '\n')
			at := string(content[start:end])
			c, ok := m.Member("command")
			require.True(t, ok)
			require.True(t, strings.HasPrefix(at, m.Key+":"), "%q: %q", m.Key, at)
			require.True(t, strings.HasSuffix(at, c.Text), "%q: %q", c.Text, at)
			require.NotContains(t, at, "\n")
			last = end
		}
	})
}
