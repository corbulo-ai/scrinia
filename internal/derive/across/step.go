package across

import (
	"context"
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// The derive across step: one unit per body part, with no dependencies among them; inside it
// one sub-unit per function group (a callable and its closures), keyed on the group's own inputs; then the part's
// across blob as a Publish sub-unit. A group that passes the work fuse (capacity.AcrossWork) is recorded unresolved
// alone as a defect of the index, and one that fails (a panic, a broken invariant) fails alone: either way its bodies' facts are
// Absent with the reason. Nothing reads another part's bodies or another function's facts.

// Source is what the step reads of the stages before it: per build unit its name, its parts and why its link facts
// are absent, and whether a library package is the runtime of its language.
type Source interface {
	Units() int
	Name(u int) string
	Parts(u int) int
	Part(u, k int) PartRefs
	// LinkAbsent is why unit u's link facts are absent (its parts' units fail with it); ReasonInvalid when they exist.
	LinkAbsent(u int) model.Reason
	LibraryRuntime(u int, pkg string) bool
	// EntryRuns is what unit u's language says of a callable its runner calls as role: whether its activations may
	// run at once.
	EntryRuns(u int, role model.CallableRole) model.EntryRuns
	// Path is unit u's import path.
	Path(u int) string
	// Library reports whether unit u is a library slice's: its code is the dependency's, so none of its
	// callables is an entry of the repository; the library calls them, and its calls' rules state what reaches
	// repository code.
	Library(u int) bool
	// InterfaceNodes are the node portions holding the nodes of interface pkg.typ (link's nodes step): a repository
	// interface's are the node portions of its package's units, a library interface's the node range part of its
	// request key; none when no unit built them. absent is why one is missing (its nodes unit failed).
	InterfaceNodes(pkg, typ string) (addrs []store.Addr, absent model.Reason)
}

// PartRefs are the blobs one part unit reads: the body part (its address and run-cache key), its derived blob, or
// why its derived facts are absent (DerivedAbsent: its derive part failed), and its outgoing link shards; Size is the
// body part's bytes (scheduling only).
type PartRefs struct {
	Body, Derived store.BlobRef
	DerivedAbsent model.Reason
	Links         []store.Addr
	Size          uint64
}

// StepInput is the step's input: its source, the catalogue's library rules and the reader of blobs the run settled or
// published.
type StepInput struct {
	Source  Source
	Library *Library
	Reader  store.Reader
	// Present reports whether a blob is in the store or settled in the run cache with its address
	// (store.Reader.Present): a part unit's cached output whose across blob is neither is computed again.
	Present func(key, addr store.Addr) (bool, error)
	// Routes are, per unit, its files' routes by a file rule's path convention (catalog.UnitFileRoutes): a callable a
	// routed file exports under one of its rule's export names is an entry of the rule's kind (fileRouteEntries).
	Routes catalog.UnitFileRoutes
	// repoPaths are the import paths of the repository's units (no library slice's): a call through one of their
	// interfaces applies its library candidates' rules (Step sets it)
	repoPaths map[string]bool
}

// GroupBudget is the work budget of the function group with label, given the work fuse (capacity.AcrossWork).
// Tests replace it to stop one group at its budget.
var GroupBudget = func(_ string, budget uint64) uint64 { return budget }

// Step plans the step: one unit per (build unit, body part), keyed on the part, its derived blob, its link shards and
// its unit's LinkAbsent. A unit's output (store.AcrossOutput) records the catalogue lookups its groups keyed on: the
// unit holds while every one has the digest it read, so a changed rule redoes the parts that looked it up, and
// inside them only those groups.
func Step(in StepInput) (run.Step, error) {
	v, err := Version()
	if err != nil {
		return run.Step{}, fmt.Errorf("derive across version: %w", err)
	}
	st := run.Step{Stage: model.StageAcross, Memory: capacity.ResolveMemory}
	w := &work{max: uint64(capacity.Constant(capacity.AcrossReadWork))} // planning's work: a fuse, never a result
	in.repoPaths = map[string]bool{}
	for u := 0; u < in.Source.Units(); u++ {
		w.Add(1)
		if !in.Source.Library(u) {
			in.repoPaths[in.Source.Path(u)] = true
		}
	}
	for u := 0; u < in.Source.Units(); u++ {
		w.Add(1)
		for k := 0; k < in.Source.Parts(u); k++ {
			w.Add(1)
			p := part{unit: u, k: k, name: fmt.Sprintf("%s#%d", in.Source.Name(u), k), refs: in.Source.Part(u, k)}
			ks := [][]byte{[]byte("across part"), v[:], capacity.KeyOf(capacity.AcrossReadWork),
				in.Library.routerKey[:],
				p.refs.Body.Addr[:], p.refs.Derived.Addr[:], []byte("derived absent " + p.refs.DerivedAbsent.String()),
				[]byte("link absent " + in.Source.LinkAbsent(u).String()), in.routesKey(u, w)}
			for _, a := range p.refs.Links {
				w.Add(1)
				ks = append(ks, a[:])
			}
			key := run.KeyOf(ks...)
			st.Units = append(st.Units, run.Spec{
				ID:      run.UnitID{Step: model.StageAcross, Kind: run.UnitPart, Name: "across " + p.name},
				Cost:    int64(p.refs.Size) * 4,
				Library: in.Source.Library(u),
				Key:     func([]run.Result) (run.Key, error) { return key, nil },
				Work: func(ctx context.Context, ru run.Unit, _ []run.Result) ([]byte, error) {
					if r := in.Source.LinkAbsent(p.unit); r != model.ReasonInvalid {
						return nil, run.Fail(run.ClassDeterministic, r, "%s: its link facts are absent", p.name)
					}
					return runPart(ctx, ru, in, p)
				},
				Reuse: func(output []byte) (run.ReuseCheck, error) { return partReuse(output, in) },
			})
		}
	}
	if w.Over() {
		return run.Step{}, errors.New("derive across: planning passed the AcrossReadWork fuse")
	}
	return st, nil
}

// budget is the work budget of the group with label: the AcrossWork fuse, never derived from the claim, so a group's
// facts are the same at any claim; its memory is charged as it works (groupMemory).
func (in StepInput) budget(label string) uint64 {
	return GroupBudget(label, uint64(capacity.Constant(capacity.AcrossWork)))
}

// stopHolds reports whether a group recorded unresolved after charging charged work units would stop again under
// budget: an output recorded at a smaller budget than this run's is computed again (it may now complete); one that
// completed holds under any budget.
func stopHolds(charged, budget uint64) bool { return budget < charged }

// partReuse is the reuse check of a part unit's cached output: gone unless its across blob is present (a blob
// overwritten in the run cache by other bytes is not), else partHolds.
func partReuse(output []byte, in StepInput) (run.ReuseCheck, error) {
	o, err := store.ReadAcrossOutput(output)
	if err != nil {
		return run.ReuseCheck{}, err
	}
	present, err := in.Present(o.Head.Key, o.Head.Addr)
	if err != nil || !present {
		return run.GoneUnless(false, nil), err
	}
	ok, err := partHolds(output, in)
	return run.StaleUnless(ok), err
}

// partHolds reports whether a part unit's cached output holds: its lookups (lookupsHold) and every group it recorded
// unresolved at its budget would stop again under this run's.
func partHolds(output []byte, in StepInput) (bool, error) {
	o, err := store.ReadAcrossOutput(output)
	if err != nil {
		return false, err
	}
	u := &o.Unresolved
	w := &work{max: uint64(capacity.Constant(capacity.AcrossReadWork))}
	for i, s := range u.Group {
		w.Add(1)
		if !stopHolds(u.Work[i], in.budget(o.Strings.At(s))) {
			return false, nil
		}
	}
	return lookupsHold(o, in.Library, in.Source), nil
}

// part is one part unit as planned.
type part struct {
	unit, k int
	name    string
	refs    PartRefs
}

// lookupsHold reports whether every catalogue lookup a part unit's output o records has the digest the catalogue
// gives now, and every node portion read for its entries by implementation is the one the source gives now.
func lookupsHold(o *store.AcrossOutput, lib *Library, src Source) bool {
	w := &work{max: uint64(capacity.Constant(capacity.AcrossReadWork))}
	for i, k := range o.Lookups.Key {
		w.Add(1)
		if lib.cat.Digest(k) != o.Lookups.Digest[i] {
			return false
		}
	}
	n := &o.Nodes // the node portions its entries by implementation read
	for i := range n.Digest {
		w.Add(1)
		addrs, absent := src.InterfaceNodes(o.Strings.At(n.Pkg[i]), o.Strings.At(n.Type[i]))
		if nodesDigest(addrs, absent, w) != n.Digest[i] {
			return false
		}
	}
	return true
}
