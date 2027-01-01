package gql_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestPrisma_rawOfAnyType: a raw query of a client that is typed as one of two, or that nobody states the type of, is read all the same.
func TestPrisma_rawOfAnyType(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, map[string]string{"prisma/schema.prisma": prismaSchema, "m.ts": "import { PrismaClient, Prisma } from \"@prisma/client\";\n" +
		"export const a = (db: PrismaClient | Prisma.TransactionClient, id: string) => db.$queryRaw`SELECT id FROM projects WHERE id = ${id} FOR UPDATE`;\n" +
		"export const b = (ctx: any, id: string) => ctx.db.$executeRaw`DELETE FROM projects WHERE id = ${id}`;\n" +
		"export const c = (db: PrismaClient | Prisma.TransactionClient, id: string) => db.project.findFirst({ where: { id } });\n",
		"package.json": `{"name":"m","version":"1.0.0"}`, "tsconfig.json": `{"compilerOptions":{"module":"commonjs","strict":true}}`})
	require.Empty(t, h.Failed)
	var got struct {
		Ops gqlRows[struct {
			Place        string
			StoreTouches []struct {
				Mode       string
				ByName     bool
				Collection struct{ Name string }
			}
		}]
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ ops(effect: [Store], op: [Call]) { total rows { place storeTouches { mode byName collection { name } } } } }`, &got)
	var rows []string
	for _, o := range got.Ops.Rows {
		for _, x := range o.StoreTouches {
			rows = append(rows, fmt.Sprintf("%s %s %s %v", o.Place, x.Mode, x.Collection.Name, x.ByName))
		}
	}
	slices.Sort(rows)
	require.Equal(t, []string{"m.ts:2 Read projects false", "m.ts:3 Delete projects true", "m.ts:4 Read projects false"}, rows)
}

// TestPrisma_partlyRead: a call that may bring tables along in a way that isn't read says that its statement isn't wholly known; one that brings
// them in the open says nothing of the kind, nor one that only orders or limits.
func TestPrisma_partlyRead(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, map[string]string{"prisma/schema.prisma": prismaSchema, "m.ts": `import { PrismaClient, Prisma } from "@prisma/client";
const db = new PrismaClient();
export const a = (id: string, all: boolean) => db.apiKey.findMany({ where: { id }, ...(all && { include: { project: true } }) });
export const b = (id: string, include: Prisma.ApiKeyInclude) => db.apiKey.findMany({ where: { id }, include });
export const c = (id: string) => db.apiKey.findMany({ where: { id }, include: { project: true } });
export const d = (id: string, take: number) => db.apiKey.findMany({ where: { id }, take, orderBy: { note: "asc" } });
`, "package.json": `{"name":"m","version":"1.0.0"}`, "tsconfig.json": `{"compilerOptions":{"module":"commonjs","strict":true}}`})
	require.Empty(t, h.Failed)
	var got struct {
		Ops gqlRows[struct {
			Place        string
			StoreTouches []struct{ BuiltText bool }
		}]
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ ops(effect: [Store], op: [Call]) { total rows { place storeTouches { builtText } } } }`, &got)
	open := map[string]bool{}
	for _, o := range got.Ops.Rows {
		for _, x := range o.StoreTouches {
			open[o.Place] = x.BuiltText
		}
	}
	require.Equal(t, map[string]bool{"m.ts:3": true, "m.ts:4": true, "m.ts:5": false, "m.ts:6": false}, open)
}

// TestPrisma_byName: where nobody says what the receiver is, a model's name with an operation of the client behind it says that it is the client.
// On an object of a known type, with a name that is no model's or with another method it says nothing.
func TestPrisma_byName(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, map[string]string{"prisma/schema.prisma": prismaSchema, "m.ts": `import { router } from "somewhere";
class Api { project = { findFirst: (q: unknown) => q } }
export const a = router(({ ctx, id }) => ctx.db.project.findFirst({ where: { id } }));
export const b = (api: Api, id: string) => api.project.findFirst({ where: { id } });
export const c = router(({ ctx, id }) => ctx.db.projects.findFirst({ where: { id } }));
export const d = router(({ ctx, id }) => ctx.db.project.useQuery({ where: { id } }));
`, "db.ts": "import { PrismaClient } from \"@prisma/client\";\nexport const db = new PrismaClient();\nexport const all = () => db.apiKey.findMany();\n", "package.json": `{"name":"m","version":"1.0.0"}`, "tsconfig.json": `{"compilerOptions":{"module":"commonjs","strict":true}}`})
	require.Empty(t, h.Failed)
	var got struct {
		Collections struct {
			Rows []struct {
				Accesses gqlRows[struct{ Place string }]
			}
		}
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ collections(named: ["projects"]) { rows { accesses { total rows { place } } } } }`, &got)
	var at []string
	for _, c := range got.Collections.Rows {
		for _, o := range c.Accesses.Rows {
			at = append(at, o.Place)
		}
	}
	slices.Sort(at)
	require.Equal(t, []string{"m.ts:3"}, at)
	// and it says so itself
	var said struct {
		Ops gqlRows[struct {
			Place        string
			StoreTouches []struct{ ByName, BuiltText bool }
		}]
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ ops(effect: [Store], op: [Call]) { total rows { place storeTouches { byName builtText } } } }`, &said)
	marks := map[string]bool{}
	for _, o := range said.Ops.Rows {
		for _, x := range o.StoreTouches {
			marks[o.Place] = x.ByName
			require.False(t, x.BuiltText)
		}
	}
	require.Equal(t, map[string]bool{"m.ts:3": true, "db.ts:3": false}, marks)
}
