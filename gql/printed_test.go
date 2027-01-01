package gql_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestCallee_printed: a call that prints or encodes a value runs the methods for that of the value, and of what the value holds as far as the function
// goes into it. Those of the program are callees. Where an interface or a type that is not known is printed, the list is open for that reason alone.
func TestCallee_printed(t *testing.T) {
	t.Parallel()
	const reason = "PrintedValue"
	cases := []struct{ call, callees, open string }{ // the methods named, and the types of which it is not known
		{`fmt.Errorf("%d", n)`, "", ""},
		{`fmt.Println("x", 1, nil)`, "", ""},
		{`fmt.Println(bad{})`, "bad.Error", ""},
		{`fmt.Errorf("%w", err)`, "bad.Error", "error"}, // the error types of the program that are made an error
		{`fmt.Sprintf("%v %v", err, box{Err: err})`, "bad.Error", "error"},
		{`fmt.Println(level(2))`, "level.String", ""},
		{`fmt.Println(err)`, "", "error"},
		{`fmt.Println(x)`, "", "any"},
		{`fmt.Printf("%v", box{Err: err})`, "", "error"},
		{`fmt.Printf("%v", &box{Err: err})`, "", "error"},
		{`fmt.Printf("%v", holder{B: bad{}})`, "bad.Error", ""},
		{`fmt.Printf("%v", hidden{err: err})`, "", ""},
		{`fmt.Printf("%v", next{P: &holder{}})`, "", ""},
		{`fmt.Printf("%v", []error{err})`, "", "error"},
		{`fmt.Printf("%v", []bad{{}})`, "bad.Error", ""},
		{`fmt.Printf("%v", map[level]bad{})`, "bad.Error level.String", ""},
		{`fmt.Printf("%v", map[string]error{"a": err})`, "", "error"},
		{`fmt.Printf("%v %v", args...)`, "", "any"},
		{`fmt.Println(wrap{err})`, "", "error"},
		{`fmt.Println(byPointer{})`, "", ""},
		{`fmt.Println(&byPointer{})`, "byPointer.String", ""},
		{`fmt.Println(otherForm{})`, "", ""},
		{`fmt.Println(time.Now(), time.Second)`, "", ""},
		{`fmt.Println(both{})`, "both.Error", ""},
		{`fmt.Fprintln(os.Stderr, bad{})`, "bad.Error", ""},
		{`log.Printf("%v", err)`, "", "error"},
		{`log.Default().Println(bad{})`, "bad.Error", ""},
		{`json.Marshal(err)`, "", "error"},
		{`json.Marshal(bad{})`, "", ""},
		{`json.Marshal(coded{})`, "coded.MarshalJSON", ""},
		{`json.Marshal(&inner{})`, "byText.MarshalText", ""},
		{`json.Marshal(next{P: &holder{}})`, "", ""},
		{`json.Marshal(left{E: err})`, "", ""},
		{`json.NewEncoder(os.Stdout).Encode(box{Err: err})`, "", "error"},
		{`slog.Info("x", "n", 1)`, "", ""},
		{`slog.Info("x", "err", err)`, "", "error"},
		{`slog.Info("x", "err", bad{})`, "bad.Error", ""},
		{`slog.Info("x", slog.Any("err", err))`, "", "log/slog.Attr"},
		{`slog.InfoContext(ctx, "x", "c", coded{})`, "coded.MarshalJSON", ""},
		{`slog.Info("x", "v", valued{})`, "valued.LogValue", "example.com/m.valued"},
		{`tmpl.Execute(os.Stdout, 1)`, "", ""},
		{`tmpl.Execute(os.Stdout, bad{})`, "bad.Error", "example.com/m.bad"},
		{`tmpl.Execute(os.Stdout, map[string]int{})`, "", ""},
	}
	var src strings.Builder
	src.WriteString("package main\n\nimport (\n\t\"context\"\n\t\"encoding/json\"\n\t\"fmt\"\n\t\"log\"\n\t\"log/slog\"\n\t\"os\"\n\t\"text/template\"\n\t\"time\"\n)\n\n" + `
type bad struct{}

func (bad) Error() string { return "bad" }

type level int

func (level) String() string { return "level" }

type box struct{ Err error }
type holder struct{ B bad }
type hidden struct{ err error }
type next struct{ P *holder }
type wrap struct{ error }

type byPointer struct{}

func (*byPointer) String() string { return "p" }

type otherForm struct{}

func (otherForm) String(n int) string { return "no" }

type both struct{}

func (both) Error() string  { return "e" }
func (both) String() string { return "s" }

type coded struct{}

func (coded) MarshalJSON() ([]byte, error) { return nil, nil }

type byText struct{}

func (*byText) MarshalText() ([]byte, error) { return nil, nil }

type inner struct{ T byText }

type left struct {
	E error ` + "`json:\"-\"`" + `
}

type valued struct{}

func (valued) LogValue() slog.Value { return slog.IntValue(1) }

func may() error { return bad{} }

func main() {
	n, err, ctx, tmpl := 1, may(), context.Background(), template.New("t")
	var x any = os.Args
	args := []any{err, n}
	_, _, _, _, _, _ = n, ctx, tmpl, x, args, time.Second
`)
	first := strings.Count(src.String(), "\n") + 1
	for _, c := range cases {
		fmt.Fprintf(&src, "\t%s\n", c.call)
	}
	src.WriteString("}\n")
	h := heldfixture.Hold(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n", "main.go": src.String()})
	require.Empty(t, h.Failed)
	var got struct {
		Ops struct {
			Rows []struct {
				Place      string
				Callee     []struct{ Name string }
				CalleeGaps []struct{ Reason, Read string }
			}
		}
		Method struct {
			Rows []struct {
				Callers struct {
					Rows []struct{ Place string }
				}
			}
		}
	}
	askHeld(t, h, `{ ops(op: [Call], in: "main.go") { rows(first: 1000) { place callee { name } calleeGaps { reason read } } }
		method: functions(named: "m.level.String", match: EndsWith) { rows { callers { rows(first: 1000) { place } } } } }`, &got)
	for i, c := range cases {
		place, own, open, seen := fmt.Sprintf("main.go:%d", first+i), []string{}, "", false
		for _, r := range got.Ops.Rows {
			if r.Place != place {
				continue
			}
			seen = true
			for _, f := range r.Callee {
				if n, ok := strings.CutPrefix(f.Name, "example.com/m."); ok {
					own = append(own, n)
				}
			}
			for _, g := range r.CalleeGaps {
				if g.Reason != reason {
					assert.Contains(t, c.call, "Fprint", "open for another reason: %s", g.Read) // os.Stderr's Write
				}
				if g.Reason == reason {
					said, _, _ := strings.Cut(g.Read, ";") // the candidates follow, where the call has rows of its own to them
					open += strings.TrimPrefix(said, "prints a value whose String, Error, Format or Marshal method is not known: ")
				}
			}
		}
		slices.Sort(own)
		assert.True(t, seen, c.call)
		assert.Equal(t, c.callees, strings.Join(slices.Compact(own), " "), c.call)
		assert.Equal(t, c.open, open, c.call)
	}
	require.Len(t, got.Method.Rows, 1)
	places := []string{}
	for _, c := range got.Method.Rows[0].Callers.Rows {
		places = append(places, c.Place)
	}
	for i, c := range cases {
		if c.call == `fmt.Println(level(2))` {
			require.Contains(t, places, fmt.Sprintf("main.go:%d", first+i), "what prints a value calls its String")
		}
	}
}
