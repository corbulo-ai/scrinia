package across

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// countBlob adds what the report reads of a part's across blob to c: its bytes, its bodies' Absent facts by reason,
// its gaps by reason, its read rows, its reads by completeness, memory merges, objects by kind and origin set bytes, and each body's section
// bytes (bucketed, and the largest). The failure counters are added with zero so their lines always print.
func countBlob(c run.Counts, blob []byte, w *work) error {
	b, err := store.Parse(blob)
	if err != nil {
		return err
	}
	c.Add(run.CountAcrossFactsBytes, "", int64(len(blob)))
	c.Add(run.CountAcrossGroups, "", 0)
	c.Add(run.CountAcrossGroupsFailed, model.ReasonInternalFailure.String(), 0)
	c.Add(run.CountAcrossAbsent, model.ReasonBudget.String(), 0)
	c.Add(run.CountAcrossHops, "", 0)
	c.Add(run.CountAcrossReads, "exact", 0)
	c.Add(run.CountAcrossReads, "closed", 0)
	c.Add(run.CountAcrossMerges, "", 0)
	c.Add(run.CountAcrossSetBytes, "", 0)
	for i, e := range b.Entries() {
		w.Add(1)
		if e.Kind != store.SecAcross {
			continue
		}
		data, err := b.Section(i)
		if err != nil {
			return err
		}
		c.Add(run.CountAcrossCallableBytes, run.Bucket(uint64(len(data))), 1)
		c.Add(run.CountAcrossCallableMax, "", int64(len(data)))
		var x model.AcrossFacts
		if err := b.View(i, store.SecAcross, &x); err != nil {
			return err
		}
		if x.Head.Status != model.DeriveComplete {
			c.Add(run.CountAcrossAbsent, x.Head.Reason.String(), 1)
			continue
		}
		c.Add(run.CountAcrossHops, "", int64(len(x.Hops.Use)))
		c.Add(run.CountAcrossMerges, "", int64(len(x.MemMerges.Block)))
		c.Add(run.CountAcrossSetBytes, "", int64(16*len(x.Sets.Key)+5*len(x.Sets.Root)))
		for _, k := range x.Objects.Kind {
			w.Add(1)
			c.Add(run.CountAcrossObjects, k.String(), 1)
		}
		for n, cm := range x.Reads.Compl {
			w.Add(1)
			c.Add(run.CountAcrossReads, readLabel(cm, x.Reads.Reason[n]), 1)
		}
		for _, r := range x.Gaps.Reason {
			w.Add(1)
			c.Add(run.CountAcrossGaps, r.String(), 1)
		}
		for n, k := range x.Wiring.Kind {
			w.Add(1)
			if n < len(x.Wiring.Compl) {
				c.Add(run.CountAcrossWiringItems, k.String()+" "+x.Wiring.Compl[n].String(), 1)
			}
		}
	}
	return nil
}

// readLabel is a read's completeness as the report prints it: exact, closed, open <Reason>.
func readLabel(c model.Completeness, why model.Reason) string {
	switch c {
	case model.CompletenessExact:
		return "exact"
	case model.CompletenessClosedSet:
		return "closed"
	case model.CompletenessOpen, model.CompletenessInvalid:
	}
	return "open " + why.String()
}
