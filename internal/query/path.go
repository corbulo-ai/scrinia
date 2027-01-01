package query

import (
	"fmt"
	"slices"
	"strings"
)

// Path answers: a follow's answer read as trajectories — one subgraph
// per end, or per start–end pair, each a group of the answer (its member edges reach the trajectory's nodes, its
// keyed-by edges its end and start) and so queryable as any group. A trajectory is recovered from the answer's own
// edges after the traversal, never by enumerating paths during it: the traversal keeps no per-path state.
//
// The rule against explosion: a trajectory is never one path. The trajectory of end E is the union of every path of
// the answer's edges from a start to E (the nodes a start reaches that reach E); of the pair (S, E) the union of every
// path from S to E. So there are at most as many trajectories as ends (or start–end pairs), however many paths the
// answer holds. The ends are the answer's results and every node of it the answer's edges leave no further (a leaf:
// where a stop rule, a break, the scope or the stored rows ended it).
//
// The union is read over the answer's edges, which a matched-site traversal took each in a context; the union does
// not re-check that the call sites of a path it holds match, so it can hold a path entering a callee through one
// site and leaving through another. The verdict never rests on the union: its witness is re-traversed (Verdict).

// The trajectory keys of a group (GroupSpec.By).
const (
	GroupEnd      = "end"       // a trajectory per end: every path from any start to it
	GroupStartEnd = "start-end" // a trajectory per start–end pair
	// GroupCohort groups the starts, not the trajectories: one group per distinct set of what a start's start–end
	// trajectories reach (the end names of their ends, CohortNone for an end that carries none, CohortIncomplete when
	// one crosses a break), its members the starts. A population's instances by what each one's paths reach: the
	// small groups are the outliers. Each start's trajectories are its own walk's, as the follow from it alone takes
	// them (not the union of every start's walk).
	GroupCohort = "cohort"
)

// GroupNearestOf prefixes a nearest-trajectory key, "nearest:<end name>": one trajectory per start, the one its own
// walk (the follow from it alone) takes to the nearest end carrying that end name — the fewest edges from the start;
// on a tie the first by place (file, then line), then by id — its members the nodes of that walk that reach that
// end, keyed by the end (keyed-by its start too, TrajAttrStartNode). A start reaching no such end has no group. What a
// cohort's reached row shows: where the start reached the end and the places on the way.
const GroupNearestOf = "nearest:"

// GroupPerSourceOf prefixes a per-source key, "per-source:<end name>": one group per start (a source), its members
// the nodes carrying that end name (its sinks) that its own walk reaches — the follow from that source alone, read
// off the one walk from every source (memgraph cohort_alone.go) — keyed by the source (TrajAttrStartNode), with
// TrajAttrCrossesBreak yes when its own walk reaches a break. A source reaching no sink has a group with no member.
const GroupPerSourceOf = "per-source:"

// PerSourceKey reports whether by is a per-source key, and its end name (the sinks').
func PerSourceKey(by string) (end string, ok bool) {
	if e, ok := strings.CutPrefix(by, GroupPerSourceOf); ok && e != "" {
		return e, true
	}
	return "", false
}

// NearestKey reports whether by is a nearest-trajectory key, and its end name.
func NearestKey(by string) (end string, ok bool) {
	if e, ok := strings.CutPrefix(by, GroupNearestOf); ok && e != "" {
		return e, true
	}
	return "", false
}

// The signature parts of a cohort that are no end name.
const (
	CohortNone       = "none"       // a trajectory whose end carries no end name (the follow stopped there unnamed)
	CohortIncomplete = "incomplete" // a trajectory crossing a break of the answer: what lies past it is not known
)

// The attributes of a trajectory group besides a group's own.
const (
	TrajAttrEnd          = "endName"         // each end name the trajectory's end carries (literal, target, escape, …)
	TrajAttrCrossesBreak = "crossesBreak"    // yes when a break of the answer stands at one of its nodes
	TrajAttrEndNode      = "trajectoryEnd"   // the id of its end node
	TrajAttrStartNode    = "trajectoryStart" // the id of its start node (GroupStartEnd)
)

// trajectoryKey reports whether by names a trajectory key.
func trajectoryKey(by string) bool { return by == GroupEnd || by == GroupStartEnd }

// GroupCohortFocus prefixes a focused cohort key, "cohort:<end name>": each start keyed by that end name alone — the
// name when one of its trajectories ends at a node carrying it, else CohortIncomplete when one crosses a break, else
// CohortNone (the starts no path of which reaches the end: an unguarded site, a handler that never calls the check).
const GroupCohortFocus = GroupCohort + ":"

// GroupVerdict groups a claim follow's starts by each start's own verdict: the
// claim decided for that start alone, as a question from it alone decides it. Its keys are the outcomes (Holds,
// Refuted, Unresolved); it needs a claim.
const GroupVerdict = "verdict"

// GroupCohortEvery prefixes "cohort-every:<end name>": a start is keyed by that end name when every one of its
// trajectories ends at a node carrying it, else CohortIncomplete when one crosses a break, else CohortNone (one ends
// elsewhere): what holds on every way, where a focused cohort says what holds on some. A node with no end that the engine
// proves nothing enters (its entry is decided, or it has provably no source) is no way at all, and does not count.
const GroupCohortEvery = GroupCohort + "-every:"

// CohortEvery reports whether by is a cohort-every key, and its end name.
func CohortEvery(by string) (end string, ok bool) {
	if e, ok := strings.CutPrefix(by, GroupCohortEvery); ok && e != "" {
		return e, true
	}
	return "", false
}

// CohortKey reports whether by is a cohort key, and the end name it focuses on ("" for a whole signature).
func CohortKey(by string) (focus string, ok bool) {
	if by == GroupCohort {
		return "", true
	}
	if e, ok := CohortEvery(by); ok {
		return e, true
	}
	if f, ok := strings.CutPrefix(by, GroupCohortFocus); ok && f != "" {
		return f, true
	}
	return "", false
}

// pathKey reports whether by groups an answer by its paths (a trajectory key or a cohort): over its nodes.
func pathKey(by string) bool {
	_, cohort := CohortKey(by)
	return trajectoryKey(by) || cohort
}

// closure is every node adj reaches from the given nodes, them included.
func closure(from []int, adj [][]int) []bool {
	seen := make([]bool, len(adj))
	// a node is queued once (seen), so the queue holds at most every node: made at that size and read by index, it
	// is never grown or copied (taken from its front, it was regrown along a long path)
	queue := append(make([]int, 0, len(adj)), from...)
	for _, i := range from {
		seen[i] = true
	}
	for h := 0; h < len(queue); h++ {
		n := queue[h]
		for _, m := range adj[n] {
			if !seen[m] {
				seen[m] = true
				queue = append(queue, m)
			}
		}
	}
	return seen
}

// Claim is what a path question claims of its answer (the envelope's verdict).
type Claim string

// The claims.
const (
	// ClaimSomePath: some path from a start reaches a node named by the end "target" (a question that avoids a
	// barrier stops at it and does not go on).
	ClaimSomePath Claim = "some-path"
	// ClaimEveryPath: every path from a start passes the question's barrier (a stop rule): no path reaches a node
	// named by the end "escape".
	ClaimEveryPath Claim = "every-path"
)

// The end names a claim reads.
const (
	EndTarget = "target"
	EndEscape = "escape"
)

// ClaimEnd is the end name claim c reads, or why c is no claim.
func ClaimEnd(c Claim) (string, error) {
	switch c {
	case ClaimSomePath:
		return EndTarget, nil
	case ClaimEveryPath:
		return EndEscape, nil
	}
	return "", Refuse(InvalidArguments, fmt.Errorf("claim %q is not %s or %s", c, ClaimSomePath, ClaimEveryPath))
}

// The verdicts.
const (
	Holds      = "holds"
	Refuted    = "refuted"
	Unresolved = "unresolved"
)

// Verdict is a path answer's verdict on its claim. Witness are the trajectory groups that show it: the trajectories
// to the ends that decided it (a target reached, an escape found), or every trajectory where the claim holds by the
// whole answer (every path stopped at the barrier). Reasons are the answer's breaks and frontier handles that left it
// unresolved: an unresolved verdict always has one.
type Verdict struct {
	Claim   Claim    `json:"claim"`
	Outcome string   `json:"outcome"`
	Witness []string `json:"witness"`
	Reasons []string `json:"reasons"`
	// Assumed are the calls at which the verdict took an assumption: breaks it read as premises only by an assumption
	// — the start's own outside-only dispatch (AssumedStart, always) or one the asker stated (AssumeOutsideReturns) —
	// on a verdict one path decides those at its starts and on the one path to each witness's end, on one every path has
	// to decide those on all of them, on an unresolved one every such break of the answer. A verdict with an assumption is not complete: it holds only if the assumption does. Empty when none was
	// needed.
	Assumed []AssumedAt `json:"assumed,omitempty"`
	// Way is the path the verdict's first witness names: the nodes on it from the start to its end, each once, in the
	// order it passes them. Nil where no witness decided the verdict, or which way it goes is not known.
	Way []string `json:"-"`
	// IfReturns is the verdict under AssumeCallsReturn, which Assumed names the calls of, where that decides an unresolved
	// one; nil where it does not, or the asker assumed it.
	IfReturns *Verdict `json:"ifReturns,omitempty"`
	// Here is what an unresolved claim is as far as this repository goes, where nothing but a type of a module that imports it
	// leaves it open: OtherModules are the types at which such a module could change it. "" where anything else does.
	Here         string   `json:"here,omitempty"`
	OtherModules []string `json:"otherModules,omitempty"`
}

// HereGroup is the group of a claim's starts (GroupVerdict) whose verdict is outcome in this repository alone (Verdict.Here).
func HereGroup(outcome string) string { return outcome + "_here" }

// Whole decides claim c, which answer s leaves unresolved, by the whole of it: no path came to an end of the claim, and at each break that is
// no premise it is known all the same that none does. Either the paths went into all that can run there (Break.Followed, and with outside,
// where the asker takes code outside to return, Break.RestOutside), or only a type of another module could change it (Break.OtherModules):
// modules are those types then, and the claim is decided for this repository alone. outcome is "" where the answer does not decide it.
func Whole(c Claim, s *Section, premise func(Break) bool, outside bool) (outcome string, modules []string, err error) {
	end, err := ClaimEnd(c)
	if err != nil {
		return "", nil, err
	}
	if len(s.Frontier) > 0 || endNamed(s, end) {
		return "", nil, nil
	}
	for _, b := range s.Breaks {
		switch {
		case premise(b) || b.Followed || outside && b.RestOutside:
		case len(b.OtherModules) > 0:
			modules = append(modules, b.OtherModules...)
		default:
			return "", nil, nil
		}
	}
	slices.Sort(modules)
	outcome = Refuted
	if c == ClaimEveryPath {
		outcome = Holds
	}
	return outcome, slices.Compact(modules), nil
}

// endNamed reports whether a path of answer s came to an end named end, over a break or not.
func endNamed(s *Section, end string) bool {
	return slices.ContainsFunc(s.Nodes, func(n Node) bool {
		return n.Kind != NodeGroup && slices.Contains(n.Attrs, Attr{Name: "end", Value: end})
	})
}

// AssumedAt is one assumption a verdict rests on: the node (a call) it was taken at, and which.
type AssumedAt struct {
	At   string     `json:"at"`
	Kind Assumption `json:"kind"`
}

// Premise reports whether break b is a premise of a path answer from starts (node ids): a no_rule break at a start
// about that start's own call (its far key the start). The library code a call with no rule runs is the start's own:
// whether it returns, raises or calls back, the claim reads the paths after it returns. A reader passes only its call
// starts; any other break at a start is on the paths (an open dispatch's known candidates run after it), or an
// assumption (StartAssumed).
func Premise(starts []string, b Break) bool {
	return b.Kind == "no_rule" && b.FarKey == b.At && slices.Contains(starts, b.At)
}

// StartAssumed reports whether break b is an open dispatch at a call start, about that call, none of whose candidates
// is a stored callee (OutsideOnly: a Solidity contract's external call to an interface no repository contract
// implements). The code that runs there is outside the repository; the verdict reads the paths after it returns, an
// assumption it always states (AssumedStart in Verdict.Assumed).
func StartAssumed(starts []string, b Break) bool {
	return b.Kind == "open_dispatch" && OutsideOnly(b) && slices.Contains(starts, b.At)
}

// OutsideOnly reports a break about its own node's call that runs only code outside the repository: a no_rule break
// (no rule and no held body: the call names no callee it can follow), or an open_dispatch break whose every candidate
// is the dispatch node itself or a function of a library (none is a stored callee; a call through a function value names
// repository functions that may run: no). An open_dispatch break with nothing stored past its node is none: it says that the call may run the
// function the question asks, or another one, which the call returning does not decide. A no_rule break is one either way:
// what is not known of such a call, its effects too, is what the asker takes on.
func OutsideOnly(b Break) bool {
	if b.FarKey != b.At {
		return false
	}
	switch b.Kind {
	case "no_rule":
		return true
	case "open_dispatch":
		return b.Far != FarNoneStored && !slices.ContainsFunc(b.Candidates, func(c Edge) bool { return c.Kind != DispatchNode && !c.Outside })
	}
	return false
}

// DispatchNode is the via of an open_dispatch break's candidate that is the dispatch node the call names (the
// control-flow breaks' "dispatch node" step, common.json cflow-breaks); any other candidate is code that may run.
const DispatchNode = "dispatch node"

// Assumption is an assumption a path question's verdict may rest on when the asker states it: never by default.
type Assumption string

// The assumptions.
const (
	// AssumeOutsideReturns: a call on a path that runs only code outside the repository (OutsideOnly) returns
	// normally: the path goes on after it. Every break it is taken at is listed on the verdict (Verdict.Assumed).
	AssumeOutsideReturns Assumption = "OutsideReturns"
	// AssumeCallsReturn: AssumeOutsideReturns, and for a claim that some path reaches a target also every other call on
	// that path whose callee is not known (OwnCall) returns normally. What it runs does not matter there: whatever it
	// is, the path goes on after it. A claim about every path, and that no path reaches a target, rest on what such a
	// call runs: for them it is AssumeOutsideReturns alone.
	AssumeCallsReturn Assumption = "CallsReturn"
	// AssumedStart: the call a path question starts at runs only code outside the repository through an open dispatch
	// (StartAssumed) and returns normally: never stated by the asker, always listed on the verdict it is taken for.
	AssumedStart Assumption = "Start"
)

// Valid reports an assumption an asker may state.
func (a Assumption) Valid() bool { return a == AssumeOutsideReturns || a == AssumeCallsReturn }

// OwnCall reports a break about what its own node's call runs: no rule says it, or its callee is not known.
func OwnCall(b Break) bool {
	return b.FarKey == b.At && (b.Kind == "no_rule" || b.Kind == "open_dispatch")
}

// Decide is the verdict of claim c on path answer s, whose trajectory groups by end are groups (end node id → its
// group ids) and in which the ends named by the claim that a path reached crossing no break are clean (end node ids).
// A verdict reads only the breaks on the paths it reasons about:
//   - a clean end decides: some-path holds on a clean target, every-path is refuted on a clean escape. The witness's
//     paths cross no break, so a break or frontier elsewhere in the answer does not reach them.
//   - with no clean end, the claim is decided the other way only by the whole answer, every path of which it reads:
//     no frontier, no break but a premise, and no end of the claim named. Otherwise it is unresolved, its reasons the
//     breaks that are no premise and the frontier.
//
// premise reports a break that is about a start itself, not about the paths after it: a call start's own callee (a
// library call with no rule: whether it returns, raises or calls back is the start's, and the paths are those after it
// returns). It is never a break on a path: an open dispatch at a start is code the paths run (they enter its known
// candidates). The caller states which breaks are premises, and computes clean with their nodes' edges kept.
func Decide(c Claim, s *Section, groups map[string][]string, clean []string, premise func(Break) bool) (Verdict, error) {
	end, err := ClaimEnd(c)
	if err != nil {
		return Verdict{}, err
	}
	v := Verdict{Claim: c, Witness: []string{}, Reasons: []string{}}
	var reasons []string
	for _, b := range s.Breaks {
		if !premise(b) {
			reasons = append(reasons, b.Kind+" at "+b.At)
		}
	}
	for _, f := range s.Frontier {
		reasons = append(reasons, "frontier at "+f.At)
	}
	whole := len(reasons) == 0
	named := endNamed(s, end)
	for _, id := range clean {
		v.Witness = append(v.Witness, groups[id]...)
	}
	slices.Sort(v.Witness)
	v.Witness = slices.Compact(v.Witness)
	decided, other := Holds, Refuted
	if c == ClaimEveryPath {
		decided, other = Refuted, Holds
	}
	switch {
	case len(v.Witness) > 0:
		v.Outcome = decided
	case whole && !named:
		v.Outcome = other
		if c == ClaimEveryPath {
			for _, ids := range groups {
				v.Witness = append(v.Witness, ids...)
			}
			slices.Sort(v.Witness)
			v.Witness = slices.Compact(v.Witness)
		}
	default:
		v.Outcome, v.Reasons = Unresolved, append(v.Reasons, reasons...)
		if len(v.Reasons) == 0 {
			// complete, yet an end of the claim is named and none is clean: an index or reader defect, never sent
			return Verdict{}, fmt.Errorf("query: claim %s: unresolved on a complete answer with no reason", c)
		}
	}
	return v, nil
}
