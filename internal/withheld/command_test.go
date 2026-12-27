package withheld

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// someOptions are some for the test of what does not depend on which there are; the table's are tested in registry and detect.
var someOptions = Options{{Flags: []string{"--private-key"}}, {Programs: []string{"tool"}, After: []string{"login"}, Letters: "p"}}

// TestCommand_growth: a text ten times as long is read in ten times the characters, flat or nested, quotes closed or not;
// and what is nested deeper than is read is
func TestCommand_growth(t *testing.T) {
	t.Parallel()
	const key = "0x1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a7988"
	for name, text := range map[string]func(n int) string{
		"flat":              func(n int) string { return strings.Repeat("cast send --private-key a \"b c\" $(d) && ", n) },
		"one word":          func(n int) string { return strings.Repeat("'a'\"b\"c", n) },
		"substitutions":     func(n int) string { return strings.Repeat("$(", n) + "a" + strings.Repeat(")", n) },
		"not closed":        func(n int) string { return strings.Repeat("$(a ", n) },
		"quotes":            func(n int) string { return strings.Repeat("\"a 'b ", n) },
		"secrets":           func(n int) string { return "--private-key " + strings.Repeat("a$(b --private-key c)", n) },
		"nested secrets":    func(n int) string { return strings.Repeat("--private-key \"$(", n) + "a" + strings.Repeat(")\"", n) },
		"quotes not closed": func(n int) string { return strings.Repeat("${a \\\"b `c ", n) },
	} {
		read := func(n int) float64 {
			r := &commandReader{options: someOptions}
			r.without(text(n), 0)
			return float64(r.read)
		}
		require.InDelta(t, 10, read(20000)/read(2000), 1, name)
	}
	for _, deep := range []int{1, maxNested, maxNested + 1, 1000} {
		got := someOptions.Command(strings.Repeat("$(", deep) + "cast send --private-key " + key + strings.Repeat(")", deep))
		require.NotContains(t, got, key)
		require.Contains(t, got, Mark)
		require.Equal(t, deep <= maxNested, strings.Contains(got, "cast send --private-key "+Mark), "%d deep", deep)
	}
}

// TestCommandIn: a text is read as a command only where it names a program of the options or gives one a secret; any other value stays.
func TestCommandIn(t *testing.T) {
	const key = "0x1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a7988"
	for text, want := range map[string]string{
		"tool login -p apple":                                               "tool login -p _",
		"/usr/bin/tool login -p apple":                                      "/usr/bin/tool login -p _",
		"--private-key " + key + " --slow":                                  "--private-key _ --slow", // the options of a command another line writes
		"$(shell tool login -p apple)":                                      "$(shell tool login -p _)",
		"DB_PASSWORD=apple tool x":                                          "DB_PASSWORD=_ tool x",
		"tool x\nother --password apple":                                    "tool x\nother --password _",
		"KEY=$$(tool read 'a | b') tool x":                                  "KEY=$$(tool read 'a | b') tool x", // a makefile's second dollar, and the quotes inside
		"tool login -p \"a$(b 'c;d')\"":                                     "tool login -p \"_$(b 'c;d')\"",
		"tool login -p $(or $(PW),apple)":                                   "tool login -p _", // a function of make, and no command
		"tool login -p '${{ secrets.PW || 'apple' }}'":                      "tool login -p '${{ secrets.PW || '_' }}'",
		"tool login -p a${{ secrets.PW }}":                                  "tool login -p _${{ secrets.PW }}",
		"tool login -p ${{ secrets['PW'] || 'apple' }}":                     "tool login -p ${{ secrets['PW'] || '_' }}",
		"API_TOKEN=\"${{ secrets['PW'] }}\" tool --token='${{ env['T'] }}'": "API_TOKEN=\"${{ secrets['PW'] }}\" tool --token='${{ env['T'] }}'",
		"tool login -p `b c`":                                               "tool login -p `b c`",
		"--private-key $(KEY)":                                              "--private-key $(KEY)",
		"other login -p apple --password apple":                             "other login -p apple --password apple",
		"apple":                                                             "apple",
		key:                                                                 key,
		"https://me:apple@host/x DB_PASSWORD=pear":                          "https://me:apple@host/x DB_PASSWORD=pear",
		"": "",
	} {
		require.Equal(t, want, marks.Replace(someOptions.CommandIn(text)), text)
	}
}

// TestWords: a command given as a list is stored without the words that are secrets, as one given as a line is. | parts the words, _ stands
// for what is cut, and what is before || is another list's: an entrypoint, whose command this is.
func TestWords(t *testing.T) {
	const key = "0x1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a7988"
	for _, row := range [][2]string{
		{"tool|login|-p|apple", "tool|login|-p|_"},
		{"tool||login|-p|apple", "login|-p|_"}, // the program is the entrypoint's
		{"other||login|-p|apple", "login|-p|apple"},
		{"a|--private-key|" + key + "|--private-key=" + key, "a|--private-key|_|--private-key=_"},
		{"a|--private-key|$KEY|--private-key=${KEY}", "a|--private-key|$KEY|--private-key=${KEY}"},
		{"a|--password|two words|b c", "a|--password|_|b c"}, // by the option's name
		{"env|DB_PASSWORD=apple|MODE=x y|a", "env|DB_PASSWORD=_|MODE=x y|a"},
		{"a|" + key + "|--key-file|./k.pem", "a|_|--key-file|./k.pem"},
		{"sh|-c|tool login -p apple && b", "sh|-c|tool login -p _ && b"},
		{"sh|-c|DB_PASSWORD=apple tool x", "sh|-c|DB_PASSWORD=_ tool x"},
		{"run|a --private-key " + key, "run|a --private-key _"}, // a word that holds a command
		{"a|--node=https://me:apple@host/x|https://host/v2/aB3dE5fG7hJ9kL1mN2pQ4rS6", "a|--node=https://_@host/x|https://host/v2/_"},
		{"it's|a \"quote|", "it's|a \"quote|"},
	} {
		var before []string
		words := row[0]
		if b, w, ok := strings.Cut(row[0], "||"); ok {
			before, words = strings.Split(b, "|"), w
		}
		got := someOptions.Words(before, strings.Split(words, "|"))
		require.Equal(t, row[1], marks.Replace(strings.Join(got, "|")), row[0])
	}
	require.Empty(t, someOptions.Words(nil, nil))
}

// marks has _ for each mark of a text.
var marks = strings.NewReplacer(Published, "_", Unpublished, "_", Mark, "_")

// TestMarkOf: a mark says what a withheld value's keys are where it is nothing but keys, and says the same of a mark.
func TestMarkOf(t *testing.T) {
	const known, own = "0xac0974bec39a17e36ba4a6b4d238ff944bacb478cbed5efcae784d7bf4f2ff80", "0x1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a7988"
	const phrase = "test test test test test test test test test test test junk"
	for text, want := range map[string]string{
		known: Published, known[2:]: Published, phrase: Published, known + "," + known[2:]: Published,
		own: Unpublished, own[2:]: Unpublished, "one two three four five six seven eight nine ten eleven twelve": Unpublished,
		known + "," + own: Published + "," + Unpublished, own + ", " + known: Published + "," + Unpublished,
		"": Mark, "made-up": Mark, known + ",made-up": Mark, "echo " + known: Mark, known + "0": Mark, known[:64]: Mark, "echo " + phrase: Mark, "$KEY": Mark,
	} {
		got := MarkOf(text)
		require.Equal(t, want, got, text)
		require.Equal(t, want, MarkOf(got), text)
		require.Contains(t, got, Mark)
	}
}

// TestCommand_marks: a mark stands for the key alone, also in the place of a variable's value, and a command read again is the same.
func TestCommand_marks(t *testing.T) {
	const known, own = "0xac0974bec39a17e36ba4a6b4d238ff944bacb478cbed5efcae784d7bf4f2ff80", "0x1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a7988"
	for text, want := range map[string]string{
		"cast send --private-key " + known:                      "cast send --private-key " + Published,
		"cast send --private-key ${KEY:-" + known + "}":         "cast send --private-key ${KEY:-" + Published + "}",
		"cast send --private-key \"${KEY-" + own + "}\"":        "cast send --private-key \"${KEY-" + Unpublished + "}\"",
		"cast send --private-key ${KEY:-${OTHER:-" + own + "}}": "cast send --private-key ${KEY:-${OTHER:-" + Unpublished + "}}",
		"cast send --private-key ${KEY:-$OTHER}":                "cast send --private-key ${KEY:-$OTHER}",
		"cast send --private-key pre${KEY:-" + own + "}":        "cast send --private-key " + Mark + "${KEY:-" + Unpublished + "}",
		"cast send --private-key ${KEY:-" + own:                 "cast send --private-key " + Mark, // not closed
		"cast send --private-keys " + known + "," + own:         "cast send --private-keys " + Published + "," + Unpublished,
	} {
		got := someOptions.Command(text)
		require.Equal(t, want, got, text)
		require.Equal(t, want, someOptions.Command(got), text)
	}
	require.NotContains(t, someOptions.Command("cast send --private-key "+strings.Repeat("${K:-", 1000)+own+strings.Repeat("}", 1000)), own[2:])
}
