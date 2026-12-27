package fixture

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Want is one answer a question fixture states in its archive comment, one per line: "want: <outcome> <file>:<line> [arg]"
// (outcome demonstrated, refuted or undecided; arg the refuting rule or the break kind), or "want: none".
type Want struct {
	Outcome string
	File    string
	Line    int
	Arg     string
}

// ParseWants are the answers comment states. A comment stating none, both "want: none" and an answer, or a want line
// of another form is an error.
func ParseWants(comment string) ([]Want, error) { return parseAnswers(comment, "want:") }

// ParseToday are the answers a fixture stating a known failure says its detector gives today, one per line in the form
// of a want line: "today: <outcome> <file>:<line> [arg]", or "today: none". They keep the failure to the one stated:
// a test that finds another answer than these fails, so an answer the detector gives today is not lost behind it.
func ParseToday(comment string) ([]Want, error) { return parseAnswers(comment, "today:") }

// parseAnswers are the answers of the comment's lines that start with word.
func parseAnswers(comment, word string) ([]Want, error) {
	var out []Want
	none := false
	for _, l := range strings.Split(comment, "\n") {
		rest, ok := strings.CutPrefix(strings.TrimSpace(l), word)
		if !ok {
			continue
		}
		f := strings.Fields(rest)
		switch {
		case len(f) == 1 && f[0] == "none":
			none = true
		case len(f) == 2 || len(f) == 3:
			file, line, ok := strings.Cut(f[1], ":")
			n, err := strconv.Atoi(line)
			if !ok || err != nil {
				return nil, fmt.Errorf("line %q: the site is not file:line", l)
			}
			w := Want{Outcome: f[0], File: file, Line: n}
			if len(f) == 3 {
				w.Arg = f[2]
			}
			out = append(out, w)
		default:
			return nil, fmt.Errorf("line %q is not \"%s <outcome> <file>:<line> [arg]\" or \"%s none\"", l, word, word)
		}
	}
	if none == (len(out) > 0) {
		return nil, fmt.Errorf("the comment states no %q answer, or both none and an answer", word)
	}
	return out, nil
}

// claimTestCode is the line of a report-validation fixture whose reports' rule claims a defect of test code too.
const claimTestCode = "claim: test-code"

// ClaimsTestCode reports whether the reports a report-validation fixture states claim a defect of test code too: its
// comment has the line "claim: test-code".
func ClaimsTestCode(comment string) bool {
	for _, l := range strings.Split(comment, "\n") {
		if strings.TrimSpace(l) == claimTestCode {
			return true
		}
	}
	return false
}

// knownFailure is a fixture's "known-failure: #<issue> <why>" line.
var knownFailure = regexp.MustCompile(`^known-failure:\s*(#\d+)\s+\S`)

// ParseKnownFailure is the issue comment states its detector answers wrongly today ("known-failure: #<issue> <why>";
// "" for none). A known-failure line without an issue number and a reason is an error.
func ParseKnownFailure(comment string) (string, error) {
	for _, l := range strings.Split(comment, "\n") {
		l = strings.TrimSpace(l)
		if !strings.HasPrefix(l, "known-failure:") {
			continue
		}
		m := knownFailure.FindStringSubmatch(l)
		if m == nil {
			return "", fmt.Errorf("%q is not \"known-failure: #<issue> <why>\"", l)
		}
		return m[1], nil
	}
	return "", nil
}

// WantLines are the answers ws as lines "<outcome> <file>:<line> <arg>", sorted: what CandidateLines gives for
// candidates that match them.
func WantLines(ws []Want) []string {
	out := make([]string, 0, len(ws))
	for _, w := range ws {
		out = append(out, fmt.Sprintf("%s %s:%d %s", w.Outcome, w.File, w.Line, w.Arg))
	}
	slices.Sort(out)
	return out
}

// candidate is the part of a candidate's written form (a detector's record) a want line states.
type candidate struct {
	Detector string `json:"detector"`
	Site     struct {
		File string `json:"file"`
		Line uint32 `json:"line"`
	} `json:"site"`
	Outcome string `json:"outcome"`
	Rule    string `json:"rule"`
	Gaps    []struct {
		Kind string `json:"kind"`
	} `json:"gaps"`
}

// CandidateLines describes each candidate (written as a detector's record: its detector, site, outcome, refuting rule
// and gaps) as a want line does, sorted: its outcome, its site, and the refuting rule's name or the gap kinds (sorted,
// comma-separated). Where a want of ws at the same outcome and site states no arg, the line states none.
func CandidateLines(records []json.RawMessage, ws []Want) ([]string, error) {
	anyArg := map[string]bool{}
	for _, w := range ws {
		if w.Arg == "" {
			anyArg[fmt.Sprintf("%s %s:%d", w.Outcome, w.File, w.Line)] = true
		}
	}
	out := make([]string, 0, len(records))
	for _, r := range records {
		var c candidate
		if err := json.Unmarshal(r, &c); err != nil {
			return nil, fmt.Errorf("reading a candidate: %w", err)
		}
		arg := ""
		switch c.Outcome {
		case "refuted":
			arg = strings.TrimPrefix(c.Rule, c.Detector+".")
		case "undecided":
			var kinds []string
			for _, g := range c.Gaps {
				kinds = append(kinds, g.Kind)
			}
			slices.Sort(kinds)
			arg = strings.Join(slices.Compact(kinds), ",")
		}
		at := fmt.Sprintf("%s %s:%d", c.Outcome, c.Site.File, c.Site.Line)
		if anyArg[at] {
			arg = ""
		}
		out = append(out, at+" "+arg)
	}
	slices.Sort(out)
	return out, nil
}
