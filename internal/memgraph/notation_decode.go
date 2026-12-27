package memgraph

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync/atomic"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
)

// strict decodes b into v: an unknown key, trailing data or a type mismatch is an error.
func strict(b []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var te *json.UnmarshalTypeError
		if errors.As(err, &te) && te.Field != "" {
			return fmt.Errorf("%s: %s expected, got %s", te.Field, fieldShape(te.Type), te.Value)
		}
		return err
	}
	if dec.More() {
		return errors.New("trailing data after the value")
	}
	return nil
}

// DecodeQueries decodes the query files (by name, without .json): the shared file "common" (defs and sub-queries
// only) and one file per question. It resolves every def, use and extends; it does not run the schema check
// (QuerySet.Check).
func DecodeQueries(files map[string][]byte) (*QuerySet, error) { return decodeQueries(files, "") }

// treeDecodes counts the decodes of a whole set of query files in this process. The written queries of the tree are
// decoded once (Queries); a user's query adds none (UserQuery).
var treeDecodes atomic.Int64

// decodeQueries is DecodeQueries with user's file the user's query (in.go: the one that may name earlier answers).
func decodeQueries(files map[string][]byte, user string) (*QuerySet, error) {
	treeDecodes.Add(1)
	qs := &QuerySet{Descs: map[string]*Desc{}, Subs: map[string]*SubQuery{}, Lanes: map[string][]string{}, files: map[string]*qFile{}}
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if n != commonFile {
			f, err := decodeQueryFile(n, files[n])
			if err != nil {
				return nil, err
			}
			qs.files[n] = f
			continue
		}
		sum := sha256.Sum256(files[n])
		f := &qFile{name: n, hash: hex.EncodeToString(sum[:])}
		if err := strict(files[n], f); err != nil {
			return nil, fmt.Errorf("memgraph: query file %s.json: %w", n, err)
		}
		if f.Name != "" || f.Ask != "" || len(f.Rules) > 0 || len(f.Ends) > 0 || len(f.Breaks) > 0 || f.Extends != "" {
			return nil, fmt.Errorf("memgraph: query file %s.json holds defs and sub-queries only", n)
		}
		qs.files[n] = f
	}
	d := &decoder{qs: qs, busy: map[string]bool{}, user: user}
	for _, n := range names {
		if n == commonFile {
			continue
		}
		if _, err := d.query(n); err != nil {
			return nil, err
		}
	}
	if c, ok := qs.files[commonFile]; ok {
		subs := make([]string, 0, len(c.SubQueries))
		for s := range c.SubQueries {
			subs = append(subs, s)
		}
		sort.Strings(subs)
		for _, s := range subs {
			if _, err := d.subQuery(s); err != nil {
				return nil, err
			}
		}
	}
	return qs, nil
}

type decoder struct {
	qs   *QuerySet
	busy map[string]bool
	// user is the user's query file being decoded (UserQuery), the one file whose predicates may name an earlier
	// answer (in): a written query of the tree is given none.
	user string
	// reads are what each query being decoded names, innermost last (Desc.reads)
	reads []readSet
}

// famSet is a set of families.
type famSet map[graphaccess.Family]bool

// readSet is what a query names: its families, its held attributes and its node kinds.
type readSet struct {
	fams  famSet
	attrs map[string]bool
	kinds map[Kind]bool
}

// read notes that the query being decoded names family f.
func (d *decoder) read(f graphaccess.Family) {
	if n := len(d.reads); n > 0 {
		d.reads[n-1].fams[f] = true
	}
}

// readAttr notes that the query being decoded names held attribute a.
func (d *decoder) readAttr(a string) {
	if n := len(d.reads); n > 0 {
		d.reads[n-1].attrs[a] = true
	}
}

// readKind notes that the query being decoded names node kind k.
func (d *decoder) readKind(k Kind) {
	if n := len(d.reads); n > 0 {
		d.reads[n-1].kinds[k] = true
	}
}

// readAll notes that the query being decoded names all of rs (a query or sub-query it extends or asks).
func (d *decoder) readAll(rs readSet) {
	for f := range rs.fams {
		d.read(f)
	}
	for a := range rs.attrs {
		d.readAttr(a)
	}
	for k := range rs.kinds {
		d.readKind(k)
	}
}

// collect runs decode with a set of its own collecting what it names, and returns the set; it is the enclosing
// query's too.
func (d *decoder) collect(decode func() error) (readSet, error) {
	d.reads = append(d.reads, readSet{fams: famSet{}, attrs: map[string]bool{}, kinds: map[Kind]bool{}})
	err := decode()
	rs := d.reads[len(d.reads)-1]
	d.reads = d.reads[:len(d.reads)-1]
	d.readAll(rs)
	return rs, err
}

// defHasLists decodes a node predicate's defHasNot and defHas lists.
func (s scope) defHasLists(not, has json.RawMessage) (hasNot, hasList []HasEdge, err error) {
	if hasNot, err = s.hasList(not); err != nil {
		return nil, nil, err
	}
	hasList, err = s.hasList(has)
	return hasNot, hasList, err
}
