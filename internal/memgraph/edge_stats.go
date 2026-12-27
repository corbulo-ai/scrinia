package memgraph

import (
	"context"
	"fmt"
	"io"
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// EdgeStats writes how the held graph's edges are spread: per edge family and direction
// (out: gr.Fwd, in: gr.Rev), its edges by completeness (Exact; a closed candidate set; Open), the nodes having any,
// the degree distribution and the share of the family's edges at nodes of degree above 64, 256 and 1024 (one node
// linked to many: a candidate set or an over-approximation), the family's declared fan-out class (out: with its
// edges per node and a Bounded family's nodes over the bound), and the top nodes by degree, named. For the families
// whose rows carry an edge kind (call, link), the same per edge kind. top is how many nodes are named per family.
func (gr *Graph) EdgeStats(ctx context.Context, out io.Writer, top int) error {
	w := &statWriter{w: out}
	kinds := map[Kind]int{}
	for _, k := range gr.Kinds {
		kinds[k]++
	}
	w.printf("nodes %d\n", len(gr.Kinds))
	for _, k := range slices.Sorted(func(yield func(Kind) bool) {
		for k := range kinds {
			if !yield(k) {
				return
			}
		}
	}) {
		w.printf("  %-14s %d\n", k, kinds[k])
	}
	for _, dir := range []struct {
		name string
		a    *Adj
	}{{"out", &gr.Fwd}, {"in", &gr.Rev}} {
		if err := gr.adjStats(ctx, w, dir.name, dir.a, top); err != nil {
			return err
		}
	}
	return w.err
}

// statWriter writes EdgeStats' lines, keeping the first write error (EdgeStats returns it).
type statWriter struct {
	w   io.Writer
	err error
}

func (w *statWriter) printf(format string, args ...any) {
	if w.err == nil {
		_, w.err = fmt.Fprintf(w.w, format, args...)
	}
}

// degreeBands are the degrees EdgeStats reports the share of a family's edges above (a node linked to many: a
// candidate set or an over-approximation); a node above the first is named among the top nodes. Report bands, not
// limits: nothing is left out.
var degreeBands = [...]int{64, 256, 1024}

// familyStat is one family's (or one family and edge kind's) edges in one direction.
type familyStat struct {
	edges              int64
	exact, closed, opn int64
	other              int64
	deg                map[uint32]int // node → its degree
}

func (s *familyStat) add(n uint32, c model.Completeness) {
	s.edges++
	switch c {
	case model.CompletenessExact:
		s.exact++
	case model.CompletenessClosedSet:
		s.closed++
	case model.CompletenessOpen:
		s.opn++
	default:
		s.other++
	}
	s.deg[n]++
}

type statKey struct {
	fam  graphaccess.Family
	kind model.EdgeKind
	byK  bool
}

func (gr *Graph) adjStats(ctx context.Context, w *statWriter, dir string, a *Adj, top int) error {
	stats := map[statKey]*familyStat{}
	get := func(k statKey) *familyStat {
		s := stats[k]
		if s == nil {
			s = &familyStat{deg: map[uint32]int{}}
			stats[k] = s
		}
		return s
	}
	for n := 0; n+1 < len(a.Off); n++ {
		if n&0xfffff == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		for k := a.Off[n]; k < a.Off[n+1]; k++ {
			f := a.Fam[k]
			get(statKey{fam: f}).add(uint32(n), a.Compl[k])
			if f == graphaccess.FamCall || f == graphaccess.FamLink {
				get(statKey{fam: f, kind: a.Kind[k], byK: true}).add(uint32(n), a.Compl[k])
			}
		}
	}
	keys := make([]statKey, 0, len(stats))
	for k := range stats {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].fam != keys[j].fam {
			return keys[i].fam < keys[j].fam
		}
		if keys[i].byK != keys[j].byK {
			return !keys[i].byK
		}
		return keys[i].kind < keys[j].kind
	})
	w.printf("\n== %s edges\n", dir)
	for _, k := range keys {
		s := stats[k]
		label := FamilyName(k.fam)
		if k.byK {
			label = "  " + label + "/" + k.kind.String()
		}
		degs := make([]int, 0, len(s.deg))
		for _, d := range s.deg {
			degs = append(degs, d)
		}
		slices.Sort(degs)
		pct := func(q float64) int { return degs[min(len(degs)-1, int(q*float64(len(degs))))] }
		var over [len(degreeBands)]int64 // per band, the edges at nodes of a higher degree
		for _, d := range degs {
			for b, lo := range degreeBands {
				if d > lo {
					over[b] += int64(d)
				}
			}
		}
		share := func(x int64) string { return fmt.Sprintf("%.1f%%", 100*float64(x)/float64(s.edges)) }
		w.printf("%-34s edges %10d  exact %s closed %s open %s other %s  nodes %8d  degree p50 %d p90 %d p99 %d max %d  edges at degree",
			label, s.edges, share(s.exact), share(s.closed), share(s.opn), share(s.other), len(degs), pct(0.5), pct(0.9), pct(0.99),
			degs[len(degs)-1])
		for b, lo := range degreeBands {
			w.printf(" >%d %s", lo, share(over[b]))
		}
		if !k.byK {
			gr.fanoutStat(w, dir, k.fam, s)
		}
		w.printf("\n")
		if k.byK || top <= 0 {
			continue
		}
		hubs := make([]uint32, 0, len(s.deg))
		for n, d := range s.deg {
			if d > degreeBands[0] {
				hubs = append(hubs, n)
			}
		}
		sort.Slice(hubs, func(i, j int) bool {
			if s.deg[hubs[i]] != s.deg[hubs[j]] {
				return s.deg[hubs[i]] > s.deg[hubs[j]]
			}
			return hubs[i] < hubs[j]
		})
		for _, n := range hubs[:min(top, len(hubs))] {
			name, err := gr.statName(ctx, n)
			if err != nil {
				return err
			}
			w.printf("    %7d  %s\n", s.deg[n], name)
		}
	}
	return nil
}

// fanoutStat writes the family's declared fan-out class (FamilyFanout) on its line, and in the stored direction (out)
// the edges per node holding any, and for a Bounded family the nodes over its bound (CheckSchema's failure on a
// fixture): the degree report a stored generation is read against.
func (gr *Graph) fanoutStat(w *statWriter, dir string, f graphaccess.Family, s *familyStat) {
	fan := FamilyFanout(f)
	w.printf("  fanout %s", fan)
	if dir != "out" {
		return
	}
	w.printf(" edges/node %.2f", float64(s.edges)/float64(max(len(s.deg), 1)))
	if k, ok := fan.Bound(); ok {
		over := 0
		for _, d := range s.deg {
			if d > k {
				over++
			}
		}
		w.printf(" over-bound %d", over)
	}
}

// statName names node n for a statistics line: its kind, its op for a value, and the callable it is in.
func (gr *Graph) statName(ctx context.Context, n uint32) (string, error) {
	c := n
	if gr.Kinds[n] != KindCallable {
		c = gr.Owner[n]
	}
	where := gr.NodeID(n)
	if c != model.NoIndex && int(c) < len(gr.fns) && gr.fns[c] != nil {
		pkg, _, name, err := gr.callableNames(ctx, c)
		if err != nil {
			return "", err
		}
		where = pkg + "." + name + " (" + gr.NodeID(n) + ")"
	}
	if gr.Kinds[n] == KindValue {
		return fmt.Sprintf("%s %s %s", gr.Kinds[n], gr.Op[n], where), nil
	}
	return fmt.Sprintf("%s %s", gr.Kinds[n], where), nil
}
