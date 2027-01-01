package function

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/verification"
)

// repository is a graph of functions, each of which divides by a number on a line of its own; the last two on one line.
type repository struct{ places, functions map[string]any }

const divisions = 7

// divisionsBy makes one: the first function divides by 0, and the graph has no flow with the last place.
func divisionsBy(t *testing.T) repository {
	t.Helper()
	var places []any
	functions := map[string]any{}
	add := func(line, id string) {
		places = append(places, map[string]any{"id": id, "place": line, "open": "", "owner": map[string]any{"name": "f", "language": "L", "fileClass": "Source", "reached": true, "testOnly": false},
			"operands": []any{map[string]any{"op": map[string]any{"id": "x"}}}})
	}
	for i := range divisions {
		by, at := fmt.Sprint(i), fmt.Sprint(i+divisions)
		o := divided(at, by)
		line := o["place"].(string)
		add(line, "v:"+at)
		functions[line] = oneFunction(flowing(t, map[string][]map[string]any{"0": {literal(by), o}}))
		if i == divisions-1 {
			add(line, "v:none")
		}
	}
	return repository{places: map[string]any{"ops": map[string]any{"total": len(places), "complete": true, "gaps": []any{}, "rows": places}}, functions: functions}
}

func (r repository) ask(_ context.Context, document, operation string, variables []byte) ([]byte, error) {
	var data any
	switch {
	case operation == "places":
		data = r.places
	case operation == "functionsAt":
		var given struct{ Line string }
		if err := json.Unmarshal(variables, &given); err != nil {
			return nil, err
		}
		data = r.functions[given.Line]
	case strings.Contains(document, "languageProfile"):
		data = map[string]any{"overview": map[string]any{"languageProfile": []any{map[string]any{"language": "L", "wholeNumbers": "Wraps", "truth": nil}}}}
	default:
		data = map[string]any{"overview": map[string]any{"languages": []any{map[string]any{"key": "L", "count": divisions}}}}
	}
	return json.Marshal(map[string]any{"data": data})
}

func (r repository) asker(string) (verification.Ask, error) { return r.ask, nil }

// byZero is an engine that knows what a place is that divides by a constant.
func byZero(q Question) (Answer, error) {
	fails := q.Of.Values[q.Place.Numbers[1]].Constant == "0"
	if fails != q.Always {
		return Answer{Verdict: Possible, Values: map[int]string{}, Ways: map[int]int{}}, nil
	}
	return Answer{Verdict: Impossible}, nil
}

func (r repository) prove(ctx context.Context, t *testing.T, width int, e Engine) (*verification.Proof, error) {
	t.Helper()
	lim, err := capacity.Effective(1<<30, width)
	if err != nil {
		t.Fatal(err)
	}
	m, err := verification.ReadRow(context.WithoutCancel(ctx), lim, "1.3", r.asker)
	if err != nil {
		t.Fatal(err)
	}
	return Prover{Asker: r.asker, Engine: e, Cost: 1, Watch: func(string) func(string, int) { return func(string, int) {} }}.Prove(ctx, lim, m)
}

// Every place has its result, two of one line too, and the proof is the same at any width.
func TestProve_isTheSameAtAnyWidth(t *testing.T) {
	r := divisionsBy(t)
	var first *verification.Proof
	for _, width := range []int{1, 4} {
		p, err := r.prove(t.Context(), t, width, told(byZero))
		if err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = p
		}
		if !reflect.DeepEqual(p, first) {
			t.Errorf("at width %d it is\n%s\nand at width 1\n%s", width, p.Text(), first.Text())
		}
	}
	var got []string
	for _, p := range first.Places {
		got = append(got, string(p.Status))
	}
	if want := "Broken Safe Safe Safe Safe Safe Safe Gap"; strings.Join(got, " ") != want {
		t.Errorf("the results are %v, want %s", got, want)
	}
	if last := first.Places[len(first.Places)-1]; last.Missing[0].Kind != verification.LacksPlace || last.Questions != 0 {
		t.Errorf("a place no flow has is %+v", last)
	}
	if first.Places[0].Questions == 0 {
		t.Error("the questions of a place are not counted")
	}
}

// An engine that fails ends the run with the place it was asked about: it is no Gap.
func TestProve_anErrorIsNoResult(t *testing.T) {
	down := errors.New("it is down")
	p, err := divisionsBy(t).prove(t.Context(), t, 1, told(func(q Question) (Answer, error) {
		if q.Of.Values[q.Place.Numbers[1]].Constant == "3" {
			return Answer{}, down
		}
		return byZero(q)
	}))
	if !errors.Is(err, down) || !strings.Contains(err.Error(), "a.x:10") {
		t.Errorf("got %+v, %v", p, err)
	}
}

func TestProve_stopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var asked atomic.Int32
	_, err := divisionsBy(t).prove(ctx, t, 1, told(func(q Question) (Answer, error) {
		asked.Add(1)
		cancel()
		return Answer{}, ctx.Err()
	}))
	if !errors.Is(err, context.Canceled) || asked.Load() != 1 {
		t.Errorf("cancelled at the first question, it asked %d: %v", asked.Load(), err)
	}
}

func TestProve_aPanicIsAnError(t *testing.T) {
	_, err := divisionsBy(t).prove(t.Context(), t, 4, told(func(q Question) (Answer, error) { panic("the engine's") }))
	if err == nil || !strings.Contains(err.Error(), "the engine's") {
		t.Errorf("a panic is %v", err)
	}
}

// A row that this does not verify is refused, not answered with nothing.
func TestProve_anotherRow(t *testing.T) {
	if Proves("1.1") || !Proves("1.3") {
		t.Error("it proves another row")
	}
	if p, err := (Prover{}).Prove(t.Context(), nil, &verification.RowMap{Number: "1.1"}); err == nil {
		t.Errorf("got %+v", p)
	}
}
