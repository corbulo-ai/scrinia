package memgraph

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// UserQuery decodes a user's written query: one file of the notation, decoded
// strictly beside the written queries of the tree (so it may name their defs, rules, ends and breaks, and extend
// one as a follow), then checked against the schema before it runs (§8.3). A user's query is a find or a follow;
// its name is its own (or query.UserQuery when it states none) and may not be a written query's. Any failure is
// an error: a wrong query is refused, never answered empty.
//
// The tree's written queries are the process's (Queries: decoded and checked once; they are compiled in, so they
// are the same for every generation held): only the user's file is decoded here, in a set that starts as the
// tree's. Decoding the tree again for every user query cost the same whatever was asked, and a GraphQL document
// issues several.
func UserQuery(text []byte) (*Desc, error) {
	var head struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(text, &head); err != nil {
		return nil, fmt.Errorf("memgraph: a user's query: %w", err)
	}
	tree, err := Queries()
	if err != nil {
		return nil, err
	}
	name := head.Name
	if name == "" {
		name = query.UserQuery
	}
	if _, taken := tree.files[name]; taken {
		return nil, fmt.Errorf("memgraph: a user's query may not be named %q: the name is taken", head.Name)
	}
	f, err := decodeQueryFile(name, text)
	if err != nil {
		return nil, err
	}
	// The user's set: the tree's decoded queries, sub-queries, lanes and files (shared, never written: a query the
	// decoder finds decoded is returned as it is) and the user's file, which is the one thing decoded into it.
	qs := &QuerySet{Descs: maps.Clone(tree.Descs), Subs: maps.Clone(tree.Subs), Lanes: maps.Clone(tree.Lanes), files: maps.Clone(tree.files)}
	qs.files[name] = f
	dec := &decoder{qs: qs, busy: map[string]bool{}, user: name}
	d, err := dec.query(name)
	if err != nil {
		return nil, err
	}
	if d.Ask != query.AskFind && d.Ask != query.AskFollow {
		return nil, fmt.Errorf("memgraph: a user's query is a find or a follow, not %q", d.Ask)
	}
	if err := qs.checkQuery(name); err != nil {
		return nil, err
	}
	return d, nil
}

// decodeQueryFile decodes one query file (not the common one) strictly and checks what a query file may state.
func decodeQueryFile(n string, text []byte) (*qFile, error) {
	sum := sha256.Sum256(text)
	f := &qFile{name: n, hash: hex.EncodeToString(sum[:])}
	if err := strict(text, f); err != nil {
		return nil, fmt.Errorf("memgraph: query file %s.json: %w", n, err)
	}
	if len(f.SubQueries) > 0 {
		return nil, fmt.Errorf("memgraph: query file %s.json: sub-queries are declared in %s.json", n, commonFile)
	}
	if f.Name != n && (n != query.UserQuery || f.Name != "") {
		return nil, fmt.Errorf("memgraph: query file %s.json: name %q is not the file's name", n, f.Name)
	}
	return f, nil
}
