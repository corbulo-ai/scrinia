package derive

import (
	"bytes"
	"compress/flate"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// record is a derive part unit's output: the derived blob's address and key, and the counters of its facts.
// Absent bodies and the largest group are always counted, zero included, so the report shows them.
func record(blob []byte, key store.Addr, groupMax int64) ([]byte, error) {
	b, err := store.Parse(blob)
	if err != nil {
		return nil, err
	}
	c := run.Counts{}
	c.Add(run.CountDerivedBytes, "", int64(len(blob)))
	c.Add(run.CountDeriveLargestGroup, "", groupMax)
	c.Add(run.CountBodiesAbsent, model.ReasonBudget.String(), 0)
	c.Add(run.CountBodiesAbsent, model.ReasonInternalFailure.String(), 0)
	c.Add(run.CountBodiesTruncated, "", 0)
	var zb bytes.Buffer
	zw, err := flate.NewWriter(&zb, flate.BestSpeed)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(blob); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	c.Add(run.CountDerivedFlate, "", int64(zb.Len()))
	for i, e := range b.Entries() {
		if e.Kind != store.SecDerived {
			continue
		}
		var d model.Derived
		if err := b.View(i, store.SecDerived, &d); err != nil {
			return nil, err
		}
		count(c, &d)
	}
	r := &store.DerivedRecord{Head: store.DerivedRef{Addr: store.AddrOf(blob), Key: key}}
	if r.Counts, err = store.CounterRowsOf(c, model.NewInterner(&r.Strings)); err != nil {
		return nil, err
	}
	out := store.NewBuilder(store.KindFragment, store.NewStamps(0))
	if err := out.Add(store.SecDerivedRecord, 0, 0, r); err != nil {
		return nil, err
	}
	return out.Bytes()
}

// edgeCounts names the counter of each counted derived edge kind (cleanup edges are counted by completeness).
var edgeCounts = map[model.EdgeKind]run.Counter{model.EdgeCControlDep: run.CountControlDeps,
	model.EdgeCCleanup: run.CountCleanupEdges, model.EdgeCRecover: run.CountRecoverEdges}

// count adds one body's facts to the counters.
func count(c run.Counts, d *model.Derived) {
	c.Add(run.CountBodies, "", 1)
	if d.Head.Status != model.DeriveComplete {
		c.Add(run.CountBodiesAbsent, d.Head.Reason.String(), 1)
		return
	}
	if d.Head.BodyOpen == 1 {
		c.Add(run.CountBodiesTruncated, "", 1)
	}
	c.Add(run.CountOpsDerived, "", int64(d.Head.Ops))
	c.Add(run.CountDeriveWork, "", int64(d.Head.Work))
	c.Add(run.CountDeriveLargestBody, "", int64(d.Head.Work))
	c.Add(run.CountMerges, "", int64(len(d.Merges.Block)))
	for _, f := range d.Merges.Flags {
		if f&model.MergeLoopCarried != 0 {
			c.Add(run.CountMergesLoopCarried, "", 1)
		}
		if f&model.MergeIrreducible != 0 {
			c.Add(run.CountMergesIrreducible, "", 1)
		}
	}
	for _, r := range d.DefUse.Reason {
		c.Add(run.CountDefUse, r.String(), 1)
	}
	c.Add(run.CountGuards, "", int64(len(d.Guards.Branch)))
	for i, k := range d.Preds.Kind {
		c.Add(run.CountPredicates, k.String(), 1)
		if k == model.PredUntyped {
			c.Add(run.CountPredicatesUntyped, d.Preds.Reason[i].String(), 1)
		}
	}
	for i, k := range d.Edges.Kind {
		id, ok := edgeCounts[k]
		if !ok {
			continue
		}
		detail := ""
		if k == model.EdgeCCleanup {
			detail = d.Edges.Prov[i].Compl.String()
		}
		c.Add(id, detail, 1)
	}
	for _, o := range d.Returns.Origin {
		c.Add(run.CountReturns, o.String(), 1)
	}
	for i := range d.Loops.Head {
		c.Add(run.CountNaturalLoops, "", 1)
		if d.Loops.Merge[i] != model.NoIndex {
			c.Add(run.CountInductionVariables, "", 1)
		}
	}
	for i, k := range d.Cuts.Kind {
		if d.Cuts.Prov[i].Compl == model.CompletenessExact {
			c.Add(run.CountCutsExact, k.String(), 1)
			continue
		}
		// An Open row cuts nothing: its status is unknown (its reason), or its callee is a hook that may return.
		detail := d.Cuts.Reason[i].String()
		if d.Cuts.Reason[i] == model.ReasonInvalid {
			detail = k.String()
		}
		c.Add(run.CountCutsOpen, detail, 1)
	}
}

// Counts reads the counters of a derive part unit's output, with its derived blob's reference.
func Counts(out []byte) (*store.DerivedRecord, error) {
	b, err := store.Parse(out)
	if err != nil {
		return nil, err
	}
	i, ok := b.First(store.SecDerivedRecord)
	if !ok {
		return nil, store.ErrCorrupt
	}
	var r store.DerivedRecord
	return &r, b.View(i, store.SecDerivedRecord, &r)
}
