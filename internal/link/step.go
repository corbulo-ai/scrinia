package link

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Input is what the Link step reads: the units (canonical order) with their derived blobs, the blob reader, the
// store it writes the generation-level blobs into, and the wiring rules (none before slice 7).
type Input struct {
	Units   []store.Unit
	Reader  store.Reader
	Catalog *catalog.Catalog
	// FileModules states per language of the units whether it names a declaration under its declaring file's path
	// (lang.Language.FileModules); every unit's language must be in it.
	FileModules map[model.LanguageID]bool
	// Routes are, per unit, its files' routes by a file rule's path convention (catalog.UnitFileRoutes): an exported
	// callable of a routed file under one of its rule's export names is called by the framework. nil: no file
	// routes (a run with no file rules, a test of link alone).
	Routes catalog.UnitFileRoutes
	// Limits are the run's: the width a unit reads its body parts with (allBodies)
	Limits *capacity.Limits
}

// unitLimits are the limits a link unit reads: the link-row shard bound.
var unitLimits = []capacity.LimitID{capacity.LinkShardRows}

// stamp is what every link-stage key holds of the code that computes it: link's own version, no stored version (an
// output another layout wrote is read by name).
func stamp() ([][]byte, error) {
	v, err := Version()
	if err != nil {
		return nil, fmt.Errorf("link version: %w", err)
	}
	return [][]byte{v[:]}, nil
}

// partsOf lists unit u's body parts.
func partsOf(u *store.Unit) [][]byte {
	var out [][]byte
	for _, a := range u.Rec.Parts.Addr {
		out = append(out, a[:])
	}
	return out
}

// isLibrary reports a unit of held library code (run.Spec.Library: a defect reading it leaves it unresolved).
func isLibrary(u *store.Unit) bool { return u.Rec.Head.Origin == model.CodeOriginLibrary }

// unitCost is a link-stage unit's charged cost from its unit's body bytes.
func unitCost(u *store.Unit) int64 {
	var c int64
	for _, s := range u.Rec.Parts.Size {
		c += int64(s)
	}
	return 2 * c
}

// ScanStep plans the first step of the Link stage: a scan unit per build unit, unit
// i scanning unit i. The rest of the stage is planned from its results (Step).
func ScanStep(in Input) (run.Step, error) {
	st, err := stamp()
	if err != nil {
		return run.Step{}, err
	}
	out := run.Step{Stage: model.StageLink, Phase: "scan", Memory: capacity.ResolveMemory}
	mods, err := newModules(in.Units, in.FileModules)
	if err != nil {
		return run.Step{}, err
	}
	for i := range in.Units {
		u, own := &in.Units[i], mods.byID[unitIDOf(&in.Units[i])]
		out.Units = append(out.Units, run.Spec{
			ID:      run.UnitID{Step: model.StageLink, Kind: run.UnitBuildUnit, Name: "scan " + u.Name},
			Cost:    unitCost(u),
			Library: isLibrary(u),
			Key: func([]run.Result) (run.Key, error) {
				sb, err := u.SurfaceBytes()
				if err != nil {
					return run.Key{}, err
				}
				return run.KeyOf(append(append([][]byte{[]byte("link scan"), sb}, st...), partsOf(u)...)...), nil
			},
			Work: func(ctx context.Context, ru run.Unit, _ []run.Result) ([]byte, error) {
				return scanUnit(ctx, ru, in, u, own)
			},
			Reuse: storedCheck(in.Reader, scanHolds),
			Holds: scanHolds,
		})
	}
	return out, nil
}

// Step plans the second step of the Link stage from the scans' results (scans[i] is unit i's, from ScanStep): a link
// unit per build unit, unit i linking unit i. MergeStep, NodesStep, AccessorStep and CallsStep follow. A link unit
// reads, by lookup, the export and method-set portions of the units of the paths its scan touches, and its key holds
// their digests: nothing repository-wide. narrowed is the parameter classes' narrowing (ParamStep; nil in the first
// round): a unit's narrowed calls are in its key.
func Step(in Input, scans []run.Result, narrowed *Narrowing) (run.Step, error) {
	stamp, err := stamp()
	if err != nil {
		return run.Step{}, err
	}
	if narrowed == nil {
		narrowed = &Narrowing{}
	}
	n := len(in.Units)
	if len(scans) != n {
		return run.Step{}, fmt.Errorf("%d units but %d scans", n, len(scans))
	}
	st := run.Step{Stage: model.StageLink, Phase: "units", Memory: capacity.ResolveMemory}
	mods, err := newModules(in.Units, in.FileModules)
	if err != nil {
		return run.Step{}, err
	}
	byPath := mods.units
	for i := range in.Units {
		i, u := i, &in.Units[i]
		st.Units = append(st.Units, run.Spec{
			ID:      run.UnitID{Step: model.StageLink, Kind: run.UnitBuildUnit, Name: u.Name},
			Cost:    unitCost(u),
			Library: isLibrary(u),
			Key: func([]run.Result) (run.Key, error) {
				if scans[i].State == run.StateFailed {
					// Its scan failed: the unit cannot link and fails too, on a key naming that failure.
					return run.KeyOf(append([][]byte{[]byte("link unit, scan failed"), []byte(scans[i].Err.Reason.String())}, partsOf(u)...)...), nil
				}
				v, err := touchedOf(context.Background(), in.Reader, in.Units, scans, byPath, i, false, in.Catalog)
				if err != nil {
					return run.Key{}, err
				}
				scanKey := run.KeyOf(scans[i].Output)
				parts := append(append([][]byte{[]byte("link unit"), scanKey[:], capacity.KeyOf(unitLimits...)}, stamp...),
					partsOf(u)...)
				if sites := narrowed.Units[i]; len(sites) > 0 {
					nb, err := json.Marshal(sites)
					if err != nil {
						return run.Key{}, err
					}
					parts = append(parts, []byte("narrowed"), nb)
				}
				if os := narrowed.Overrides[i]; len(os) > 0 {
					ob, err := json.Marshal(os)
					if err != nil {
						return run.Key{}, err
					}
					parts = append(parts, []byte("overrides"), ob)
				}
				return run.KeyOf(append(parts, v.key()...)...), nil
			},
			Work: func(ctx context.Context, ru run.Unit, _ []run.Result) ([]byte, error) {
				if scans[i].State == run.StateFailed {
					return nil, run.Fail(run.ClassInternal, model.ReasonInternalFailure, "%s: its link scan failed (%v)", u.Name, scans[i].Err.Reason)
				}
				prof := ru.Profile() // its phases, stated once it has run run.UnitPhaseQuiet
				end := prof.Phase("touched")
				v, err := touchedOf(ctx, in.Reader, in.Units, scans, byPath, i, true, in.Catalog)
				if err != nil {
					return nil, err
				}
				end()
				end = prof.Phase("record")
				byFile := make([]bool, len(v.index))
				for k, r := range v.index {
					byFile[k] = mods.byFile[r]
				}
				rec, err := newRecord(v.units, v.scans, byFile)
				if err != nil {
					return nil, errors.Join(err, v.close())
				}
				end()
				defer prof.Phase("link")()
				out, err := linkUnit(ctx, ru, in, u, uint32(v.self), rec, v.scans[v.self], v.paths, in.Catalog, narrowed.Units[i], narrowed.Overrides[i])
				return out, errors.Join(err, v.close())
			},
			// The catalogue is not in the key: a unit is reused while every catalogue key it looked up still
			// resolves to the rules it saw (a changed rule, or a new rule for a recorded miss, re-runs it alone).
			Reuse: func(out []byte) (run.ReuseCheck, error) { return reusable(in.Reader, in.Catalog, out) },
			Holds: func(out []byte) ([][32]byte, error) { return unitHolds(in.Reader, out) },
		})
	}
	return st, nil
}

// blobsHeld is addresses as run.Spec.Holds lists them.
func blobsHeld(as ...store.Addr) [][32]byte {
	out := make([][32]byte, len(as))
	for i, a := range as {
		out[i] = a
	}
	return out
}

// scanHolds is what a link scan's output names that its reuse reads: the scan.
func scanHolds(out []byte) ([][32]byte, error) {
	h, err := scanHead(out)
	if err != nil {
		return nil, err
	}
	return blobsHeld(h.Scan), nil
}

// unitWrote is what a link unit's output names directly: its portion and aggregate blobs, its links shards and its
// directories.
func unitWrote(o *store.LinkOutput) []store.Addr {
	return append(append([]store.Addr{o.Portions, o.Aggregate}, o.Parts.Links...), o.Parts.Directory...)
}

// unitHolds is what a link unit's output names that its reuse reads (reusable): unitWrote and the incoming lists its
// portion blob names.
func unitHolds(rd store.Reader, out []byte) ([][32]byte, error) {
	o, err := readOutput(out)
	if err != nil {
		return nil, err
	}
	v, err := openLink(context.Background(), rd, out)
	if err != nil {
		return nil, err
	}
	hs := blobsHeld(append(unitWrote(o), v.incoming.Addr...)...)
	return hs, v.close()
}

// storedCheck is the Reuse of an output whose reuse reads only the blobs it names (holds): it holds while every one is
// stored, and a blob gone is ReuseGone.
func storedCheck(rd store.Reader, holds func([]byte) ([][32]byte, error)) func([]byte) (run.ReuseCheck, error) {
	return func(out []byte) (run.ReuseCheck, error) {
		hs, err := holds(out)
		if err != nil {
			return run.ReuseCheck{}, err
		}
		ok, err := has(rd, hs)
		return run.GoneUnless(ok, hs), err
	}
}

// has reports whether every blob of a run.Spec.Holds list is stored.
func has(rd store.Reader, hs [][32]byte) (bool, error) {
	for _, h := range hs {
		ok, err := rd.Source.Has(context.Background(), rd.Project, store.Addr(h))
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// reusable checks that every blob a link unit wrote is still in the store (else ReuseGone) and every catalogue key it
// looked up still names the rules it saw (else ReuseStale). The blobs it found are the unit's holds (unitHolds), read
// on the one open of its portion blob.
func reusable(rd store.Reader, cat *catalog.Catalog, out []byte) (run.ReuseCheck, error) {
	o, err := readOutput(out)
	if err != nil {
		return run.ReuseCheck{}, err
	}
	wrote := blobsHeld(unitWrote(o)...)
	ok, err := has(rd, wrote)
	if err != nil || !ok {
		return run.GoneUnless(ok, nil), err
	}
	v, err := openLink(context.Background(), rd, out)
	if err != nil {
		return run.ReuseCheck{}, err
	}
	incoming := blobsHeld(v.incoming.Addr...)
	ok, err = has(rd, incoming)
	c := run.GoneUnless(ok, append(wrote, incoming...))
	if ok && !lookupsCurrent(cat, &v.tables.Lookups) {
		c = run.StaleUnless(false)
	}
	return c, errors.Join(err, v.close())
}

// StageResult is what the Link stage's steps produced, for publication: per unit its link unit's output (nil when it
// failed, with its reason in Absent), the incoming directory, the merged structures, the nodes units' outputs, the
// calls units' results (one per CallsPlan position) and per unit its field accessor sets' blob (zero, with
// FieldAbsent, for a failed group). Every output is a fixed head: it holds O(units), never a row per edge.
type StageResult struct {
	Scans       []run.Result
	Outs        [][]byte
	Absent      []model.Reason
	In          *store.InTable
	Merged      *Merged
	Nodes       *Nodes
	CallsPlan   []int
	Calls       []run.Result
	FieldSets   []store.Addr
	FieldAbsent []model.Reason
}

// Result reads the Link stage's outputs into what publication needs, and the counters as report lines. A unit whose
// link failed has no links, directory or call-layer blobs; one whose calls unit failed has no call-layer portions
// (CallAbsent, its reason); one whose accessor group failed has a zero field-set address and its reason.
func Result(units []store.Unit, sr *StageResult) (*store.LinkResult, []run.CoverageLine, error) {
	n := len(units)
	outs, absent := sr.Outs, sr.Absent
	if len(outs) != n || len(absent) != n || len(sr.Scans) != n || len(sr.FieldSets) != n || len(sr.FieldAbsent) != n || len(sr.CallsPlan) != len(sr.Calls) ||
		sr.In == nil {
		return nil, nil, fmt.Errorf("%w: link stage outputs for %d units differ", store.ErrCorrupt, n)
	}
	res := &store.LinkResult{CallFwd: make([]store.Addr, n), CallRev: make([][]store.Addr, n), CallAbsent: append([]model.Reason(nil), absent...),
		Nodes: sr.Nodes.Unit, NodesAbsent: sr.Nodes.UnitAbsent, Index: sr.Merged.table(structIndex), Consts: sr.Merged.table(structConsts), NodeRanges: sr.Nodes.rangeTable(), Layouts: sr.Merged.table(structLayouts),
		Hierarchy:  sr.Merged.table(structHierarchy),
		Values:     sr.Merged.table(structValues),
		LinkAbsent: absent, FieldSets: sr.FieldSets, FieldSetsAbsent: sr.FieldAbsent, In: *sr.In,
		Aggregate: make([]store.Addr, n), AggregateAbsent: absent, Callables: make([]uint32, n)}
	for i := range units {
		res.Callables[i] = uint32(len(units[i].Rec.Callables.Name))
		if sr.Scans[i].State == run.StateFailed {
			continue // no scan: every body of the unit, none linked
		}
		sh, err := scanHead(sr.Scans[i].Output)
		if err != nil {
			return nil, nil, err
		}
		res.Callables[i] = sh.CallableCount
	}
	counts := run.Counts{}
	counts.Merge(sr.Nodes.Counts)
	for k, u := range sr.CallsPlan {
		r := sr.Calls[k]
		if r.State == run.StateFailed {
			res.CallAbsent[u] = r.Err.Reason
			sh, err := scanHead(sr.Scans[u].Output)
			if err != nil {
				return nil, nil, err
			}
			counts.Add(run.CountCallablesLinkAbsent, units[u].Name, int64(sh.CallableCount))
			continue
		}
		c, err := readCalls(r.Output)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", r.ID.Name, err)
		}
		res.CallFwd[u], res.CallRev[u] = c.Forward, append([]store.Addr(nil), c.Reverse...)
		cc, err := c.Counts.Counts(&c.Strings)
		if err != nil {
			return nil, nil, err
		}
		counts.Merge(cc)
	}
	for i, b := range outs {
		if absent[i] != model.ReasonInvalid {
			if sr.Scans[i].State != run.StateFailed {
				sh, err := scanHead(sr.Scans[i].Output)
				if err != nil {
					return nil, nil, err
				}
				counts.Add(run.CountCallablesLinkAbsent, units[i].Name, int64(sh.CallableCount))
			}
			np := len(units[i].Rec.Parts.Addr)
			res.Links, res.Directory = append(res.Links, nil), append(res.Directory, make([]store.Addr, np))
			res.LinkShards = append(res.LinkShards, make([]uint32, np))
			continue
		}
		o, err := readOutput(b)
		if err != nil {
			return nil, nil, err
		}
		oc, err := o.Counts.Counts(&o.Strings)
		if err != nil {
			return nil, nil, err
		}
		counts.Merge(oc)
		shards := 0
		for _, n := range o.Parts.LinkShards {
			shards += int(n)
		}
		if len(o.Parts.LinkShards) != len(units[i].Rec.Parts.Addr) || len(o.Parts.Directory) != len(o.Parts.LinkShards) ||
			shards != len(o.Parts.Links) {
			return nil, nil, fmt.Errorf("%w: %s: link output parts differ from the unit's", store.ErrCorrupt, units[i].Name)
		}
		res.Links, res.Directory = append(res.Links, o.Parts.Links), append(res.Directory, o.Parts.Directory)
		res.LinkShards = append(res.LinkShards, o.Parts.LinkShards)
		res.Aggregate[i] = o.Aggregate
	}
	return res, counts.Lines(), nil
}
