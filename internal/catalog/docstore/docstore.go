// Package docstore is the catalogue of the document stores a program reaches over HTTP through the store's own client:
// Elasticsearch's and OpenSearch's clients of Go, TypeScript/JavaScript, Python and Ruby. A call is an access of an index, a
// collection of documents: what it does (model.EffectDocuments, whose text is the access), the index (EffectTable), the
// document's id (EffectKey) and the document (EffectValue). The persisted-data run reads them (memgraph persist_documents.go).
//
// The operands stand where the client takes them:
//   - Go's esapi: the fields of a request (esapi.IndexRequest{Index, DocumentID, Body}, run by its Do); the arguments of a function
//     value of the client (client.Index(index, body), whose type esapi.Index the rule is of); and the options such a call is given,
//     each made by a call of its own (client.Search.WithIndex(…)): a rule that states a part, and no effect.
//   - Go's typedapi: a chain of calls (client.Index(index).Id(id).Request(doc).Do(ctx)); every call before Do states a part.
//   - TypeScript: the members of the one object (client.index({index, id, document})).
//   - Python and Ruby: keywords (es.index(index=…, id=…, document=…), client.index(index: …, id: …, body: …)).
//
// A bulk request, a multi-search and a multi-get name their indices, and a bulk request what is done to each document, in the
// body, unless the call names one index for all: "InBody" says that the call does not tell.
package docstore

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"elasticsearch", "opensearch", "elastic", "esapi", "typedapi"}

// The packages, one for each language.
var (
	Go         = &c.Package{ID: 341, Name: "docstore-go", Entries: goEntries()}
	TypeScript = &c.Package{ID: 342, Name: "docstore-typescript", Entries: typeScriptEntries()}
	Python     = &c.Package{ID: 343, Name: "docstore-python", Entries: pythonEntries()}
	Ruby       = &c.Package{ID: 344, Name: "docstore-ruby", Entries: rubyEntries()}
)

const (
	insert = "Insert"
	update = "Update"
	remove = "Delete"
	read   = "Read"
	inBody = "InBody"
)

// api is one call of the clients: its name in each (goName, name), what it does, and which operands it has.
type api struct {
	goName string // esapi's type, whose request is <goName>Request
	typed  string // typedapi's package and type below core (or indices); "" for none
	name   string // the method of the TypeScript client; the Python and Ruby clients write it in snake case (snake)
	snake  string
	does   string
	index  int  // the position of esapi's index argument; -1 where it is an option (WithIndex)
	id     int  // the same of the document's id; -1: the call has none, or it is an option (WithDocumentID)
	hasID  bool // the call is about one document
	body   int  // the same of the body; -1: none, or an option (WithBody)
}

// apis are the calls that touch the documents of an index, read at go-elasticsearch v8.19.7 esapi/api.*.go (the function types and
// the fields of the requests) and the REST API specification the other clients are generated from. Index writes a document whether
// or not the id is taken; Create refuses one that is.
var apis = []api{
	{"Index", "index.Index", "index", "index", update, 0, -1, true, 1},
	{"Create", "create.Create", "create", "create", insert, 0, 1, true, 2},
	{"Update", "update.Update", "update", "update", update, 0, 1, true, 2},
	{"Delete", "delete.Delete", "delete", "delete", remove, 0, 1, true, -1},
	{"Get", "get.Get", "get", "get", read, 0, 1, true, -1},
	{"GetSource", "getsource.GetSource", "getSource", "get_source", read, 0, 1, true, -1},
	{"Exists", "exists.Exists", "exists", "exists", read, 0, 1, true, -1},
	{"Search", "search.Search", "search", "search", read, -1, -1, false, -1},
	{"Count", "count.Count", "count", "count", read, -1, -1, false, -1},
	{"DeleteByQuery", "deletebyquery.DeleteByQuery", "deleteByQuery", "delete_by_query", remove, 0, -1, false, -1},
	{"UpdateByQuery", "updatebyquery.UpdateByQuery", "updateByQuery", "update_by_query", update, 0, -1, false, -1},
	{"FleetSearch", "", "", "", read, 0, -1, false, -1},
	{"Mget", "mget.Mget", "mget", "mget", read, -1, -1, false, -1},
	{"Msearch", "msearch.Msearch", "msearch", "msearch", read, -1, -1, false, -1},
	{"FleetMsearch", "", "", "", read, -1, -1, false, -1},
	{"Bulk", "bulk.Bulk", "bulk", "bulk", inBody, -1, -1, false, -1},
}

// indicesDelete deletes the indices themselves, with every document in them.
var indicesDelete = api{goName: "IndicesDelete", does: remove, index: 0, id: -1, body: -1}

// access is the rule of a call that touches documents: its effect, which way it moves data, and its operands.
func access(does, source string, contract bool, roles ...c.OperandRole) c.Entry {
	dir := model.AccessWrite
	if does == read {
		dir = model.AccessRead
	}
	return c.Entry{Labels: []model.LabelKind{model.LabelStore}, Contract: contract, Source: source,
		Access: []c.Access{{Label: model.LabelStore, Form: c.AccessStated, Dir: dir}},
		Roles:  append([]c.OperandRole{{Role: model.EffectDocuments, Text: does}}, roles...)}
}

func at(r model.EffectRole, e c.Endpoint) c.OperandRole { return c.OperandRole{Role: r, At: e} }

// part is the rule of a call that makes one part of a request: no effect of its own.
func part(source string, contract, variadic bool, role c.OperandRole) c.Entry {
	return c.Entry{Contract: contract, Source: source, Roles: []c.OperandRole{role}, RolesVariadic: variadic}
}

func keyed(callee c.Callee, e c.Entry) c.Entry {
	e.Callee = callee
	return e
}

func goEntries() []c.Entry {
	const (
		esSource        = "github.com/elastic/go-elasticsearch/v8@v8.19.7 esapi/api.*.go: the function type, its request's fields and Do, its With… options"
		transportSource = "github.com/elastic/elastic-transport-go/v8@v8.11.0 elastictransport/elastictransport.go: Interface.Perform sends the request; esapi/esapi.go: type Transport interface"
		typedSource     = "github.com/elastic/go-elasticsearch/v8@v8.19.7 typedapi/core/*/*.go: New… func(index string), Id, Index, Do"
	)
	var out []c.Entry
	for _, pkg := range []string{"github.com/elastic/go-elasticsearch/v7/esapi", "github.com/elastic/go-elasticsearch/v8/esapi", "github.com/elastic/go-elasticsearch/v9/esapi",
		"github.com/opensearch-project/opensearch-go/opensearchapi", "github.com/opensearch-project/opensearch-go/v2/opensearchapi"} {
		for _, a := range append(append([]api(nil), apis...), indicesDelete) {
			fields := []c.OperandRole{at(model.EffectTable, c.Recv().At("Index"))}
			var args []c.OperandRole
			if a.index >= 0 {
				args = append(args, at(model.EffectTable, c.Arg(uint8(a.index))))
			}
			if a.hasID {
				fields = append(fields, at(model.EffectKey, c.Recv().At("DocumentID")))
			}
			if a.id >= 0 {
				args = append(args, at(model.EffectKey, c.Arg(uint8(a.id))))
			}
			if a.body >= 0 {
				fields = append(fields, at(model.EffectValue, c.Recv().At("Body")))
				args = append(args, at(model.EffectValue, c.Arg(uint8(a.body))))
			}
			out = append(out, keyed(c.M(pkg, a.goName+"Request", "Do"), access(a.does, esSource, false, fields...)),
				keyed(c.Fn(pkg, a.goName), access(a.does, esSource, true, args...)))
			if a.index < 0 {
				out = append(out, keyed(c.M(pkg, a.goName, "WithIndex"), part(esSource, false, true, at(model.EffectTable, c.Arg(0)))))
			}
			if a.hasID && a.id < 0 {
				out = append(out, keyed(c.M(pkg, a.goName, "WithDocumentID"), part(esSource, false, false, at(model.EffectKey, c.Arg(0)))))
			}
		}
	}
	for _, major := range []string{"v8", "v9"} {
		for _, a := range apis {
			if a.typed == "" {
				continue
			}
			pkg, typ := split(a.typed)
			pkg = "github.com/elastic/go-elasticsearch/" + major + "/typedapi/core/" + pkg
			out = append(out, keyed(c.M(pkg, typ, "Do"), access(a.does, typedSource, false)))
			switch {
			case a.index >= 0:
				out = append(out, keyed(c.Fn(pkg, "New"+typ), part(typedSource, true, false, at(model.EffectTable, c.Arg(0)))))
				if a.id >= 0 { // New…(index, id)
					e := &out[len(out)-1]
					e.Roles = append(e.Roles, at(model.EffectKey, c.Arg(uint8(a.id))))
				}
			default:
				out = append(out, keyed(c.M(pkg, typ, "Index"), part(typedSource, false, false, at(model.EffectTable, c.Arg(0)))))
			}
			if a.hasID && a.id < 0 {
				out = append(out, keyed(c.M(pkg, typ, "Id"), part(typedSource, false, false, at(model.EffectKey, c.Arg(0)))))
			}
		}
	}
	// what every request of the clients is handed to: the calls no rule above names are requests to the store's server too
	for _, i := range [][2]string{{"github.com/elastic/elastic-transport-go/v8/elastictransport", "Interface"}, {"github.com/elastic/go-elasticsearch/v7/esapi", "Transport"},
		{"github.com/elastic/go-elasticsearch/v8/esapi", "Transport"}, {"github.com/elastic/go-elasticsearch/v9/esapi", "Transport"},
		{"github.com/opensearch-project/opensearch-go/opensearchapi", "Transport"}, {"github.com/opensearch-project/opensearch-go/v2/opensearchapi", "Transport"}} {
		out = append(out, keyed(c.M(i[0], i[1], "Perform"), c.Entry{Contract: true, Labels: []model.LabelKind{model.LabelNetwork}, Source: transportSource,
			Roles: []c.OperandRole{at(model.EffectRequest, c.Arg(0))}}))
	}
	return out
}

func split(s string) (pkg, name string) {
	for i := range s {
		if s[i] == '.' {
			return s[:i], s[i+1:]
		}
	}
	return "", s
}

func typeScriptEntries() []c.Entry {
	const source = "@elastic/elasticsearch lib/api/api/*.d.ts: index(params: IndexRequest, …) with index, id and document (before 8: body); @opensearch-project/opensearch the same with body"
	var out []c.Entry
	for _, pkg := range []string{"npm:@elastic/elasticsearch", "npm:@opensearch-project/opensearch"} {
		for _, a := range apis {
			if a.name == "" {
				continue
			}
			roles := []c.OperandRole{at(model.EffectTable, c.Arg(0).At("index"))}
			if a.hasID {
				roles = append(roles, at(model.EffectKey, c.Arg(0).At("id")))
			}
			if a.body >= 0 {
				roles = append(roles, at(model.EffectValue, c.Arg(0).At("document")), at(model.EffectValue, c.Arg(0).At("body")))
			}
			// the methods are declared on the class API, which Client extends; without the package's declarations a call names Client's
			for _, recv := range []string{"Client", "default"} {
				out = append(out, keyed(c.M(pkg, recv, a.name), access(a.does, source, true, roles...)))
			}
		}
	}
	return out
}

// byName is a position no call passes an argument at: the operands of the Python and Ruby clients are named.
const byName = 100

func namedEntries(owners []c.Callee, source string) []c.Entry {
	var out []c.Entry
	for _, o := range owners {
		for _, a := range apis {
			if a.snake == "" {
				continue
			}
			roles := []c.OperandRole{at(model.EffectTable, c.Named(byName, "index"))}
			if a.hasID {
				roles = append(roles, at(model.EffectKey, c.Named(byName+1, "id")))
			}
			if a.body >= 0 {
				roles = append(roles, at(model.EffectValue, c.Named(byName+2, "document")), at(model.EffectValue, c.Named(byName+3, "body")))
			}
			out = append(out, keyed(c.M(o.Pkg, o.Recv, a.snake), access(a.does, source, true, roles...)))
		}
	}
	return out
}

func pythonEntries() []c.Entry {
	return namedEntries([]c.Callee{c.M("py:elasticsearch", "Elasticsearch", ""), c.M("py:elasticsearch", "AsyncElasticsearch", ""),
		c.M("py:opensearchpy", "OpenSearch", ""), c.M("py:opensearchpy", "AsyncOpenSearch", "")},
		"elasticsearch-py 8 _sync/client/__init__.py: def index(self, *, index, document, id=None, …); opensearch-py the same names")
}

func rubyEntries() []c.Entry {
	return namedEntries([]c.Callee{c.M("ruby", "Elasticsearch::Client", ""), c.M("ruby", "OpenSearch::Client", "")},
		"elasticsearch-ruby 8 elasticsearch-api/lib/elasticsearch/api/actions/*.rb: def index(arguments = {}) with :index, :id, :body")
}
