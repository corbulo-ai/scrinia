package verification

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// TestDecide is the rule of results as a table.
func TestDecide(t *testing.T) {
	flow := []Missing{{What: "the flow is not whole", Places: []string{"f:1"}}}
	loop := []Missing{{What: "what n is in the loop", With: &Value{Name: "n", Is: "0"}, Places: []string{"f:3"}}}
	otherLoop := []Missing{{What: "what n is in the loop", With: &Value{Name: "n", Is: "7"}, Places: []string{"f:3"}}}
	callers := []Missing{{Kind: LacksCallers, What: "what the callers pass", With: &Value{Name: "k", Is: "0"}, Places: []string{"f:1"}}}
	test := []Missing{{Kind: LacksWay, What: "whether the condition holds", Places: []string{"f:2"}, OnWay: true}}
	onWay := []Missing{callers[0]}
	onWay[0].OnWay = true
	reads := []Assumption{{Text: "nothing else changes n", Places: []string{"f:1", "f:2"}}}
	conditions, row := []string{"it is one"}, []Assumption{{Text: "it is one"}}
	way := []string{"f:1", "f:4"}
	never, fails := Found{Never: true}, Found{Way: way}
	for name, c := range map[string]struct {
		found []Found
		want  Result
	}{
		"no way to fail":                                          {[]Found{never}, Result{Status: Safe, RestsOn: row}},
		"it rests on what the model takes too":                    {[]Found{{Never: true, RestsOn: reads}}, Result{Status: Safe, RestsOn: append(row[:1:1], reads...)}},
		"on what every one of them takes, once":                   {[]Found{{Bits: 1, Never: true, RestsOn: reads}, {Bits: 2, Never: true, RestsOn: reads}}, Result{Status: Safe, RestsOn: append(row[:1:1], reads...)}},
		"what is none of the row rests on none of its conditions": {[]Found{{Not: "by no number"}}, Result{Status: Safe, Reason: "by no number"}},
		"what it rests on otherwise stays":                        {[]Found{{Not: "nothing comes to it", RestsOn: reads}}, Result{Status: Safe, Reason: "nothing comes to it", RestsOn: reads}},
		"a flow that is not whole is never safe":                  {[]Found{{Lacks: flow, Never: true}}, Result{Status: Gap, Missing: flow}},
		"nor where nothing could fail in it":                      {[]Found{{Lacks: flow, Not: "by no number"}}, Result{Status: Gap, Missing: flow}},
		"nor is it broken":                                        {[]Found{{Lacks: flow}}, Result{Status: Gap, Missing: flow}},
		"it fails whatever is not known":                          {[]Found{fails}, Result{Status: Broken, RestsOn: row, Way: way}},
		"with an input": {[]Found{{Input: []Value{{Name: "k", Is: "0"}}, Way: way, RestsOn: reads}},
			Result{Status: Broken, RestsOn: append(row[:1:1], reads...), Input: []Value{{Name: "k", Is: "0"}}, Way: way}},
		"on one platform only":               {[]Found{{Bits: 1, Never: true}, {Bits: 2, Way: way}}, Result{Status: Broken, RestsOn: row, Way: way, Bits: []int{2}}},
		"on both":                            {[]Found{{Bits: 1, Way: way}, {Bits: 2, Way: way}}, Result{Status: Broken, RestsOn: row, Way: way}},
		"one of two operations fails":        {[]Found{never, {Undecided: "no answer"}, fails}, Result{Status: Broken, RestsOn: row, Way: way}},
		"a parameter decides":                {[]Found{{Needs: callers, Way: way}}, Result{Status: Gap, Missing: callers, Way: way}},
		"an unknown value decides":           {[]Found{{Needs: loop, Way: way}}, Result{Status: Gap, Missing: loop, Way: way}},
		"an input alone does not make it so": {[]Found{{Needs: loop, Input: []Value{{Name: "k", Is: "0"}}}}, Result{Status: Gap, Missing: loop}},
		"the engine does not decide":         {[]Found{{Undecided: "no answer"}}, Result{Status: Gap, Missing: []Missing{{Kind: LacksDecision, What: "no answer"}}}},
		"not on one platform":                {[]Found{{Bits: 1, Never: true}, {Bits: 2, Undecided: "no answer"}}, Result{Status: Gap, Missing: []Missing{{Kind: LacksDecision, What: "no answer"}}}},
		"one of two operations is not known": {[]Found{never, {Needs: loop}}, Result{Status: Gap, Missing: loop}},
		"the same is missing on both, once":  {[]Found{{Bits: 1, Needs: loop}, {Bits: 2, Needs: otherLoop}}, Result{Status: Gap, Missing: loop}},
		"all that is missing is named":       {[]Found{{Needs: callers}, {Needs: loop}}, Result{Status: Gap, Missing: append(callers[:1:1], loop...)}},
		"what is only on the way is last": {[]Found{{Needs: append(test[:1:1], loop...)}, {Needs: append(test[:1:1], callers...)}},
			Result{Status: Gap, Missing: append(append(loop[:1:1], callers...), test...)}},
		"what decides elsewhere is not only on the way": {[]Found{{Needs: onWay}, {Needs: callers}}, Result{Status: Gap, Missing: callers}},
		"nothing is found":                    {nil, Result{Status: Gap, Missing: []Missing{{Kind: LacksPlace, What: "the operation that may fail is in no flow the graph gives"}}}},
		"it would be safe":                    {[]Found{{Needs: loop, Sure: &never}}, Result{Status: Gap, Missing: loop, WithSure: Safe}},
		"it would be broken":                  {[]Found{{Needs: loop, Sure: &fails}, never}, Result{Status: Gap, Missing: loop, WithSure: Broken}},
		"it would be a gap":                   {[]Found{{Needs: loop, Sure: &Found{Needs: callers}}}, Result{Status: Gap, Missing: loop}},
		"it would be one by another":          {[]Found{{Needs: loop, Sure: &never}, {Needs: callers}}, Result{Status: Gap, Missing: append(loop[:1:1], callers...)}},
		"what is decided needs no other ways": {[]Found{fails, {Needs: loop, Sure: &never}}, Result{Status: Broken, RestsOn: row, Way: way}},
	} {
		if got := Decide(Verdict{Status: ToVerify, RestsOn: conditions}, c.found); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", name, got, c.want)
		}
	}
	notReached := Verdict{Status: ToVerify, RestsOn: conditions, ReachNotKnown: true}
	if got := Decide(notReached, []Found{fails}); got.Status != Gap || len(got.Missing) != 1 || got.Input != nil {
		t.Errorf("it fails, and no entry is known to reach it: %+v", got)
	}
	if got := Decide(notReached, []Found{never}); got.Status != Safe {
		t.Errorf("it cannot fail, whether an entry reaches it or not: %+v", got)
	}
}

// TestDecide_callers is the rule where who calls the function was asked.
func TestDecide_callers(t *testing.T) {
	needs := []Missing{{Kind: LacksCallers, What: "what the callers pass", Places: []string{"f:1"}}}
	outside := []Missing{{Kind: LacksCallers, What: "whether code outside calls it", Places: []string{"f:1"}}}
	reach := []Missing{{Kind: LacksReach, What: "whether an entry reaches it: it fails whatever its values are"}}
	through := []Step{{Function: "g", Place: "f:7"}, {Function: "f", Place: "f:2"}}
	nobody := []Assumption{{Text: "nobody calls h", Places: []string{"f:9"}}}
	open := Found{Needs: needs}.Lacking(outside, true)
	never, fails := Found{As: "g", Never: true}, Found{As: "g", Through: through}
	notReached := Found{As: "g", Through: through, ReachNotKnown: true}
	both := []Missing{needs[0], outside[0]}
	for name, c := range map[string]struct {
		found []Found
		want  Result
	}{
		"no caller passes it":                       {[]Found{never, {As: "h", Never: true}}, Result{Status: Safe}},
		"one does, and more are not known":          {[]Found{open, fails}, Result{Status: Broken, Through: through}},
		"one does that no entry is known to reach":  {[]Found{notReached, never}, Result{Status: Gap, Missing: reach, Through: through}},
		"only code outside may":                     {[]Found{open, never}, Result{Status: Gap, Missing: both, WithNoOutsideCaller: Safe}},
		"who else calls it is not known":            {[]Found{Found{Needs: needs}.Lacking(outside, false), never}, Result{Status: Gap, Missing: both}},
		"code outside may, and a known one too":     {[]Found{open, {As: "g", Needs: needs}}, Result{Status: Gap, Missing: both}},
		"code outside may, and one not reached":     {[]Found{open, notReached}, Result{Status: Gap, Missing: append(both[:2:2], reach...), Through: through}},
		"nobody calls one that leads there":         {[]Found{never, {As: "h", Never: true, NoCaller: true, RestsOn: nobody}}, Result{Status: Safe, RestsOn: nobody, NoCaller: true}},
		"on one platform with one caller":           {[]Found{{As: "g", Bits: 1, Through: through}, {As: "g", Bits: 2, Never: true}}, Result{Status: Broken, Bits: []int{1}, Through: through}},
		"on both with one, on none with the other":  {[]Found{{As: "g", Bits: 1, Through: through}, {As: "g", Bits: 2, Through: through}, {As: "h", Bits: 1, Never: true}}, Result{Status: Broken, Through: through}},
		"one of two operations on one platform":     {[]Found{{Of: "a", Bits: 1, Through: through}, {Of: "b", Bits: 1, Never: true}}, Result{Status: Broken, Through: through}},
		"what is left out for outside code decides": {[]Found{open}, Result{Status: Gap, Missing: both}},
	} {
		if got := Decide(Verdict{Status: ToVerify}, c.found); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", name, got, c.want)
		}
	}
	// The caller is what an entry has to reach; whether one is known to reach the function it calls does not matter then.
	if got := Decide(Verdict{Status: ToVerify, ReachNotKnown: true}, []Found{fails}); got.Status != Broken {
		t.Errorf("an entry reaches the caller: %+v", got)
	}
	// With each assignment taken for one to the variable read, what nobody else knows is still not known.
	sure := Found{Needs: needs, Sure: &Found{Needs: needs, Asks: true}}.Lacking(outside, true)
	if got := Decide(Verdict{Status: ToVerify}, []Found{sure}); got.WithSure != "" || len(sure.Sure.Needs) != len(both) {
		t.Errorf("who calls it is not known: %+v", got)
	}
}

// What a step has where several run at once is left out where it has none of it: the results without it are what they were.
func TestStep_written(t *testing.T) {
	r := Result{Status: Broken, Way: []string{"f:7", "f:2"}, Through: []Step{{Function: "g", Place: "f:7"}, {Function: "f", Place: "f:2"}}}
	for want, r := range map[string]Result{
		`{"status":"Broken","way":["f:7","f:2"],"through":[{"function":"g","place":"f:7"},{"function":"f","place":"f:2"}]}`: r,
		`{"status":"Broken","through":[{"function":"g","place":"f:7","actor":2,"does":"takes A"}]}`: {Status: Broken,
			Through: []Step{{Function: "g", Place: "f:7", Actor: 2, Does: "takes A"}}},
	} {
		if got, err := json.Marshal(r); err != nil || string(got) != want {
			t.Errorf("got %s, %v, want %s", got, err, want)
		}
	}
	p := Proved{Place: "f:2", Result: Result{Status: Broken, Through: []Step{{Function: "g", Place: "f:7", Actor: 2, Does: "takes A"}}}}
	var b strings.Builder
	if p.text(&b); !strings.Contains(b.String(), "    through 2: g at f:7, takes A\n") {
		t.Errorf("got %s", b.String())
	}
}

// TestConclude is the rule of results of a model's run as a table: what the code does not say never leaves a place without a result.
func TestConclude(t *testing.T) {
	closes := Missing{What: "whether what was begun before is ended here", With: &Value{Name: "Call os.File.Close", Is: "false"}, Places: []string{"f:5"}}
	reads := Missing{What: "whether what was begun before is ended here", With: &Value{Name: "Call os.File.Read", Is: "false"}, Places: []string{"f:4"}}
	ours := Missing{Kind: LacksLoop, What: "whether a round of the loop before has ended it", Places: []string{"f:2"}}
	test := Missing{Kind: LacksWay, What: "whether the condition holds", Places: []string{"f:3"}, OnWay: true, Beside: true}
	other := Missing{Kind: LacksOperation, What: "what the operation gives", Places: []string{"f:6"}, OnWay: true, Beside: true}
	isFailure := Missing{What: "what the call does", With: &Value{Name: "Call errors.Is", Is: "true"}, Places: []string{"f:4"}, OnWay: true}
	late := []Missing{{Kind: LacksTime, What: "it was still being asked"}}
	way, input := []string{"f:1", "f:7"}, []Value{{Name: "k", Is: "0"}}
	onWay := Assumption{Text: "control can take this way, which the graph has: 2 values that decide it are about nothing that is checked, and were left out"}
	called := Assumption{Text: "the function that the way begins in is called"}
	for name, c := range map[string]struct {
		found []Found
		want  Result
	}{
		"no way to fail":                 {[]Found{{Never: true}}, Result{Status: Safe}},
		"it fails whatever is not known": {[]Found{{Way: way}}, Result{Status: Broken, Way: way}},
		"what the code does not say of the failure is taken not to be so": {[]Found{{Needs: []Missing{reads, closes}, Way: way}},
			Result{Status: SafeIf, Granted: []If{{All: []Missing{reads, closes}, Way: way}}}},
		"what the model does not compute of it likewise": {[]Found{{Needs: []Missing{ours, closes}, Way: way}},
			Result{Status: SafeIf, Granted: []If{{All: []Missing{ours, closes}, Way: way}}}},
		"what no check depends on is left out of it": {[]Found{{Needs: []Missing{test, closes, other}, Way: way}},
			Result{Status: SafeIf, Granted: []If{{All: []Missing{closes}, Way: way}}}},
		"what decides the way and is about what is checked is granted too": {[]Found{{Needs: []Missing{test, isFailure}, Way: way}},
			Result{Status: SafeIf, Granted: []If{{All: []Missing{isFailure}, Way: way}}}},
		"each way to fail is granted once": {[]Found{{Bits: 1, Needs: []Missing{closes}, Way: way}, {Bits: 2, Needs: []Missing{closes}, Way: way}, {Never: true}},
			Result{Status: SafeIf, Granted: []If{{All: []Missing{closes}, Way: way}}}},
		"a way that needs nothing but what no check depends on is broken": {[]Found{{Needs: []Missing{test, other}, Input: input, Way: way}},
			Result{Status: Broken, RestsOn: []Assumption{onWay}, Input: input, Way: way}},
		"also beside one that is granted": {[]Found{{Needs: []Missing{closes}, Way: way}, {Needs: []Missing{test, other}, Way: way}},
			Result{Status: Broken, RestsOn: []Assumption{onWay}, Way: way}},
		"and where nothing is known to call the function": {[]Found{{Way: way, ReachNotKnown: true}}, Result{Status: Broken, RestsOn: []Assumption{called}, Way: way}},
		"only what the engine did not answer is not finished": {[]Found{{Lacks: late}, {Needs: []Missing{closes}, Way: way}},
			Result{Status: NotFinished, Missing: late, Granted: []If{{All: []Missing{closes}, Way: way}}}},
		"nor what it could not decide": {[]Found{{Undecided: "no answer"}}, Result{Status: NotFinished, Missing: []Missing{{Kind: LacksDecision, What: "no answer"}}}},
	} {
		if got := Conclude(c.found); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", name, got, c.want)
		}
		if got := Conclude(c.found); got.Status == Gap || got.Status == BrokenIf {
			t.Errorf("%s: %s is no result of a run", name, got.Status)
		}
	}
	text := Proved{Place: "f:1", Functions: []string{"f"}, Result: Conclude([]Found{{Needs: []Missing{test, closes}, Way: way}})}.Text()
	want := "f:1  Safe if  f\n    taken for granted, the code does not say it:\n        what was begun before is ended here: os.File.Close (f:5)\n"
	if text != want {
		t.Errorf("the text:\n got %q\nwant %q", text, want)
	}
}
