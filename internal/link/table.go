package link

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// table is a links blob under construction with its own unit and key tables.
type table struct {
	t         model.LinkTable
	in        *model.Interner
	rows      map[unitID]uint32
	keys      map[model.KeyHash]uint32
	named     map[[2]uint32]bool
	published map[[2]uint32]bool // the declarations whose published name is written
}

func newTable(self unitID) *table {
	t := &table{rows: map[unitID]uint32{}, keys: map[model.KeyHash]uint32{}, named: map[[2]uint32]bool{}, published: map[[2]uint32]bool{}}
	t.in = model.NewInterner(&t.t.Strings)
	t.unit(self)
	return t
}

func (t *table) unit(id unitID) uint32 {
	if r, ok := t.rows[id]; ok {
		return r
	}
	u := &t.t.Units
	r := uint32(len(u.Path))
	u.Path, u.Config, u.Variant = append(u.Path, t.in.Intern(id.path)), append(u.Config, t.in.Intern(id.config)), append(u.Variant, t.in.Intern(id.variant))
	u.Dir, u.Kind = append(u.Dir, t.in.Intern(id.dir)), append(u.Kind, id.kind)
	t.rows[id] = r
	return r
}

func (t *table) key(k model.KeyHash) uint32 {
	if r, ok := t.keys[k]; ok {
		return r
	}
	r := uint32(len(t.t.Keys))
	t.t.Keys = append(t.t.Keys, k)
	t.keys[k] = r
	return r
}

// add appends e, remapping its units (ids are the producing output's unit rows) and keys, and carrying the names
// of external endpoints and of repository callees the catalogue rules, and the published names of its endpoints.
func (t *table) add(e edge, ids []unitID, names map[[2]any]declName, tiers map[[2]any]uint8, published map[[2]any]string) {
	remap := func(r model.FullRef) model.LinkRef {
		id := ids[r.Unit]
		out := model.LinkRef{Unit: t.unit(id), Sub: r.Sub, Key: t.key(r.Key)}
		if !t.named[[2]uint32{out.Unit, out.Key}] { // an external endpoint, or a repository callee the catalogue rules (repositoryRuled)
			if n, ok := names[[2]any{r.Unit, r.Key}]; ok {
				t.named[[2]uint32{out.Unit, out.Key}] = true
				nm := &t.t.Names
				nm.Unit, nm.Key, nm.Recv, nm.Name = append(nm.Unit, out.Unit), append(nm.Key, out.Key), append(nm.Recv, t.in.Intern(n.recv)), append(nm.Name, t.in.Intern(n.name))
				nm.Overload = append(nm.Overload, optStr(t.in, n.overload))
				nm.Tier = append(nm.Tier, tiers[[2]any{r.Unit, r.Key}])
			}
		}
		if len(published) > 0 && !t.published[[2]uint32{out.Unit, out.Key}] {
			if n, ok := published[[2]any{r.Unit, r.Key}]; ok {
				t.published[[2]uint32{out.Unit, out.Key}] = true
				pb := &t.t.Published
				pb.Unit, pb.Key, pb.Name = append(pb.Unit, out.Unit), append(pb.Key, out.Key), append(pb.Name, t.in.Intern(n))
			}
		}
		return out
	}
	x := &t.t.Edges
	x.Kind, x.Src, x.Dst = append(x.Kind, e.kind), append(x.Src, remap(e.src)), append(x.Dst, remap(e.dst))
	x.Aux, x.Prov, x.Reason = append(x.Aux, e.aux), append(x.Prov, e.prov), append(x.Reason, e.reason)
}

func (t *table) bytes() ([]byte, error) {
	b := store.NewBuilder(store.KindLinks, store.NewStamps(0))
	if err := b.Add(store.SecLinks, 0, 0, &t.t); err != nil {
		return nil, err
	}
	return b.Bytes()
}
