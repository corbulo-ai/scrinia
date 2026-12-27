package run

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

func mib(b int64) string { return fmt.Sprintf("%.1f MiB", float64(b)/(1<<20)) }

// memLimit states a GOMEMLIMIT: none when it is unset (math.MaxInt64).
func memLimit(b int64) string {
	if b == math.MaxInt64 {
		return "none"
	}
	return mib(b)
}

// gogc states a GOGC: off when it is -1.
func gogc(pct int64) string {
	if pct < 0 {
		return "off"
	}
	return fmt.Sprintf("%d%%", pct)
}

func dur(d time.Duration) string {
	if d == 0 {
		return "-"
	}
	return d.Round(time.Millisecond).String()
}

// Text renders the report for people (I3, I4): why it is slow and why it failed, naming units.
func (r Report) Text() string {
	var b strings.Builder
	p := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	p("run %s  mode %v  outcome %v  wall %s", r.Run, modeName(r.Mode), r.Outcome, dur(r.Ended.Sub(r.Started)))
	if r.Until != model.StageInvalid {
		p("stopped after %v: nothing published", r.Until)
	}
	p("%-10s %7s %7s %7s %7s %6s %8s %9s %9s %9s %8s %8s %8s %5s", "step", "units", "reused", "done", "failed", "split",
		"planned", "wall", "busy", "reuse", "p50", "p95", "max", "hit%")
	for _, s := range r.Steps {
		p("%-10v %7d %7d %7d %7d %6d %8d %9s %9s %9s %8s %8s %8s %5.0f", s.Stage, s.Units, s.Reused, s.Done, s.Failed,
			s.Split, s.Planned, dur(s.Wall), dur(s.Busy), dur(s.Reuse), dur(s.P50), dur(s.P95), dur(s.Max), s.HitRate*100)
	}
	// the text names the first few of each list; report.json (the Report itself) names every one
	firstFailures, firstSlowest := int(capacity.Constant(capacity.ReportFailures)), int(capacity.Constant(capacity.ReportSlowest))
	for _, s := range r.Steps {
		if s.Refused > 0 {
			p("refused %v: %d units ran again though the cache held their output under an unchanged key: a blob it names is gone from the store (swept)",
				s.Stage, s.Refused)
		}
		if len(s.Slowest) > 0 {
			var parts []string
			for _, u := range s.Slowest[:min(len(s.Slowest), firstSlowest)] {
				parts = append(parts, fmt.Sprintf("%s %s", u.Unit, dur(u.Duration)))
			}
			more := ""
			if len(s.Slowest) > firstSlowest {
				more = fmt.Sprintf(" (of %d units that ran; report.json names every one)", len(s.Slowest))
			}
			p("slowest %v: %s%s", s.Stage, strings.Join(parts, " · "), more)
		}
		for _, f := range s.Failures[:min(len(s.Failures), firstFailures)] {
			cached := ""
			if f.Reused {
				cached = " (cached: input unchanged)"
			}
			at := ""
			if f.At != "" {
				at = " at " + f.At
			}
			p("failed %v: %s %s/%s: %s%s%s", s.Stage, f.Unit, f.Class, f.Reason, firstLine(f.Message), at, cached)
		}
		if n := len(s.Failures) - firstFailures; n > 0 {
			p("failed %v: %d more failed units (report.json names every one)", s.Stage, n)
		}
		if len(s.FailuresByReason) > 0 {
			p("failed %v by reason: %s", s.Stage, counts(s.FailuresByReason))
		}
		for _, f := range s.UnresolvedUnits[:min(len(s.UnresolvedUnits), firstFailures)] {
			p("unresolved library unit %v: %s %s/%s: %s", s.Stage, f.Unit, f.Class, f.Reason, firstLine(f.Message))
		}
		if n := len(s.UnresolvedUnits) - firstFailures; n > 0 {
			p("unresolved library unit %v: %d more (report.json names every one)", s.Stage, n)
		}
		if s.Unresolved > 0 {
			p("unresolved library units %v: %d", s.Stage, s.Unresolved)
		}
		if len(s.FuseTrips) > 0 {
			p("fuse trips (index defects) %v: %s", s.Stage, strings.Join(s.FuseTrips, ", "))
		}
		for _, bs := range s.BudgetStops {
			if bs.NeedsClaim <= 0 {
				// a unit whose input record stopped at its budget fails with that stop (pipeline below, reach): it
				// needs what that record's unit needs, which its own line names (it read "needs 0 bytes")
				p("stopped at budget %v: %s: a record it reads stopped at its budget (%s)", s.Stage, bs.Unit, bs.Limit)
				continue
			}
			p("stopped at budget %v: %s needs %d bytes of %s: a claim of %d bytes holds it", s.Stage, bs.Unit, bs.Needs,
				bs.Limit, bs.NeedsClaim)
		}
		if len(s.OverClaim) > 0 {
			p("over claim %v (ran alone): %s", s.Stage, strings.Join(s.OverClaim, ", "))
		}
		if len(s.LimitHits) > 0 {
			p("limit hits %v: %s", s.Stage, counts(s.LimitHits))
		}
	}
	p("memory: claim %s · GOMEMLIMIT %s · GOGC %s · charged peak %s · heap peak %s · rss peak %s · store blobs on the heap peak %s",
		mib(r.Claim), memLimit(r.MemLimit), gogc(r.GCPercent), mib(r.ChargedPeak), mib(r.HeapPeak), mib(r.RSSPeak), mib(r.HeapBlobsPeak))
	if r.NeededClaim > 0 {
		p("needed claim: %d bytes, for %s (the project's next run claims it)", r.NeededClaim, r.NeededBy)
	}
	if r.Mode != ModePlan {
		p("cache: %s of bound %s, %d evicted, %s trimmed at open, %d sub-unit outputs not cached · ledger records repaired on open: %d",
			mib(r.CacheBytes), mib(r.CacheBound), r.CacheEvicted, mib(r.CacheTrimmed), r.CacheRefused, r.LedgerRepaired)
	}
	p("limits")
	for _, l := range r.Limits {
		p("  %-26s %-13s %12d  %s; prevents %s; %s%s", l.Name, roleName(l.Role), l.Value, l.Bounds, l.Prevents, l.Derivation,
			measured(l.Measured))
	}
	p("coverage")
	for _, c := range r.Coverage {
		p("  %-10v %-58s %8d", c.Stage, c.Label, c.N)
	}
	return b.String()
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i] + " …"
	}
	return s
}

func counts(m map[string]int) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s %d", k, m[k])
	}
	return strings.Join(parts, ", ")
}

var modeNames = [...]string{"invalid", "run", "retry-failed", "from-step", "plan", "explain"}

func modeName(m Mode) string { return enumName(modeNames[:], int(m), "Mode") }

var roleNames = [...]string{"invalid", "partitioning", "scheduling", "fuse", "configuration", "report", "precision"}

func roleName[K ~uint8](k K) string { return enumName(roleNames[:], int(k), "Role") }

// measured prints a limit's measurements: repository, observed value and unit.
func measured(ms []capacity.Measurement) string {
	var b strings.Builder
	for _, m := range ms {
		fmt.Fprintf(&b, " · measured %d (%s) on %s", m.Observed, m.Unit, m.Repository)
		if m.Commit != "" {
			b.WriteString(" at " + m.Commit)
		}
	}
	return b.String()
}
