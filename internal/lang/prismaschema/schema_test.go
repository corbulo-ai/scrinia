package prismaschema

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRead(t *testing.T) {
	t.Parallel()
	s := Read(`generator client {
  provider = "prisma-client-js"
  output   = "../generated/client" // beside the code
}
datasource db {
  provider = "postgresql"
  url      = env("DATABASE_URL")
}
/// A key. See https://example.com
model ApiKey {
  id        String   @id @default(cuid())
  projectId String?  @map("project_id")
  note      String   @default("a // b") // a text
  project   Project? @relation(fields: [projectId], references: [id], onDelete: Cascade)
  madeBy    User     @relation("made", fields: [madeById], references: [id])
  madeById  String   @map("made_by_id")
  scope     Scope[]
  @@unique([projectId, note])
  @@map("api_keys")
}
enum Scope {
  ALL
  ONE // just one
  @@map("scope")
}`, `model Project {
  id   String @id
  keys ApiKey[]
}
model User {
  id    String @id
  email String @unique
  made  ApiKey[] @relation("made")
}
view Report {
  n Int
}`)
	require.Equal(t, "../generated/client", s.Output)
	require.Equal(t, "postgresql", s.Provider)
	require.Equal(t, []*Enum{{Name: "Scope", Values: []string{"ALL", "ONE"}}}, s.Enums)
	k := s.Model("ApiKey")
	require.Equal(t, "api_keys", k.Table)
	require.Equal(t, &Field{Name: "projectId", Column: "project_id", Type: "String", Option: true, Line: 12}, k.Field("projectId"))
	require.Equal(t, &Field{Name: "project", Type: "Project", Option: true, Relation: "Project", Keys: []string{"projectId"}, References: []string{"id"}, Line: 14}, k.Field("project"))
	require.Equal(t, "made", k.Field("madeBy").RelationName)
	require.Equal(t, "note", k.Field("note").Column)
	require.True(t, k.Field("id").ID)
	require.True(t, k.Field("scope").List)
	require.Empty(t, k.Field("scope").Relation)
	require.Same(t, k.Field("project"), s.Other(s.Model("Project"), s.Model("Project").Field("keys")))
	require.Same(t, k.Field("madeBy"), s.Other(s.Model("User"), s.Model("User").Field("made")))
	require.True(t, s.Model("User").Field("email").Unique)
	require.True(t, s.Model("Report").View)
	require.Equal(t, "Project", s.Model("Project").Table)
	require.Same(t, k, s.Of("ApiKeyDelegate"))
	require.Nil(t, s.Of("ModelDelegate"))
	d := s.Declarations()
	require.Contains(t, d, "  readonly apiKey: ApiKeyDelegate;\n")
	require.Contains(t, d, "export interface ApiKeyPayload extends ApiKey {\n  project: ProjectPayload | null;\n  madeBy: UserPayload;\n")
	require.Contains(t, d, "export type Scope = 'ALL' | 'ONE';")
}
