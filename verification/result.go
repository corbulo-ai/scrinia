package verification

import (
	"slices"
	"strconv"
	"strings"
)

// Result is what the verification of one place comes to: Safe, Broken or a Gap, and of a run of a model Safe, Broken, Broken if or Not finished.
type Result struct {
	Status Status `json:"status"`
	// Reason, of Safe: why the place cannot fail in the way the row says, whatever its values are.
	Reason  string       `json:"reason,omitempty"`
	RestsOn []Assumption `json:"restsOn,omitempty"` // of Safe and Broken
	Input   []Value      `json:"input,omitempty"`   // of Broken: with it the place fails, whatever else is not known
	Way     []string     `json:"way,omitempty"`     // of Broken, and of a Gap that names values: the places control goes through to it
	Bits    []int        `json:"bits,omitempty"`    // of Broken: the widths of the platform it fails on, where it does not on all
	// If are, of Broken if, the ways by which the place fails if something is so that the code does not say; of Not finished those that were
	// found until then.
	If []If `json:"if,omitempty"`
	// Otherwise, of Broken if, is what it is where none of these is so. Where it is not given, that was not found out.
	Otherwise Status `json:"otherwise,omitempty"`
	// Granted is, of the run of a model, what the code does not say and the result takes not to be so: each is a way by which the place
	// would fail if all of it were so. A Safe with one holds as far as that is right, and whoever reads it can check exactly that.
	Granted []If      `json:"granted,omitempty"`
	Missing []Missing `json:"missing,omitempty"` // of a Gap: first what decides what fails there, then what is on the way
	// WithSure, of a Gap: Safe or Broken where it would be that if it were known which assignment gives a variable its
	// value.
	WithSure Status `json:"withSure,omitempty"`
	// WithNoOutsideCaller, of a Gap: Safe where every caller that is known passes only what cannot fail, and all that is
	// missing is whether code outside the repository calls it with something else.
	WithNoOutsideCaller Status `json:"withNoOutsideCaller,omitempty"`
	// NoCaller says of a Safe that it rests on nobody calling a function that leads to it: RestsOn names it.
	NoCaller bool `json:"noCaller,omitempty"`
	// Through, where Way leads through calls: each function in its order with the place of its call of the next, the last
	// with the place itself.
	Through []Step `json:"through,omitempty"`
}

// If is a way to fail with what has to be so for it, all of it together, as one answer of the engine has it.
type If struct {
	All     []Missing `json:"all"`
	Input   []Value   `json:"input,omitempty"`
	Way     []string  `json:"way,omitempty"`
	Through []Step    `json:"through,omitempty"`
}

// Step is a function on the way to a place, and where in it the way goes on.
type Step struct {
	Function string `json:"function"`
	Place    string `json:"place"`
	// Actor, where several have to run at the same time for the place to fail: which of them it is, counted from 1.
	Actor int    `json:"actor,omitempty"`
	Does  string `json:"does,omitempty"` // what it does there, where that is more than to call the next
}

// Assumption is something a result takes for true, with the places it is about.
type Assumption struct {
	Text   string   `json:"text"`
	Places []string `json:"places,omitempty"`
}

// Value is a value the place fails with, with the places it comes from.
type Value struct {
	Name   string   `json:"name"`
	Is     string   `json:"is"`
	Places []string `json:"places,omitempty"`
}

// Missing is what has to be known for a place to be decided.
type Missing struct {
	Kind   Lack     `json:"kind"`
	What   string   `json:"what"`
	With   *Value   `json:"with,omitempty"` // the value it fails with, where one value is missing
	Places []string `json:"places,omitempty"`
	OnWay  bool     `json:"onWay,omitempty"` // it only decides whether control comes there, and nothing of what fails there
	Among  []string `json:"among,omitempty"` // of a choice: what is known that it may be
	// Of is the operation whose value With is, and Held says that this is what is held there, and not what a call gives. Outside says that
	// it is what a call gives or does that runs no code of the application.
	Of      string `json:"-"`
	Held    bool   `json:"-"`
	Outside bool   `json:"-"`
	Not     *Taken `json:"-"` // how to ask whether it fails where this is not so; nil: that cannot be asked
	// Beside says that no check depends on it: it was left out of the run, and is whatever the way needs.
	Beside bool `json:"-"`
	// Ours says that it is no blank of the code: it stands there, and the model or the run does not have it.
	Ours bool `json:"ours,omitempty"`
}

// Taken is a value of a run, by the operation that it is of and why it is not known, that is or is not what is said here.
type Taken struct{ Of, Why, Is string }

// Settles says whether nothing new is asked by taking t not to be so where that is taken of the other: it is the same, or both say which
// number one value is.
func (t Taken) Settles(other Taken) bool {
	return t == other || t.Of == other.Of && t.Why == other.Why && t.number() && other.number()
}

func (t Taken) number() bool {
	return t.Is != "" && strings.ContainsRune("-0123456789", rune(t.Is[0]))
}

// Lack is a kind of what is missing.
type Lack string

// The kinds, in the order they are counted in.
const (
	LacksCallers    Lack = "what the callers pass"
	LacksAssignment Lack = "which assignment gives a variable its value, which is not published"
	LacksLoop       Lack = "what a loop leaves in a variable"
	LacksCall       Lack = "the result of a call"
	LacksRead       Lack = "what is read"
	LacksOperation  Lack = "the result of another operation"
	LacksWay        Lack = "how control comes there"
	LacksFailure    Lack = "whether a call fails after which a rule does not hold"
	LacksReach      Lack = "whether an entry reaches it"
	LacksDecision   Lack = "a decision of the engine within its time and memory"
	LacksRoom       Lack = "not finished here: it is more than this run has room for"
	LacksTime       Lack = "not finished here: its time was over"
	LacksModel      Lack = "a model of what it depends on"
	LacksFlow       Lack = "a flow of the function that is whole"
	LacksPlace      Lack = "the operation that may fail"
	LacksAgain      Lack = "whether the holder of a lock may take it again"
	LacksBehind     Lack = "whether a reader waits behind a writer that waits"
	LacksTogether   Lack = "whether two functions run at the same time on one object"
	LacksObject     Lack = "whether two locks are of one object"
	LacksTaken      Lack = "which locks a call takes"
	LacksWait       Lack = "whether something ends that is waited for while a lock is held"
	LacksWhole      Lack = "a question small enough to be looked at whole"
)

var lacks = [...]Lack{LacksCallers, LacksAssignment, LacksLoop, LacksCall, LacksRead, LacksOperation, LacksWay, LacksFailure, LacksReach,
	LacksDecision, LacksRoom, LacksTime, LacksModel, LacksFlow, LacksPlace, LacksAgain, LacksBehind, LacksTogether, LacksObject, LacksTaken, LacksWait, LacksWhole}

// ours are the kinds that say of themselves that the model or the run is not finished.
var ours = map[Lack]bool{LacksAssignment: true, LacksLoop: true, LacksOperation: true, LacksDecision: true, LacksRoom: true, LacksTime: true, LacksModel: true,
	LacksFlow: true, LacksPlace: true, LacksWhole: true}

func (m Missing) ours() bool { return m.Ours || ours[m.Kind] }

// Found is what a model and its engine find of one place, or of one operation of it, on one platform; where callers are
// asked, of it as one of them calls it. The first of Lacks, Never, Not, Undecided that is given says all; with none of them
// the place may fail, as Needs says.
type Found struct {
	Of        string       // the operation
	As        string       // the caller the way begins in, where callers are asked
	Bits      int          // the width of the platform; 0: it makes no difference
	Lacks     []Missing    // what the model has not whole: nothing is known to be safe in it
	Not       string       // why nothing fails here in the way the row says, whatever the values are
	Never     bool         // the engine finds no way to fail
	Undecided string       // the engine finds neither
	Needs     []Missing    // what has to be so for the place to fail, and is not known to be
	Ruled     bool         // what is found beside it is so where one of Needs is not
	Input     []Value      // what an entry gives for it to fail
	Way       []string     // the places control goes through to fail
	Through   []Step       // the calls on it
	RestsOn   []Assumption // what the model takes for true in it
	Sure      *Found       // the same with each assignment to a name taken as one to the variable read, where that is not known
	Asks      bool         // it needs what a caller passes: who calls the function may decide it
	// ReachNotKnown says of what fails through a call, that no entry is known to reach the caller the way begins in.
	ReachNotKnown bool
	// NoCaller says, of Never, that it is so because nobody calls a function on the way: RestsOn names it.
	NoCaller bool
	// Outside says that nothing is missing but whether code outside the repository calls it, and that who is known to
	// call it passes nothing it fails with.
	Outside bool
}

// Decide is the one rule of results. Found is all that is found of one place: each of its operations that may fail, on
// each platform, and as each caller calls it where that decides. The place is Safe where none can fail, Broken where one
// does with an input that an entry gives and whatever else is not known, else a Gap. Of is what the map says of the place:
// the conditions the statement rests on, and whether an entry is known to reach the function that has it.
//
// Broken needs an entry that is known to reach the function the way begins in: the one that has the place, or its caller.
// A caller that is not known makes a Gap, whatever the others pass; what it would be without callers from outside the
// repository is said beside it.
func Decide(of Verdict, found []Found) Result {
	out := decide(of, found)
	if out.Status != Gap {
		return out
	}
	if slices.ContainsFunc(found, func(f Found) bool { return f.Sure != nil }) {
		sure := slices.Clone(found)
		for i, f := range sure {
			if f.Sure != nil {
				sure[i] = *f.Sure
			}
		}
		if as := decide(of, sure); as.Status != Gap {
			out.WithSure = as.Status
		}
	}
	known := slices.DeleteFunc(slices.Clone(found), func(f Found) bool { return f.Outside })
	if len(known) < len(found) && decide(of, known).Status == Safe {
		out.WithNoOutsideCaller = Safe
	}
	return out
}

// Conclude is Decide for the run of a model, and it always answers where the engine has: Safe or Broken. The run has tried whatever a
// blank of the code may be, so what the engine found is a way to fail and what has to be so for it. That is read in the ordinary way:
//
//   - What no check depends on (Missing.Beside) is no part of what is checked: it was left out of the run. A way that fails with
//     nothing else is one that the graph has, and it counts as one that can be taken: the place is Broken, and the result says how
//     many such values decide the way.
//   - Whatever else the way needs and the code does not say is taken not to be so (Granted): a call that gets what was opened ends
//     it, a test of a failure says that there is one only where there is, code that nobody has seen does not undo what a check did.
//     What is always to be expected, input from outside and the failure of a call, is no such thing: Checking.Always has made it an
//     input of the way before.
//
// Only where the engine gave no answer for a part (its time or room was over, or no model could be made) is the place Not finished.
func Conclude(found []Found) Result {
	out := Decide(Verdict{Status: ToVerify}, found)
	if out.Status != Gap {
		return out
	}
	safe := Result{Status: Safe}
	var unanswered []Missing
	for _, f := range found {
		deciding := slices.DeleteFunc(slices.Clone(f.Needs), func(m Missing) bool { return m.Beside })
		switch {
		case !f.whole() || f.Undecided != "":
			unanswered = with(unanswered, f.missing(), equalMissing)
		case f.Not != "":
			safe.Reason, safe.RestsOn = f.Not, with(safe.RestsOn, f.RestsOn, equalAssumptions)
		case f.Never:
			safe.NoCaller, safe.RestsOn = safe.NoCaller || f.NoCaller, with(safe.RestsOn, f.RestsOn, equalAssumptions)
		case len(deciding) == 0:
			broken := Result{Status: Broken, RestsOn: slices.Clone(f.RestsOn), Input: f.Input, Way: f.Way, Through: f.Through}
			if n := len(f.Needs); n > 0 {
				broken.RestsOn = append(broken.RestsOn, Assumption{Text: "control can take this way, which the graph has: " + strconv.Itoa(n) + " values that decide it are about nothing that is checked, and were left out"})
			}
			if f.ReachNotKnown {
				broken.RestsOn = append(broken.RestsOn, Assumption{Text: "the function that the way begins in is called"})
			}
			return broken
		default:
			if is := (If{deciding, f.Input, f.Way, f.Through}); !slices.ContainsFunc(safe.Granted, is.equal) {
				safe.Granted = append(safe.Granted, is)
			}
		}
	}
	if len(unanswered) > 0 {
		return Result{Status: NotFinished, Missing: unanswered, Granted: safe.Granted}
	}
	if len(safe.Granted) > 0 { // it is safe only if what is taken for granted is so
		safe.Status = SafeIf
	}
	return safe
}

// Perhaps says whether the place fails if something is so that the code does not say, and nothing else is missing for it: such a one is asked
// again where that is not so. What the model does not compute is not asked again: of the places of the corpus that cost ten times the
// questions and ended three of them at their time, which were Safe without it.
func (f Found) Perhaps() bool {
	return f.whole() && f.Not == "" && !f.Never && f.Undecided == "" && len(f.Needs) > 0 && len(f.Way)+len(f.Through) > 0 && !slices.ContainsFunc(f.Needs, Missing.ours)
}

func (a If) equal(b If) bool {
	return slices.EqualFunc(a.All, b.All, equalMissing)
}

// NotFound is what is found of an operation that no model has.
func NotFound() Found {
	return Found{Lacks: []Missing{{Kind: LacksPlace, What: "the operation that may fail is in no flow the graph gives"}}}
}

func decide(of Verdict, found []Found) Result {
	if len(found) == 0 {
		return decide(of, []Found{NotFound()})
	}
	conditions := func() (out []Assumption) {
		for _, text := range of.RestsOn {
			out = append(out, Assumption{Text: text})
		}
		return out
	}
	reached := func(f Found) bool { return !f.ReachNotKnown && (f.As != "" || !of.ReachNotKnown) }
	if i := slices.IndexFunc(found, func(f Found) bool { return f.fails() && reached(f) }); i >= 0 {
		f := found[i]
		out := Result{Status: Broken, RestsOn: append(conditions(), f.RestsOn...), Input: f.Input, Way: f.Way, Through: f.Through}
		for _, g := range found {
			if g.Of == f.Of && g.As == f.As && g.Bits != 0 && !g.fails() {
				out.Bits = []int{f.Bits}
			}
		}
		return out
	}
	safe, gap := Result{Status: Safe}, Result{Status: Gap}
	var missing []Missing
	numbers := false
	for _, f := range found {
		switch {
		case f.whole() && f.Not != "":
			safe.Reason = f.Not
			safe.RestsOn = with(safe.RestsOn, f.RestsOn, equalAssumptions)
		case f.whole() && f.Never:
			numbers, safe.NoCaller = true, safe.NoCaller || f.NoCaller
			safe.RestsOn = with(safe.RestsOn, f.RestsOn, equalAssumptions)
		default:
			missing = append(missing, f.missing()...)
			if gap.Way == nil {
				gap.Way, gap.Through = f.Way, f.Through
			}
		}
	}
	if len(missing) > 0 {
		apart := func(onWay bool) []Missing {
			return slices.DeleteFunc(slices.Clone(missing), func(m Missing) bool { return m.OnWay != onWay })
		}
		gap.Missing = with(with(nil, apart(false), equalMissing), apart(true), equalMissing)
		return gap
	}
	if numbers {
		// What is none of the row's kind rests on none of its conditions, and may contradict them.
		safe.RestsOn = append(conditions(), safe.RestsOn...)
	}
	return safe
}

// whole says whether the model has all of the place.
func (f Found) whole() bool { return len(f.Lacks) == 0 }

// fails says whether the place fails, whatever is not known.
func (f Found) fails() bool {
	return f.whole() && f.Not == "" && !f.Never && f.Undecided == "" && len(f.Needs) == 0
}

// Broken says of what is found through a caller whether the place is Broken by it.
func (f Found) Broken() bool { return f.fails() && !f.ReachNotKnown }

// Lacking is what is found where more is missing: who else gives what it needs. Outside says that it is only whether code
// outside the repository does.
func (f Found) Lacking(more []Missing, outside bool) Found {
	f.Needs, f.Outside = slices.Concat(f.Needs, more), outside
	if f.Sure != nil && f.Sure.Asks {
		sure := f.Sure.Lacking(more, outside)
		f.Sure = &sure
	}
	return f
}

// missing is what a place that is neither safe nor broken lacks.
func (f Found) missing() []Missing {
	switch {
	case !f.whole():
		return f.Lacks
	case f.Undecided != "":
		return []Missing{{Kind: LacksDecision, What: f.Undecided}}
	case f.fails():
		return []Missing{{Kind: LacksReach, What: "whether an entry reaches it: it fails whatever its values are"}}
	}
	return f.Needs
}

// with is a and those of b that a has not.
func with[T any](a, b []T, equal func(T, T) bool) []T {
	for _, x := range b {
		if !slices.ContainsFunc(a, func(y T) bool { return equal(x, y) }) {
			a = append(a, x)
		}
	}
	return a
}

func equalAssumptions(a, b Assumption) bool {
	return a.Text == b.Text && slices.Equal(a.Places, b.Places)
}

// equalMissing says whether the same is missing: the value it fails with may differ between two platforms.
func equalMissing(a, b Missing) bool {
	name := func(m Missing) string {
		if m.With == nil {
			return ""
		}
		return m.With.Name
	}
	return a.Kind == b.Kind && a.What == b.What && name(a) == name(b) && slices.Equal(a.Places, b.Places)
}
