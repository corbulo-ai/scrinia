package catalog

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// callbackRule is a valid rule of a method M(f func(a, b) r, xs) (r, err): it invokes argument 0 with an element of
// argument 1 and a value it makes, and the invoked function's result reaches result 0; result 1 is an iterator.
func callbackRule() Entry {
	xs, res := Arg(1), Res(0)
	return Entry{Callee: M("example.com/lib", "T", "M"), Source: "lib source, line 1", Module: "example.com/lib",
		Versions: Versions{Min: "v1.2.0", Max: "v1.4.0"},
		Summary: &Summary{Params: 2, NResults: 2,
			Callbacks: []Callback{{Function: Arg(0), When: WhenEach,
				Params:  []Passed{Pass(xs.Elem()), Made()},
				Results: []Returned{{To: &res, How: HowCopy}}}},
			Results: []Result{{Slot: 1, Yields: []Passed{Pass(xs.Keys())}}}}}
}

// Each case breaks one rule of a valid entry and names the failure New must report.
func TestEntryValidation(t *testing.T) {
	t.Parallel()
	cb := func(e *Entry) *Callback { return &e.Summary.Callbacks[0] }
	tests := []struct {
		name   string
		mutate func(e *Entry)
		want   string
	}{
		{"a callee without a name", func(e *Entry) { e.Callee.Name, e.Callee.Recv = "", "" }, "names its callee's package and name"},
		{"a role naming the member called in a rule of one member", func(e *Entry) {
			e.Roles = []OperandRole{{Role: model.EffectTopic, Member: true}}
		}, "the member called names the role only in a rule for every member of a type"},
		{"a role under a condition on no form", func(e *Entry) {
			e.Roles = []OperandRole{{Role: model.EffectWaitOwner, At: Arg(1), If: []Condition{{Subject: Arg(1)}}}}
		}, "role EffectWaitOwner: a condition on no form of the call"},
		{"a role under a condition on a part of an argument", func(e *Entry) {
			e.Roles = []OperandRole{{Role: model.EffectWaitOwner, At: Arg(1), If: []Condition{*Arity(Arg(1).Elem(), FormNotList)}}}
		}, "role EffectWaitOwner: an argument-form condition names a whole argument"},
		{"labels of some calls that says of none which", func(e *Entry) {
			e.Labels, e.Where = []model.LabelKind{model.LabelFile}, &LabelsWhere{At: Arg(0)}
		}, "those that read the operand from a variable, or those that do not pass it"},
		{"labels of some calls in place of no labels", func(e *Entry) { e.Labels, e.Where = nil, &LabelsWhere{At: Arg(0), Absent: true} },
			"in place of labels of its own"},
		{"no source", func(e *Entry) { e.Source = "" }, "names its source"},
		{"a function listed by two callbacks", func(e *Entry) {
			e.Summary.Callbacks = append(e.Summary.Callbacks, Callback{Function: Arg(0), When: WhenNow})
		}, "callback 1: its function is listed by an earlier callback and neither states its own condition"},
		{"a second callback of one function where only one has a condition", func(e *Entry) {
			e.Summary.Callbacks = append(e.Summary.Callbacks, Callback{Function: Arg(0), When: WhenNow, If: Arity(Arg(1), FormFunction)})
		}, "callback 1: its function is listed by an earlier callback and neither states its own condition"},
		{"a callback that does not say when it runs", func(e *Entry) { cb(e).When = WhenInvalid }, "callback 0: states when it is called"},
		{"catches with its only callback run later", func(e *Entry) { e.Catches, cb(e).When = true, WhenLater },
			"a rule that catches the panics inside its call states a callback invoked before it returns and returns"},
		{"catches and never returns", func(e *Entry) { e.Catches, e.Exit = true, model.LeavePanic },
			"a rule that catches the panics inside its call states a callback invoked before it returns and returns"},
		{"an undefined when", func(e *Entry) { cb(e).When = WhenRepeated + 1 }, "callback 0: undefined when 6"},
		{"a passed receiver of a method", func(e *Entry) {
			cb(e).Method, cb(e).This = &Callee{Pkg: "p", Recv: "I", Name: "m"}, &Passed{Kind: PassMade}
		}, "callback 0: a method's receiver is the value at its function"},
		{"a passed receiver with no pass kind", func(e *Entry) { cb(e).This = &Passed{} }, "callback 0 receiver: no pass kind"},
		{"a rest that is a result", func(e *Entry) { r := Res(0); cb(e).Rest = &r }, "callback 0: the rest it passes are arguments of the call"},
		{"a rest outside the signature", func(e *Entry) { r := Arg(3); cb(e).Rest = &r }, "callback 0 rest: argument 3 outside 2 parameters"},
		{"a raise both caught at a destination and leaving the call", func(e *Entry) {
			r := Res(0).Rejected()
			cb(e).Rejects, cb(e).Unwinds = &r, true
		}, "callback 0: what it raises goes to a destination and leaves the call"},
		{"a raise into the call's own result", func(e *Entry) { r := Res(0); cb(e).Rejects = &r },
			"callback 0: what it raises is no value of the call's result 0"},
		{"an accumulator with nothing for the first invocation", func(e *Entry) { cb(e).Accumulate, cb(e).Params = true, nil },
			"callback 0: an accumulator names what the first invocation receives"},
		{"a condition that is not a form", func(e *Entry) { cb(e).If = Arity(Res(0), FormPassed) }, "callback 0: an argument-form condition names a whole argument"},
		{"a passed part three levels deep", func(e *Entry) { x := Arg(1).Elem().Elem().Elem(); cb(e).Params[0].From = &x },
			"callback 0 parameter 0: endpoint"},
		{"a callback of a result", func(e *Entry) { cb(e).Function = Res(0) }, "callback 0: invokes result 0, not an input"},
		{"a callback of an argument outside the signature", func(e *Entry) { cb(e).Function = Arg(5) }, "callback 0: argument 5 outside 2 parameters"},
		{"a callback of the receiver of a function", func(e *Entry) { e.Callee.Recv = ""; cb(e).Function = Recv() },
			"callback 0: invokes the receiver of a function"},
		{"a returned endpoint outside the signature", func(e *Entry) { r := Res(4); cb(e).Results[0].To = &r },
			"callback 0 result 0: result 4 outside 2 results"},
		{"a returned value without a how", func(e *Entry) { cb(e).Results[0].How = 0 }, "callback 0 result 0: undefined how 0"},
		{"a later invocation's result as the call's result", func(e *Entry) { cb(e).When = WhenLater },
			"callback 0 result 0: invoked after the call returns, it cannot be the call's result 0"},
		{"a method that names no interface method", func(e *Entry) { cb(e).Method = &Callee{Pkg: "net/http", Name: "ServeHTTP"} },
			"callback 0: its method names no interface method"},
		{"optional without a method", func(e *Entry) { cb(e).Optional = true }, "callback 0: optional without a method"},
		{"a passed element without its input", func(e *Entry) { cb(e).Params[0].From = nil },
			"callback 0 parameter 0: a value or pointed-at memory names the input it comes from"},
		{"a passed value from a result", func(e *Entry) { r := Res(0); cb(e).Params[0].From = &r }, "callback 0 parameter 0: comes from result 0, not an input"},
		{"a passed value from outside the signature", func(e *Entry) { a := Arg(9); cb(e).Params[0].From = &a },
			"callback 0 parameter 0: argument 9 outside 2 parameters"},
		{"a made value with an input", func(e *Entry) { a := Arg(1); cb(e).Params[1].From = &a },
			"callback 0 parameter 1: a made or external value comes from no input"},
		{"an external value without a source", func(e *Entry) { cb(e).Params[1].Kind = PassExternal },
			"callback 0 parameter 1: an external value, and only it, names its source"},
		{"a source on a made value", func(e *Entry) { cb(e).Params[1].Source = model.InputRequest },
			"callback 0 parameter 1: an external value, and only it, names its source"},
		{"a source on an input's value", func(e *Entry) { cb(e).Params[0].Source = model.InputRequest },
			"callback 0 parameter 0: only an external value has a source"},
		{"no pass kind", func(e *Entry) { cb(e).Params[1].Kind = PassInvalid }, "callback 0 parameter 1: no pass kind"},
		{"an undefined pass kind", func(e *Entry) { cb(e).Params[1].Kind = 40 }, "callback 0 parameter 1: undefined pass kind 40"},
		{"an iterator result that yields from outside the signature", func(e *Entry) { a := Arg(7); e.Summary.Results[0].Yields[0].From = &a },
			"result 1 yields parameter 0: argument 7 outside 2 parameters"},
		{"a result contract outside the signature", func(e *Entry) { e.Summary.Results[0].Slot = 3 }, "result 3 outside 2 results"},
		{"versions without a module", func(e *Entry) { e.Module = "" }, "versions v1.2.0..v1.4.0 without a module"},
		{"a module without versions", func(e *Entry) { e.Versions = Versions{} }, "module example.com/lib without a version range"},
		{"a malformed version", func(e *Entry) { e.Versions.Min = "v1..2" }, `"v1..2" is not a version`},
		{"a range whose first version is above its last", func(e *Entry) { e.Versions.Min = "v1.5.0" }, "the first is above the last"},
		{"a range whose ends have different prefixes", func(e *Entry) { e.Versions.Max = "r1.4.0" }, "the two ends are spelled with different prefixes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			valid := callbackRule()
			_, err := New(&Package{ID: 7, Name: "lib", Entries: []Entry{valid}})
			require.NoError(t, err)
			e := callbackRule()
			tt.mutate(&e)
			_, err = New(&Package{ID: 7, Name: "lib", Entries: []Entry{e}})
			require.ErrorContains(t, err, tt.want)
		})
	}
}

// Every failure of every rule is reported, not only the first.
func TestEveryInvalidRuleIsReported(t *testing.T) {
	t.Parallel()
	a, b := callbackRule(), callbackRule()
	a.Source, a.Summary.Callbacks[0].When = "", WhenRepeated
	b.Callee.Name = "N"
	b.Summary.Callbacks[0].Params[1].Kind = PassInvalid
	_, err := New(&Package{ID: 7, Name: "lib", Entries: []Entry{a, b}})
	for _, want := range []string{"example.com/lib.T#M: a rule names its source", "invoked after the call returns",
		"example.com/lib.T#N: callback 0 parameter 1: no pass kind"} {
		require.ErrorContains(t, err, want)
	}
}

// fakeSigs is a library's declarations as a test states them.
type fakeSigs struct {
	params, results int
	known           bool
	iface           map[Callee]bool
}

func (f fakeSigs) Invoked(Callee, Callback) (int, int, bool) { return f.params, f.results, f.known }

func (f fakeSigs) InterfaceMethod(m Callee) (is, known bool) {
	is, known = f.iface[m]
	return is, known
}

// A callback passes as many values as the invoked function has parameters and states none or all of its results,
// and a method it names is an interface's: checked against the declarations where they are at hand.
func TestCheckSignatures(t *testing.T) {
	t.Parallel()
	serve := Callee{Pkg: "net/http", Recv: "Handler", Name: "ServeHTTP"}
	withMethod := func(e *Entry) { e.Summary.Callbacks[0].Method = &serve }
	tests := []struct {
		name   string
		mutate func(e *Entry)
		sigs   fakeSigs
		want   string
	}{
		{name: "the invoked function's shape", sigs: fakeSigs{params: 2, results: 1, known: true}},
		{name: "no declaration at hand: not checked", sigs: fakeSigs{params: 9, results: 9}},
		{name: "too few values passed", sigs: fakeSigs{params: 3, results: 1, known: true},
			want: "lib rule example.com/lib.T#M callback 0: passes 2 values, the invoked function has 3 parameters"},
		{name: "some of the results stated", sigs: fakeSigs{params: 2, results: 2, known: true},
			want: "callback 0: states 1 results, the invoked function has 2"},
		{name: "no result stated", mutate: func(e *Entry) { e.Summary.Callbacks[0].Results = nil }, sigs: fakeSigs{params: 2, results: 2, known: true}},
		{name: "an interface method", mutate: withMethod, sigs: fakeSigs{iface: map[Callee]bool{serve: true}}},
		{name: "a method of a type that is no interface", mutate: withMethod, sigs: fakeSigs{iface: map[Callee]bool{serve: false}},
			want: "callback 0: net/http.Handler#ServeHTTP is no interface method"},
		{name: "a method of a type not at hand: not checked", mutate: withMethod, sigs: fakeSigs{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := callbackRule()
			if tt.mutate != nil {
				tt.mutate(&e)
			}
			_, err := New(&Package{ID: 7, Name: "lib", Entries: []Entry{e}, Signatures: tt.sigs})
			if tt.want == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tt.want)
		})
	}
}

// TestCellFormValidation: a depth names a declared cell below its position; points names a cell below an input and
// is not an alias too; a shared object names its cell and elements and nothing else.
func TestCellFormValidation(t *testing.T) {
	t.Parallel()
	base := func() Entry {
		return Entry{Callee: M("example.com/lib", "T", "M"), Source: "lib source, line 1", Module: "example.com/lib",
			Versions: Versions{Min: "v1.2.0", Max: "v1.4.0"}, Summary: &Summary{Params: 1, NResults: 1}}
	}
	cell := Endpoint{Kind: model.PositionReceiver, Below: true, Field: "lib.T#c", Depth: 2}
	for _, tt := range []struct {
		name   string
		mutate func(s *Summary)
		want   string
	}{
		{"valid", func(s *Summary) {
			s.Flows = []Flow{{From: Arg(0), To: cell, How: HowCopy}}
			s.Results = []Result{{Slot: 0, Points: &cell}}
		}, ""},
		{"depth without a cell", func(s *Summary) {
			s.Flows = []Flow{{From: Arg(0), To: Endpoint{Kind: model.PositionReceiver, Depth: 2}, How: HowCopy}}
		}, "a depth names how far below"},
		{"points at no cell", func(s *Summary) { s.Results = []Result{{Slot: 0, Points: &Endpoint{Kind: model.PositionReceiver}}} }, "points names a cell"},
		{"points and alias", func(s *Summary) {
			r := Recv()
			s.Results = []Result{{Slot: 0, Points: &cell, Alias: &r}}
		}, "not both"},
		{"shared with an alias", func(s *Summary) {
			r := Recv()
			s.Results = []Result{{Slot: 0, Shared: &Shared{Elems: []uint8{0, 1}, Cell: "lib#c"}, Alias: &r}}
		}, "a shared object names its cell"},
		{"shared", func(s *Summary) {
			s.Results = []Result{{Slot: 0, Shared: &Shared{Elems: []uint8{0, 1}, Cell: "lib#c"}}}
		}, ""},
	} {
		e := base()
		tt.mutate(e.Summary)
		err := e.validate()
		if tt.want == "" {
			require.NoError(t, err, tt.name)
			continue
		}
		require.ErrorContains(t, err, tt.want, tt.name)
	}
}
