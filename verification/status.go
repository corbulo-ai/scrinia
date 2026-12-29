package verification

import (
	"cmp"
	"fmt"
	"slices"
)

// Status is what the map says of a place, and for one to verify what its verification does.
type Status string

// The statuses, each of which a place has one of. Safe and Broken are results; a Result may be a Gap too.
const (
	Safe     Status = "Safe"
	Broken   Status = "Broken"
	ToVerify Status = "To verify"
	Gap      Status = "Gap" // a fact the proof needs is missing
	// Of a run of a model, which tries whatever a blank of it may be: it fails with some of what these may be (Result.If), or the model or
	// the run does not have all that stands in the code, and that is for us to finish.
	BrokenIf Status = "Broken if"
	// Of a run of a model too: no way fails but ways that need something the code does not say, which is taken not to be so (Result.Granted).
	SafeIf      Status = "Safe if"
	NotFinished Status = "Not finished"
	NoImpact    Status = "No impact" // it need not be verified: Verdict.Reason
	Excluded    Status = "Excluded"  // the list holds it, and it is no place of the row: Verdict.Reason
)

// The reasons of NoImpact.
const (
	TestOrGenerated = "test or generated code"
	NotReached      = "not reached"
	OnlyTests       = "only tests reach it"
)

// functionReasons are the reasons a function gives, in the order of the rule.
var functionReasons = [...]string{TestOrGenerated, NotReached, OnlyTests}

// Verdict is the status of one place and why.
type Verdict struct {
	Status  Status   `json:"status"`
	Reason  string   `json:"reason,omitempty"`  // of NoImpact and Excluded
	Missing []string `json:"missing,omitempty"` // of a Gap: the names of the row's needs that are missing, in the row's order
	RestsOn []string `json:"restsOn,omitempty"` // of ToVerify: the row's conditions the statement rests on here
	// ReachNotKnown, of ToVerify: no function of the place is known to be reached, and whether one is, is not known.
	// A proof does not need it.
	ReachNotKnown bool `json:"reachNotKnown,omitempty"`
}

// standing is what the functions of a place say of it, each on its own.
type standing struct {
	open    bool                       // one of them may be missing, or it is not known whether an entry reaches one
	missing bool                       // one of them may be missing
	reached bool                       // an entry reaches one that gives no reason
	without bool                       // one of them gives no reason
	gives   [len(functionReasons)]bool // by reason: one of them gives it
}

// reason is why the place has no impact, "" where it may have one. There is a reason only where there is a function,
// all are known and each gives one: the first, in the rule's order, that one of them gives.
func (s standing) reason() string {
	if s.missing || s.without {
		return ""
	}
	for i, given := range s.gives {
		if given {
			return functionReasons[i]
		}
	}
	return ""
}

// onlyTests is whether tests reach each function that is known, and nothing else does.
func (s standing) onlyTests() bool {
	return !s.without && !s.reached && s.gives[slices.Index(functionReasons[:], OnlyTests)]
}

func (s standing) reachNotKnown() bool { return !s.reached && s.open }

// with is what the functions of s and those of o say together.
func (s standing) with(o standing) standing {
	s.open, s.missing, s.reached, s.without = s.open || o.open, s.missing || o.missing, s.reached || o.reached, s.without || o.without
	for i, given := range o.gives {
		s.gives[i] = s.gives[i] || given
	}
	return s
}

// reading is what the rule reads of one row of the list; the readings of one place are put together with merge.
type reading struct {
	functions standing
	places    int // the rows that are of a place of the row
	excluded  string
	missing   []bool // per need of the row
	restsOn   []bool // per condition of the row
}

// read reads the row p of list, an object of the answer. A field that p has not is an error: the document does not ask
// it, which says nothing of the code.
func (r *Row) read(list string, p map[string]any) (reading, error) {
	out := reading{missing: make([]bool, len(r.Needs)), restsOn: make([]bool, len(r.Conditions))}
	var err error
	if out.functions, err = r.readFunctions(p); err != nil {
		return reading{}, err
	}
	for _, x := range r.Excluded {
		leaves, err := x.holds(list, p)
		if err != nil {
			return reading{}, err
		}
		if leaves {
			out.excluded = x.Reason
			return out, nil // the needs and conditions are of its places
		}
	}
	out.places = 1
	for i, n := range r.Needs {
		if out.missing[i], err = n.holds(list, p); err != nil {
			return reading{}, err
		}
	}
	for i, c := range r.Conditions {
		if out.restsOn[i], err = c.holds(list, p); err != nil {
			return reading{}, err
		}
	}
	return out, nil
}

// merge is what several rows of one place say of it: its functions are those of all of them, it is a place where one of
// them is, and it needs what any needs.
func (a reading) merge(b reading) reading {
	out := reading{functions: a.functions.with(b.functions), places: a.places + b.places, excluded: cmp.Or(a.excluded, b.excluded),
		missing: slices.Clone(a.missing), restsOn: slices.Clone(a.restsOn)}
	for i, m := range b.missing {
		out.missing[i] = out.missing[i] || m
	}
	for i, c := range b.restsOn {
		out.restsOn[i] = out.restsOn[i] || c
	}
	return out
}

// verdict is the one rule of the statuses: the first that holds. What is not known makes no reason for No impact, and only
// a need of the row makes a gap.
func (r *Row) verdict(p reading) Verdict {
	switch {
	case p.places == 0:
		return Verdict{Status: Excluded, Reason: p.excluded}
	case p.functions.reason() != "":
		return Verdict{Status: NoImpact, Reason: p.functions.reason()}
	}
	var missing []string
	for i, n := range r.Needs {
		if p.missing[i] {
			missing = append(missing, n.Name)
		}
	}
	if len(missing) > 0 {
		return Verdict{Status: Gap, Missing: missing}
	}
	v := Verdict{Status: ToVerify, ReachNotKnown: p.functions.reachNotKnown()}
	for i, c := range r.Conditions {
		if p.restsOn[i] {
			v.RestsOn = append(v.RestsOn, c.Text)
		}
	}
	return v
}

// readFunctions reads what the functions of p say. One the graph does not know (null) may be any.
func (w Ways) readFunctions(p map[string]any) (standing, error) {
	fs, all, err := w.functionsOf(p)
	if err != nil {
		return standing{}, err
	}
	out := standing{open: !all, missing: !all}
	for _, f := range fs {
		reason, at, err := functionStanding(f)
		if err != nil {
			return standing{}, err
		}
		if reason != "" {
			out.gives[slices.Index(functionReasons[:], reason)] = true
			continue
		}
		out.without, out.reached, out.open = true, out.reached || at == yes, out.open || at == unknown
	}
	return out, nil
}

// functionsOf are the functions of p, null for one the graph does not know, and whether the graph says they are all.
func (w Ways) functionsOf(p map[string]any) (out []map[string]any, all bool, err error) {
	all = true
	if w.IsFunction {
		return []map[string]any{p}, true, nil
	}
	for _, way := range w.Functions {
		vs, complete, err := values(p, way)
		if err != nil {
			return nil, false, err
		}
		if complete == unknown {
			return nil, false, fmt.Errorf("%s: the document does not ask whether each list on the way is complete", way)
		}
		all = all && complete == yes
		for _, v := range vs {
			f, ok := v.(map[string]any)
			if !ok && v != nil {
				return nil, false, fmt.Errorf("%s is %v, no function", way, v)
			}
			out = append(out, f)
		}
	}
	return out, all, nil
}

func testOrGenerated(class member[string]) bool { return is(class, "Test") || is(class, "Generated") }

// functionStanding is the reason function f gives, "" for none, and whether an entry reaches it.
func functionStanding(f map[string]any) (string, known, error) {
	if f == nil {
		return "", unknown, nil
	}
	of, err := typed[reach](f)
	if err != nil {
		return "", unknown, fmt.Errorf("a function of the place: %w", err)
	}
	reached := unknown
	if of.Reached.value != nil {
		reached = no
		if *of.Reached.value {
			reached = yes
		}
	}
	switch {
	case testOrGenerated(of.FileClass):
		return TestOrGenerated, reached, nil
	case reached == no:
		return NotReached, reached, nil
	case is(of.TestOnly, true):
		return OnlyTests, reached, nil
	}
	return "", reached, nil
}

// asked reports whether a fact of lists is asked of list.
func asked(lists []string, list string) bool { return len(lists) == 0 || slices.Contains(lists, list) }

// holds reports whether x leaves out the row p of list.
func (x Exclusion) holds(list string, p map[string]any) (bool, error) {
	if x.With != nil && asked(x.Lists, list) {
		if with, err := x.With.holds(list, p); err != nil || !with {
			return false, err
		}
	}
	if !x.byValues() {
		return x.Fact.holds(list, p)
	}
	if !asked(x.Lists, list) {
		return false, nil
	}
	vs, _, err := values(p, x.Field)
	if err != nil {
		return false, err
	}
	if x.NotAs != "" {
		others, _, err := values(p, x.NotAs)
		if err != nil {
			return false, err
		}
		return !slices.ContainsFunc(vs, func(v any) bool { return v != nil && slices.Contains(others, v) }), nil
	}
	for _, v := range vs {
		switch v.(type) {
		case map[string]any, []any:
			return false, fmt.Errorf("%s: %v is no single value", x.Field, v)
		}
		if slices.Contains(x.In, v) {
			return true, nil
		}
		if slices.Contains(x.NotIn, v) || (x.Only != nil && !slices.Contains(x.Only, v)) {
			return false, nil
		}
	}
	return x.NotIn != nil || (x.Only != nil && len(vs) > 0), nil
}

// holds reports whether f holds at the row p of list.
func (f Fact) holds(list string, p map[string]any) (bool, error) {
	if !asked(f.Lists, list) {
		return false, nil
	}
	if f.Is == IsUnpublished {
		return true, nil
	}
	vs, _, err := values(p, f.Field)
	if err != nil {
		return false, err
	}
	given := slices.ContainsFunc(vs, func(v any) bool { return v != nil })
	switch f.Is {
	case IsNull:
		return len(vs) == 0 || slices.Contains(vs, nil), nil
	case IsEmpty:
		return !given, nil
	case IsGiven:
		return given, nil
	case IsFalse:
		return slices.Contains(vs, any(false)), nil
	case IsTrue:
		return slices.Contains(vs, any(true)), nil
	}
	return false, fmt.Errorf("%s: what is %q", f.Field, string(f.Is))
}
