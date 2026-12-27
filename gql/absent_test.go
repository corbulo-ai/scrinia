package gql_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
)

// TestFiles_whatWasNotMeasuredIsNull: a file's class, language, line counts and digest are answered where the index
// measured them and null where it did not — never a default. The checkout holds a Go source file, the
// module file and a text file:
//
//   - m.go is Go source, published by the unit example.com/m: 4 lines, 3 of them not blank, class Source.
//   - docs/notes.txt is claimed by no language: it has no class and no language, it was not read (no
//     digest) and no unit publishes it, so its lines were never counted. It is not Source, and it has not 0 lines
//     (it has 3).
//   - go.mod is read by the Go front end (class Config, a digest) but no unit publishes it: its lines were never
//     counted either (it has 3).
func TestFiles_whatWasNotMeasuredIsNull(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"go.mod":         "module example.com/m\n\ngo 1.22\n",
		"m.go":           "package m\n\n// F returns n.\nfunc F(n int) int { return n }\n",
		"docs/notes.txt": "one\ntwo\nthree\n",
	}
	digest := func(path string) *string {
		sum := sha256.Sum256([]byte(files[path]))
		s := hex.EncodeToString(sum[:])
		return &s
	}
	pin := pinned(t, files)
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess},
		`{ files { total complete rows { path class language lines nonBlank digest unit } } }`, gql.JSON)
	require.NoError(t, err, out)
	type file struct {
		Path     string  `json:"path"`
		Class    *string `json:"class"`
		Language *string `json:"language"`
		Lines    *int    `json:"lines"`
		NonBlank *int    `json:"nonBlank"`
		Digest   *string `json:"digest"`
		Unit     *string `json:"unit"`
	}
	var answer struct {
		Data struct {
			Files struct {
				Total    int    `json:"total"`
				Complete bool   `json:"complete"`
				Rows     []file `json:"rows"`
			} `json:"files"`
		} `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
	require.Empty(t, answer.Errors, out)
	require.Equal(t, 3, answer.Data.Files.Total)
	got := map[string]file{}
	for _, f := range answer.Data.Files.Rows {
		got[f.Path] = f
	}
	str := func(s string) *string { return &s }
	num := func(n int) *int { return &n }
	require.Equal(t, file{Path: "m.go", Class: str("Source"), Language: str("Go"), Lines: num(4), NonBlank: num(3),
		Digest: digest("m.go"), Unit: str("example.com/m")}, got["m.go"])
	require.Equal(t, file{Path: "docs/notes.txt"}, got["docs/notes.txt"],
		"a file no language claims: nothing of it was measured")
	mod := got["go.mod"]
	require.Equal(t, str("Config"), mod.Class)
	require.Equal(t, digest("go.mod"), mod.Digest)
	require.Nil(t, mod.Unit)
	require.Nil(t, mod.Lines, "no unit publishes go.mod: its lines were not counted")
	require.Nil(t, mod.NonBlank)

	// the text answer shows no class for the file that has none
	sess, err = gql.OpenSession("")
	require.NoError(t, err)
	text, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess}, `{ files { rows { path class } } }`, gql.Text)
	require.NoError(t, err)
	require.NotContains(t, text, "notes.txt  Source")
	require.Contains(t, text, "notes.txt")
}
