package link

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// The library-call record's portions: each repository unit's sites (the call ops of its own whose static call row
// names a summarised callee, with the version a declaration names and the call's operand shape) are one portion,
// settled in the run cache under the unit's own stored inputs, so a one-file edit redoes the edited unit's portion
// alone. The record is their merge: the portions are disjoint by unit and the record's sites are unit-major, so the
// k-way merge of the unit-ordered portions is their concatenation in unit order (the order collectSites read them in
// when the record was one unit); choosing each site's summary and numbering the sites reads the merged list.

// SettlePortion settles unit u's library-call portion, named name, under key: the cached output when the run cache
// holds key, else work's (stored under key). ran reports whether work ran.
type SettlePortion func(u uint32, name string, key run.Key, work func() ([]byte, error)) (out []byte, ran bool, err error)

// libraryCallPortion is one repository unit's portion: its sites in table and row order, and the callable rows read
// to find their callers' bodies.
type libraryCallPortion struct {
	Sites         []portionSite `json:"sites,omitempty"`
	CallablesRead int64         `json:"callables_read"`
}

// portionSite is a rawSite of the portion's unit.
type portionSite struct {
	Caller      model.KeyHash   `json:"caller"`
	Op          model.OpIx      `json:"op"`
	Pkg         string          `json:"pkg"`
	Recv        string          `json:"recv,omitempty"`
	Name        string          `json:"name"`
	Declared    *libraryVersion `json:"declared,omitempty"`
	RecvOperand bool            `json:"recv_operand,omitempty"`
	File        string          `json:"file,omitempty"`
	Callable    string          `json:"callable,omitempty"`
	ArgSlots    uint32          `json:"arg_slots,omitempty"`
}

// portionSites settles every repository unit's portion (in unit order, one at a time: a unit's sub-units settle
// through its one run.Unit, which settles one at a time) and merges them into the generation's raw sites. With no
// summarised callee no call is a site: nothing is settled.
func portionSites(ctx context.Context, g *store.Generation, identities map[catalog.Callee]bool, settle SettlePortion,
	work *LibraryCallWork) ([]rawSite, error) {
	if len(identities) == 0 {
		return nil, nil
	}
	code, err := LibraryCallCode()
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(identities))
	for c := range identities {
		ids = append(ids, c.Pkg+"\x00"+c.Recv+"\x00"+c.Name)
	}
	sort.Strings(ids)
	idKey := run.KeyOf(append([][]byte{[]byte("library-call identities")}, stringParts(ids)...)...)
	libKey := libraryUnitsKey(g)
	man := &g.Manifest
	units := &man.Units
	var out []rawSite
	for i := range units.ImportPath {
		u := uint32(i)
		if units.Origin[u] == model.CodeOriginLibrary || g.LinkAbsent(u) != model.ReasonInvalid {
			continue // a library unit has no calls; a failed unit's calls are not known
		}
		name := fmt.Sprintf("library calls portion %s [%s %s %s]", man.Strings.At(units.ImportPath[u]), man.Strings.At(units.Config[u]),
			man.Strings.At(units.Variant[u]), man.Strings.At(units.Dir[u]))
		key := run.KeyOf(append([][]byte{[]byte("library calls portion"), code[:], idKey[:], libKey[:]}, UnitInputs(g, u)...)...)
		b, ran, err := settle(u, name, key, func() ([]byte, error) { return libraryCallPortionOf(ctx, g, u, identities) })
		if err != nil {
			return nil, err
		}
		var p libraryCallPortion
		if err := json.Unmarshal(b, &p); err != nil {
			return nil, fmt.Errorf("decoding %s: %w", name, err)
		}
		if ran {
			work.PortionsRun++
			work.CallablesRead += p.CallablesRead
		} else {
			work.PortionsReused++
		}
		for _, s := range p.Sites {
			out = append(out, rawSite{unit: u, caller: s.Caller, op: s.Op, in: lang.LibrarySite{File: s.File, Callable: s.Callable, Op: s.Op}, callee: catalog.Callee{Pkg: s.Pkg, Recv: s.Recv, Name: s.Name},
				declared: s.Declared, recvOperand: s.RecvOperand, argSlots: s.ArgSlots})
		}
	}
	return out, nil
}

// libraryCallPortionOf computes repository unit u's portion.
func libraryCallPortionOf(ctx context.Context, g *store.Generation, u uint32, identities map[catalog.Callee]bool) ([]byte, error) {
	callers := siteCallers{}
	raw, err := collectSites(ctx, g, u, identities, &callers)
	if err != nil {
		return nil, err
	}
	p := libraryCallPortion{CallablesRead: callers.read}
	for _, r := range raw {
		p.Sites = append(p.Sites, portionSite{Caller: r.caller, Op: r.op, File: r.in.File, Callable: r.in.Callable, Pkg: r.callee.Pkg, Recv: r.callee.Recv, Name: r.callee.Name,
			Declared: r.declared, RecvOperand: r.recvOperand, ArgSlots: r.argSlots})
	}
	b, err := json.Marshal(p)
	if err != nil {
		return nil, fmt.Errorf("encoding a library-call portion: %w", err)
	}
	return b, nil
}

// UnitInputs are the stored blobs unit u's portion reads: its parts (bodies and file fragments), their directories and
// outgoing links shards, and the incoming links blobs whose other end is in u (store.Generation.Links).
func UnitInputs(g *store.Generation, u uint32) [][]byte {
	man := &g.Manifest
	p := &man.Parts
	var out [][]byte
	add := func(a store.Addr) { out = append(out, append([]byte(nil), a[:]...)) }
	first, n := man.Units.PartFirst[u], man.Units.PartCount[u]
	for k := first; k < first+n; k++ {
		add(p.Addr[k])
		add(p.Directory[k])
		for _, a := range man.Links.Addr[p.LinkFirst[k] : p.LinkFirst[k]+p.LinkCount[k]] {
			add(a)
		}
	}
	in := &man.In
	for i := sort.Search(len(in.Target), func(i int) bool { return in.Target[i] >= u }); i < len(in.Target) && in.Target[i] == u; i++ {
		add(in.Addr[i])
	}
	return out
}

// libraryUnitsKey is the identity of the generation's library units, which a portion's call naming a declaration
// resolves to (rowUnit, Declaration): each one's name, library version, link state, parts and directories.
func libraryUnitsKey(g *store.Generation) run.Key {
	man := &g.Manifest
	units := &man.Units
	parts := [][]byte{[]byte("library units")}
	for u := range units.ImportPath {
		if units.Origin[u] != model.CodeOriginLibrary {
			continue
		}
		l := units.Library[u]
		hash := ""
		if l.Hash != model.NoStr {
			hash = man.Strings.At(l.Hash)
		}
		parts = append(parts, stringParts([]string{man.Strings.At(units.ImportPath[u]), man.Strings.At(units.Config[u]),
			man.Strings.At(units.Variant[u]), man.Strings.At(units.Dir[u]), man.Strings.At(l.Module), man.Strings.At(l.Version),
			hash, g.LinkAbsent(uint32(u)).String()})...)
		for k := units.PartFirst[u]; k < units.PartFirst[u]+units.PartCount[u]; k++ {
			a, d := man.Parts.Addr[k], man.Parts.Directory[k]
			parts = append(parts, append([]byte(nil), a[:]...), append([]byte(nil), d[:]...))
		}
	}
	return run.KeyOf(parts...)
}

func stringParts(ss []string) [][]byte {
	out := make([][]byte, len(ss))
	for i, s := range ss {
		out[i] = []byte(s)
	}
	return out
}
