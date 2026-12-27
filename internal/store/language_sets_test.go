package store

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// languageHeader stands for a language's own section set (a header record): in no store layout.
type languageHeader struct {
	Head struct{ Arith uint8 }
	Key  []uint32
	Line []uint32
}

// TestLanguageSetOfAnotherStoreLayoutIsReadAsWritten: a blob another store layout wrote, read by the names the store
// keeps for that layout (which state the store's sets only), still reads a language's own section set: its layout is
// the language's (in the unit keys and the blob's LangVersion), so it is read as written. Before, a reused parse
// output of the previous store layout failed ("the generation's names hold no table set golang.headerRecord") and the
// run stopped: the bump batch 2 run on vspd.
func TestLanguageSetOfAnotherStoreLayoutIsReadAsWritten(t *testing.T) {
	want := languageHeader{Key: []uint32{3, 4}, Line: []uint32{10, 20}}
	want.Head.Arith = 2
	b := NewBuilder(KindBody, NewStamps(1))
	require.NoError(t, b.Add(SecLanguage, 0, 0, &want))
	data, err := b.Bytes()
	require.NoError(t, err)
	blob, err := Parse(data)
	require.NoError(t, err)
	older, err := parseNames([]byte(strings.Replace(string(ownNames), "\nc Locals.Site 8 ", "\nc Locals.Origin 8 ", 1)))
	require.NoError(t, err)
	require.NotNil(t, older)
	blob.names, blob.bound = older, true

	var got languageHeader
	require.NoError(t, blob.View(0, SecLanguage, &got))
	require.Equal(t, want, got)

	// a set of the store's own layout the names omit is still corrupt
	_, err = (&Names{sets: map[string][]storedLeaf{}, enums: map[string]storedEnum{}}).bind(storedSets[0])
	require.ErrorIs(t, err, ErrCorrupt)
}
