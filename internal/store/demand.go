package store

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// DemandEntry is one row of a demand table (model.Demand) read back: a library callee of a dependency
// module that calls looked up with no rule, at the module version selected for the calling unit's module, the reason
// no derived rule answers it when one is recorded, and the call ops demanding it.
type DemandEntry struct {
	Ecosystem, Module, Version string
	Pkg, Recv, Name            string
	Reason                     model.Reason
	Sites                      uint64
}

// DemandText is a demand row's key as text: its columns separated by a byte no name holds. Demand tables are sorted
// by it, one row per key.
func DemandText(ecosystem, module, version, pkg, recv, name string) string {
	return strings.Join([]string{ecosystem, module, version, pkg, recv, name}, "\x00")
}

func (d DemandEntry) key() string {
	return DemandText(d.Ecosystem, d.Module, d.Version, d.Pkg, d.Recv, d.Name)
}

// demandEntries reads a demand table against its string pool, checking its columns and key order.
func demandEntries(t *model.Demand, s *model.Strings) ([]DemandEntry, error) {
	n := len(t.Ecosystem)
	if len(t.Module) != n || len(t.Version) != n || len(t.Pkg) != n || len(t.Recv) != n || len(t.Name) != n || len(t.Reason) != n || len(t.Sites) != n {
		return nil, corrupt("demand columns differ")
	}
	out := make([]DemandEntry, n)
	for i := range out {
		cols := []model.StrIx{t.Ecosystem[i], t.Module[i], t.Version[i], t.Pkg[i], t.Recv[i], t.Name[i]}
		for _, x := range cols {
			if x == model.NoStr || int(x) >= s.Len() {
				return nil, corrupt("demand row %d names a missing string", i)
			}
		}
		out[i] = DemandEntry{Ecosystem: s.At(cols[0]), Module: s.At(cols[1]), Version: s.At(cols[2]), Pkg: s.At(cols[3]),
			Recv: s.At(cols[4]), Name: s.At(cols[5]), Reason: t.Reason[i], Sites: t.Sites[i]}
		if out[i].Module == "" || out[i].Pkg == "" || out[i].Name == "" || out[i].Sites == 0 {
			return nil, corrupt("demand row %d names no module or callee, or no site", i)
		}
		if (out[i].Version == "") != (out[i].Reason == model.ReasonUnpinned) {
			return nil, corrupt("demand row %d: an unselected version is Unpinned, and only it", i)
		}
		if i > 0 && out[i-1].key() >= out[i].key() {
			return nil, corrupt("demand rows are not one row per key in key order")
		}
	}
	return out, nil
}

// foldDemand merges the units' demand rows (each list in key order) into the generation's, sites summed per key,
// interned in the manifest's pool. Two units stating different reasons for one key read different catalogues: an
// error, never a guess.
func foldDemand(units [][]DemandEntry, mi *model.Interner) (model.Demand, error) {
	var out model.Demand
	lens := make([]int, len(units))
	for i, u := range units {
		lens[i] = len(u)
	}
	var last *DemandEntry
	var err error
	merge(lens, func(a, b cursor) bool { return units[a.run][a.row].key() < units[b.run][b.row].key() }, func(c cursor) {
		d := units[c.run][c.row]
		if last != nil && last.key() == d.key() {
			if last.Reason != d.Reason && err == nil {
				err = corrupt("demand of %s.%s#%s at %s@%s: units state reasons %v and %v", d.Pkg, d.Recv, d.Name, d.Module, d.Version, last.Reason, d.Reason)
			}
			out.Sites[len(out.Sites)-1] += d.Sites
			return
		}
		last = &units[c.run][c.row]
		out.Ecosystem, out.Module, out.Version = append(out.Ecosystem, mi.Intern(d.Ecosystem)), append(out.Module, mi.Intern(d.Module)), append(out.Version, mi.Intern(d.Version))
		out.Pkg, out.Recv, out.Name = append(out.Pkg, mi.Intern(d.Pkg)), append(out.Recv, mi.Intern(d.Recv)), append(out.Name, mi.Intern(d.Name))
		out.Reason, out.Sites = append(out.Reason, d.Reason), append(out.Sites, d.Sites)
	})
	return out, err
}

// Demand is the generation's demand list: every library callee of a dependency module the
// repository's calls look up with no rule, at the selected version, in key order. The acquisition and the summariser
// read it; a unit whose aggregate portion is absent is not in it (its reason is in the unit table).
func (g *Generation) Demand() ([]DemandEntry, error) {
	return demandEntries(&g.Manifest.Aggregate.Demand, &g.Manifest.Strings)
}
