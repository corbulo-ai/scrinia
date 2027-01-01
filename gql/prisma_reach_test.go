package gql_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestPrisma_importedAlone: a file that imports nothing but the client, or nothing but a type that a file of the project passes on from the library,
// knows what the client has: what it imports says so without naming the library.
func TestPrisma_importedAlone(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, map[string]string{"prisma/schema.prisma": prismaSchema, "db.ts": `import { PrismaClient } from "@prisma/client";
class Single {
  static get(): PrismaClient { return new PrismaClient(); }
}
const plainly = () => { const c = new PrismaClient(); return c; };
export const single = globalThis.db ?? Single.get();
export const made = new PrismaClient();
export const given = plainly();
export * from "@prisma/client";
`, "a.ts": `import { single } from "./db";
export const a = (id: string) => single.project.findFirst({ where: { id } });
`, "b.ts": `import { made } from "./db";
export const b = (id: string) => made.project.findFirst({ where: { id } });
`, "c.ts": `import { given } from "./db";
export const c = (id: string) => given.project.findFirst({ where: { id } });
`, "d.ts": `import { type Prisma } from "./db";
export const d = (id: string, tx: Prisma.TransactionClient) => tx.project.findFirst({ where: { id } });
`, "package.json": `{"name":"m","version":"1.0.0"}`, "tsconfig.json": `{"compilerOptions":{"module":"commonjs","strict":true}}`})
	require.Empty(t, h.Failed)
	var got struct {
		Collections struct {
			Rows []struct {
				Accesses gqlRows[struct{ Place string }]
			}
		}
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ collections(named: ["projects"]) { rows { accesses(mode: [Read]) { total rows { place } } } } }`, &got)
	require.Len(t, got.Collections.Rows, 1)
	var at []string
	for _, o := range got.Collections.Rows[0].Accesses.Rows {
		at = append(at, o.Place)
	}
	slices.Sort(at)
	require.Equal(t, []string{"a.ts:2", "b.ts:2", "c.ts:2", "d.ts:2"}, at)
}
