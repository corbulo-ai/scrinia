package jsonfile

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// TestClaims: the paths foundry v1.11.0 writes a run's record to (get_paths), below a project at any depth, and none beside
// them. A record of a run that sent nothing is claimed, and classified as none of the format's.
func TestClaims(t *testing.T) {
	t.Parallel()
	for p, want := range map[string]recordForm{
		"broadcast/Deploy.s.sol/1/run-latest.json":                         recordSent,
		"packages/core/broadcast/Deploy.s.sol/8453/deploy-1733944384.json": recordSent,
		"broadcast/multi/Deploy.s.sol-latest/run.json":                     recordSent,
		"broadcast/Deploy.s.sol/1/dry-run/run-latest.json":                 recordDry,
		"broadcast/multi/dry-run/Deploy.s.sol-latest/run.json":             recordDry,
		".openzeppelin/mainnet.json":                                       recordNone,
		"ignition/deployments/chain-1/journal.jsonl":                       recordNone,
		"broadcast/config.json":                                            recordNone,
		"src/broadcast/channels/list/a.json":                               recordNone,
		"broadcast/Deploy.s.sol/1/run-latest.txt":                          recordNone,
		"package.json": recordNone,
	} {
		require.Equal(t, want, broadcastRecord(p), p)
	}
	for p, want := range map[string]bool{".openzeppelin/mainnet.json": true, "a/.openzeppelin/unknown-81457.json": true, ".openzeppelin/upgrade.lock": false,
		"ignition/deployments/chain-1/journal.jsonl": true, "ignition/deployments/chain-1/artifacts/A#B.json": false, "logs/journal.jsonl": false} {
		require.Equal(t, want, (&Format{}).Claims(p), p)
	}
}

// TestParse_lastKey: of a key stated twice the last member is the one, where the tool reads its file with JSON.parse.
func TestParse_lastKey(t *testing.T) {
	t.Parallel()
	root, err := Parse([]byte(`{"a":1,"b":2,"a":3}`), lastKey)
	require.NoError(t, err)
	require.Len(t, root.Members, 2)
	require.Equal(t, "3", root.Members[0].Text)
}

// TestParseLines: a journal is a line break before each document (file-journal.ts, _appendJsonLine); a list of them.
func TestParseLines(t *testing.T) {
	t.Parallel()
	root, err := ParseLines([]byte("\n{\"a\":1}\n{\"a\":2}"), lastKey)
	require.NoError(t, err)
	require.Len(t, root.Members, 2)
	require.Equal(t, "2", root.Members[1].Members[0].Text)
	_, err = ParseLines([]byte("\n{\"a\":1}\n{\"a\":"), lastKey)
	require.EqualError(t, err, "line 3: the document ends before it is closed")
}

// flat prints a tree: a line per scalar, its path, text and source as written.
func flat(src, at string, n *lang.DataNode) []string {
	switch n.Kind {
	case lang.DataMap, lang.DataList:
		out := []string{at + " " + src[n.Site.Start:n.Site.End]}
		for _, m := range n.Members {
			out = append(out, flat(src, at+"/"+m.Key, m)...)
		}
		return out
	case lang.DataNull:
		return []string{at + " null @" + src[n.Site.Start:n.Site.End]}
	}
	return []string{at + "=" + n.Text + " @" + src[n.Site.Start:n.Site.End]}
}

// TestParse: the trees of JSON's values (RFC 8259), each member's place from its key to the end of its value.
func TestParse(t *testing.T) {
	t.Parallel()
	const src = `{"a": [1.50, "x\ty"], "b" : {"c": null, "d":true}, "e": {}}`
	root, err := Parse([]byte(src), oneKey)
	require.NoError(t, err)
	require.Equal(t, []string{" " + src, `/a "a": [1.50, "x\ty"]`, "/a/=1.50 @1.50", "/a/=x\ty @\"x\\ty\"", `/b "b" : {"c": null, "d":true}`,
		`/b/c null @"c": null`, `/b/d=true @"d":true`, `/e "e": {}`}, flat(src, "", root))
	for in, want := range map[string]string{
		"{\n\"a\": 1,\n\"a\": 2}": "line 3: the key a is stated twice in one object",
		"{\"a\":\n 1":             "line 2: the document ends before it is closed",
		"":                        "line 1: the document ends before it is closed",
		"{}\n{}":                  "line 2: text after the document",
		"[1\n2]":                  "line 2: invalid character '2' after array element",
		strings.Repeat("[", maxDepth+2) + strings.Repeat("]", maxDepth+2): "line 1: the document nests too deep",
	} {
		_, err := Parse([]byte(in), oneKey)
		require.EqualError(t, err, want, "%.20q", in)
	}
}
