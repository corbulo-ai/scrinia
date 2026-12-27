package link

import (
	"context"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// unitBodies maps every part of unit u and returns its callables' bodies and fragments, and the release function.
// The callables of a key two or more of them share are not among them (setAside): the unit's link names a callable
// by its key, so none of them can be linked, and every other callable is.
func unitBodies(ctx context.Context, ru run.Unit, rd store.Reader, u *store.Unit) ([]*fn, []*partView, func() error, error) {
	fns, parts, release, err := allBodies(ctx, ru, rd, u)
	if err != nil {
		return nil, nil, nil, err
	}
	return linkable(fns, parts), parts, release, nil
}

// linkable are fns without the set-aside bodies (setAside), which it also takes out of parts.
func linkable(fns []*fn, parts []*partView) []*fn {
	aside := setAside(fns)
	if len(aside) == 0 {
		return fns
	}
	keep := func(fs []*fn) []*fn {
		var out []*fn
		for _, f := range fs {
			if !aside[f] {
				out = append(out, f)
			}
		}
		return out
	}
	for _, pv := range parts {
		pv.bodies = keep(pv.bodies)
	}
	return keep(fns)
}

// setAside are the bodies of fns whose callable cannot be linked: those of a key two or more callables share (the
// unit's front end gave two declarations one key), and the closures declared in them, whose keys are made from
// their enclosing callable's.
func setAside(fns []*fn) map[*fn]bool {
	byKey := map[model.KeyHash]int{}
	for _, f := range fns {
		byKey[f.key]++
	}
	aside := map[*fn]bool{}
	top := map[[2]uint32]bool{} // (file, decl) of a set-aside callable
	for _, f := range fns {
		if byKey[f.key] > 1 {
			aside[f] = true
			top[[2]uint32{f.file, uint32(f.decl)}] = true
		}
	}
	if len(aside) == 0 {
		return nil
	}
	for _, f := range fns {
		if f.kind == model.CallableClosure && top[[2]uint32{f.file, uint32(topCallable(&f.frag.Decls, f.decl))}] {
			aside[f] = true
		}
	}
	return aside
}

// unlinkedKeys are the keys of the bodies of fns set aside (setAside).
func unlinkedKeys(fns []*fn) map[model.KeyHash]bool {
	out := map[model.KeyHash]bool{}
	for f := range setAside(fns) {
		out[f.key] = true
	}
	return out
}

// repeatedKeys are the keys two or more of unit u's callables share, each with its callables' rows (Rec.Callables) in
// index order, the keys in the order of their first row; asideRows are the rows of every set-aside callable.
func repeatedKeys(u *store.Unit, all []*fn) (keys []model.KeyHash, rows map[model.KeyHash][]int, asideRows map[[2]uint32]bool) {
	aside := setAside(all)
	if len(aside) == 0 {
		return nil, nil, nil
	}
	byRow := map[[2]uint32]*fn{}
	byKey := map[model.KeyHash]int{}
	for _, f := range all {
		byRow[[2]uint32{f.file, f.row}] = f
		byKey[f.key]++
	}
	rows, asideRows = map[model.KeyHash][]int{}, map[[2]uint32]bool{}
	c := &u.Rec.Callables
	for i := range c.Name {
		f := byRow[[2]uint32{c.File[i], c.Row[i]}]
		if f == nil || !aside[f] {
			continue
		}
		asideRows[[2]uint32{c.File[i], c.Row[i]}] = true
		if byKey[f.key] < 2 {
			continue // a closure of a set-aside callable, its own key no other's: set aside with the callable it is in
		}
		if rows[f.key] == nil {
			keys = append(keys, f.key)
		}
		rows[f.key] = append(rows[f.key], i)
	}
	return keys, rows, asideRows
}

// failRepeated records each key two or more of unit u's callables share (repeatedKeys: their rows) as a failed
// sub-unit of the scan naming the key and every callable of it: the unit's front end gave two declarations one key,
// a defect of the index. Those callables, and the closures in them, are not linked (setAside); their declarations
// are ExportUnlinked, and a call of one is open, to its declaration. Every other callable of the unit links.
func failRepeated(ru run.Unit, u *store.Unit, keys []model.KeyHash, rows map[model.KeyHash][]int) error {
	c := &u.Rec.Callables
	site := func(i int) string {
		file := fmt.Sprintf("file %d", c.File[i])
		if int(c.File[i]) < len(u.Rec.Files.Path) {
			file = u.Rec.Strings.At(u.Rec.Files.Path[c.File[i]])
		}
		return fmt.Sprintf("%s (%s:%d)", u.Rec.Strings.At(c.Name[i]), file, c.Line[i])
	}
	for _, k := range keys {
		names := ""
		for j, i := range rows[k] {
			if j > 0 {
				names += " and "
			}
			names += site(i)
		}
		id := run.UnitID{Step: model.StageLink, Kind: run.UnitFunction, Name: fmt.Sprintf("scan %s key %x", u.Name, k[:8])}
		msg := fmt.Sprintf("%s: %d callables have key %x: %s; the unit's callables are named by key, so none of them is linked",
			u.Name, len(rows[k]), k[:], names)
		if _, err := ru.Sub(id, run.KeyOf([]byte("repeated callable key"), []byte(msg)), func() ([]byte, error) {
			return nil, run.Fail(run.ClassDeterministic, model.ReasonInternalFailure, "%s", msg)
		}); err != nil {
			return err
		}
	}
	return nil
}
