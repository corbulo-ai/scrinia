package store

import (
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// Summary folds the stored sizes of the units that ran this run (put units settled Done) and of all of them
// into the report's Publish lines: blobs by kind (raw, flate level 1, largest), bytes per
// column, bytes written this run, parts per unit.
func Summary(results []run.Result, m *ManifestRecord) ([]run.CoverageLine, error) {
	all := newSizer()
	var writtenBlobs, writtenBytes uint64
	for _, r := range results {
		if r.Output == nil || r.ID.Kind != run.UnitBuildUnit {
			continue
		}
		rec, err := SizesOf(r.Output)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", r.ID.Name, err)
		}
		// what a unit that ran wrote in this run, as it reported it (run.Unit.Wrote): no output holds it
		writtenBlobs += uint64(r.Wrote[run.CountKey{Counter: run.CountPartBlobsWritten}])
		writtenBytes += uint64(r.Wrote[run.CountKey{Counter: run.CountPartBytesWritten}])
		if err := all.add(rec); err != nil {
			return nil, err
		}
	}
	var lines []run.CoverageLine
	add := func(label string, n uint64) {
		lines = append(lines, run.CoverageLine{Stage: model.StagePublish, Label: label, N: int64(n)})
	}
	kinds := make([]Kind, 0, len(all.blobs))
	for k := range all.blobs {
		kinds = append(kinds, k)
	}
	sort.Slice(kinds, func(i, j int) bool { return kinds[i] < kinds[j] })
	for _, k := range kinds {
		v := all.blobs[k]
		add(fmt.Sprintf("%v blobs", k), v[0])
		add(fmt.Sprintf("%v bytes (raw, as mapped)", k), v[1])
		if v[1] > 0 {
			add(fmt.Sprintf("%v bytes flate level 1 (durable-copy estimate, %.1fx)", k, float64(v[1])/float64(max(v[2], 1))), v[2])
		}
		add(fmt.Sprintf("%v largest blob bytes", k), v[3])
	}
	add("blobs written this run (parts)", writtenBlobs)
	add("bytes written this run (parts)", writtenBytes)
	if m != nil {
		hist := map[uint32]uint64{}
		for _, c := range m.Units.PartCount {
			hist[c]++
		}
		counts := make([]uint32, 0, len(hist))
		for c := range hist {
			counts = append(counts, c)
		}
		sort.Slice(counts, func(i, j int) bool { return counts[i] < counts[j] })
		for _, c := range counts {
			add(fmt.Sprintf("units with %d part(s)", c), hist[c])
		}
	}
	names := make([]string, 0, len(all.cols))
	for n := range all.cols {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool { return all.cols[names[i]][1] > all.cols[names[j]][1] })
	for _, n := range names {
		if v := all.cols[n]; v[1] > 0 {
			add(fmt.Sprintf("column %s bytes (%d rows)", n, v[0]), v[1])
		}
	}
	return lines, nil
}
