package gql_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

const prismaSchema = `generator client {
  provider = "prisma-client-js"
}
datasource db {
  provider = "postgresql"
  url      = env("DATABASE_URL")
}
model Project {
  id    String   @id
  orgId String   @map("org_id")
  keys  ApiKey[]
  @@map("projects")
}
model ApiKey {
  id        String  @id
  projectId String  @map("project_id")
  note      String?
  uses      Int     @default(0)
  project   Project @relation(fields: [projectId], references: [id])
  @@unique([projectId, note])
  @@map("api_keys")
}
`

// TestPrisma: the calls of a client that a tool writes from a schema file, which no checkout has, are the statements that they send: the table
// of the model, its columns by their names there, the tables of relations in conditions, in what is brought along and in what is written with
// it. The client is found wherever it goes: an extended one, one in a transaction, in a parameter and in a field of a class.
func TestPrisma(t *testing.T) {
	t.Parallel()
	lines := []string{
		`import { PrismaClient, Prisma } from "@prisma/client";`, "",
		`const base = new PrismaClient();`, "",
		`export const db = base.$extends({ name: "retry" });`, "",
		`export const one = (projectId: string) => db.apiKey.findFirst({ where: { projectId }, include: { project: true } });`, "Read api_keys projects | api_keys.project_id projects.id",
		`export const two = (tx: Prisma.TransactionClient, id: string) => tx.apiKey.update({ where: { id }, data: { note: "x", uses: { increment: 1 } } });`, "Update api_keys | api_keys.id | api_keys.note api_keys.uses",
		`export const inTx = (id: string) => db.$transaction(async (tx) => { await tx.project.deleteMany({ where: { id } }); });`, "Delete projects | projects.id",
		`export const related = (orgId: string) => db.apiKey.findMany({ where: { project: { orgId }, OR: [{ note: { in: ["a"] } }, { uses: 0 }] }, select: { id: true } });`, "Read api_keys projects | api_keys.note api_keys.uses projects.id projects.org_id",
		`export const some = (id: string) => db.project.findMany({ where: { keys: { some: { id } } } });`, "Read api_keys projects | api_keys.id api_keys.project_id",
		`export const both = (projectId: string, note: string) => db.apiKey.findUnique({ where: { projectId_note: { projectId, note } } });`, "Read api_keys | api_keys.note api_keys.project_id",
		`export const made = (orgId: string) => db.project.create({ data: { orgId, keys: { create: { note: "n" } } } });`, "Insert api_keys projects |  | api_keys.note projects.org_id",
		`export const tied = (p: string) => db.apiKey.create({ data: { note: "n", project: { connect: { id: p } } } });`, "Insert api_keys |  | api_keys.note api_keys.project_id",
		`export const many = (ids: string[], p: string) => db.apiKey.createMany({ data: ids.map((id) => ({ id, projectId: p })) });`, "Insert api_keys |  | api_keys.id api_keys.project_id",
		`export const upsert = (id: string, p: string) => db.apiKey.upsert({ where: { id }, create: { id, projectId: p }, update: { note: "u" } });`, "Insert Update api_keys | api_keys.id | api_keys.id api_keys.note api_keys.project_id",
		`export const held = (id: string, more: object) => { const where = { id, ...more }; return db.project.count({ where }); };`, "Read projects | projects.id ?",
		`export const given = (where: Prisma.ApiKeyWhereInput) => db.apiKey.findMany({ where });`, "Read api_keys |  ?",
		"export const raw = (id: string, l?: string) => db.$queryRaw<{ id: string }[]>`SELECT id FROM projects WHERE org_id = ${id} ${l ? Prisma.sql`LIMIT 1` : Prisma.empty}`;", "Read projects | projects.org_id ?",
		`export class Repo { constructor(private readonly client: PrismaClient) {} get(id: string) { return this.client.project.findUnique({ where: { id } }); } }`, "Read projects | projects.id",
		`export const none = (id: string) => db.nothing.findUnique({ where: { id } });`, "",
	}
	var src, want []string
	for i := 0; i < len(lines); i += 2 {
		src, want = append(src, lines[i]), append(want, lines[i+1])
	}
	h := heldfixture.Hold(t, map[string]string{"prisma/schema.prisma": prismaSchema, "m.ts": strings.Join(src, "\n") + "\n",
		"package.json": `{"name":"m","version":"1.0.0"}`, "tsconfig.json": `{"compilerOptions":{"module":"commonjs","strict":true}}`})
	require.Empty(t, h.Failed)
	var got struct {
		Ops gqlRows[struct {
			Place        string
			StoreTouches []struct {
				Mode       string
				BuiltText  bool
				Collection struct{ Name string }
			}
			StoreUses []struct {
				Role  string
				Field struct{ QualifiedName string }
			}
		}]
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ ops(effect: [Store], op: [Call]) { total rows(first: 100) { place storeTouches { mode builtText collection { name } } storeUses { role field { qualifiedName } } } } }`, &got)
	at := map[string]string{}
	add := func(xs *[]string, x string) {
		if !slices.Contains(*xs, x) {
			*xs = append(*xs, x)
		}
	}
	for _, o := range got.Ops.Rows {
		var modes, tables, asked, written []string
		built := ""
		for _, c := range o.StoreTouches {
			add(&modes, c.Mode)
			add(&tables, c.Collection.Name)
			if c.BuiltText {
				built = " ?"
			}
		}
		if len(tables) == 0 {
			continue
		}
		for _, u := range o.StoreUses {
			switch u.Role {
			case "Key", "Filter":
				add(&asked, u.Field.QualifiedName)
			case "Written", "Upsert":
				add(&written, u.Field.QualifiedName)
			}
		}
		for _, xs := range [][]string{modes, tables, asked, written} {
			slices.Sort(xs)
		}
		s := strings.Join(modes, " ") + " " + strings.Join(tables, " ") + " | " + strings.Join(asked, " ") + built
		if len(written) > 0 {
			s += " | " + strings.Join(written, " ")
		}
		at[o.Place] = s
	}
	for i, w := range want {
		if got := at[fmt.Sprintf("m.ts:%d", i+1)]; got != w {
			t.Errorf("%s\n  want %q\n  got  %q", src[i], w, got)
		}
	}
	// the schema file gives the tables, as there is no migration that makes them
	var tables struct {
		Collections struct {
			Rows []struct {
				Name, Steps any
				Flags       []string
				Checks      []struct {
					Kind   string
					Fields []string
				}
			}
		}
		StoreFields struct {
			Rows []struct {
				Type        string
				Flags       []string
				Constraints []string
				References  []struct {
					Field struct{ QualifiedName string }
				}
			}
		}
		Keys struct {
			Rows []struct{ Constraints []string }
		}
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ collections(named: ["api_keys"]) { rows { name steps flags checks { kind fields } } } storeFields(named: ["api_keys.project_id"]) { rows { type flags constraints references { field { qualifiedName } } } } keys: storeFields(named: ["api_keys.id"]) { rows { constraints } } }`, &tables)
	require.Len(t, tables.Collections.Rows, 1)
	c := tables.Collections.Rows[0]
	require.Empty(t, c.Flags)
	require.Contains(t, fmt.Sprint(c.Steps), "prisma/schema.prisma:14")
	require.Equal(t, "[{Unique [project_id note]}]", fmt.Sprint(c.Checks))
	require.Len(t, tables.StoreFields.Rows, 1)
	require.Len(t, tables.Keys.Rows, 1)
	require.Equal(t, []string{"Key"}, tables.Keys.Rows[0].Constraints) // a key is told of its field
	f := tables.StoreFields.Rows[0]
	require.Equal(t, "text", f.Type)
	require.Contains(t, f.Flags, "Required")
	require.Equal(t, "[{{projects.id}}]", fmt.Sprint(f.References))
}

// TestPrisma_exportedClient: a client that another module exports, without an annotation, is one: made once and kept on the global object, given by a
// function or a static method, extended.
func TestPrisma_exportedClient(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, map[string]string{"prisma/schema.prisma": prismaSchema, "db.ts": `import { type Prisma, PrismaClient } from "@prisma/client";
class Single {
  private static instance: PrismaClient;
  public static getInstance(): PrismaClient {
    if (Single.instance) { return Single.instance; }
    Single.instance = make();
    return Single.instance;
  }
}
const make = () => {
  const client = new PrismaClient({});
  const extended = client.$extends({});
  return (process.env.X ? extended.$extends({}) : extended) as unknown as PrismaClient;
};
const plainly = () => { const c = new PrismaClient(); return c; };
export const single = globalThis.db ?? Single.getInstance();
export const made = (global as unknown as { db?: PrismaClient }).db || new PrismaClient().$extends({});
export const given = plainly();
export const unknown = JSON.parse("{}");
export * from "@prisma/client";
`, "m.ts": `import { single, made, given, unknown, type PrismaClient } from "./db";
export const a = (id: string) => single.project.findFirst({ where: { id } });
export const b = (id: string) => made.project.findFirst({ where: { id } });
export const c = (id: string) => given.project.findFirst({ where: { id } });
export const d = (id: string, ctx: { db: typeof single }) => ctx.db.project.findFirst({ where: { id } });
export const e = ({ db, id }: { db: Pick<PrismaClient, "project">; id: string }) => db.project.findFirst({ where: { id } });
export const f = (id: string) => single.$transaction(async (tx) => tx.project.findFirst({ where: { id } }));
export const g = (id: string) => unknown.projects.findFirst({ where: { id } });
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
	require.Equal(t, []string{"m.ts:2", "m.ts:3", "m.ts:4", "m.ts:5", "m.ts:6", "m.ts:7"}, at)
}
