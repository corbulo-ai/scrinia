package memgraph

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// userQueryTexts are user-written queries of the notation's forms: follows built on a written query of the tree
// (bare, with a rule's context set, named and unnamed) and a find of its own.
func userQueryTexts() []string {
	return []string{
		`{"name": "mine", "extends": "origins", "ask": "follow"}`,
		`{"extends": "origins", "ask": "follow"}`,
		`{"name": "entered", "extends": "origins", "ask": "follow", "set": [{"where": {"via": "parameter ← argument"}, "context": "entered"}]}`,
		`{"name": "callers-of", "extends": "reach", "ask": "follow"}`,
		`{"name": "unrouted", "ask": "find", "start": {"kinds": ["value"], "when": {"unmapped": ["no_route"]}}}`,
		`{"name": "narrowed", "extends": "origins", "ask": "follow", "narrow": {"edgeKinds": ["parameter ← argument"]}}`,
	}
}

// decodedWithTheTree is a user's query decoded the long way: every written query of the tree decoded again beside
// it, in a set of its own.
func decodedWithTheTree(t *testing.T, text string, name string) (*Desc, error) {
	t.Helper()
	files, err := embeddedQueryFiles()
	require.NoError(t, err)
	files[name] = []byte(text)
	qs, err := decodeQueries(files, name)
	if err != nil {
		return nil, err
	}
	if err := qs.checkQuery(name); err != nil {
		return nil, err
	}
	return qs.Descs[name], nil
}

// TestUserQuery_decodesTheTreeOnce: the written queries of the tree are decoded once for the process, whatever is
// asked: a user's query is decoded alone, beside the tree's set already held. Any number of user queries (the
// written queries one GraphQL document issues, and those of the documents after it) add no decode of the tree, and
// each decodes to what it decodes to with the whole tree decoded again beside it.
func TestUserQuery_decodesTheTreeOnce(t *testing.T) {
	_, err := Queries()
	require.NoError(t, err)
	before := treeDecodes.Load()

	names := []string{"mine", query.UserQuery, "entered", "callers-of", "unrouted", "narrowed"}
	var got []*Desc
	for round := 0; round < 3; round++ { // three documents' worth of the same queries
		for _, text := range userQueryTexts() {
			d, err := UserQuery([]byte(text))
			require.NoError(t, err, text)
			if round == 0 {
				got = append(got, d)
			}
		}
	}
	require.Equal(t, before, treeDecodes.Load(), "three rounds of user queries decoded the tree's written queries again")

	for i, text := range userQueryTexts() {
		want, err := decodedWithTheTree(t, text, names[i])
		require.NoError(t, err, text)
		require.Equal(t, want, got[i], "query %d decodes as it does beside a tree decoded for it alone: %s", i, text)
	}
	// The tree's own set is as it was: a user's query built on one of its queries changed nothing in it.
	fresh, err := embeddedQueryFiles()
	require.NoError(t, err)
	again, err := DecodeQueries(fresh)
	require.NoError(t, err)
	held, err := Queries()
	require.NoError(t, err)
	require.Equal(t, again.Descs, held.Descs)
	require.Equal(t, again.Subs, held.Subs)
}

// TestUserQuery_concurrent: the tree's set is shared by every user's query, so users' queries decoded at once (the
// graph service answers several documents at a time) read it and write none of it: under the race detector, each
// decodes to what it decodes to alone, and the tree's set is as a fresh decode of the tree.
func TestUserQuery_concurrent(t *testing.T) {
	texts := userQueryTexts()
	want := make([]*Desc, len(texts))
	for i, text := range texts {
		d, err := UserQuery([]byte(text))
		require.NoError(t, err, text)
		want[i] = d
	}
	t.Run("at once", func(t *testing.T) {
		for round := 0; round < 4; round++ {
			for i, text := range texts {
				t.Run(fmt.Sprintf("%d-%d", round, i), func(t *testing.T) {
					t.Parallel()
					d, err := UserQuery([]byte(text))
					require.NoError(t, err, text)
					require.Equal(t, want[i], d, text)
				})
			}
		}
	})
	fresh, err := embeddedQueryFiles()
	require.NoError(t, err)
	again, err := DecodeQueries(fresh)
	require.NoError(t, err)
	held, err := Queries()
	require.NoError(t, err)
	require.Equal(t, again.Descs, held.Descs)
}

// A user's query that is refused is refused as before: a name the tree has, an ask that is no find or follow, a
// file that is no query, and a query the schema refuses.
func TestUserQuery_refusals(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		text string
		// decoder is set when the refusal is the decoder's or the schema check's, whose message must be the one the
		// query gets decoded beside a tree of its own.
		decoder bool
	}{
		{text: `{"name": "origins", "extends": "reach", "ask": "follow"}`},
		{text: `{"name": "x", "ask": "origins", "direction": "backward"}`},
		{text: `not json`},
		{text: `{"name": "x", "extends": "no-such-query", "ask": "follow"}`, decoder: true},
		{text: `{"name": "x", "ask": "find", "start": {"kinds": ["no-such-kind"]}}`, decoder: true},
		{text: `{"name": "x", "extends": "origins", "ask": "follow", "set": [{"where": {"via": "parameter ← argument"}, "context": "sideways"}]}`, decoder: true},
	} {
		_, err := UserQuery([]byte(tt.text))
		require.Error(t, err, tt.text)
		if !tt.decoder {
			continue
		}
		_, wantErr := decodedWithTheTree(t, tt.text, "x")
		require.Error(t, wantErr, tt.text)
		require.Equal(t, fmt.Sprint(wantErr), fmt.Sprint(err), "the refusal says what it said: %s", tt.text)
	}
}
