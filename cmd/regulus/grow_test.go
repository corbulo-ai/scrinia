package main

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/repofile"
	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/function"
)

// ofReads asks for one function: its checks are of one row.
const ofReads = `{ functions(named: "reads") { rows(first: 100) { name place } } }`

// behindAnInterface is a program with a field that is written where an object is made, and n ways to come there that nobody has to
// look at to know what the place reads.
func behindAnInterface(n int) map[string]string {
	var b strings.Builder
	b.WriteString("package main\n\nimport \"os\"\n\ntype box struct{ n *int }\n\nfunc made(k int) *box { return &box{n: &k} }\n\ntype maker interface{ make(k int) *box }\n\n")
	for i := range n {
		fmt.Fprintf(&b, "type maker%d struct{}\n\nfunc (maker%d) make(k int) *box { return made(k + %d) }\n\n", i, i, i)
	}
	b.WriteString("func reads(b *box, k int) int {\n\tif k > 3 {\n\t\treturn *b.n + 10/(k-3)\n\t}\n\treturn 10/twice(k) + 20/thrice(k)\n}\n\nfunc twice(k int) int { return k + k }\n\nfunc thrice(k int) int { return k + k + k }\n\nfunc main() {\n\tall := []maker{")
	for i := range n {
		fmt.Fprintf(&b, "maker%d{}, ", i)
	}
	b.WriteString("}\n\tk := len(os.Args)\n\tprint(reads(&box{n: &k}, k), *all[k-1].make(k).n)\n}\n")
	return map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n", "main.go": b.String()}
}

// askers gives sessions on the program; told is told of each question which session has it, with the context it is asked in.
func askers(t *testing.T, h *heldfixture.Held, told func(ctx context.Context, session int64, operation string)) func(string) (verification.Ask, error) {
	t.Helper()
	roles := testRoles(t)
	var sessions atomic.Int64
	return func(string) (verification.Ask, error) {
		sess, err := gql.OpenSession("")
		id := sessions.Add(1)
		return withRoles(func(ctx context.Context, document, operation string, variables []byte) ([]byte, error) {
			told(ctx, id, operation)
			out, err := gql.Run(ctx, gql.Config{Reader: h.Reader, CallRoles: roles, Session: sess,
				Request: &gql.Request{Operation: operation, Variables: variables}}, document, gql.JSON)
			return []byte(out), err
		}), err
	}
}

// growing decides every check of the program at that width, and says how many functions were read.
func growing(t *testing.T, h *heldfixture.Held, width int, most time.Duration) ([]function.CheckedPlace, int64) {
	t.Helper()
	return growingOf(t, h, ofReads, width, most)
}

func growingOf(t *testing.T, h *heldfixture.Held, row string, width int, most time.Duration) ([]function.CheckedPlace, int64) {
	t.Helper()
	var read atomic.Int64
	asker := askers(t, h, func(_ context.Context, _ int64, operation string) {
		if operation == "code" {
			read.Add(1)
		}
	})
	lim, err := capacity.Effective(int64(width)<<30, width)
	ok(t, err)
	m, err := beginModels(t.Context(), lim, asker, 1, row, true, fixedNow)
	ok(t, err)
	p := function.Prover{Engine: engine(t), Cost: 1 << 30, Room: 1 << 28, Alone: func() int64 { return 1 << 30 }, Time: most,
		Watch: func(string) func(string, int) { return func(string, int) {} }}
	out, _, err := p.Checks(t.Context(), lim, m.Models, m)
	ok(t, err)
	return out, read.Load()
}

type growingModel struct{}

// TestGrow_asks: the checks of one row grow side by side, and a session is not for two at once: each has its own.
func TestGrow_asks(t *testing.T) {
	var mu sync.Mutex
	by := map[int64]map[int]bool{}
	asker := askers(t, heldfixture.Hold(t, behindAnInterface(2)), func(ctx context.Context, session int64, _ string) {
		if of, grows := ctx.Value(growingModel{}).(int); grows {
			mu.Lock()
			defer mu.Unlock()
			if by[session] == nil {
				by[session] = map[int]bool{}
			}
			by[session][of] = true
		}
	})
	lim, err := capacity.Effective(1<<30, 1)
	ok(t, err)
	m, err := beginModels(t.Context(), lim, asker, 1, ofReads, true, fixedNow)
	ok(t, err)
	for i, is := range m.Models {
		var what []string
		for _, o := range is.Open {
			if o.More != "" {
				what = append(what, o.More)
			}
		}
		_, err := m.Grow(context.WithValue(t.Context(), growingModel{}, i), is, what)
		ok(t, err)
	}
	if len(by) < 2 {
		t.Fatalf("less than two of %d models ask when they grow: %v", len(m.Models), by)
	}
	for session, of := range by {
		if len(of) > 1 {
			t.Errorf("the session %d is that of the models %v", session, of)
		}
	}
}

// TestGrow_width: the checks of one row grow side by side, and come to what they come to one by one.
func TestGrow_width(t *testing.T) {
	h := heldfixture.Hold(t, behindAnInterface(2))
	one, _ := growing(t, h, 1, time.Minute)
	many, _ := growing(t, h, 8, time.Minute)
	if len(one) < 4 || !reflect.DeepEqual(one, many) {
		t.Errorf("one at a time %d checks\n%+v\neight at a time\n%+v", len(one), one, many)
	}
}

// TestGrow_same: a place has the same result each time, with the same runs and as many questions, one at a time and side by side; also where
// it fails by a way that is open and by one that is sure, of which the engine may give either.
func TestGrow_same(t *testing.T) {
	const names = "src/main/java/m/Names.java"
	of := heldfixture.Read(t, repofile.Path(t, "cmd/regulus/testdata/never/NilDeref/java.txtar")).Files
	h := heldfixture.HoldJava(t, map[string]string{names: of[names]})
	one, _ := growingOf(t, h, failing("NilDeref"), 1, time.Minute)
	for range 2 {
		if many, _ := growingOf(t, h, failing("NilDeref"), 8, time.Minute); len(one) < 4 || !reflect.DeepEqual(one, many) {
			t.Errorf("one at a time %d checks\n%+v\neight at a time\n%+v", len(one), one, many)
		}
	}
}

// TestGrow_reads: what a run does not ask for is not read, however many functions lead to who writes the field.
func TestGrow_reads(t *testing.T) {
	in := map[int]int64{}
	for _, n := range []int{2, 12} {
		all, read := growing(t, heldfixture.Hold(t, behindAnInterface(n)), 2, time.Minute)
		in[n] = read
		for _, is := range all {
			t.Log(n, "ways:", is.Place, is.Function, is.Status, is.Runs, "runs")
		}
	}
	if in[2] != in[12] {
		t.Errorf("%d functions are read with 2 ways to who writes the field, and %d with 12", in[2], in[12])
	}
}

// TestGrow_time: a place whose time is over is Not finished and says so, and what was being opened then; no other one is.
func TestGrow_time(t *testing.T) {
	h := heldfixture.Hold(t, behindAnInterface(2))
	all, _ := growing(t, h, 2, time.Nanosecond)
	for _, is := range all {
		if is.Status != verification.NotFinished || len(is.Missing) != 1 || is.Missing[0].Kind != verification.LacksTime {
			t.Errorf("%s: %+v", is.Place, is)
		}
	}
}

// comesUpon is a program that reads fields that are set once, after a call that nobody follows: of an object that the function itself gets,
// and of a type. N functions call each other above it.
func comesUpon(n int) map[string]string {
	var b strings.Builder
	b.WriteString(`package m;

class Kept {
  static final Kept FIRST = java.util.ServiceLoader.load(Kept.class).iterator().next();
  final int[] all;

  Kept(int[] all) {
    this.all = all;
  }
}

public class Above {
  static int to0(java.util.Iterator<Kept> from, Runnable other) {
    Kept kept = from.next();
    other.run();
    return kept.all.length + Kept.FIRST.all.length;
  }
`)
	for i := range n {
		fmt.Fprintf(&b, "\n  static int to%d(java.util.Iterator<Kept> from, Runnable other) {\n    return to%d(from, other) + %d;\n  }\n", i+1, i, i)
	}
	fmt.Fprintf(&b, "\n  public static void main(String[] args) {\n    System.exit(to%d(java.util.ServiceLoader.load(Kept.class).iterator(), () -> {}));\n  }\n}\n", n)
	return map[string]string{"src/main/java/m/Above.java": b.String()}
}

// TestGrow_noFurtherThanTheObject: what an object holds that a function itself comes upon, and what a type holds that is set once, is not
// asked of who calls the function: with six times as many of them the engine has about as many questions, and the place is Safe if the same is
// so, which it names.
func TestGrow_noFurtherThanTheObject(t *testing.T) {
	const row = `{ function(name: "Above.to0") { function { ops(mayPanic: [NilDeref]) { total complete rows(first: 20) { id place } } } } }`
	asked := map[int]int{}
	for _, n := range []int{2, 12} {
		all, _ := growingOf(t, heldfixture.HoldJava(t, comesUpon(n)), row, 2, time.Minute)
		lengths := 0
		for _, is := range all {
			if !strings.HasSuffix(is.Place, ":16") {
				continue
			}
			lengths++
			asked[n] += is.Questions
			if is.Status != verification.SafeIf || len(is.Granted) == 0 {
				t.Errorf("with %d functions above it: %+v", n, is)
			}
		}
		if lengths == 0 {
			t.Fatalf("with %d functions above it no place where the lengths are read: %+v", n, all)
		}
	}
	if of := float64(asked[12]) / float64(asked[2]); of > 1.5 {
		t.Errorf("%d questions with 2 functions above the place and %d with 12", asked[2], asked[12])
	}
}
