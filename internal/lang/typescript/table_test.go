package typescript

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// TestEveryKindHasARow (TR1): for each grammar, the rows that name it cover exactly its concrete named kinds —
// every kind has a row and no row names a kind the grammar lacks — and every context token a row names is a token
// of the grammars it claims.
func TestEveryKindHasARow(t *testing.T) {
	l, err := New()
	require.NoError(t, err)
	for id, g := range map[grammarID]*treesitter.Grammar{grammarTypeScript: l.grammars.ts, grammarTSX: l.grammars.tsx,
		grammarJavaScript: l.grammars.js} {
		var names []string
		for _, r := range table {
			if r.kind == "" || !r.grammars.has(id) {
				continue
			}
			names = append(names, r.kind)
			for _, tok := range r.tokens {
				_, err := g.Token(tok)
				require.NoError(t, err, "row %d %s", r.No, r.Name)
			}
		}
		require.NoError(t, g.CheckTable([]treesitter.KindClass{treesitter.ClassNamed}, names).Err(), "grammar %s", g.Name())
	}
}

// TestTableRows: row numbers are unique, every row has a status, NotModeled rows carry their reason and the
// others none, a context row has a kind row to refine, and only the syntax-gap row names no kind.
func TestTableRows(t *testing.T) {
	seen := map[uint16]string{}
	kindRows := map[string]bool{}
	for _, r := range table {
		if len(r.tokens) == 0 && r.kind != "" && r.Name == r.kind {
			kindRows[r.kind] = true
		}
	}
	for _, r := range table {
		prev, dup := seen[r.No]
		require.False(t, dup, "row %d: %s and %s", r.No, prev, r.Name)
		seen[r.No] = r.Name
		require.NotEqual(t, translate.StatusInvalid, r.Status, r.Name)
		require.Equal(t, r.Status == translate.StatusNotModeled, r.Reason != model.ReasonInvalid, r.Name)
		got, ok := rowByNo(r.No)
		require.True(t, ok)
		require.Equal(t, r.Name, got.Name)
		switch {
		case r.kind == "":
			require.Equal(t, rSyntaxGap, r.No, "only the syntax gap names no kind")
		case r.Name != r.kind:
			require.True(t, kindRows[r.kind], "context row %s refines no kind row", r.Name)
		}
	}
}
