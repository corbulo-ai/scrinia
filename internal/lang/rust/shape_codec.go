package rust

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// The shapes' serialised form: one JSON document per crate, its types interned in a table (a type is written
// once and named by its row; 0 is none), maps written with sorted keys (encoding/json), so the same inputs give
// the same bytes.

// shapeDoc is one crate's shapes.
type shapeDoc struct {
	Crate    string                           `json:"crate"`
	Version  string                           `json:"version"`
	Types    []tyDTO                          `json:"types"`
	Surface  map[string]map[string][]entryDTO `json:"surface"`
	Macros   []string                         `json:"macros,omitempty"` // containers holding an item-position macro invocation
	Rules    map[string]string                `json:"rules,omitempty"`  // #[macro_export] macros: name → definition text
	Fns      map[string]sigDTO                `json:"fns"`
	Fields   map[string][]fieldDTO            `json:"fields,omitempty"`
	Vars     map[string]varDTO                `json:"vars,omitempty"`
	Aliases  map[string]int                   `json:"aliases,omitempty"`
	Variants map[string][]string              `json:"variants,omitempty"`
	Generics map[string][]string              `json:"generics,omitempty"`
	Defaults map[string][]int                 `json:"defaults,omitempty"` // a generic item's parameters' default types (-1: none)
	Impls    []implDTO                        `json:"impls,omitempty"`
	Traits   map[string][]int                 `json:"traits,omitempty"` // a trait's supertraits
	Bounds   map[string][]int                 `json:"bounds,omitempty"`
	Assoc    map[string]int                   `json:"assoc,omitempty"`
}

type tyDTO struct {
	K    uint8    `json:"k"`
	B    uint8    `json:"b,omitempty"`
	Bits uint16   `json:"w,omitempty"`
	S    *symDTO  `json:"s,omitempty"`
	E    int      `json:"e,omitempty"`
	M    []memDTO `json:"m,omitempty"`
	N    int64    `json:"n,omitempty"`
	F    uint16   `json:"f,omitempty"`
	Raw  bool     `json:"raw,omitempty"`
	Mut  bool     `json:"mut,omitempty"`
	Prim string   `json:"prim,omitempty"`
	LP   bool     `json:"lp,omitempty"`
}

type memDTO struct {
	K uint8  `json:"k"`
	N string `json:"n,omitempty"`
	T int    `json:"t,omitempty"`
}

type symDTO struct {
	K    uint8  `json:"k"`
	Pkg  string `json:"p,omitempty"`
	Name string `json:"n,omitempty"`
	Recv string `json:"r,omitempty"`
	Ord  uint32 `json:"o,omitempty"`
}

type entryDTO struct {
	K    uint8  `json:"k"`
	NS   uint8  `json:"ns"`
	C    string `json:"c"`
	P    string `json:"p"`
	V    uint8  `json:"v"`
	From string `json:"f,omitempty"`
	X    bool   `json:"x,omitempty"`
}

type sigDTO struct {
	Sym    symDTO `json:"sym"`
	Recv   int    `json:"recv,omitempty"`
	Form   uint8  `json:"form,omitempty"`
	Params []int  `json:"params,omitempty"`
	Result int    `json:"result,omitempty"`
	Body   bool   `json:"body,omitempty"`
}

type fieldDTO struct {
	N string `json:"n"`
	T int    `json:"t,omitempty"`
}

type varDTO struct {
	T int   `json:"t,omitempty"`
	K uint8 `json:"k"`
}

type implDTO struct {
	Pat    int               `json:"pat"`
	Owner  string            `json:"owner"`
	Trait  string            `json:"trait,omitempty"`
	TCrate string            `json:"tc,omitempty"`
	TPath  string            `json:"tp,omitempty"`
	TArgs  []int             `json:"ta,omitempty"`
	Vars   []string          `json:"vars,omitempty"`
	Fns    map[string]sigDTO `json:"fns,omitempty"`
}

// typeTable interns types for encoding.
type typeTable struct {
	rows []tyDTO
	ix   map[string]int
	seen map[*rt]int
}

func (tt *typeTable) put(t *rt) int {
	if t == nil {
		return 0
	}
	if i, ok := tt.seen[t]; ok {
		return i
	}
	d := tyDTO{K: uint8(t.kind), B: uint8(t.basic), Bits: t.bits, E: tt.put(t.elem), N: t.n, F: uint16(t.flags), Raw: t.raw,
		Mut: t.mut, Prim: t.prim, LP: t.lenParam}
	if t.sym != nil {
		s := symOut(*t.sym)
		d.S = &s
	}
	for _, m := range t.mems {
		d.M = append(d.M, memDTO{K: uint8(m.kind), N: m.name, T: tt.put(m.t)})
	}
	key, err := json.Marshal(d)
	if err != nil {
		panic(err) // a struct of plain fields always marshals
	}
	if i, ok := tt.ix[string(key)]; ok {
		tt.seen[t] = i
		return i
	}
	tt.rows = append(tt.rows, d)
	i := len(tt.rows)
	tt.ix[string(key)], tt.seen[t] = i, i
	return i
}

func symOut(s translate.SymSpec) symDTO {
	return symDTO{K: uint8(s.Kind), Pkg: s.Pkg, Name: s.Name, Recv: s.Recv, Ord: s.Ord}
}

func symIn(s symDTO) translate.SymSpec {
	return translate.SymSpec{Kind: model.SymKind(s.K), Pkg: s.Pkg, Name: s.Name, Recv: s.Recv, Ord: s.Ord}
}

// encodeShape writes a crate's shapes.
func encodeShape(c *shapeCrate) ([]byte, error) {
	tt := &typeTable{ix: map[string]int{}, seen: map[*rt]int{}}
	d := shapeDoc{Crate: c.name, Version: c.version, Surface: map[string]map[string][]entryDTO{}, Fns: map[string]sigDTO{},
		Fields: map[string][]fieldDTO{}, Vars: map[string]varDTO{}, Aliases: map[string]int{}, Variants: c.env.variants,
		Generics: c.env.generics, Traits: map[string][]int{}, Bounds: map[string][]int{}, Assoc: map[string]int{}}
	for _, path := range sortedNames(c.surface.containers) {
		names := c.surface.containers[path]
		out := map[string][]entryDTO{}
		for n, es := range names {
			for _, e := range es {
				out[n] = append(out[n], entryDTO{K: uint8(e.kind), NS: uint8(e.ns), C: e.crate, P: e.path, V: uint8(e.vis),
					From: e.from, X: e.external})
			}
		}
		d.Surface[path] = out
	}
	d.Macros = sortedNames(c.surface.macros)
	if len(c.surface.rules) > 0 {
		d.Rules = map[string]string{}
		for n, r := range c.surface.rules {
			d.Rules[n] = r.text
		}
	}
	for _, k := range sortedNames(c.env.fns) {
		s := c.env.fns[k]
		d.Fns[k] = sigOut(tt, s)
	}
	for _, k := range sortedNames(c.env.fields) {
		fs := c.env.fields[k]
		for _, f := range fs {
			d.Fields[k] = append(d.Fields[k], fieldDTO{N: f.name, T: tt.put(f.t)})
		}
	}
	for _, k := range sortedNames(c.env.vars) {
		v := c.env.vars[k]
		d.Vars[k] = varDTO{T: tt.put(v.t), K: uint8(v.kind)}
	}
	for _, k := range sortedNames(c.env.aliases) {
		t := c.env.aliases[k]
		d.Aliases[k] = tt.put(t)
	}
	for _, k := range sortedNames(c.env.paramDefaults) {
		if d.Defaults == nil {
			d.Defaults = map[string][]int{}
		}
		for _, t := range c.env.paramDefaults[k] {
			ix := -1
			if t != nil {
				ix = tt.put(t)
			}
			d.Defaults[k] = append(d.Defaults[k], ix)
		}
	}
	for _, r := range c.env.impls {
		id := implDTO{Pat: tt.put(r.pat), Owner: r.owner, Trait: r.trait, TCrate: r.tid.crate, TPath: r.tid.path,
			Fns: map[string]sigDTO{}}
		for _, a := range r.targs {
			id.TArgs = append(id.TArgs, tt.put(a))
		}
		for _, name := range sortedNames(r.methods) {
			id.Fns[name] = sigOut(tt, r.methods[name])
		}
		for v := range r.vars {
			id.Vars = append(id.Vars, v)
		}
		sort.Strings(id.Vars)
		d.Impls = append(d.Impls, id)
	}
	for _, k := range sortedNames(c.env.traits) {
		tr := c.env.traits[k]
		var ss []int
		for _, s := range tr.supers {
			ss = append(ss, tt.put(s))
		}
		d.Traits[k] = ss
	}
	for _, k := range sortedNames(c.env.bounds) {
		bs := c.env.bounds[k]
		var ss []int
		for _, b := range bs {
			ss = append(ss, tt.put(b))
		}
		d.Bounds[k] = ss
	}
	for _, k := range sortedNames(c.env.assoc) {
		t := c.env.assoc[k]
		d.Assoc[k] = tt.put(t)
	}
	d.Types = tt.rows
	return json.Marshal(d)
}

// decodeShape reads a crate's shapes back: its surface and env.
func decodeShape(b []byte) (*shapeCrate, error) {
	var d shapeDoc
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, fmt.Errorf("shape record: %w", err)
	}
	ts := make([]*rt, len(d.Types)+1)
	var get func(i int) (*rt, error)
	get = func(i int) (*rt, error) {
		if i == 0 {
			return nil, nil
		}
		if i < 0 || i > len(d.Types) {
			return nil, fmt.Errorf("shape of %s names type %d of %d", d.Crate, i, len(d.Types))
		}
		if ts[i] != nil {
			return ts[i], nil
		}
		x := d.Types[i-1]
		if x.E >= i {
			return nil, fmt.Errorf("shape of %s: type %d names a later type %d", d.Crate, i, x.E)
		}
		t := &rt{kind: model.TypeKind(x.K), basic: model.BasicKind(x.B), bits: x.Bits, n: x.N, flags: model.TypeFlags(x.F),
			raw: x.Raw, mut: x.Mut, prim: x.Prim, lenParam: x.LP}
		if x.S != nil {
			s := symIn(*x.S)
			t.sym = &s
		}
		var err error
		if t.elem, err = get(x.E); err != nil {
			return nil, err
		}
		for _, m := range x.M {
			if m.T >= i {
				return nil, fmt.Errorf("shape of %s: type %d names a later type %d", d.Crate, i, m.T)
			}
			mt, err := get(m.T)
			if err != nil {
				return nil, err
			}
			t.mems = append(t.mems, rmem{kind: model.MemberKind(m.K), name: m.N, t: mt})
		}
		ts[i] = t
		return t, nil
	}
	var firstErr error
	ty := func(i int) *rt {
		t, err := get(i)
		if err != nil && firstErr == nil {
			firstErr = err
		}
		return t
	}
	s := &surface{crate: d.Crate, containers: map[string]map[string][]entry{}, macros: map[string]bool{}}
	for _, c := range d.Macros {
		s.macros[c] = true
	}
	names := sortedNames(d.Rules)
	texts := make([]string, len(names))
	for i, n := range names {
		texts[i] = d.Rules[n]
	}
	rules, err := readRules(d.Crate, names, texts, func(s string) string { return s })
	if err != nil {
		return nil, err
	}
	s.rules = rules
	for path, names := range d.Surface {
		m := map[string][]entry{}
		for n, es := range names {
			for _, e := range es {
				m[n] = append(m[n], entry{kind: entryKind(e.K), ns: ns(e.NS), crate: e.C, path: e.P, vis: vis(e.V), from: e.From,
					external: e.X})
			}
		}
		s.containers[path] = m
	}
	s.hash = shapeHash(b)
	e := newEnv()
	e.crate = d.Crate
	sigIn := func(sd sigDTO) *fnSig {
		sig := &fnSig{sym: symIn(sd.Sym), recv: ty(sd.Recv), form: recvForm(sd.Form), result: ty(sd.Result), body: sd.Body}
		for _, p := range sd.Params {
			sig.params = append(sig.params, ty(p))
		}
		return sig
	}
	for k, sd := range d.Fns {
		e.fns[k] = sigIn(sd)
	}
	for k, fs := range d.Fields {
		for _, f := range fs {
			e.fields[k] = append(e.fields[k], fieldSig{name: f.N, t: ty(f.T)})
		}
	}
	for k, v := range d.Vars {
		e.vars[k] = varSig{t: ty(v.T), kind: model.SymKind(v.K)}
	}
	for k, t := range d.Aliases {
		e.aliases[k] = ty(t)
	}
	if d.Variants != nil {
		e.variants = d.Variants
	}
	if d.Generics != nil {
		e.generics = d.Generics
	}
	for k, ixs := range d.Defaults {
		ds := make([]*rt, len(ixs))
		for i, ix := range ixs {
			if ix >= 0 {
				ds[i] = ty(ix)
			}
		}
		e.paramDefaults[k] = ds
	}
	for _, id := range d.Impls {
		r := &implRec{pat: ty(id.Pat), owner: id.Owner, crate: d.Crate, trait: id.Trait, tid: traitID{id.TCrate, id.TPath},
			vars: map[string]bool{}, methods: map[string]*fnSig{}}
		for _, a := range id.TArgs {
			r.targs = append(r.targs, ty(a))
		}
		for name, sd := range id.Fns {
			r.methods[name] = sigIn(sd)
		}
		for _, v := range id.Vars {
			r.vars[v] = true
		}
		e.impls = append(e.impls, r)
	}
	for k, ss := range d.Traits {
		tr := &traitRec{}
		for _, x := range ss {
			tr.supers = append(tr.supers, ty(x))
		}
		e.traits[k] = tr
	}
	for k, bs := range d.Bounds {
		for _, x := range bs {
			e.bounds[k] = append(e.bounds[k], ty(x))
		}
	}
	for k, t := range d.Assoc {
		e.assoc[k] = ty(t)
	}
	if firstErr != nil {
		return nil, firstErr
	}
	e.index()
	return &shapeCrate{name: d.Crate, version: d.Version, surface: s, env: e}, nil
}

// shapeHash is a shape record's identity (a dependent's resolve key reads it).
func shapeHash(b []byte) [32]byte { return sha256.Sum256(b) }

// sigOut writes a signature.
func sigOut(tt *typeTable, s *fnSig) sigDTO {
	sd := sigDTO{Sym: symOut(s.sym), Recv: tt.put(s.recv), Form: uint8(s.form), Result: tt.put(s.result), Body: s.body}
	for _, p := range s.params {
		sd.Params = append(sd.Params, tt.put(p))
	}
	return sd
}
