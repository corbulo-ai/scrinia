package store

import (
	"bytes"
	"context"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Links views unit u's links blobs: every shard of the outgoing rows of each of its parts, then every shard of
// every incoming blob whose other end is in u (row 0 of each blob's unit table is u). Nothing is left out: a part's
// rows over the shard bound are in its later shards.
func (g *Generation) Links(ctx context.Context, u uint32) ([]*model.LinkTable, error) {
	t := &g.Manifest.Units
	if int(u) >= len(t.PartFirst) {
		return nil, corrupt("no unit %d", u)
	}
	if err := g.linkAbsent(u); err != nil {
		return nil, err
	}
	var addrs []Addr
	first, n := t.PartFirst[u], t.PartCount[u]
	p := &g.Manifest.Parts
	if int(first+n) > len(p.LinkFirst) || int(first+n) > len(p.LinkCount) {
		return nil, corrupt("unit %d names parts past the part table", u)
	}
	for k := first; k < first+n; k++ {
		if int(p.LinkFirst[k]+p.LinkCount[k]) > len(g.Manifest.Links.Addr) {
			return nil, corrupt("part %d names links shards past the shard table", k)
		}
		addrs = append(addrs, g.Manifest.Links.Addr[p.LinkFirst[k]:p.LinkFirst[k]+p.LinkCount[k]]...)
	}
	in := &g.Manifest.In
	for i := sort.Search(len(in.Target), func(i int) bool { return in.Target[i] >= u }); i < len(in.Target) && in.Target[i] == u; i++ {
		addrs = append(addrs, in.Addr[i])
	}
	out := make([]*model.LinkTable, 0, len(addrs))
	for _, a := range addrs {
		lt := &model.LinkTable{}
		if err := g.view(ctx, a, KindLinks, SecLinks, lt); err != nil {
			return nil, err
		}
		if err := CheckLinks(lt); err != nil {
			return nil, err
		}
		out = append(out, lt)
	}
	return out, nil
}

// CheckLinks checks a links table's columns, unit and key rows, so readers never index past them.
func CheckLinks(t *model.LinkTable) error {
	nu, err := u32(len(t.Units.Path), "units")
	if err != nil {
		return err
	}
	nk, err := u32(len(t.Keys), "keys")
	if err != nil {
		return err
	}
	if len(t.Units.Config) != int(nu) || len(t.Units.Variant) != int(nu) || len(t.Units.Dir) != int(nu) || len(t.Units.Kind) != int(nu) {
		return corrupt("link unit columns differ")
	}
	e := &t.Edges
	n := len(e.Kind)
	if len(e.Src) != n || len(e.Dst) != n || len(e.Aux) != n || len(e.Prov) != n || len(e.Reason) != n {
		return corrupt("link edge columns differ")
	}
	for i := 0; i < n; i++ {
		if e.Src[i].Unit >= nu || e.Dst[i].Unit >= nu || e.Src[i].Key >= nk || e.Dst[i].Key >= nk {
			return corrupt("link edge names a unit or key row past its table")
		}
	}
	nm := &t.Names
	if len(nm.Key) != len(nm.Unit) || len(nm.Recv) != len(nm.Unit) || len(nm.Name) != len(nm.Unit) || len(nm.Overload) != len(nm.Unit) {
		return corrupt("link name columns differ")
	}
	for i := range nm.Unit {
		if nm.Unit[i] >= nu || nm.Key[i] >= nk {
			return corrupt("link name names a row past its table")
		}
	}
	pb := &t.Published
	if len(pb.Key) != len(pb.Unit) || len(pb.Name) != len(pb.Unit) {
		return corrupt("link published name columns differ")
	}
	for i := range pb.Unit {
		if pb.Unit[i] >= nu || pb.Key[i] >= nk || int(pb.Name[i]) >= t.Strings.Len() {
			return corrupt("link published name names a row or a string past its table")
		}
	}
	for _, x := range append(append(append(append([]model.StrIx(nil), t.Units.Path...), nm.Name...), nm.Recv...), nm.Overload...) {
		if x != model.NoStr && int(x) >= t.Strings.Len() {
			return corrupt("links blob names a missing string")
		}
	}
	return nil
}

// CallPortions views unit u's forward call-layer portion (callees: one blob) or the shards of its reverse portion
// (callers), in callable order; a callable's rows may continue into the next shard (model.CallPortion).
func (g *Generation) CallPortions(ctx context.Context, u uint32, reverse bool) ([]*model.CallPortion, error) {
	t := &g.Manifest.Units
	if int(u) >= len(t.CallFwd) || int(u) >= len(t.RevFirst) || int(u) >= len(t.RevCount) {
		return nil, corrupt("no unit %d", u)
	}
	if r := g.CallAbsent(u); r != model.ReasonInvalid {
		return nil, &AbsentError{What: fmt.Sprintf("call-layer portions of unit %d", u), Reason: r}
	}
	addrs := []Addr{t.CallFwd[u]}
	if reverse {
		first, n := t.RevFirst[u], t.RevCount[u]
		if int(first)+int(n) > len(g.Manifest.Rev.Addr) {
			return nil, corrupt("unit %d names reverse call-layer shards past the shard table", u)
		}
		addrs = g.Manifest.Rev.Addr[first : first+n]
	}
	out := make([]*model.CallPortion, 0, len(addrs))
	for _, a := range addrs {
		p := &model.CallPortion{}
		if err := g.view(ctx, a, KindCallLayer, SecCallLayer, p); err != nil {
			return nil, err
		}
		if err := checkPortion(p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func checkPortion(p *model.CallPortion) error {
	n := len(p.Nodes.Key)
	if _, err := u32(int(p.Head.First)+n, "callables"); err != nil {
		return err
	}
	nd := &p.Nodes
	if len(nd.Flags) != n || len(nd.CallerCompl) != n || len(nd.CallerReason) != n || len(nd.CalleeOpen) != n || len(p.Edges.Off) != n+1 {
		return corrupt("call portion node columns differ")
	}
	e := &p.Edges
	m := len(e.Unit)
	m32, err := u32(m, "call edges")
	if err != nil {
		return err
	}
	if len(e.Index) != m || len(e.Kind) != m || len(e.Aux) != m || len(e.Sites) != m || len(e.Compl) != m || e.Off[n] != m32 {
		return corrupt("call portion edge columns differ")
	}
	for i := 0; i < n; i++ {
		if e.Off[i] > e.Off[i+1] {
			return corrupt("call portion offsets decrease")
		}
	}
	nu, ne := len(p.Units.Path), len(p.Ext.Key)
	if len(p.Units.Kind) != nu || len(p.Ext.Unit) != ne || len(p.Ext.Recv) != ne || len(p.Ext.Name) != ne {
		return corrupt("call portion table columns differ")
	}
	for i := 0; i < m; i++ {
		if e.Unit[i] == model.NoIndex && int(e.Index[i]) >= ne || e.Unit[i] != model.NoIndex && int(e.Unit[i]) >= nu {
			return corrupt("call portion edge names a row past its table")
		}
	}
	for _, u := range p.Ext.Unit {
		if int(u) >= nu {
			return corrupt("call portion external names a unit row past its table")
		}
	}
	return nil
}

// IndexShard views part i of the value index; a part whose range unit failed reads Absent.
func (g *Generation) IndexShard(ctx context.Context, i int) (*model.GenIndex, error) {
	t := &g.Manifest.Index
	if i < 0 || i >= len(t.Addr) || len(t.Absent) != len(t.Addr) {
		return nil, corrupt("no index part %d", i)
	}
	if r := t.Absent[i]; r != model.ReasonInvalid {
		return nil, &AbsentError{What: fmt.Sprintf("value index part %d", i), Reason: r}
	}
	gi := &model.GenIndex{}
	return gi, g.view(ctx, t.Addr[i], KindIndex, SecGenIndex, gi)
}

// LayoutShard views part i of the layout postings, checked: its columns agree and its rows are sorted by type, then
// member. A part whose range unit failed reads Absent.
func (g *Generation) LayoutShard(ctx context.Context, i int) (*model.LayoutPostings, error) {
	t := &g.Manifest.Layouts
	if i < 0 || i >= len(t.Addr) || len(t.Absent) != len(t.Addr) {
		return nil, corrupt("no layout part %d", i)
	}
	if r := t.Absent[i]; r != model.ReasonInvalid {
		return nil, &AbsentError{What: fmt.Sprintf("layout postings part %d", i), Reason: r}
	}
	p := &model.LayoutPostings{}
	if err := g.view(ctx, t.Addr[i], KindPortion, SecLayoutPostings, p); err != nil {
		return nil, err
	}
	if len(p.Member) != len(p.Type) || len(p.Reason) != len(p.Type) {
		return nil, corrupt("layout part %d: columns differ", i)
	}
	for r := 1; r < len(p.Type); r++ {
		if c := bytes.Compare(p.Type[r-1][:], p.Type[r][:]); c > 0 || c == 0 && bytes.Compare(p.Member[r-1][:], p.Member[r][:]) >= 0 {
			return nil, corrupt("layout part %d: row %d is out of order", i, r)
		}
	}
	return p, nil
}

// CheckHierarchy views and checks every hierarchy-posting range part of the generation and returns how many it read;
// an absent one is skipped (its reason is in the manifest).
func (g *Generation) CheckHierarchy(ctx context.Context) (int, error) {
	return g.EachHierarchyPostings(ctx, func(*model.HierarchyPostings) error { return nil })
}

// EachHierarchyPostings views and checks every hierarchy-posting range part of the generation (a
// declaration's subtypes, the overrides of a method, a contract's completeness), in key order — its columns agree,
// its rows are sorted by key — calls f with each and returns how many it read; an absent one is skipped.
func (g *Generation) EachHierarchyPostings(ctx context.Context, f func(*model.HierarchyPostings) error) (int, error) {
	n := 0
	t := &g.Manifest.Hierarchy
	if len(t.Absent) != len(t.Addr) {
		return 0, corrupt("hierarchy table columns differ")
	}
	for i, a := range t.Addr {
		if t.Absent[i] != model.ReasonInvalid {
			continue
		}
		p := &model.HierarchyPostings{}
		if err := g.view(ctx, a, KindPortion, SecHierarchyPostings, p); err != nil {
			return n, err
		}
		rows := len(p.Key)
		if len(p.Kind) != rows || len(p.Unit) != rows || len(p.Sub) != rows || len(p.Owner) != rows || len(p.NoBody) != rows || len(p.Hides) != rows || len(p.Reason) != rows ||
			len(p.Order) != rows || len(p.TypeKey) != rows {
			return n, corrupt("hierarchy part %d: columns differ", i)
		}
		for r := 1; r < rows; r++ {
			if bytes.Compare(p.Key[r-1][:], p.Key[r][:]) > 0 {
				return n, corrupt("hierarchy part %d: row %d is out of order", i, r)
			}
		}
		for r, u := range p.Unit {
			if int(u) >= len(p.Units.Path) {
				return n, corrupt("hierarchy part %d: row %d names unit %d of %d", i, r, u, len(p.Units.Path))
			}
		}
		if err := f(p); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// Part returns the range part whose key range holds key, or false when none does.
func (t *RangeTable) Part(key model.KeyHash) (int, bool) { return t.part(key) }

// part returns the range part whose key range holds key, or false when none does.
func (t *RangeTable) part(key model.KeyHash) (int, bool) {
	i := sort.Search(len(t.Prefix), func(i int) bool { return bytes.Compare(t.Prefix[i][:], key[:]) > 0 }) - 1
	if i < 0 || i >= len(t.Depth) || !(KeyRange{Prefix: t.Prefix[i], Depth: t.Depth[i]}).Contains(key) {
		return 0, false
	}
	return i, true
}

// Body views the body section of a callable row.
func (g *Generation) Body(ctx context.Context, c CallableRow) (*model.Body, error) {
	p, err := g.part(ctx, c.Part)
	if err != nil {
		return nil, err
	}
	i, ok := p.Find(SecBody, c.File, c.Row)
	if !ok {
		return nil, fmt.Errorf("%w: body of %s in part %d", ErrNotFound, c.Name, c.Part)
	}
	var b model.Body
	return &b, p.View(i, SecBody, &b)
}

func (g *Generation) part(ctx context.Context, row uint32) (*Mapped, error) {
	return g.mapPart(ctx, row, g.Manifest.Parts.Addr, g.parts)
}

func (g *Generation) mapPart(ctx context.Context, row uint32, addrs []Addr, cache map[uint32]*Mapped) (*Mapped, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if m, ok := cache[row]; ok {
		return m, nil
	}
	if int(row) >= len(addrs) {
		return nil, corrupt("no part %d of %d", row, len(addrs))
	}
	m, err := g.open(ctx, addrs[row])
	if err != nil {
		return nil, err
	}
	cache[row] = m
	return m, nil
}

// Derived views the derived facts of a callable row's body.
func (g *Generation) Derived(ctx context.Context, c CallableRow) (*model.Derived, error) {
	if int(c.Part) < len(g.Manifest.Parts.DerivedAbsent) {
		if r := g.Manifest.Parts.DerivedAbsent[c.Part]; r != model.ReasonInvalid {
			return &model.Derived{Head: model.DerivedHead{Status: model.DeriveAbsent, Reason: r}}, nil
		}
	}
	p, err := g.mapPart(ctx, c.Part, g.Manifest.Parts.Derived, g.derived)
	if err != nil {
		return nil, err
	}
	i, ok := p.Find(SecDerived, c.File, c.Row)
	if !ok {
		return nil, fmt.Errorf("%w: derived facts of %s in part %d", ErrNotFound, c.Name, c.Part)
	}
	var d model.Derived
	return &d, p.View(i, SecDerived, &d)
}

// Across views the across facts of a callable row's body (section SecAcross of its part's across blob). A part whose
// derive across unit failed gives Absent facts with the reason.
func (g *Generation) Across(ctx context.Context, c CallableRow) (*model.AcrossFacts, error) {
	if int(c.Part) < len(g.Manifest.Parts.AcrossAbsent) {
		if r := g.Manifest.Parts.AcrossAbsent[c.Part]; r != model.ReasonInvalid {
			return &model.AcrossFacts{Head: model.AcrossHead{Status: model.DeriveAbsent, Reason: r}}, nil
		}
	}
	p, err := g.mapPart(ctx, c.Part, g.Manifest.Parts.Across, g.acrosses)
	if err != nil {
		return nil, err
	}
	i, ok := p.Find(SecAcross, c.File, c.Row)
	if !ok {
		return nil, fmt.Errorf("%w: across facts of %s in part %d", ErrNotFound, c.Name, c.Part)
	}
	var x model.AcrossFacts
	return &x, p.View(i, SecAcross, &x)
}

// InitOrder views the order in which unit u initialises its variables, as its unit fragment states it (in the unit's
// first part); empty for a unit that states none.
func (g *Generation) InitOrder(ctx context.Context, u uint32) (model.InitOrder, error) {
	t := &g.Manifest.Units
	if int(u) >= len(t.PartFirst) {
		return model.InitOrder{}, corrupt("no unit %d", u)
	}
	if t.PartCount[u] == 0 {
		return model.InitOrder{}, nil
	}
	p, err := g.part(ctx, t.PartFirst[u])
	if err != nil {
		return model.InitOrder{}, err
	}
	i, ok := p.Find(SecUnit, 0, 0)
	if !ok {
		return model.InitOrder{}, nil
	}
	var f model.UnitFragment
	err = p.View(i, SecUnit, &f)
	return f.Init, err
}

// UnitName returns unit u's import path and configuration.
func (g *Generation) UnitName(u uint32) (importPath, config string, err error) {
	t := &g.Manifest.Units
	if int(u) >= len(t.ImportPath) || int(u) >= len(t.Config) {
		return "", "", corrupt("no unit %d", u)
	}
	s := &g.Manifest.Strings
	if int(t.ImportPath[u]) >= s.Len() || int(t.Config[u]) >= s.Len() {
		return "", "", corrupt("unit %d names a missing string", u)
	}
	return model.PackageImportPath(s.At(t.ImportPath[u])), s.At(t.Config[u]), nil
}

// UnitCount is the number of published units.
func (g *Generation) UnitCount() int { return len(g.Manifest.Units.ImportPath) }

// PartBytes is the bytes of every published unit's parts: the input size of the work that holds the generation
// (capacity.GenerationCost).
func (g *Generation) PartBytes() int64 {
	var n uint64
	for _, b := range g.Manifest.Units.Bytes {
		n += b
	}
	return int64(n)
}
