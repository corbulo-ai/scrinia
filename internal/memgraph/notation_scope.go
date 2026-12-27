package memgraph

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
)

// scope is where a value is decoded: the file whose defs its "@name" references resolve in first (then common's),
// and the query whose lanes its lane names are numbered in, with the renames of the uses it came through.
type scope struct {
	d      *decoder
	defs   *qFile
	lanes  []string
	rename map[string]string
}

func (s scope) errf(format string, args ...any) error {
	return fmt.Errorf("memgraph: query file %s.json: %s", s.defs.name, fmt.Sprintf(format, args...))
}

// ref resolves "@name" or "@file/name" to the def and the scope its own references resolve in.
func (s scope) ref(r string) (json.RawMessage, scope, error) {
	name := strings.TrimPrefix(r, "@")
	file := s.defs
	if i := strings.IndexByte(name, '/'); i >= 0 {
		f, ok := s.d.qs.files[name[:i]]
		if !ok {
			return nil, s, s.errf("reference %s: no query file %s.json", r, name[:i])
		}
		file, name = f, name[i+1:]
	}
	if v, ok := file.Defs[name]; ok {
		s.defs = file
		return v, s, nil
	}
	if c, ok := s.d.qs.files[commonFile]; ok && file == s.defs {
		if v, ok := c.Defs[name]; ok {
			s.defs = c
			return v, s, nil
		}
	}
	return nil, s, s.errf("reference %s names no def", r)
}

// refOf is the reference raw holds, if it is a JSON string starting with "@".
func refOf(raw json.RawMessage) (string, bool) {
	t := bytes.TrimSpace(raw)
	if len(t) < 2 || t[0] != '"' {
		return "", false
	}
	var s string
	if json.Unmarshal(t, &s) != nil || !strings.HasPrefix(s, "@") {
		return "", false
	}
	return s, true
}

// quotedOf is the string a list item {"text": "…"} quotes: a value given as data (a literal "@@", "@Override"),
// passed on as that JSON string and never read as a reference however it starts.
func quotedOf(raw json.RawMessage) (json.RawMessage, bool) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || t[0] != '{' {
		return nil, false
	}
	var q struct {
		Text *string `json:"text"`
	}
	if strict(t, &q) != nil || q.Text == nil {
		return nil, false
	}
	out, err := json.Marshal(*q.Text)
	if err != nil {
		return nil, false
	}
	return out, true
}

// each calls fn on every item of the list raw holds: a list, or a reference to one; an item that is a reference to
// a list contributes that list's items (in the def's scope).
func (s scope) each(raw json.RawMessage, fn func(scope, json.RawMessage) error) error {
	if len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return nil
	}
	if r, ok := refOf(raw); ok {
		v, rs, err := s.ref(r)
		if err != nil {
			return err
		}
		return rs.each(v, fn)
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return s.errf(`a list expected, got %s; write ["…", "…"]`, jsonShape(raw))
	}
	for _, it := range items {
		if text, ok := quotedOf(it); ok {
			if err := fn(s, text); err != nil {
				return err
			}
			continue
		}
		if r, ok := refOf(it); ok {
			v, rs, err := s.ref(r)
			if err != nil {
				return err
			}
			if t := bytes.TrimSpace(v); len(t) > 0 && t[0] == '[' {
				if err := rs.each(v, fn); err != nil {
					return err
				}
				continue
			}
			if err := fn(rs, v); err != nil {
				return err
			}
			continue
		}
		if err := fn(s, it); err != nil {
			return err
		}
	}
	return nil
}

// obj resolves a value that may be a reference to a def holding one object.
func (s scope) obj(raw json.RawMessage) (json.RawMessage, scope, error) {
	if r, ok := refOf(raw); ok {
		v, rs, err := s.ref(r)
		if err != nil {
			return nil, s, err
		}
		return rs.obj(v)
	}
	return raw, s, nil
}

// names decodes a list of names in vocabulary voc (field: the key, for the error).
func names[T any](s scope, raw json.RawMessage, field string, voc map[string]T) ([]T, error) {
	if err := s.listShape(raw, field); err != nil {
		return nil, err
	}
	var out []T
	err := s.each(raw, func(_ scope, it json.RawMessage) error {
		var n string
		if err := json.Unmarshal(it, &n); err != nil {
			return s.errf("%s: a name expected, got %s", field, it)
		}
		v, ok := voc[n]
		if !ok {
			return s.errf("%s: unknown name %q; the names are %s", field, n, vocabNames(voc))
		}
		out = append(out, v)
		return nil
	})
	return out, err
}

func flagsOf(s scope, raw json.RawMessage, field string) (Flag, error) {
	got, err := names(s, raw, field, flagVocab())
	var f Flag
	for _, x := range got {
		f |= x
	}
	return f, err
}

func triOf(s scope, v, field string) (Tri, error) {
	switch v {
	case "":
		return Any, nil
	case "yes":
		return Yes, nil
	case "no":
		return No, nil
	}
	return Any, s.errf("%s: %q is not yes or no", field, v)
}

func adjOf(s scope, v string) (Adjacency, error) {
	switch v {
	case "out":
		return Out, nil
	case "in":
		return In, nil
	}
	return Out, s.errf("adj: %q is not out or in (a missing adj is an error)", v)
}

// kindNames decodes a list of node kinds (field names it in errors) and notes them as read by the query being decoded:
// a node kind only a publication record makes is that record's (runKinds).
func (s scope) kindNames(raw json.RawMessage, field string) ([]Kind, error) {
	ks, err := names(s, raw, field, kindVocab())
	if s.d != nil {
		for _, k := range ks {
			s.d.readKind(k)
		}
	}
	return ks, err
}

func famOf(s scope, v string) (graphaccess.Family, error) {
	if v == "" {
		return 0, s.errf("a family is required")
	}
	f, ok := familyVocab()[v]
	if !ok {
		return 0, s.errf("family: unknown family %q", v)
	}
	if s.d != nil {
		s.d.read(f)
	}
	return f, nil
}

func (s scope) lane(n string) (uint8, error) {
	if r, ok := s.rename[n]; ok {
		n = r
	}
	for i, l := range s.lanes {
		if l == n {
			return uint8(i), nil
		}
	}
	return 0, s.errf("lane %q is not declared", n)
}

func (s scope) laneList(ns []string) ([]uint8, error) {
	var out []uint8
	for _, n := range ns {
		l, err := s.lane(n)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}

func (s scope) pred(raw json.RawMessage) (NodePred, error) {
	var p NodePred
	if len(bytes.TrimSpace(raw)) == 0 {
		return p, nil
	}
	raw, s, err := s.obj(raw)
	if err != nil {
		return p, err
	}
	errs := []error{}
	add := func(e error) {
		if e != nil {
			errs = append(errs, e)
		}
	}
	if raw, p.Attrs, err = s.attrs(raw); err != nil {
		return p, err
	}
	var q qNodePred
	if err := strict(raw, &q); err != nil {
		return p, s.errf("node predicate: %v%s", err, predHint(raw, err))
	}
	var e error
	p.Kinds, e = s.kindNames(q.Kinds, "kinds")
	add(e)
	p.Ops, e = names(s, q.Ops, "ops", opVocab())
	add(e)
	p.NotOps, e = names(s, q.NotOps, "notOps", opVocab())
	add(e)
	p.Sources, e = names(s, q.Sources, "sources", sourceVocab())
	add(e)
	p.Origin, e = triOf(s, q.Origin, "origin")
	add(e)
	p.Origins, e = names(s, q.Origins, "origins", originVocab())
	add(e)
	p.Merge, e = triOf(s, q.Merge, "merge")
	add(e)
	p.All, e = flagsOf(s, q.All, "all")
	add(e)
	p.None, e = flagsOf(s, q.None, "none")
	add(e)
	p.Mem, e = names(s, q.Mem, "mem", memVocab())
	add(e)
	p.Parts, e = names(s, q.Parts, "parts", partVocab())
	add(e)
	p.Private, e = triOf(s, q.Private, "private")
	add(e)
	p.Carried, e = triOf(s, q.Carried, "carried")
	add(e)
	p.Exits, e = names(s, q.Exits, "exits", exitVocab())
	add(e)
	p.OwnerEntry, e = triOf(s, q.OwnerEntry, "ownerEntry")
	add(e)
	p.OwnerOpen, e = triOf(s, q.OwnerOpen, "ownerOpen")
	add(e)
	p.OwnerLoop, e = triOf(s, q.OwnerLoop, "ownerLoop")
	add(e)
	p.YieldCall, e = triOf(s, q.YieldCall, "yieldCall")
	add(e)
	p.Repo, e = triOf(s, q.Repo, "repo")
	add(e)
	p.DefOps, e = names(s, q.DefOps, "defOps", opVocab())
	add(e)
	p.DefNone, e = flagsOf(s, q.DefNone, "defNone")
	add(e)
	p.DefHasNot, p.DefHas, e = s.defHasLists(q.DefHasNot, q.DefHas)
	add(e)
	p.IterSources, e = names(s, q.IterSources, "iterSources", iterVocab())
	add(e)
	p.WiringEntry, e = triOf(s, q.WiringEntry, "wiringEntry")
	add(e)
	p.WiringEntries, e = names(s, q.WiringEntries, "wiringEntries", entryVocab())
	add(e)
	p.WiringKinds, e = names(s, q.WiringKinds, "wiringKinds", wiringVocab())
	add(e)
	p.Has, e = s.hasList(q.Has)
	add(e)
	p.HasNot, e = s.hasList(q.HasNot)
	add(e)
	if len(bytes.TrimSpace(q.Not)) > 0 {
		inner, err := s.pred(q.Not)
		add(err)
		p.Not = &inner
		p.NotKinds, _ = predKinds(&inner) // the checker reports the fields no kind carries
	}
	if q.Sub != nil {
		sq, err := s.d.subQuery(q.Sub.Query)
		add(err)
		c, err := triOf(s, q.Sub.Closed, "sub.closed")
		add(err)
		created, err := triOf(s, q.Sub.Created, "sub.created")
		add(err)
		for _, n := range q.Sub.Ends {
			if _, ok := endNames[n]; !ok {
				add(s.errf("sub.ends: %q is no end name", n))
			}
		}
		for _, n := range q.Sub.Only {
			if _, ok := endNames[n]; !ok {
				add(s.errf("sub.only: %q is no end name", n))
			}
		}
		p.Sub = &SubPred{Query: sq, Ends: q.Sub.Ends, Only: q.Sub.Only, Closed: c, Created: created}
	}
	p.Names, e = s.namePreds(q.Name)
	add(e)
	if len(bytes.TrimSpace(q.In)) > 0 {
		p.In, e = s.inPred(q.In)
		add(e)
	}
	if len(errs) == 0 {
		p.ByName = predByName(&p)
	}
	return p, errors.Join(errs...)
}

func (s scope) hasList(raw json.RawMessage) ([]HasEdge, error) {
	var out []HasEdge
	err := s.each(raw, func(s scope, it json.RawMessage) error {
		h, err := s.has(it)
		out = append(out, h)
		return err
	})
	return out, err
}

func (s scope) has(raw json.RawMessage) (HasEdge, error) {
	var h HasEdge
	raw, s, err := s.obj(raw)
	if err != nil {
		return h, err
	}
	var q qHas
	if err := strict(raw, &q); err != nil {
		return h, s.errf("edge shape: %v", err)
	}
	if h.Fam, err = famOf(s, q.Family); err != nil {
		return h, err
	}
	if h.Adj, err = adjOf(s, q.Adj); err != nil {
		return h, err
	}
	if h.Edge, err = s.edge(q.Edge, h.Fam); err != nil {
		return h, err
	}
	h.ToOwner = q.ToOwner
	if len(bytes.TrimSpace(q.Eq)) > 0 {
		if h.Eq, err = s.edgeEq(q.Eq); err != nil {
			return h, err
		}
	}
	h.To, err = s.pred(q.To)
	return h, err
}

// edgeEq decodes an edge shape's eq: {"from": <key>, "to": <key>}, the keys a group or an in predicate names.
func (s scope) edgeEq(raw json.RawMessage) (*EdgeEq, error) {
	var q struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := strict(raw, &q); err != nil {
		return nil, s.errf("eq: %v (from and to, each a key)", err)
	}
	for _, k := range []string{q.From, q.To} {
		if err := eqKeyValid(k); err != nil {
			return nil, s.errf("eq: %v", err)
		}
	}
	return &EdgeEq{From: q.From, To: q.To}, nil
}

func (s scope) edge(raw json.RawMessage, fam graphaccess.Family) (EdgePred, error) {
	var p EdgePred
	if len(bytes.TrimSpace(raw)) == 0 {
		return p, nil
	}
	raw, s, err := s.obj(raw)
	if err != nil {
		return p, err
	}
	var q qEdgePred
	if err := strict(raw, &q); err != nil {
		return p, s.errf("edge predicate: %v", err)
	}
	decl := familyDecl(fam)
	errs := []error{}
	add := func(e error) {
		if e != nil {
			errs = append(errs, e)
		}
	}
	var e error
	p.Kinds, e = names(s, q.Kinds, "edge kinds", edgeKindVocab())
	add(e)
	p.NotKinds, e = names(s, q.NotKinds, "edge notKinds", edgeKindVocab())
	add(e)
	for _, n := range q.Aux {
		v, ok := decl.auxValue(n)
		if !ok {
			add(s.errf("aux: %q is no aux value of family %s", n, FamilyName(fam)))
		}
		p.Aux = append(p.Aux, v)
	}
	for _, x := range []struct {
		ns  []string
		dst *uint32
		key string
	}{{q.AuxAll, &p.AuxAll, "auxAll"}, {q.AuxNone, &p.AuxNone, "auxNone"}} {
		for _, n := range x.ns {
			b, ok := decl.AuxBits[n]
			if !ok {
				add(s.errf("%s: %q is no aux bit of family %s", x.key, n, FamilyName(fam)))
			}
			*x.dst |= b
		}
	}
	for _, n := range q.AuxEnd {
		v, ok := libraryEndVocab()[n]
		if !ok {
			add(s.errf("auxEnd: unknown name %q", n))
		}
		p.AuxEnd = append(p.AuxEnd, v)
	}
	p.Flag, e = triOf(s, q.Flag, "edge flag")
	add(e)
	p.Slot = q.Slot
	p.Exact, e = triOf(s, q.Exact, "edge exact")
	add(e)
	p.SlotIsLast, e = triOf(s, q.SlotIsLast, "edge slotIsLast")
	add(e)
	if p.SlotIsLast != Any && fam != graphaccess.FamOperand {
		add(s.errf("slotIsLast on family %s: only an operand row has a last position", FamilyName(fam)))
	}
	if q.Narrow != "" {
		p.Narrow, e = s.d.subQuery(q.Narrow)
		add(e)
	}
	return p, errors.Join(errs...)
}
