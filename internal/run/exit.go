package run

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/capacity"
)

// Exit codes of index-build. ExitConfig is decided by the command before a run exists.
const (
	ExitClean       = 0 // every unit settled without failure
	ExitToolFailure = 1 // the run itself failed (ledger, lease, cache I/O)
	ExitConfig      = 2 // invalid configuration or usage
	ExitUnitsFailed = 3 // some units failed; the rest of the run is complete
	ExitSystemic    = 4 // one reason failed more than SystemicShare of a step's units (and at least SystemicMin), or a repository-wide unit failed; see Systemic
	ExitCancelled   = 5 // cancelled; the ledger and cache are consistent and a rerun resumes
)

// ExitCode classifies a finished run. The report names the reason of every non-zero code.
func ExitCode(r Report, lim *capacity.Limits) int {
	switch r.Outcome {
	case OutcomeToolFailure, OutcomeOpen:
		return ExitToolFailure
	case OutcomeCancelled:
		return ExitCancelled
	case OutcomeCompleted:
	}
	if len(Systemic(r, lim)) > 0 {
		return ExitSystemic
	}
	for _, s := range r.Steps {
		if s.Failed > 0 {
			return ExitUnitsFailed
		}
	}
	return ExitClean
}

// Systemic returns, per step, the failure reasons that make the run systemic: a reason that failed at least
// SystemicMin units and more than SystemicShare percent of the step's units, and every failed repository-wide unit
// but one stopped at its budget (StepReport.Wide).
func Systemic(r Report, lim *capacity.Limits) []string {
	share, least := lim.Value(capacity.SystemicShare), lim.Value(capacity.SystemicMin)
	var out []string
	for _, s := range r.Steps {
		for reason, n := range s.FailuresByReason {
			if int64(n) >= least && int64(n)*100 > share*int64(s.shareUnits()) {
				out = append(out, s.Stage.String()+": "+reason)
			}
		}
		for _, u := range s.Wide {
			out = append(out, s.Stage.String()+": repository-wide unit "+u+" failed")
		}
	}
	sort.Strings(out)
	return out
}

// shareUnits is the number of units a failure share of the step is taken over: the units planned, or the units
// that settled with a result when those are more. A step's sub-units (a file's translation, settled inside a
// resolve unit) are never planned, so a step made of sub-units has no planned unit at all and its share is taken
// over what ran: reused, done and failed.
func (s StepReport) shareUnits() int {
	return max(s.Units, s.Reused+s.Done+s.Failed)
}
