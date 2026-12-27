package shellscript

import (
	"fmt"
	"strings"
	"testing"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
	"github.com/corbulo-ai/scrinia/internal/testexec"
	"github.com/corbulo-ai/scrinia/internal/withheld"
	"github.com/stretchr/testify/require"
)

// rows are the stored commands of a script.
func rows(t *testing.T, text string) []string {
	t.Helper()
	file, err := (&Format{}).Read(lang.File{}, []byte(text))
	require.NoError(t, err)
	commands, ok := file.Docs[0].Root.Member("commands")
	require.True(t, ok)
	out := []string{}
	for _, m := range commands.Members {
		out = append(out, m.Text)
	}
	return out
}

// TestClaims_Classify: a file is a shell script by its ending, or by its first line where its name has none.
func TestClaims_Classify(t *testing.T) {
	t.Parallel()
	f, err := New(nil)
	require.NoError(t, err)
	for _, c := range []struct {
		path, text     string
		claimed, given bool
	}{
		{"scripts/run.sh", "a\n", true, true},
		{"run.bash", "", true, true},
		{"run.sh", "#!/usr/bin/env python3\n", true, false},
		{"run.sh", "#!/bin/zsh\n", true, false},
		{"run.sh", "a\x00b", true, false},
		{"entrypoint", "#!/bin/sh -e\na\n", true, true},
		{"entrypoint", "#! /usr/bin/env -S bash -x\n", true, true},
		{"entrypoint", "#!/usr/local/bin/bash", true, true},
		{"entrypoint", "a\n#!/bin/sh\n", true, false},
		{"LICENSE", "The licence", true, false},
		{"tool", "#!/usr/bin/env node\n", true, false},
		{"run.zsh", "", false, false},
		{"run.sh.tmpl", "", false, false},
		{".envrc", "", false, false},
	} {
		require.Equal(t, c.claimed, f.Claims(c.path), c.path)
		if !c.claimed {
			continue
		}
		got, err := f.Classify(c.path, []byte(c.text), nil)
		require.NoError(t, err)
		require.Equal(t, c.given, got.Ignored != lang.IgnoredNotLanguage, "%s: %q", c.path, c.text)
	}
}

// TestRead: a row per complete command with its place, the shell of the first line, and the part that is not read.
func TestRead(t *testing.T) {
	t.Parallel()
	text := "#!/bin/bash\nset -e\n\nif a; then\n  b\nfi # c\nd; e\nfor\n"
	file, err := (&Format{}).Read(lang.File{}, []byte(text))
	require.NoError(t, err)
	root := file.Docs[0].Root
	shell, ok := root.Member("shell")
	require.True(t, ok)
	require.Equal(t, "bash", shell.Text)
	require.Equal(t, model.Site{End: uint32(strings.Index(text, "\n"))}, shell.Site)
	require.Equal(t, []string{"set -e", "if a; then\n  b\nfi", "d; e"}, rows(t, text))
	commands, _ := root.Member("commands")
	at := uint32(strings.Index(text, "if a"))
	require.Equal(t, model.Site{Start: at, End: at + uint32(len("if a; then\n  b\nfi"))}, commands.Members[1].Site)
	require.Equal(t, []model.Site{{Start: uint32(strings.Index(text, "for")), End: uint32(len(text))}}, file.Skipped)
	_, ok = func() (*lang.DataNode, bool) {
		file, err := (&Format{}).Read(lang.File{}, []byte("a"))
		require.NoError(t, err)
		return file.Docs[0].Root.Member("shell")
	}()
	require.False(t, ok)
}

// TestShellOf: what the first line has the script run by, with its options.
func TestShellOf(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{"#!/bin/sh -e\na": "sh -e", "#! /usr/bin/env -S A=1 bash -x -e\n": "bash -x -e", "#!/usr/bin/env dash": "dash",
		"#!/usr/bin/env -S python3 -u": "", "a\n#!/bin/sh": "", "#!": ""} {
		got, _ := shellOf([]byte(text))
		require.Equal(t, want, got, text)
	}
}

// secrets are commands beside what is stored of each, with _ for the byte that stands for what is withheld. The values
// are made up here.
var secrets = []struct{ text, want string }{
	{`KEY=abc run`, `KEY=_ run`},
	{`export API_KEY='a"b' PORT=1`, `export API_KEY="_" PORT=1`},
	{`A="${PRIVATE_KEY:-0xabc}" run`, `A="${PRIVATE_KEY:-"_"}" run`},
	{`KEY=${KEY:=abc}`, `KEY=${KEY:=_}`},
	{`KEY="$OTHER" run`, `KEY="$OTHER" run`},
	{`KEY=$(cat /run/secrets/key)`, `KEY=$(cat /run/secrets/key)`},
	{`KEY=$(echo abc | base64)`, `KEY=_`},
	{`KEYS=(abc "$B" def)`, `KEYS=(_ "$B" _)`},
	{`run --private-key abc --port 1`, `run --private-key _ --port 1`},
	{`run --private-key --port 1`, `run --private-key --port 1`},
	{`run --password=abc "--token=$T-d"`, `run --password=_ "--token=""$T""_"`},
	{`[ "$1" = "--key" ] && run --no-key b`, `[ "$1" = "--key" ] && run --no-key b`},
	{`jq '.app.token_pairs=[1] | .a["key"]="b"' f`, `jq '.app.token_pairs=[1] | .a["key"]="b"' f`},
	{`echo "PORT=1 KEY=abc" >f`, `echo "PORT=1 KEY=""_" >f`},
	{`echo "//registry.example/:_authToken=abc" >f`, `echo "//registry.example/:_authToken=""_" >f`},
	{`npm publish --//registry.example/:_authToken=abc x`, `npm publish --//registry.example/:_authToken=_ x`},
	{`run ` + "npm" + `_` + strings.Repeat("a", 36) + ` x`, `run _ x`},
	{`MAX_TOKENS=4096 PASSWORD_MIN_LENGTH=12 TOKEN=4096 run --max-tokens 4096 --token 4096`, `MAX_TOKENS=4096 PASSWORD_MIN_LENGTH=12 TOKEN=_ run --max-tokens 4096 --token _`},
	{`export "${A}_KEY=abc" "$A_URL=x KEY=abc"`, `export "${A}""_KEY=""_" "$A_URL""=x KEY=""_"`},
	{`echo "a=$b PORT=1 KEY=$C"`, `echo "a=$b PORT=1 KEY=$C"`},
	{`echo "GENESIS_HASH=` + hex64 + ` KEY=abc"`, `_`},
	{`key=${key#abc} b=${key/abc/d}`, `key=${key#abc} b=${key/abc/d}`},
	{`token() { a; }`, `token() { a; }`},
	{`run --genesis-hash 0x` + hex64, `run --genesis-hash 0x` + hex64},
	{`GENESIS_HASH=0x` + hex64 + ` run`, `GENESIS_HASH=0x` + hex64 + ` run`},
	{`run 0x` + hex64, `run _`},
	{`[ "$A" = ` + hex64 + ` ] && b`, `[ "$A" = _ ] && b`},
	{`case $a in ` + hex64 + `) b;; esac`, `case $a in _) b;; esac`},
	{`run "$(sign --key abc)" x`, `run "$(sign --key _)" x`},
	{"run `sign --key abc`", "run `sign --key _`"},
	{"run `sign --key \\`c abc\\` --key d`", "run `_`"},
	{"run `a # note\n\\`b\\`` c", "run `_\n` c"},
	{`curl -H "Authorization: Bearer abc" -H 'X-Api-Key: a'"b" c`, `curl -H "Authorization: Bearer ""_" -H "X-Api-Key: ""_" c`},
	{`curl -H "Authorization: Bearer $T" c`, `curl -H "Authorization: Bearer $T" c`},
	{`curl -H Authorization:abc c`, `curl -H Authorization:_ c`},
	{`curl -d '{"user":"me","password":"abc"}' c`, `curl -d "{\"user\":\"me\",\"password\":\"""_" c`},
	{`curl -d "{\"token\":\"$T\"}" c`, `curl -d "{\"token\":\"$T\"}" c`},
	{"curl -d '{\"token\":\"abc\"}' -d @- <<X\n{\"token\":\"def\"}\nX", "curl -d \"{\\\"token\\\":\\\"\"\"_\" -d @- <<X\n\nX"},
	{`run --bootnodes ` + node, `run --bootnodes ` + node},
	{`run --bootnodes=` + node + ` && A="` + node + `" b`, `run --bootnodes=` + node + ` && A="` + node + `" b`},
	{`SEEDS="` + node + `,abc"`, `SEEDS="_"`},
	{`git clone https://` + hex64[:40] + `@github.com/a/b`, `git clone https://_@github.com/a/b`},
	{`git clone https://abc@github.com/a/b`, `git clone https://_@github.com/a/b`},
	{`git clone "https://$T@github.com/a/b" "https://me:$P@h/x"`, `git clone "https://$T@github.com/a/b" "https://me:$P@h/x"`},
	{`DB_URL="postgres://me:abc@$HOST/x" run`, `DB_URL="postgres://_@""$HOST""/x" run`},
	{`DB_URL=${DB_URL:-postgres://me:abc@h/x}`, `DB_URL=${DB_URL:-_}`},
	{`run https://me:abc@h/x https://h/x?access_token=abc`, `run https://_@h/x https://h/x?access_token=_`},
	{`run apple banana cherry orange lemon melon grape peach plum mango papaya guava`, `_`},
	{`run --rpc https://rpc.example/v3/0123456789abcdef0123456789abcdef`, `run --rpc https://rpc.example/v3/_`},
	{"KEY=abc$(b # note\n) c", "KEY=_$(b \n) c"},
	{"a \\\n  --key \"b\nc\" # note\nd", "a \\\n  --key \"_\"\\\n"},
	{"if a; then # note\n  b # note\nfi", "if a; then \n  b \nfi"},
	{"cat <<X\nnote $a\nX\n", "cat <<X\n\nX\n"},
	{"cat <<X | b\nnote $(c)\nX\n", "cat <<X | b\n_\nX\n"},
	{"cat <<'X'\nnote $(c)\nX\n", "cat <<'X'\n\nX\n"},
}

const (
	hex64 = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
	node  = "enode://" + hex64 + hex64 + "@10.0.0.1:30303"
)

// marked has _ for each mark of a stored command.
var marked = strings.NewReplacer(withheld.Published, "_", withheld.Unpublished, "_", Withheld, "_")

// TestStored: what is held back, beside near misses; what is stored reads as one command on the same lines.
func TestStored(t *testing.T) {
	t.Parallel()
	for _, c := range secrets {
		read, unread := shellline.Parse(c.text)
		require.Equal(t, -1, unread, c.text)
		got := stored(c.text, read[0], nil)
		require.Equal(t, strings.TrimSuffix(c.want, "\n"), strings.TrimSuffix(marked.Replace(got), "\n"), c.text)
		same(t, c.text[read[0].I:read[0].J], got)
	}
}

// same asserts that a command as it is stored is one command on as many lines.
func same(t *testing.T, text, stored string) {
	t.Helper()
	require.Equal(t, strings.Count(text, "\n"), strings.Count(stored, "\n"), "%q: %q", text, stored)
	again, unread := shellline.Parse(stored)
	require.Equal(t, -1, unread, "%q: %q", text, stored)
	require.Len(t, again, 1, "%q: %q", text, stored)
}

// TestStored_growth: eight times the secrets in one command cost about eight times the time (looking through all of them
// for each makes it sixty-four).
func TestStored_growth(t *testing.T) {
	const short, longer, most = 250, 8, 16.0
	op := func(n int) func() {
		var text strings.Builder
		text.WriteString("f() {\n")
		for i := range n {
			fmt.Fprintf(&text, "KEY=a$(d --key e) run --token \"b$y\" # c\ncurl -u e:f\nHASH=%s$(d --key e)\n", hex64[i%len("0011"):]+hex64[:i%len("0011")])
		}
		text.WriteString("}\n")
		read, unread := shellline.Parse(text.String())
		require.Equal(t, -1, unread)
		return func() { stored(text.String(), read[0], options) }
	}
	require.Less(t, testexec.ThreadCPUGrowth(t, op(short), op(longer*short)), most)
}

// TestStored_growthOfAWord: the same for one word that gives many names a value: each is looked at once, not all that follows it.
func TestStored_growthOfAWord(t *testing.T) {
	const short, longer, most = 200, 8, 16.0
	op := func(unit string) func(int) func() {
		return func(n int) func() {
			text := `echo "` + hex64 + " " + strings.Repeat(unit, n) + `"`
			read, unread := shellline.Parse(text)
			require.Equal(t, -1, unread)
			return func() { stored(text, read[0], options) }
		}
	}
	for _, unit := range []string{"a=/b ", "a=$b ", "KEY=$b ", "Bearer $a ", "curl -u $a:$b "} {
		require.Less(t, testexec.ThreadCPUGrowth(t, op(unit)(short), op(unit)(longer*short)), most, unit)
	}
}

// options are some for the tests of what does not depend on which there are; the catalogue's are tested in internal/registry.
var options = withheld.Options{{Programs: []string{"curl"}, Letters: "u", Alone: "s", Flags: []string{"--user"}}, {Programs: []string{"openssl"}, Flags: []string{"-pass"}, Prefix: "pass:"}}

// FuzzRead: whatever a script holds, each stored row is one command on the lines of the script's.
func FuzzRead(f *testing.F) {
	for _, c := range secrets {
		f.Add(c.text)
	}
	f.Add("curl -su a:$b-c d; sh -c 'curl -u \"a b\"' \"$(curl --user=a)\"; openssl enc -pass pass:a$(b # c\n)")
	f.Fuzz(func(t *testing.T, text string) {
		if strings.Contains(text, Withheld) {
			t.Skip("no script holds the byte (Classify)")
		}
		read, _ := shellline.Parse(text)
		for _, c := range read {
			same(t, text[c.I:c.J], stored(text, c, options))
		}
	})
}
