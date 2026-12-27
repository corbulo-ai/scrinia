package store

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
)

// Readable refuses only a pointer of a generation that predates named columns (*UnnamedError), without mapping
// anything: a reader opens every generation that states its names, whatever format, layout or model wrote it. The
// versions stay on the pointer as what the generation was written by.
// Which graph version a consumer needs is the consumer's concern: the reader adds no version gate, and a fact a
// generation does not hold reads as null.
func (p Pointer) Readable() error {
	if p.Format < NamedFormat {
		return &UnnamedError{Format: p.Format}
	}
	return nil
}

// ReadGeneration maps a generation's manifest (nothing else), for a reader: the generation is read by the names its
// manifest states, so one written by another layout or model opens; what it does not store is absent, and what the
// reader does not know is not read. Only a generation that predates named columns is refused (*UnnamedError).
func ReadGeneration(ctx context.Context, src Source, p Pointer) (*Generation, error) {
	if err := p.Readable(); err != nil {
		return nil, err
	}
	return openGeneration(ctx, src, p, false)
}

// bindManifest settles the names the generation's manifest is read by: its own names section, which is also what
// every other blob of the manifest's layout is read by.
func (g *Generation) bindManifest() error {
	n, found, err := g.mapped.ownNames()
	if err != nil {
		return err
	}
	if !found && g.mapped.foreign {
		return corrupt("manifest %s of another layout states no names", g.Pointer.Manifest)
	}
	g.names = n
	g.layouts[g.mapped.Stamps.Layout] = n
	g.mapped.names, g.mapped.bound = n, true
	return nil
}

// bind settles the names blob b of the generation is read by: those of the layout that wrote it, whatever layout
// wrote the manifest (a generation may mix layouts: a part reused from an earlier run keeps the layout it was written
// by). This code's own layout needs none; another layout's are the names the store keeps for it (Source.Names). A
// layout whose names the store does not keep is not read (corrupt, naming the layout).
func (g *Generation) bind(b *Blob) error {
	if !b.bound {
		n, err := g.layoutNames(b.Stamps.Layout)
		if err != nil {
			return err
		}
		b.names, b.bound = n, true
	}
	if b.names != nil { // bound here or by Parse (UseNames)
		g.other.Store(true)
	}
	return nil
}

// layoutNames returns the names blobs of layout are read by, read and parsed once: those the manifest states for
// its own layout (bindManifest), nil for this code's own layout, else those the store keeps.
func (g *Generation) layoutNames(layout [32]byte) (*Names, error) {
	g.layoutMu.Lock()
	defer g.layoutMu.Unlock()
	if n, ok := g.layouts[layout]; ok {
		return n, nil
	}
	if layout == mustHex(LayoutHash) {
		return nil, nil
	}
	text, err := g.src.Names(layout)
	if errors.Is(err, ErrNotFound) {
		return nil, corrupt("generation %d of %s holds a blob of layout %x, whose names the store does not keep",
			g.Pointer.Generation, g.Pointer.Repository, layout[:8])
	}
	if err != nil {
		return nil, err
	}
	n, err := parseNames(text)
	if err != nil {
		return nil, fmt.Errorf("the names of layout %x: %w", layout[:8], err)
	}
	g.layouts[layout] = n
	return n, nil
}

// OtherNames reports whether the generation's manifest, or a blob of it read so far, is read by names that are not
// this code's own (a generation may mix layouts: Generation.bind): what such a blob does not store is absent, and a
// stored enum name this reader does not know is the enum's zero value. Asked once a load has read what it holds, it
// covers every blob the load read.
func (g *Generation) OtherNames() bool { return g.names != nil || g.other.Load() }

// StatesName reports whether the names the generation's manifest states hold value v of its enum: a generation written
// before the value was in the model holds no row of it, whatever the code it was made from does.
func (g *Generation) StatesName(v fmt.Stringer) bool {
	if g.names == nil {
		return true // this code's own names
	}
	return slices.Contains(g.names.enums[enumTypes[reflect.TypeOf(v)]].names, v.String())
}

// open maps blob a of the generation and binds its names.
func (g *Generation) open(ctx context.Context, a Addr) (*Mapped, error) {
	m, err := g.src.Open(ctx, g.Pointer.Project, a)
	if err != nil {
		return nil, err
	}
	if err := g.bind(m.Blob); err != nil {
		return nil, errors.Join(err, m.Close())
	}
	return m, nil
}

// OpenPart maps part row's blob bound to the names it is read by (a part reused from an earlier run keeps the layout
// that wrote it: Generation.bind), apart from the parts the generation holds; the caller closes it.
func (g *Generation) OpenPart(ctx context.Context, row uint32) (*Mapped, error) {
	if int(row) >= len(g.Manifest.Parts.Addr) {
		return nil, corrupt("no part %d of %d", row, len(g.Manifest.Parts.Addr))
	}
	return g.open(ctx, g.Manifest.Parts.Addr[row])
}

// parse parses a named record of the generation and binds its names.
func (g *Generation) parse(data []byte) (*Blob, error) {
	b, err := Parse(data)
	if err != nil {
		return nil, err
	}
	return b, g.bind(b)
}

// record reads the generation's named record name (a kind and the version of the code that computes it: codeName).
// A writer reads it under that exact name only: what a run reuses is what its own code computed. A reader that
// finds none under that name reads the generation's record of the kind whatever code named it (the first in name
// order, when a generation holds several); other is then true, and a record so read that fails its check reads as
// not stored.
func (g *Generation) record(ctx context.Context, manifest Addr, name string) (data []byte, other, ok bool, err error) {
	data, ok, err = g.src.Record(ctx, g.Pointer.Project, manifest, name)
	if err != nil || ok || g.writer || len(name) <= codeChars {
		return data, false, ok, err
	}
	names, err := g.src.Records(ctx, g.Pointer.Project, manifest)
	if err != nil {
		return nil, false, false, err
	}
	kind := name[:len(name)-codeChars] // the kind and its dot
	for _, n := range names {
		if len(n) == len(name) && n[:len(kind)] == kind {
			data, ok, err = g.src.Record(ctx, g.Pointer.Project, manifest, n)
			return data, true, ok, err
		}
	}
	return nil, false, false, nil
}
