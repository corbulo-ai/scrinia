package link

import (
	"bytes"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

func postingLess(a, b posting) bool {
	if c := bytes.Compare(a.key[:], b.key[:]); c != 0 {
		return c < 0
	}
	if a.kind != b.kind {
		return a.kind < b.kind
	}
	if a.callable != b.callable {
		return a.callable < b.callable
	}
	return a.op < b.op
}

// directory builds the directory blob of body part k: the declarations of its files with their callable's
// unit-wide index, its callables, its postings and its summary counters.
func (l *linker) directory(u *store.Unit, scan *model.LinkScan, fns []*fn, k uint32) ([]byte, error) {
	d := &store.UnitDirectory{}
	in := model.NewInterner(&d.Strings)
	h := u.Rec.Head
	d.Head = store.UnitHead{ImportPath: in.Intern(u.Rec.Strings.At(h.ImportPath)), Config: in.Intern(u.Rec.Strings.At(h.Config)),
		Variant: in.Intern(u.Rec.Strings.At(h.Variant)), Name: in.Intern(u.Rec.Strings.At(h.Name)), Dir: in.Intern(u.Rec.Strings.At(h.Dir)), Lang: h.Lang}
	byDecl := map[[2]uint32]uint32{}
	for _, f := range fns {
		byDecl[[2]uint32{f.file, uint32(f.decl)}] = l.callable[f.key]
	}
	parent := map[uint32]uint32{} // a closure's unit-wide index → its enclosing callable's (the language's closure parent)
	for _, f := range fns {
		if f.kind != model.CallableClosure {
			continue
		}
		if p, ok := byDecl[[2]uint32{f.file, uint32(f.frag.Decls.Parent[f.decl])}]; ok {
			parent[l.callable[f.key]] = p
		}
	}
	inPart := func(file uint32) bool { return int(file) < len(u.Rec.Files.Part) && u.Rec.Files.Part[file] == k }
	r := &u.Rec.Decls
	for i, key := range r.Key {
		if !inPart(r.File[i]) {
			continue
		}
		c, ok := byDecl[[2]uint32{r.File[i], r.Decl[i]}]
		if !ok {
			c = model.NoIndex
		}
		d.Decls.Key, d.Decls.File, d.Decls.Decl = append(d.Decls.Key, key), append(d.Decls.File, r.File[i]), append(d.Decls.Decl, r.Decl[i])
		d.Decls.Callable = append(d.Decls.Callable, c)
	}
	sc := &scan.Callables
	row := map[uint32]uint32{} // unit-wide index → directory row of this part
	for i := range sc.Key {
		if sc.Part[i] == k {
			row[uint32(i)] = uint32(len(row))
		}
	}
	for i := range sc.Key {
		if sc.Part[i] != k {
			continue
		}
		pr := model.NoIndex
		if p, ok := parent[uint32(i)]; ok {
			r, inPart := row[p]
			if !inPart {
				return nil, fmt.Errorf("closure %s: its enclosing callable is not in part %d", scan.Strings.At(sc.Name[i]), k)
			}
			pr = r
		}
		dc := &d.Callables
		dc.Parent = append(dc.Parent, pr)
		dc.Index, dc.Key, dc.Name = append(dc.Index, uint32(i)), append(dc.Key, sc.Key[i]), append(dc.Name, in.Intern(scan.Strings.At(sc.Name[i])))
		dc.File, dc.Row, dc.Line, dc.Flags = append(dc.File, sc.File[i]), append(dc.Row, sc.Row[i]), append(dc.Line, sc.Line[i]), append(dc.Flags, sc.Flags[i])
	}
	var posts []posting
	for _, p := range l.posts {
		if p.part == k {
			posts = append(posts, p)
		}
	}
	sort.Slice(posts, func(i, j int) bool { return postingLess(posts[i], posts[j]) })
	for i, p := range posts {
		if i > 0 && p == posts[i-1] {
			continue
		}
		pp := &d.Postings
		pp.Key, pp.Kind, pp.Callable, pp.Op = append(pp.Key, p.key), append(pp.Kind, p.kind), append(pp.Callable, p.callable), append(pp.Op, p.op)
	}
	sum := map[string]int64{}
	for _, f := range fns {
		if f.part != k {
			continue
		}
		sum["callables"]++
		sum["ops"] += int64(len(f.body.Ops.Kind))
	}
	for _, e := range l.edges {
		if e.part == k {
			sum["edges "+e.kind.String()]++
		}
	}
	for _, key := range sortedKeys(boolKeys(sum)) {
		d.Summary.Label, d.Summary.N = append(d.Summary.Label, in.Intern(key)), append(d.Summary.N, sum[key])
	}
	b := store.NewBuilder(store.KindDirectory, store.NewStamps(0))
	if err := b.Add(store.SecUnitDir, 0, k, d); err != nil {
		return nil, err
	}
	return b.Bytes()
}

// indexKeys collects the unit's distinct posting keys, sorted, for the generation value index.
func (l *linker) indexKeys() *model.IndexKeys {
	ps := append([]posting(nil), l.posts...)
	sort.Slice(ps, func(i, j int) bool { return postingLess(ps[i], ps[j]) })
	k := &model.IndexKeys{}
	for i, p := range ps {
		if i == 0 || p.key != ps[i-1].key || p.kind != ps[i-1].kind {
			k.Key, k.Kind = append(k.Key, p.key), append(k.Kind, p.kind)
		}
	}
	return k
}

func boolKeys(m map[string]int64) map[string]bool {
	out := make(map[string]bool, len(m))
	for k := range m {
		out[k] = true
	}
	return out
}
