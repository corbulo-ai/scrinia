package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"runtime/metrics"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/readcmd"
	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/bindings"
	"github.com/corbulo-ai/scrinia/verification/component"
	"github.com/corbulo-ai/scrinia/verification/function"
	codemodel "github.com/corbulo-ai/scrinia/verification/model"
	"github.com/corbulo-ai/scrinia/verification/smt"
)

// proveCommand verifies the places to verify of one row of verification/proofs: "prove 1.3". Each is Safe,
// Broken or a Gap, from the graph's answers and the program Z3 alone.
const proveCommand = "prove"

// z3 is the program and what one question to it may take. The caller gives all of it.
type z3 struct {
	path   string
	time   time.Duration
	memory int64
}

// proves is the row that the command names, if it is a prove command.
func proves(command string) (row string, is bool) {
	if command == proveCommand {
		return "", true
	}
	row, is = strings.CutPrefix(command, proveCommand+" ")
	return strings.TrimSpace(row), is
}

// check refuses what prove cannot work with, before a generation is held for it.
func (z z3) check(command string) error {
	row, is := proves(command)
	switch {
	case (!is || component.Proves(row)) && z != z3{}:
		return errors.New("-z3, -z3-time and -z3-memory go with prove, and not with a row about locks")
	case !is || component.Proves(row):
		return nil
	case !ofModels(row) && !function.Proves(row):
		return fmt.Errorf("prove %q: want a row that is verified within one function, or one about locks", row)
	case !filepath.IsAbs(z.path):
		return fmt.Errorf("prove needs -z3, the absolute path of the program Z3: %q", z.path)
	case z.time < time.Millisecond || z.memory <= 0:
		return fmt.Errorf("prove needs -z3-time and -z3-memory, what one question may take: %v, %d bytes", z.time, z.memory)
	}
	if _, err := exec.LookPath(z.path); err != nil {
		return fmt.Errorf("-z3: %w", err)
	}
	return nil
}

// placeTimeFits refuses a kind of the map or a document without the time that one place may take, and that time with anything else.
func placeTimeFits(command string, most time.Duration) error {
	row, is := proves(command)
	switch models := is && ofModels(row); {
	case models && most < time.Millisecond:
		return fmt.Errorf("prove needs -place-time, what one place may take: %v", most)
	case !models && most != 0:
		if _, makes := modelsAsked(command); makes && most > 0 {
			return nil
		}
		return errors.New("-place-time goes with prove of a kind of the map or of a document")
	}
	return nil
}

// proverOf is what verifies row, with as many places at once as the claim has room for, and what it tells slow of. What it returns as
// an error is a refusal of the flags.
func proverOf(o options, pin *held.Pin, row, scratch string, slow *slowest) (*capacity.Limits, function.Prover, error) {
	lim, err := capacity.Effective(o.Claim, o.Width)
	if err != nil {
		return nil, function.Prover{}, fmt.Errorf("-claim and -width: %w", err)
	}
	share, cost, left := o.z3.memory, o.z3.memory, pin.ClaimLeft()
	if ofModels(row) { // a run of a model may take as much as the engine that is asked about it
		share = engineShare(min(left, lim.Value(capacity.QuestionMemory)), lim.Value(capacity.UnitWidth), o.z3.memory)
		cost = max(share+share, o.tlc.memory)
	}
	lim, room, err := engineRoom(lim, left, cost)
	if err != nil {
		return nil, function.Prover{}, fmt.Errorf("-z3-memory: %w", err)
	}
	debug.SetMemoryLimit(o.Claim - room/cost*max(share, o.tlc.memory))
	alone := func() int64 {
		debug.SetMemoryLimit(o.Claim - o.z3.memory)
		return left - o.z3.memory
	}
	fmt.Fprintln(events, "event prove runs", lim.Value(capacity.UnitWidth), "places at once:", lim.Get(capacity.UnitWidth).Derivation)
	large := smt.Engine{Path: o.z3.path, Time: o.z3.time, Memory: o.z3.memory}
	small := large
	small.Memory = share
	prover := function.Prover{Asker: o.asker(proveCommand, pin), Engine: small, Large: large, Cost: cost, Room: share,
		Alone: alone, Full: func() bool { return usedUp(debug.SetMemoryLimit(-1))() }, Watch: slow.watch, Time: o.placeTime}
	if ofModels(row) && o.tlc != (circles{}) {
		told := &circlesTold{now: time.Now}
		prover.Waits = component.Waits{Engine: o.tlc.engine(scratch), States: o.tlc.states, Watch: told.watch}.Check
	}
	return lim, prover, nil
}

// usedUp says whether the objects of this program take more than seven eighths of limit, by the runtime's own count. That holds what is no
// longer used until the collector comes to it, which it does more and more often as the limit comes near: what is still above is in use. The
// last eighth is for what the runtime needs beside the objects: on a large program the process took a sixth more than they do.
func usedUp(limit int64) func() bool {
	return func() bool {
		sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
		metrics.Read(sample)
		return sample[0].Value.Uint64() > uint64(limit-limit/8)
	}
}

// toldPanic says where a panic of one place, which is its error, was raised: that tells whoever reads it which code to open.
func toldPanic(err error) {
	if p := (*capacity.PanicError)(nil); errors.As(err, &p) {
		program.Tell("prove: the panic was raised at", capacity.PanicSite(string(p.Stack)))
	}
}

// writeAs writes what it is as -json asks for it, or else as text.
func writeAs(o options, to io.Writer, of any, text string) error {
	if o.JSON {
		return json.NewEncoder(to).Encode(of)
	}
	_, err := fmt.Fprint(to, text)
	return err
}

func runProve(ctx context.Context, o options, pin *held.Pin, row, scratch string, to io.Writer) int {
	fault := func(err error) int {
		program.Tell("prove:", err)
		toldPanic(err)
		return readcmd.ExitFault
	}
	slow := &slowest{now: time.Now}
	lim, prover, err := proverOf(o, pin, row, scratch, slow)
	if err != nil {
		program.Tell(err)
		return readcmd.ExitRefused
	}
	write := func(of any, text string) {
		err = errors.Join(err, writeAs(o, to, of, text))
	}
	prover.Decided = func(c function.CheckedPlace) { write(c, c.Text()) }
	if ofModels(row) {
		p, no := proveModels(ctx, lim, prover, pin.Generation().Generation, row, func(u unchecked) { write(u, u.text()) }, func(j function.Judged) { write(j, j.Text()) })
		if no != nil {
			return fault(no)
		}
		fmt.Fprint(events, slow)
		write(p, p.text())
		if err != nil {
			return fault(fmt.Errorf("writing it: %w", err))
		}
		if p.failed > 0 {
			return fault(fmt.Errorf("%d rows were not checked because making their model failed", p.failed))
		}
		return readcmd.ExitAnswered
	}
	m, err := verification.ReadRow(ctx, lim, row, prover.Asker)
	if err != nil {
		return fault(err)
	}
	fmt.Fprint(os.Stderr, refusedOfRow(m))
	proof, err := prover.Prove(ctx, lim, m)
	if err != nil {
		return fault(err)
	}
	fmt.Fprint(events, slow, callersEvent(proof))
	if err := writeAs(o, to, proof, proof.Text()); err != nil {
		return fault(fmt.Errorf("writing it: %w", err))
	}
	return readcmd.ExitAnswered
}

// ofModels says whether what is to be verified are the checks of models, of a kind of the map or of a document, and not a row,
// which has a number.
func ofModels(what string) bool {
	return what != "" && (what[0] < '0' || what[0] > '9')
}

// unchecked are the rows that no check is made of, each with the reason. It is written before the first check, so that a session that is
// cut has said it.
type unchecked struct {
	Rows    int                `json:"rows"`
	Without []bindings.Without `json:"without,omitempty"`
	Failed  []bindings.Without `json:"failed,omitempty"`
	NotRead []string           `json:"notRead,omitempty"` // as in made
	Unused  []string           `json:"unused,omitempty"`  // likewise
}

func (u unchecked) text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d rows\n", u.Rows)
	for _, w := range u.Without {
		fmt.Fprintf(&b, "not checked: %s %s %s: %s\n", w.Row.Type, w.Row.Name, w.Row.Place, w.Why)
	}
	for _, w := range u.Failed {
		fmt.Fprintf(&b, "failed: %s %s %s: %s\n", w.Row.Type, w.Row.Name, w.Row.Place, w.Why)
	}
	b.WriteString(notRead(u.NotRead))
	for _, r := range u.Unused {
		fmt.Fprintf(&b, "no row: %s: the lists around it gave none. Where the document has in:, the name of the folder may be wrong\n", r)
	}
	return b.String()
}

// settled is the result of a check in short.
type settled struct {
	Place    string              `json:"place"`
	Function string              `json:"function"`
	By       string              `json:"by,omitempty"`
	Status   verification.Status `json:"status"`
}

// proved are the checks of the models that were made, with their results.
type proved struct {
	Checks []function.CheckedPlace `json:"-"` // each is written once it is decided
	// Results are those of all checks in the order of the rows, whatever the order in which they were decided.
	Results []settled `json:"results"`
	// Rules are the results of the rules of the document at each of their rows, apart from those of the checks that the table makes there.
	Rules []function.Judged `json:"rules,omitempty"`
	// NotRun are the checks of the forms that nothing runs yet, by what they say.
	NotRun map[codemodel.CheckForm]int `json:"notRun,omitempty"`
	// Lacks is what is not known of the rows and so has no check: that all checks hold does not say it of these.
	Lacks []codemodel.Open `json:"lacks,omitempty"`

	failed int
}

func proveModels(ctx context.Context, lim *capacity.Limits, p function.Prover, generation int, what string, begins func(unchecked), judged func(function.Judged)) (*proved, error) {
	m, err := beginModels(ctx, lim, p.Asker, generation, what, true, time.Now)
	if err != nil {
		return nil, err
	}
	begins(unchecked{Rows: m.Rows, Without: m.Without, Failed: m.Failed, NotRead: m.NotRead, Unused: m.Unused})
	out := &proved{failed: len(m.Failed)}
	s := &spent{now: time.Now, tell: func(line string) { fmt.Fprint(events, line) }, engine: p.Engine, by: m}
	p.From, p.Values = m.from, m.values
	p.Engine, p.Large, p.Watch = s, timed{s, p.Large}, s.watch(p.Watch)
	out.Checks, out.NotRun, err = m.checks(ctx, lim, p, s, judged)
	out.Rules = m.Judged
	for _, is := range m.Models {
		for _, o := range is.Lacks {
			out.Lacks = append(out.Lacks, is.Open[o])
		}
	}
	for _, c := range out.Checks {
		out.Results = append(out.Results, settled{c.Place, c.Function, c.By, c.Status})
	}
	return out, err
}

// checks runs the models. What comes of the rules is told to judged as soon as it is known, and is in Judged then; the checks that it
// gives are the others.
func (m *made) checks(ctx context.Context, lim *capacity.Limits, p function.Prover, by function.Grower, judged func(function.Judged)) ([]function.CheckedPlace, map[codemodel.CheckForm]int, error) {
	first, decided := len(m.Models)-len(m.ruled), p.Decided
	if judged == nil {
		judged = func(function.Judged) {}
	}
	for i, j := range m.Judged {
		if !slices.Contains(m.ruled, i) {
			judged(j)
		}
	}
	p.Decided = func(c function.CheckedPlace) { // one after the other
		switch {
		case c.Model >= first:
			j := &m.Judged[m.ruled[c.Model-first]]
			j.Run(c)
			judged(*j)
		case decided != nil:
			decided(c)
		}
	}
	out, notRun, err := p.Checks(ctx, lim, m.Models, by)
	return slices.DeleteFunc(out, func(c function.CheckedPlace) bool { return c.Model >= first }), notRun, err
}

func (p *proved) text() string {
	var b strings.Builder
	b.WriteString(rulesText(p.Rules))
	if len(p.Rules) > 0 && len(p.Results) > 0 {
		b.WriteString("\nwhat the table asks of the same rows, and no rule of the document:\n")
	}
	for _, r := range p.Results {
		fmt.Fprintf(&b, "%s: %s (%s) %s\n", r.Status, r.Place, r.Function, r.By)
	}
	for _, form := range slices.Sorted(maps.Keys(p.NotRun)) {
		fmt.Fprintf(&b, "not run: %d checks that say %q\n", p.NotRun[form], form)
	}
	for _, o := range p.Lacks {
		fmt.Fprintf(&b, "not known, and so not checked: %s %s: %s\n", o.About[0].Name, o.About[0].Place, o.Why)
	}
	missing := map[verification.Lack]int{}
	for _, c := range p.Checks {
		of := map[verification.Lack]bool{}
		for _, m := range c.Missing {
			if !of[m.Kind] {
				of[m.Kind] = true
				missing[m.Kind]++
			}
		}
	}
	for _, kind := range slices.Sorted(maps.Keys(missing)) {
		fmt.Fprintf(&b, "missing at %d places: %s\n", missing[kind], kind)
	}
	return b.String()
}

// engineLeast is what one process of the engine needs for the questions of most places: of 176 that decided the places of a folder of
// 220 the largest took 46 MB, and half of them 38 MB or less, which is what the program takes before it is asked anything.
const engineLeast = 64 << 20

// engineShare is what the engine may take for one place while others are worked on, of room bytes that width places share, each
// with as much for its run: as much as there is for each, and never less than most places need, for which there are then fewer at once.
// It is not more than most, what the caller allows. A place that needs more is asked again alone.
func engineShare(room, width, most int64) int64 {
	return min(max(room/width/(1+1), engineLeast), most)
}

// engineRoom is the run's width with a process of the engine beside each place that is worked on: as many as have their
// memory in what the held generation leaves of the claim. engines is what they take together, which this process may not.
func engineRoom(lim *capacity.Limits, left, memory int64) (of *capacity.Limits, engines int64, err error) {
	room := min(left, lim.Value(capacity.QuestionMemory))
	if memory > room {
		return nil, 0, fmt.Errorf("one question may take %d bytes, and the claim has room for %d", memory, room)
	}
	width := min(room/memory, lim.Value(capacity.UnitWidth))
	of, err = lim.Narrowed(int(width), fmt.Sprintf("a question may take %d bytes, and the claim has room for %d", memory, room))
	return of, width * memory, err
}

// slowest keeps the place that took longest and the one that took the most questions.
type slowest struct {
	now   func() time.Time
	mu    sync.Mutex
	took  time.Duration
	place string // the line that took longest, its functions being read too
	most  int
	asked string // the place with the most questions
	all   int
}

func (s *slowest) watch(line string) func(place string, questions int) {
	start := s.now()
	return func(place string, questions int) {
		took := s.now().Sub(start)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.all += questions
		if took > s.took {
			s.took, s.place = took, line
		}
		if questions > s.most {
			s.most, s.asked = questions, place
		}
	}
}

// String is the event that says it, nothing where no place was worked on.
func (s *slowest) String() string {
	if s.place == "" {
		return ""
	}
	return fmt.Sprintf("event prove asked %d questions; the most of a place %d, %s; the slowest line %d ms, %s\n",
		s.all, s.most, s.asked, s.took.Milliseconds(), s.place)
}

// callersEvent says what was looked at of the callers of the proof's places, nothing where that was none.
func callersEvent(p *verification.Proof) string {
	var all, tests int
	var calls, together verification.Proved
	for _, at := range p.Places {
		all, tests = all+at.Calls, tests+at.TestCalls
		if at.Calls > calls.Calls {
			calls = at
		}
		if at.Together > together.Together {
			together = at
		}
	}
	if all == 0 {
		return ""
	}
	return fmt.Sprintf("event prove looked at %d calls, %d from tests; the most of a place %d, %s; the most functions in one model %d, %s\n",
		all, tests, calls.Calls, calls.Place, together.Together, together.Place)
}

// rulesText is how many rows of each rule have which result.
func rulesText(all []function.Judged) string {
	var b strings.Builder
	var names []string
	counts := map[string]map[string]int{}
	for _, j := range all {
		if counts[j.Asks] == nil {
			names, counts[j.Asks] = append(names, j.Asks), map[string]int{}
		}
		is := cmp.Or(string(j.Status), "not checked")
		if len(j.ButWhere) > 0 {
			is += " but where a call fails"
		}
		counts[j.Asks][is]++
	}
	for _, name := range names {
		fmt.Fprintf(&b, "rule %s\n ", name)
		for _, is := range slices.Sorted(maps.Keys(counts[name])) {
			fmt.Fprintf(&b, " %d %s", counts[name][is], is)
		}
		b.WriteString("\n")
	}
	return b.String()
}
