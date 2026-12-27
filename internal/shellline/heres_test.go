package shellline

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestWithoutHeres: beside each command what is left of it, _ for what is withheld. left puts a command in brackets, to show which it is asked for.
func TestWithoutHeres(t *testing.T) {
	t.Parallel()
	left := func(command string) string { return "[" + command + "]" }
	for text, want := range map[string]string{
		"cat >f <<X\npassword = abc\n\n  user = me\nX\na": "cat >f <<X\n_\n\n_\nX\na",
		"cat >f <<'X'\nabc $(d) `e`\nX\n":                 "cat >f <<'X'\n_\nX\n",
		"cat <<-X\n\tabc\n\tX\nb":                         "cat <<-X\n_\n\tX\nb",
		"cat <<X; cat <<Y\nabc\nX\ndef\nY\nb":             "cat <<X; cat <<Y\n_\nX\n_\nY\nb",
		"if a; then\n  cat <<X\nabc\nX\nfi":               "if a; then\n  cat <<X\n_\nX\nfi",
		"b=$(cat <<X\nabc\nX\n)":                          "b=$(cat <<X\n_\nX\n)",
		"cat <<X\nabc":                                    "cat <<X\n_", // the text ends it
		"cat <<X":                                         "cat <<X",
		"cat <<<abc\nd":                                   "cat <<<abc\nd",
		"echo $((1<<X))\nabc":                             "echo $((1<<X))\nabc",
		"a\nb":                                            "a\nb",
		"echo '<<X'\nabc\nX":                              "echo '<<X'\nabc\nX", // a word, and no here-document
		// what runs stays: a command, one of a makefile, and a workflow's expression, which a quoted end does not keep from being filled in
		"cat <<X\nabc $(d e) def\nX\n":       "cat <<X\n_[$(d e)]_\nX\n",
		"cat <<X\n$(d\ne)\nX\n":              "cat <<X\n[$(d\ne)]\nX\n",
		"cat <<X\nabc $$(d) $(E)\nX\n":       "cat <<X\n_[$$(d)] [$(E)]\nX\n",
		"cat <<'X'\nabc ${{ a.b }}\nX\n":     "cat <<'X'\n_[${{ a.b }}]\nX\n",
		"cat <<X\n$(cat <<Y\nabc\nY\n)\nX\n": "cat <<X\n[$(cat <<Y\n_\nY\n)]\nX\n",
		"a ${{ b }}\ncat <<X\nabc\nX\nc":     "a ${{ b }}\ncat <<X\n_\nX\nc",
		"cat <<X\n${A:-abc} $A\nX\n":         "cat <<X\n_\nX\n",
		"cat <<X\n$(d) $(e)\nX\n":            "cat <<X\n[$(d)] [$(e)]\nX\n",
		// from where the text cannot be read on, the here-documents are found by their lines
		"a (b\ncat <<X\nabc\nX\nc":        "a (b\ncat <<X\n_\nX\nc",
		"a (b\ncat <<-\"X\"\nabc\n\tX\nc": "a (b\ncat <<-\"X\"\n_\n\tX\nc",
		"a (b\ncat <<X\nabc":              "a (b\ncat <<X\n_",
	} {
		got := WithoutHeres(text, "_", false, left)
		require.Equal(t, want, got, text)
		require.Equal(t, strings.Count(text, "\n"), strings.Count(got, "\n"), text)
	}
	for text, want := range map[string]string{ // those alone that the text ends
		"cat <<X\nabc\nb":                       "cat <<X\nabc\nb",
		"cat <<X\nabc\nX\nb":                    "cat <<X\n_\nX\nb",
		"cat <<X\nabc\ncat <<Y\ndef\nY\nb":      "cat <<X\nabc\ncat <<Y\n_\nY\nb",
		"a (b\ncat <<X\nabc\ncat <<Y\ndef\nY\n": "a (b\ncat <<X\nabc\ncat <<Y\n_\nY\n",
	} {
		require.Equal(t, want, WithoutHeres(text, "_", true, left), text)
	}
	short := func(string) string { return "" } // what is left of a command of several lines has as many
	require.Equal(t, "cat <<X\n\n\nX\n", WithoutHeres("cat <<X\n$(d\ne)\nX\n", "_", false, short))
	require.NotContains(t, WithoutHeres(strings.Repeat("$(cat <<X\n", 100)+"abc\n", "_", false, func(command string) string { return command }), "abc")
}

// FuzzWithoutHeres: whatever the text holds, it keeps its lines, and nothing is left out of one without a here-document.
func FuzzWithoutHeres(f *testing.F) {
	for _, text := range []string{"cat <<X\nabc $(d) ${{ e }}\nX\nb", "a (b\ncat <<-X\nabc\n\tX", "a `cat <<X\n\\`b\\`\nX\n`"} {
		f.Add(text, true)
		f.Add(text, false)
	}
	f.Fuzz(func(t *testing.T, text string, ended bool) {
		got := WithoutHeres(text, "\x00", ended, func(command string) string { return command })
		require.Equal(t, strings.Count(text, "\n"), strings.Count(got, "\n"))
		if !strings.Contains(text, "<<") {
			require.Equal(t, text, got)
		}
	})
}
