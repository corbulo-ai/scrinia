package gql_test

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// checkDocuments holds each line of file that ends in a comment "want …" to it: what the store calls of the line do, each as
// "Mode index", with " id" where the call selects by the document's id, and " open" for a call whose access is not all told; sorted,
// separated by ", ". "none": no store call on the line.
func checkDocuments(t *testing.T, h *heldfixture.Held, files map[string]string, file, comment string) {
	t.Helper()
	require.Empty(t, h.Failed)
	var v struct {
		Ops struct {
			Rows []struct {
				Place        string
				StoreOpen    []string
				StoreTouches []struct {
					Mode       string
					Collection struct{ Name string }
				}
				StoreUses []struct {
					Role  string
					Field struct{ QualifiedName string }
				}
			}
		}
	}
	askGQL(context.Background(), t, h.Reader, newSession(t), `{ ops(op: [Call, OpaqueCall], effect: [Store], in: `+strconv.Quote(file)+`) { rows(first: 1000) {
		place storeOpen storeTouches { mode collection { name } } storeUses { role field { qualifiedName } } } } }`, &v)
	got := map[string][]string{}
	for _, r := range v.Ops.Rows {
		for _, a := range r.StoreTouches {
			s := a.Mode + " " + a.Collection.Name
			for _, u := range r.StoreUses {
				if u.Role == "Key" && u.Field.QualifiedName == a.Collection.Name+"._id" {
					s += " id"
				}
			}
			got[r.Place] = append(got[r.Place], s)
		}
		if len(r.StoreOpen) > 0 {
			got[r.Place] = append(got[r.Place], "open")
		}
	}
	marks := 0
	for i, l := range strings.Split(files[file], "\n") {
		_, mark, ok := strings.Cut(l, comment+" want ")
		if !ok {
			continue
		}
		marks++
		at := file + ":" + strconv.Itoa(i+1)
		slices.Sort(got[at])
		have := strings.Join(got[at], ", ")
		if have == "" {
			have = "none"
		}
		assert.Equal(t, mark, have, "%s: %s", at, l)
	}
	require.NotZero(t, marks)
}

// esapi is Elasticsearch's client for Go cut to what the test calls: requests with a Do, the client's function values with their
// options, and the chain of the typed client. Its transport is an interface, as in the client.
var esapi = map[string]string{
	"esapi/esapi.go": `package esapi

import (
	"context"
	"os"
	"io"
	"net/http"
)

type Transport interface{ Perform(*http.Request) (*http.Response, error) }

type Response struct{ StatusCode int }

type API struct {
	Index  Index
	Search Search
	Bulk   Bulk
}

func New(t Transport) *API { return &API{} }

type Index func(index string, body io.Reader, o ...func(*IndexRequest)) (*Response, error)

func (f Index) WithDocumentID(v string) func(*IndexRequest) { return func(r *IndexRequest) { r.DocumentID = v } }

type IndexRequest struct {
	Index      string
	DocumentID string
	Body       io.Reader
}

func (r IndexRequest) Do(ctx context.Context, t Transport) (*Response, error) { return do(ctx, t, "PUT", r.Index, r.Body) }

type DeleteRequest struct {
	Index      string
	DocumentID string
}

func (r DeleteRequest) Do(ctx context.Context, t Transport) (*Response, error) { return do(ctx, t, "DELETE", r.Index, nil) }

type Search func(o ...func(*SearchRequest)) (*Response, error)

func (f Search) WithIndex(v ...string) func(*SearchRequest) { return func(r *SearchRequest) { r.Index = v } }

func (f Search) WithSize(v int) func(*SearchRequest) { return func(r *SearchRequest) {} }

type SearchRequest struct {
	Index []string
	Body  io.Reader
}

func (r SearchRequest) Do(ctx context.Context, t Transport) (*Response, error) { return do(ctx, t, "POST", r.Index[0], r.Body) }

type Bulk func(body io.Reader, o ...func(*BulkRequest)) (*Response, error)

type BulkRequest struct {
	Index string
	Body  io.Reader
}

func (r BulkRequest) Do(ctx context.Context, t Transport) (*Response, error) { return do(ctx, t, "POST", r.Index, r.Body) }

func do(ctx context.Context, t Transport, method, path string, body io.Reader) (*Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, "/"+path, body)
	if err != nil {
		return nil, err
	}
	res, err := t.Perform(req)
	if err != nil {
		return nil, err
	}
	return &Response{StatusCode: res.StatusCode}, nil
}
`,
	"typedapi/api.go": `package typedapi

import "github.com/elastic/go-elasticsearch/v8/typedapi/core/index"

type API struct{ Index index.NewIndex }
`,
	"typedapi/core/index/index.go": `package index

import "context"

type NewIndex func(index string) *Index

type Response struct{}

type Index struct{ index, id string; doc any }

func (r *Index) Id(id string) *Index { r.id = id; return r }

func (r *Index) Document(doc any) *Index { r.doc = doc; return r }

func (r Index) Do(ctx context.Context) (*Response, error) { return nil, nil }
`,
}

func TestDocumentStoreOfGo(t *testing.T) {
	t.Parallel()
	const module = "github.com/elastic/go-elasticsearch/v8"
	dir := "go/" + module + "/@v/v8.19.7/"
	libs := map[string]string{dir + "go.mod": "module " + module + "\n\ngo 1.22\n", dir + "VERIFIED": "h1:es=\n"}
	for p, c := range esapi {
		libs[dir+p] = c
	}
	files := map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.22\n\nrequire " + module + " v8.19.7\n",
		"go.sum": module + " v8.19.7 h1:es=\n" + module + " v8.19.7/go.mod h1:mod=\n",
		"main.go": `package main

import (
	"context"
	"os"
	"io"
	"os"

	"github.com/elastic/go-elasticsearch/v8/esapi"
	"github.com/elastic/go-elasticsearch/v8/typedapi"
)

const agents = "agents"

func requests(ctx context.Context, t esapi.Transport, id string, body io.Reader) {
	req := esapi.IndexRequest{Index: agents, DocumentID: id, Body: body}
	req.Do(ctx, t)                                                          // want Update agents id
	esapi.IndexRequest{Index: "actions", Body: body}.Do(ctx, t)             // want Update actions
	esapi.DeleteRequest{Index: agents, DocumentID: id}.Do(ctx, t)           // want Delete agents id
	esapi.SearchRequest{Index: []string{agents, "logs-" + id}}.Do(ctx, t)   // want Read agents, Read logs-*
	esapi.SearchRequest{Body: body}.Do(ctx, t)                              // want open
	esapi.BulkRequest{Body: body}.Do(ctx, t)                                // want open
	esapi.BulkRequest{Index: agents, Body: body}.Do(ctx, t)                 // want Update agents, open
	esapi.DeleteRequest{Index: os.Getenv("INDEX"), DocumentID: id}.Do(ctx, t) // want open
}

func values(es *esapi.API, id string, body io.Reader) {
	es.Index(agents, body, es.Index.WithDocumentID(id))         // want Update agents id
	es.Search(es.Search.WithSize(3), es.Search.WithIndex("policies")) // want Read policies
	es.Search(es.Search.WithSize(3))                            // want open
	es.Bulk(body)                                               // want open
	es.Index(agents, body, func(r *esapi.IndexRequest) {})      // want Update agents
	es.Search(func(r *esapi.SearchRequest) {})                  // want open
}

func typed(ctx context.Context, api *typedapi.API, id string, doc any) {
	api.Index("checkpoints").Id(id).Document(doc).Do(ctx) // want Update checkpoints id
}

// put is a wrapper of the program: what it writes is what its callers name.
func put(ctx context.Context, t esapi.Transport, index, id string, body io.Reader) {
	req := esapi.IndexRequest{Index: index, DocumentID: id, Body: body}
	req.Do(ctx, t) // want Update enrolled id, Update servers id
}

func main() {
	ctx := context.Background()
	requests(ctx, nil, os.Args[1], nil)
	values(esapi.New(nil), os.Args[1], nil)
	typed(ctx, &typedapi.API{}, os.Args[1], nil)
	put(ctx, nil, "enrolled", os.Args[1], nil)
	put(ctx, nil, "servers", os.Args[1], nil)
}
`}
	h := heldfixture.HoldLibraries(t, files, libs)
	checkDocuments(t, h, files, "main.go", "//")
	var v struct {
		Collections struct {
			Rows []struct {
				Name     string
				Accesses struct {
					Rows []struct{ Place string }
				}
			}
		}
	}
	askGQL(context.Background(), t, h.Reader, newSession(t), `{ collections(named: ["servers"]) { rows { name accesses(mode: [Update]) { rows { place } } } } }`, &v)
	require.Len(t, v.Collections.Rows, 1)
	require.Len(t, v.Collections.Rows[0].Accesses.Rows, 1)
	require.Equal(t, "main.go:43", v.Collections.Rows[0].Accesses.Rows[0].Place)
}

func TestDocumentStoreOfPython(t *testing.T) {
	t.Parallel()
	files := map[string]string{"app.py": `from elasticsearch import AsyncElasticsearch, Elasticsearch

es = Elasticsearch("http://localhost:9200")
AGENTS = "agents"


class Repo:
    def __init__(self):
        self.es = AsyncElasticsearch()

    async def put(self, id, doc):
        await self.es.index(index="servers", id=id, document=doc)  # want Update servers id


def run(id, doc):
    es.index(index="agents", id=id, document=doc)  # want Update agents id
    es.create(index="actions", id=id, document=doc)  # want Insert actions id
    es.update(index="agents", id=id, doc=doc)  # want Update agents id
    es.delete(index="agents", id=id)  # want Delete agents id
    es.get(index=f"logs-{id}", id=id)  # want Read logs-* id
    es.search(index=["agents", "policies"], query={})  # want Read agents, Read policies
    es.search(query={})  # want open
    es.bulk(operations=[])  # want open
    es.info()  # want none
`}
	checkDocuments(t, heldfixture.Hold(t, files), files, "app.py", "#")
}

func TestDocumentStoreOfRuby(t *testing.T) {
	t.Parallel()
	files := map[string]string{"app.rb": `require "elasticsearch"

class Repo
  def initialize
    @client = Elasticsearch::Client.new(url: "http://localhost:9200")
  end

  def run(id, doc)
    @client.index(index: "agents", id: id, body: doc) # want Update agents id
    @client.delete(index: "agents", id: id) # want Delete agents id
    @client.search(index: "policies", body: {}) # want Read policies
    @client.bulk(body: []) # want open
  end
end
`}
	checkDocuments(t, heldfixture.HoldRuby(t, files), files, "app.rb", "#")
}

func TestDocumentStoreOfTypeScript(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"package.json": `{"name": "app", "version": "1.0.0", "dependencies": {"@elastic/elasticsearch": "^8.15.0"}}`,
		"package-lock.json": `{"name": "app", "version": "1.0.0", "lockfileVersion": 3, "packages": {
  "": {"name": "app", "version": "1.0.0", "dependencies": {"@elastic/elasticsearch": "^8.15.0"}},
  "node_modules/@elastic/elasticsearch": {"version": "8.15.0", "resolved": "https://registry.npmjs.org/@elastic/elasticsearch/-/elasticsearch-8.15.0.tgz", "integrity": "sha512-ZXM="}
}}`,
		"app.ts": `import { Client } from "@elastic/elasticsearch";

const client = new Client({ node: "http://localhost:9200" });

export async function run(id: string, document: object) {
  await client.index({ index: "agents", id, document }); // want Update agents id
  await client.delete({ index: "agents", id }); // want Delete agents id
  await client.search({ index: ["agents", ` + "`logs-${id}`" + `] }); // want Read agents, Read logs-*
  await client.search({ query: {} }); // want open
  await client.bulk({ operations: [] }); // want open
}
`}
	const dir = "npm/@elastic/elasticsearch/@v/8.15.0/"
	libs := map[string]string{
		dir + "VERIFIED":         "sha512-ZXM=\n",
		dir + "package.json":     `{"name": "@elastic/elasticsearch", "version": "8.15.0", "main": "index.js", "types": "index.d.ts"}`,
		dir + "index.js":         "exports.Client = require('./lib/client');\n",
		dir + "index.d.ts":       "import Client from './lib/client';\nexport { Client };\n",
		dir + "lib/client.js":    "module.exports = class Client {};\n",
		dir + "lib/client.d.ts":  "import API from './api';\nexport default class Client extends API { constructor(opts: object); }\n",
		dir + "lib/api/index.js": "module.exports = class API {};\n",
		dir + "lib/api/index.d.ts": `interface Request { index?: string | string[]; id?: string; document?: unknown; query?: object; operations?: unknown[]; }
export default interface API {
  index(this: API, params: Request): Promise<unknown>;
  delete(this: API, params: Request): Promise<unknown>;
  search(this: API, params?: Request): Promise<unknown>;
  bulk(this: API, params: Request): Promise<unknown>;
}
export default class API { constructor(); }
`}
	checkDocuments(t, heldfixture.HoldLibraries(t, files, libs), files, "app.ts", "//")
}
