package link

import (
	"context"
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// AccessorStep plans the accessor groups after the link units (links[i] is unit i's result): one unit per group,
// waiting for the groups importing it. A group reads its members' scans, their own outgoing links blobs, exactly
// the incoming blobs the directory lists for them, and the type-escape portions of the groups it waits for; it is
// keyed on those and never on the rest of their outputs. A member whose scan or link unit failed fails the group.
func AccessorStep(ctx context.Context, in Input, scans, links []run.Result, dir *store.InTable) (run.Step, [][]int, error) {
	stamp, err := stamp()
	if err != nil {
		return run.Step{}, nil, err
	}
	groups, deps := accessorGroups(in.Units)
	// incoming are the incoming links blobs the directory lists for unit u: the exact sources of its group.
	incoming := func(u int) []store.Addr {
		lo, hi := inRows(dir, u)
		return dir.Addr[lo:hi]
	}
	mods, err := newModules(in.Units, in.FileModules)
	if err != nil {
		return run.Step{}, nil, err
	}
	fm, err := markersOf(ctx, in.Reader, in.Units, mods, scans, links, in.Catalog)
	if err != nil {
		return run.Step{}, nil, err
	}
	groupOf := map[string]int{}
	for g, ms := range groups {
		for _, u := range ms {
			p, _, _, _ := in.Units[u].Identity()
			groupOf[p] = g
		}
	}
	st := run.Step{Stage: model.StageLink, Phase: "accessors", Memory: capacity.ResolveMemory}
	for g, members := range groups {
		members, gdeps := members, deps[g]
		name := "accessors " + in.Units[members[0]].Name
		if len(members) > 1 {
			name = fmt.Sprintf("%s (+%d units)", name, len(members)-1)
		}
		var cost int64
		library := true // a group of library units alone
		for _, u := range members {
			cost += unitCost(&in.Units[u]) / 8
			library = library && isLibrary(&in.Units[u])
		}
		// inputOf reads what the group reads; the escapes of the groups it waits for are its deps' outputs. release
		// unmaps the members' scans.
		inputOf := func(ctx context.Context, ds []run.Result) (ai accessorInput, release func() error, err error) {
			var releases []func() error
			release = func() error {
				var errs []error
				for _, r := range releases {
					errs = append(errs, r())
				}
				return errors.Join(errs...)
			}
			fail := func(err error) error { return errors.Join(err, release()) } // the scans opened so far, released
			for _, u := range members {
				scan, rel, err := openScan(ctx, in.Reader, scans[u].Output)
				if err != nil {
					return ai, nil, fail(err)
				}
				releases = append(releases, rel)
				own, err := readOutput(links[u].Output)
				if err != nil {
					return ai, nil, fail(err)
				}
				p, c, v, d := in.Units[u].Identity()
				m := accessorMember{id: unitID{path: p, config: c, variant: v, dir: d, kind: model.LinkUnitRepo}, scan: scan,
					blobs: append(append([]store.Addr(nil), own.Parts.Links...), incoming(u)...), failed: len(fm.byPath[p]) > 0}
				ai.members = append(ai.members, m)
			}
			escapes := map[int]*model.TypeEscapes{}
			for k, d := range ds {
				if d.State == run.StateFailed {
					continue
				}
				te, err := readEscapes(ctx, in.Reader, d.Output)
				if err != nil {
					return ai, nil, fail(err)
				}
				escapes[gdeps[k]] = te
			}
			ai.foreign = func(c unitID, key model.KeyHash) (typeEscape, bool, error) {
				g, ok := groupOf[c.path]
				if !ok {
					return typeEscape{}, false, fmt.Errorf("%w: a containment row from unit %s, not published", store.ErrCorrupt, c.path)
				}
				te, ok := escapes[g]
				if !ok {
					return typeEscape{}, false, nil // its group failed, or does not import this one: unknown
				}
				return escapeOf(te, key), true, nil
			}
			return ai, release, nil
		}
		failedMember := func() *run.Result {
			for _, u := range members {
				for _, r := range []run.Result{scans[u], links[u]} {
					if r.State == run.StateFailed {
						return &r
					}
				}
			}
			return nil
		}
		st.Units = append(st.Units, run.Spec{
			ID:      run.UnitID{Step: model.StageLink, Kind: run.UnitBuildUnit, Name: name},
			Cost:    cost,
			Deps:    gdeps,
			Library: library,
			Key: func(ds []run.Result) (run.Key, error) {
				if f := failedMember(); f != nil {
					// A member's scan or link unit failed: its sets cannot be computed and the group fails too, on a
					// key naming that failure.
					return run.KeyOf(append([][]byte{[]byte("link accessors, unit failed"), []byte(f.ID.Name + " " + f.Err.Reason.String())}, stamp...)...), nil
				}
				parts := append([][]byte{[]byte("link accessors")}, stamp...)
				for _, u := range members {
					sh, err := scanHead(scans[u].Output)
					if err != nil {
						return run.Key{}, err
					}
					own, err := readOutput(links[u].Output)
					if err != nil {
						return run.Key{}, err
					}
					p, _, _, _ := in.Units[u].Identity()
					parts = append(parts, []byte(in.Units[u].Name), sh.Exports[:])
					for _, a := range append(append([]store.Addr(nil), own.Parts.Links...), incoming(u)...) {
						parts = append(parts, a[:])
					}
					for _, f := range fm.byPath[p] {
						parts = append(parts, []byte("failed source "+f))
					}
				}
				for _, d := range ds {
					if d.State == run.StateFailed {
						parts = append(parts, []byte("escapes absent "+d.Err.Reason.String()))
						continue
					}
					o, err := readAccessors(d.Output)
					if err != nil {
						return run.Key{}, err
					}
					parts = append(parts, o.Escapes[:])
				}
				return run.KeyOf(parts...), nil
			},
			Work: func(ctx context.Context, _ run.Unit, ds []run.Result) ([]byte, error) {
				if f := failedMember(); f != nil {
					return nil, run.Fail(run.ClassInternal, model.ReasonInternalFailure, "%s: %s failed (%v)", name, f.ID.Name, f.Err.Reason)
				}
				ai, release, err := inputOf(ctx, ds)
				if err != nil {
					return nil, err
				}
				sets, te, _, err := accessorSets(ctx, in.Reader, ai)
				if err != nil {
					return nil, errors.Join(err, release())
				}
				out, err := accessorOutput(ctx, in.Reader, sets, te)
				return out, errors.Join(err, release())
			},
			Reuse: storedCheck(in.Reader, accessorHolds),
			Holds: accessorHolds,
		})
	}
	return st, groups, nil
}

// accessorHolds is what an accessor group's output names that its reuse reads: its field-set blobs and its
// type-escape portion.
func accessorHolds(out []byte) ([][32]byte, error) {
	o, err := readAccessors(out)
	if err != nil {
		return nil, err
	}
	return blobsHeld(append(append([]store.Addr(nil), o.FieldSets...), o.Escapes)...), nil
}

// accessorOutput puts the group's members' field-set blobs and its type-escape portion and returns its output: the
// addresses and the sets' counters. An accessor group's output is never a cache-only record of the blobs: Reuse
// checks they are in the store.
func accessorOutput(ctx context.Context, rd store.Reader, sets []*model.FieldAccessorSets, te *model.TypeEscapes) ([]byte, error) {
	o := &store.AccessorOutput{}
	in := model.NewInterner(&o.Strings)
	counts := run.Counts{}
	for _, fs := range sets {
		blob, err := accessorBlob(fs)
		if err != nil {
			return nil, err
		}
		a, _, err := putBlob(ctx, rd, blob)
		if err != nil {
			return nil, err
		}
		o.FieldSets = append(o.FieldSets, a)
		setCounts(counts, fs)
	}
	b := store.NewBuilder(store.KindPortion, store.NewStamps(0))
	if err := b.Add(store.SecTypeEscapes, 0, 0, te); err != nil {
		return nil, err
	}
	data, err := b.Bytes()
	if err != nil {
		return nil, err
	}
	if o.Escapes, _, err = putBlob(ctx, rd, data); err != nil {
		return nil, err
	}
	if o.Counts, err = store.CounterRowsOf(counts, in); err != nil {
		return nil, err
	}
	out := store.NewBuilder(store.KindFragment, store.NewStamps(0))
	if err := out.Add(store.SecAccessors, 0, 0, o); err != nil {
		return nil, err
	}
	return out.Bytes()
}

// readAccessors views an accessor group's output.
func readAccessors(out []byte) (*store.AccessorOutput, error) {
	b, err := store.Parse(out)
	if err != nil {
		return nil, err
	}
	i, ok := b.First(store.SecAccessors)
	if !ok {
		return nil, fmt.Errorf("%w: accessor output without its record", store.ErrCorrupt)
	}
	var o store.AccessorOutput
	if err := b.View(i, store.SecAccessors, &o); err != nil {
		return nil, err
	}
	return &o, nil
}

// readEscapes reads the type-escape portion an accessor group's output names.
func readEscapes(ctx context.Context, rd store.Reader, out []byte) (*model.TypeEscapes, error) {
	o, err := readAccessors(out)
	if err != nil {
		return nil, err
	}
	m, err := rd.Source.Open(ctx, rd.Project, o.Escapes)
	if err != nil {
		return nil, &run.ToolError{Err: err}
	}
	i, ok := m.First(store.SecTypeEscapes)
	if !ok {
		return nil, fmt.Errorf("%w: type-escape portion without its table", store.ErrCorrupt)
	}
	var te model.TypeEscapes
	if err := m.View(i, store.SecTypeEscapes, &te); err != nil {
		return nil, err
	}
	// The view is copied out: the mapping closes here.
	cp := &model.TypeEscapes{Key: append([]model.KeyHash(nil), te.Key...), Reflection: append([]uint8(nil), te.Reflection...),
		Unsafe: append([]uint8(nil), te.Unsafe...), Pointer: append([]uint8(nil), te.Pointer...), Failed: append([]uint8(nil), te.Failed...),
		Unseen: append([]model.Reason(nil), te.Unseen...), Written: append([]uint8(nil), te.Written...),
		Stored: append([]model.Reason(nil), te.Stored...)}
	return cp, m.Close()
}

// AccessorSets reads an accessor group's output: per member, in the group's member order, its field sets' address,
// and the sets' counters.
func AccessorSets(out []byte) (sets []store.Addr, counts run.Counts, err error) {
	o, err := readAccessors(out)
	if err != nil {
		return nil, nil, err
	}
	c, err := o.Counts.Counts(&o.Strings)
	if err != nil {
		return nil, nil, err
	}
	return o.FieldSets, c, nil
}
