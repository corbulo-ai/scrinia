package withheld

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// everyOption are options that use each of the ways one says where its secret is.
var everyOption = Options{
	{Flags: []string{"--private-key", "--password"}},
	{Flags: []string{"--private-keys"}, Several: true},
	{Flags: []string{"--salt"}, Shown: true},
	{Programs: []string{"docker", "tool"}, After: []string{"login"}, Letters: "p", Alone: "it"},
	{Programs: []string{"docker"}, Letters: "p", Shown: true},
	{Programs: []string{"mysql"}, Joined: "p"},
	{Programs: []string{"curl"}, Flags: []string{"--user"}, Letters: "u", From: ":"},
	{Programs: []string{"openssl"}, Flags: []string{"-passin"}, Prefix: "pass:"},
	{Programs: []string{"cast"}, After: []string{"wallet", "address"}, Operands: true},
	{Programs: []string{"chpasswd"}, Logins: true},
}

// FuzzCommand: no text of a command, or list of its words, stops the reader, and an answer holds nothing but marks that the text does not: what
// is left of it without them is the text with parts left out. The commands of testdata are the seeds, and all that a run of the tests reads.
func FuzzCommand(f *testing.F) {
	text, err := os.ReadFile("testdata/commands.txt")
	require.NoError(f, err)
	for line := range strings.Lines(string(text)) {
		command, _, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "\t")
		f.Add(command)
	}
	unmarked := strings.NewReplacer(Mark, "", "\x01", "", "\x02", "")
	within := func(t *testing.T, answer, text string) {
		rest := unmarked.Replace(text)
		for _, c := range []byte(unmarked.Replace(answer)) {
			i := strings.IndexByte(rest, c)
			require.GreaterOrEqual(t, i, 0, "%q of %q", answer, text)
			rest = rest[i+1:]
		}
	}
	f.Fuzz(func(t *testing.T, text string) {
		within(t, everyOption.Command(text), text)
		within(t, everyOption.CommandIn(text), text)
		words := strings.Split(text, " ")
		for from := range min(2, len(words)) { // the first may be another list's
			for i, w := range everyOption.Words(words[:from], words[from:]) {
				within(t, w, words[from+i])
			}
		}
		within(t, Without(text), text)
		if at := everyOption.Inside(text); at >= 0 {
			require.LessOrEqual(t, at, len(text))
		}
	})
}
