package gql_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
)

// TestUnreadUses_libraryNames: the names of the library callables are values of the question however they start. Those of a
// fetched npm library start with "@", which elsewhere in a query is a reference to a part of one.
func TestUnreadUses_libraryNames(t *testing.T) {
	t.Parallel()
	rd := pinned(t, map[string]string{
		"package.json": `{"name": "web", "version": "1.0.0", "dependencies": {"@acme/disk": "1.0.0"}}`,
		"app.ts": `import { keep } from "@acme/disk";

export function save(p: string): void {
  keep(p);
}
`,
	}).Internal().Reader
	without, err := gql.UnreadUses(context.Background(), rd, []string{"npm:other.keep"})
	require.NoError(t, err)
	with, err := gql.UnreadUses(context.Background(), rd, []string{"npm:@acme/disk.keep", "@lib/npm/@acme/disk@1.0.0/index.d.ts.Disk.constructor"})
	require.NoError(t, err)
	require.GreaterOrEqual(t, with, without)
	require.Positive(t, with, "the call of keep")
}
