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

// dirParts is what the unit's directories are built from, by body part: each reads its own part's rows, so that all of them
// together read the unit once.
type dirParts struct {
	byDecl map[[2]uint32]uint32 // a function's file and declaration → its callable's unit-wide index
	parent map[uint32]uint32    // a closure's unit-wide index → its enclosing callable's (the language's closure parent)
	parts  []dirPart
}

// dirPart are one body part's rows, each list in the unit's order.
type dirPart struct {
	decls     []int // rows of the unit's declarations
	callables []int // rows of its scan's callables
	posts     []posting
	sum       map[string]int64
}

// directoryParts sorts the unit's rows into its body parts. A row of no part of the unit is in no directory.
func (l *linker) directoryParts(u *store.Unit, scan *model.LinkScan, fns []*fn) *dirParts {
	d := &dirParts{byDecl: make(map[[2]uint32]uint32, len(fns)), parent: map[uint32]uint32{}, parts: make([]dirPart, len(u.Rec.Parts.Addr))}
	for i := range d.parts {
		d.parts[i].sum = map[string]int64{}
	}
	of := func(k uint32) *dirPart {
		if int(k) >= len(d.parts) {
			return nil
		}
		return &d.parts[k]
	}
	for _, f := range fns {
		d.byDecl[[2]uint32{f.file, uint32(f.decl)}] = l.callable[f.key]
		if p := of(f.part); p != nil {
			p.sum["callables"]++
			p.sum["ops"] += int64(len(f.body.Ops.Kind))
		}
	}
	for _, f := range fns {
		if f.kind != model.CallableClosure {
			continue
		}
		if p, ok := d.byDecl[[2]uint32{f.file, uint32(f.frag.Decls.Parent[f.decl])}]; ok {
			d.parent[l.callable[f.key]] = p
		}
	}
	r := &u.Rec.Decls
	for i := range r.Key {
		if file := r.File[i]; int(file) < len(u.Rec.Files.Part) {
			if p := of(u.Rec.Files.Part[file]); p != nil {
				p.decls = append(p.decls, i)
			}
		}
	}
	for i, k := range scan.Callables.Part {
		if p := of(k); p != nil {
			p.callables = append(p.callables, i)
		}
	}
	for _, x := range l.posts {
		if p := of(x.part); p != nil {
			p.posts = append(p.posts, x)
		}
	}
	type edgesOf struct {
		part uint32
		kind model.EdgeKind
	}
	edges := map[edgesOf]int64{}
	for i := range l.edges {
		edges[edgesOf{l.edges[i].part, l.edges[i].kind}]++
	}
	for k, n := range edges {
		if p := of(k.part); p != nil {
			p.sum["edges "+k.kind.String()] += n
		}
	}
	return d
}

// directory builds the directory blob of body part k: the declarations of its files with their callable's
// unit-wide index, its callables, its postings and its summary counters.
func (l *linker) directory(u *store.Unit, scan *model.LinkScan, ps *dirParts, k uint32) ([]byte, error) {
	d := &store.UnitDirectory{}
	in := model.NewInterner(&d.Strings)
	h := u.Rec.Head
	d.Head = store.UnitHead{ImportPath: in.Intern(u.Rec.Strings.At(h.ImportPath)), Config: in.Intern(u.Rec.Strings.At(h.Config)),
		Variant: in.Intern(u.Rec.Strings.At(h.Variant)), Name: in.Intern(u.Rec.Strings.At(h.Name)), Dir: in.Intern(u.Rec.Strings.At(h.Dir)), Lang: h.Lang}
	part := &ps.parts[k]
	r := &u.Rec.Decls
	for _, i := range part.decls {
		c, ok := ps.byDecl[[2]uint32{r.File[i], r.Decl[i]}]
		if !ok {
			c = model.NoIndex
		}
		d.Decls.Key, d.Decls.File, d.Decls.Decl = append(d.Decls.Key, r.Key[i]), append(d.Decls.File, r.File[i]), append(d.Decls.Decl, r.Decl[i])
		d.Decls.Callable = append(d.Decls.Callable, c)
	}
	sc := &scan.Callables
	row := map[uint32]uint32{} // unit-wide index → directory row of this part
	for n, i := range part.callables {
		row[uint32(i)] = uint32(n)
	}
	for _, i := range part.callables {
		pr := model.NoIndex
		if p, ok := ps.parent[uint32(i)]; ok {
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
	posts := part.posts
	sort.Slice(posts, func(i, j int) bool { return postingLess(posts[i], posts[j]) })
	for i, p := range posts {
		if i > 0 && p == posts[i-1] {
			continue
		}
		pp := &d.Postings
		pp.Key, pp.Kind, pp.Callable, pp.Op = append(pp.Key, p.key), append(pp.Kind, p.kind), append(pp.Callable, p.callable), append(pp.Op, p.op)
	}
	for _, key := range sortedKeys(boolKeys(part.sum)) {
		d.Summary.Label, d.Summary.N = append(d.Summary.Label, in.Intern(key)), append(d.Summary.N, part.sum[key])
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
