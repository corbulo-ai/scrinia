package gql_test

import (
	"os/exec"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/indexer"
)

// layerPrograms delete, make and read accounts through an adapter of their own, in the way each language writes the arguments: account by its
// name, session by a name that is not written at the call.
var layerPrograms = map[string]struct {
	files map[string]string
	layer string
}{
	"typescript": {map[string]string{"package.json": "{}", "tsconfig.json": `{"compilerOptions":{"strict":true,"target":"es2022","module":"commonjs"}}`, "m.ts": `interface Where { field: string; value: unknown }

export interface Adapter {
  deleteMany(data: { model: string; where: Where[] }): Promise<number>;
  create(data: { model: string; data: Record<string, unknown> }): Promise<void>;
  findOne(data: { model: string; where: Where[] }): Promise<unknown>;
}

export async function remove(a: Adapter, id: string) { await a.deleteMany({ model: "account", where: [{ field: "userId", value: id }] }); }

export async function make(a: Adapter, id: string) { await a.create({ model: "account", data: { userId: id, kind: "x" } }); }

export async function find(a: Adapter, id: string) { return a.findOne({ model: "account", where: [{ field: "id", value: id }] }); }

export async function any(a: Adapter, model: string) { await a.deleteMany({ model, where: [] }); }
`}, `{"store": [{"call": "Adapter.deleteMany", "mode": "Delete", "table": "0.model", "keys": "0.where[].field"},
		{"call": "Adapter.create", "mode": "Insert", "table": "0.model", "fields": "0.data.*"},
		{"call": "Adapter.findOne", "mode": "Read", "table": "0.model", "keys": "0.where[].field"}]}`},
	"python": {map[string]string{"m.py": `def remove(a, id):
    a.delete_many("account", {"userId": id})


def make(a, id):
    a.create(model="account", data={"userId": id, "kind": "x"})


def find(a, id):
    return a.find_one("account", {"id": id})


def any(a, model):
    a.delete_many(model, {})
`}, `{"store": [{"call": "delete_many", "mode": "Delete", "table": "0", "keys": "1.*"},
		{"call": "create", "mode": "Insert", "table": "model", "fields": "data.*"},
		{"call": "find_one", "mode": "Read", "table": "0", "keys": "1.*"}]}`},
	"go": {map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": `package m

type Where struct {
	Field string
	Value any
}

type Adapter interface {
	DeleteMany(model string, where ...Where) error
	Create(model string, data map[string]any) error
	FindOne(model string, where ...Where) any
}

func remove(a Adapter, id string) error { return a.DeleteMany("account", Where{Field: "userId", Value: id}) }

func make_(a Adapter, id string) error { return a.Create("account", map[string]any{"userId": id, "kind": "x"}) }

func find(a Adapter, id string) any { return a.FindOne("account", Where{Field: "id", Value: id}) }

func any_(a Adapter, model string) error { return a.DeleteMany(model) }
`}, `{"store": [{"call": "Adapter.DeleteMany", "mode": "Delete", "table": "0", "keys": "1[].Field"},
		{"call": "Adapter.Create", "mode": "Insert", "table": "0", "fields": "1.*"},
		{"call": "Adapter.FindOne", "mode": "Read", "table": "0", "keys": "1[].Field"}]}`},
}

// TestLayer: with a file that names the calls of the project's own adapter, these are store calls: the table has its fields and who changes
// it, a function has its tables, and a call whose table is not written there is a gap.
func TestLayer(t *testing.T) {
	t.Parallel()
	for language, p := range layerPrograms {
		t.Run(language, func(t *testing.T) {
			t.Parallel()
			layers, err := held.ReadLayers([]byte(p.layer))
			require.NoError(t, err)
			python, err := exec.LookPath("python3")
			require.NoError(t, err)
			h, st := heldWith(t, p.files, func(c *indexer.Config) {
				if language == "python" {
					c.Python = python
				}
			}, layers)
			pin, err := h.Pin(t.Context(), st, "p", "r", 0)
			require.NoError(t, err)
			defer func() { require.NoError(t, pin.Release()) }()
			rd := pin.Internal().Reader
			type names struct{ Rows []struct{ Name string } }
			var got struct {
				Collections struct {
					Rows []struct {
						Name             string
						Fields           names
						Deleted, Changed struct {
							Rows []struct{ Owner struct{ Name string } }
						}
					}
				}
				StoreFields struct {
					Rows []struct {
						Uses struct {
							Rows []struct {
								Place     string
								StoreUses []struct {
									Role  string
									KeyOp *string
								}
							}
						}
					}
				}
				Function struct {
					Function struct {
						Collections struct {
							Complete bool
							Rows     []struct{ Name string }
						}
					}
				}
				Any struct {
					Function struct {
						Collections struct {
							Complete bool
							Gaps     []struct{ Read string }
						}
					}
				}
				Writes struct{ Total int }
			}
			anyName := map[string]string{"go": "any_"}[language]
			if anyName == "" {
				anyName = "any"
			}
			askGQL(t.Context(), t, rd, newSession(t), `{ collections { rows { name fields { rows { name } } deleted: accesses(mode: [Delete]) { rows { owner { name } } }
				changed: accesses(mode: [Insert, Update, Delete]) { rows { owner { name } } } } }
				storeFields(named: ["account.userId"]) { rows { uses(role: [Key]) { rows { place storeUses { role keyOp } } } } }
				function(name: "remove") { function { collections(mode: [Delete]) { complete rows { name } } } }
				any: function(name: "`+anyName+`") { function { collections { complete gaps { read } } } }
				writes: ops(writes: [Store]) { total } }`, &got)
			require.Len(t, got.Collections.Rows, 1)
			c := got.Collections.Rows[0]
			require.Equal(t, "account", c.Name)
			var fields []string
			for _, f := range c.Fields.Rows {
				fields = append(fields, f.Name)
			}
			slices.Sort(fields)
			require.Equal(t, []string{"id", "kind", "userId"}, fields)
			require.Len(t, c.Deleted.Rows, 1)
			require.Len(t, c.Changed.Rows, 2)
			require.Len(t, got.StoreFields.Rows, 1)
			require.Len(t, got.StoreFields.Rows[0].Uses.Rows, 1)
			for _, u := range got.StoreFields.Rows[0].Uses.Rows[0].StoreUses {
				require.Equal(t, "Key", u.Role)
				require.Nil(t, u.KeyOp, "an operator may stand beside the field, which the layer does not name")
			}
			require.Equal(t, "account", got.Function.Function.Collections.Rows[0].Name)
			require.True(t, got.Function.Function.Collections.Complete)
			require.False(t, got.Any.Function.Collections.Complete)
			require.Equal(t, 3, got.Writes.Total)
		})
	}
}

// TestLayer_noSuchCall: a layer that names a call the program has not is refused, with the names near it: the answers would be as without it.
func TestLayer_noSuchCall(t *testing.T) {
	t.Parallel()
	layers, err := held.ReadLayers([]byte(`{"store": [{"call": "Adapter.DeleteMany", "mode": "Delete", "table": "0"}, {"call": "Adapter.Crate", "mode": "Insert", "table": "0"}]}`))
	require.NoError(t, err)
	h, st := heldWith(t, layerPrograms["go"].files, func(*indexer.Config) {}, layers)
	_, err = h.Pin(t.Context(), st, "p", "r", 0)
	require.ErrorContains(t, err, "no call is named Adapter.Crate; near: Adapter.Create")
	require.NotContains(t, err.Error(), "named Adapter.DeleteMany")
}

// TestReadLayers: a file that says something else than layers is refused with what is wrong.
func TestReadLayers(t *testing.T) {
	t.Parallel()
	for file, want := range map[string]string{
		`[]`:           "it is no list of layers",
		`{"store":[]}`: "it names no layer",
		`{"store":[{"call":"a.b","mode":"Drop","table":"0"}]}`:               `mode "Drop"`,
		`{"store":[{"call":"a.b","mode":"Delete"}]}`:                         "want where the call has its table",
		`{"store":[{"call":"*","mode":"Delete","table":"0"}]}`:               "want the name of what is called",
		`{"store":[{"call":"a.b","mode":"Delete","table":"0.*.x"}]}`:         "it stands last",
		`{"store":[{"call":"a.b","mode":"Delete","table":"0..x"}]}`:          "property names",
		`{"store":[{"call":"a.b","mode":"Delete","table":"0","tabel":"0"}]}`: `unknown field "tabel"`,
	} {
		_, err := held.ReadLayers([]byte(file))
		require.ErrorContains(t, err, want, file)
	}
}
