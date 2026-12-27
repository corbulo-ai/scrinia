package typescript

import (
	"crypto/sha256"
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// secSurface is a surfaceRecord: the export surfaces of one resolve unit's members (its importers' units read it).
const secSurface = secResolve + 1

// surfaceRecord is a unit's export surfaces in the store layout.
type surfaceRecord struct {
	Modules struct {
		Path   []model.StrIx
		Open   []uint8
		Reason []model.Reason // why an open surface is open
		Hash   []model.Hash
		Names  []model.Span
	}
	Names struct {
		Name           []model.StrIx
		Outcome        []uint8
		Kind           []model.SymKind
		Pkg, Sym, Recv []model.StrIx
		Ord            []uint32
		Reason         []model.Reason
		TypeOnly       []uint8
		Hash           []model.Hash
		Held           []model.Span // the name's rows of Held (exportTarget.held)
	}
	// Held are the closures a const binding holds for good, in its name's own package: the member ("" the binding
	// itself), the closure's owner, name and ordinal
	Held struct {
		Member, Recv, Sym []model.StrIx
		Ord               []uint32
	}
	Strings model.Strings
}

// surfaceHash identifies a surface: what an importer's translation can read of it.
func surfaceHash(sf *surface) [32]byte {
	var b strings.Builder
	fmt.Fprintf(&b, "%s open=%v %d types=%x\n", sf.path, sf.open, sf.reason, sf.types)
	for _, n := range sf.sortedNames() {
		t := sf.names[n]
		fmt.Fprintf(&b, "%s %d %d %s %s %s %d %d %v %x\n", n, t.outcome, t.sym.Kind, t.sym.Pkg, t.sym.Recv, t.sym.Name,
			t.sym.Ord, t.reason, t.typeOnly, t.hash)
		for _, k := range sortedKeys(t.held) {
			fmt.Fprintf(&b, " held %q %s %s %d\n", k, t.held[k].Recv, t.held[k].Name, t.held[k].Ord)
		}
	}
	return sha256.Sum256([]byte(b.String()))
}

// addSurfaces adds the members' surfaces to b, in path order.
func addSurfaces(b *store.Builder, sfs []*surface) error {
	r := &surfaceRecord{}
	in := model.NewInterner(&r.Strings)
	for _, sf := range sfs {
		m := &r.Modules
		m.Path, m.Open, m.Reason, m.Hash = append(m.Path, in.Intern(sf.path)), append(m.Open, b2u(sf.open)), append(m.Reason, sf.reason), append(m.Hash, sf.hash)
		m.Names = append(m.Names, model.Span{Off: uint32(len(r.Names.Name)), N: uint32(len(sf.names))})
		for _, n := range sf.sortedNames() {
			t, x := sf.names[n], &r.Names
			x.Name, x.Outcome, x.Kind = append(x.Name, in.Intern(n)), append(x.Outcome, uint8(t.outcome)), append(x.Kind, t.sym.Kind)
			x.Pkg, x.Sym, x.Recv = append(x.Pkg, in.Intern(t.sym.Pkg)), append(x.Sym, in.Intern(t.sym.Name)), append(x.Recv, in.Intern(t.sym.Recv))
			x.Ord, x.Reason, x.TypeOnly, x.Hash = append(x.Ord, t.sym.Ord), append(x.Reason, t.reason), append(x.TypeOnly, b2u(t.typeOnly)), append(x.Hash, t.hash)
			h := &r.Held
			x.Held = append(x.Held, model.Span{Off: uint32(len(h.Member)), N: uint32(len(t.held))})
			for _, k := range sortedKeys(t.held) {
				c := t.held[k]
				h.Member, h.Recv, h.Sym, h.Ord = append(h.Member, in.Intern(k)), append(h.Recv, in.Intern(c.Recv)), append(h.Sym, in.Intern(c.Name)), append(h.Ord, c.Ord)
			}
		}
	}
	return b.Add(secSurface, 0, 0, r)
}

// viewSurfaces reads the surfaces a resolve unit's output holds.
func viewSurfaces(out []byte) ([]*surface, error) { return viewSurfacesNamed(out, nil) }

// viewSurfacesNamed reads the surfaces of a record read by names (an artifact's recorded names; nil: the blob's own,
// store.ParseNamed).
func viewSurfacesNamed(out, names []byte) ([]*surface, error) {
	b, err := store.ParseNamed(out, names)
	if err != nil {
		return nil, err
	}
	i, ok := b.First(secSurface)
	if !ok {
		return nil, fmt.Errorf("%w: no surface section", store.ErrCorrupt)
	}
	var r surfaceRecord
	if err := b.View(i, secSurface, &r); err != nil {
		return nil, err
	}
	s := &strTable{s: &r.Strings}
	x := &r.Names
	h := &r.Held
	if len(x.Held) != len(x.Name) || len(h.Recv) != len(h.Member) || len(h.Sym) != len(h.Member) || len(h.Ord) != len(h.Member) {
		return nil, fmt.Errorf("%w: surface held columns of different lengths", store.ErrCorrupt)
	}
	if n := len(r.Modules.Path); len(r.Modules.Open) != n || len(r.Modules.Reason) != n || len(r.Modules.Hash) != n || len(r.Modules.Names) != n {
		return nil, fmt.Errorf("%w: surface module columns of different lengths", store.ErrCorrupt)
	}
	var out2 []*surface
	for k := range r.Modules.Path {
		sp := r.Modules.Names[k]
		if int(sp.Off+sp.N) > len(x.Name) {
			return nil, fmt.Errorf("%w: surface names outside the table", store.ErrCorrupt)
		}
		sf := &surface{path: s.at(r.Modules.Path[k]), open: r.Modules.Open[k] == 1, reason: r.Modules.Reason[k], hash: r.Modules.Hash[k],
			names: map[string]exportTarget{}}
		for j := sp.Off; j < sp.Off+sp.N; j++ {
			sf.names[s.at(x.Name[j])] = exportTarget{outcome: exportOutcome(x.Outcome[j]), reason: x.Reason[j], typeOnly: x.TypeOnly[j] == 1,
				hash: x.Hash[j], sym: translate.SymSpec{Kind: x.Kind[j], Pkg: s.at(x.Pkg[j]), Name: s.at(x.Sym[j]), Recv: s.at(x.Recv[j]), Ord: x.Ord[j]}}
			if hs := x.Held[j]; hs.N > 0 {
				if int(hs.Off+hs.N) > len(h.Member) {
					return nil, fmt.Errorf("%w: surface held rows outside the table", store.ErrCorrupt)
				}
				t := sf.names[s.at(x.Name[j])]
				t.held = map[string]translate.SymSpec{}
				for k := hs.Off; k < hs.Off+hs.N; k++ {
					t.held[s.at(h.Member[k])] = translate.SymSpec{Kind: model.SymFunction, Pkg: s.at(x.Pkg[j]), Recv: s.at(h.Recv[k]), Name: s.at(h.Sym[k]), Ord: h.Ord[k]}
				}
				sf.names[s.at(x.Name[j])] = t
			}
		}
		out2 = append(out2, sf)
	}
	return out2, s.err
}
