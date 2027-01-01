package gql_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// stoppingReader answers the first after questions from one node and holds every later one until its context ends: the
// time runs out at a known row. (Which functions call one is asked from that one: a list by calls is then not found in time.)
type stoppingReader struct {
	query.Reader
	after int32
	asked atomic.Int32
}

func (r *stoppingReader) Run(ctx context.Context, w query.Written) (*query.Section, error) {
	if len(w.Starts) == 1 && r.asked.Add(1) > r.after {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return r.Reader.Run(ctx, w)
}

// sixCalls has six functions, each of which calls one.
func sixCalls() map[string]string {
	text := "package m\n\nfunc last() {}\n"
	for i := range 6 {
		text += fmt.Sprintf("\nfunc f%d() { last() }\n", i)
	}
	return map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": text}
}

type listOf struct {
	Total    int  `json:"total"`
	Complete bool `json:"complete"`
	Rows     []struct {
		Name    string `json:"name"`
		Callees *struct {
			Total    int  `json:"total"`
			Complete bool `json:"complete"`
		} `json:"callees"`
	} `json:"rows"`
}

type stoppedAnswer struct {
	Data   map[string]*listOf `json:"data"`
	Errors []struct {
		Message    string `json:"message"`
		Path       []any  `json:"path"`
		Extensions struct {
			Code string `json:"code"`
		} `json:"extensions"`
	} `json:"errors"`
}

func runStopped(t *testing.T, rd query.Reader, bound time.Duration, doc string) (stoppedAnswer, string) {
	t.Helper()
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(context.Background(), gql.Config{Reader: rd, Session: sess, Bound: bound, Hints: true}, doc, gql.JSON)
	require.NoError(t, err, out)
	var a stoppedAnswer
	require.NoError(t, json.Unmarshal([]byte(out), &a), out)
	return a, out
}

// A list whose time runs out after its third row has these three rows whole, is not complete, and says where the rest begins;
// read from there, the two answers are the list.
func TestStopped_theRowsThatWereReady(t *testing.T) {
	t.Parallel()
	pin := pinned(t, sixCalls())
	doc := func(after int) string {
		return fmt.Sprintf(`{ l: functions(named: "f", in: "m.go") { complete total rows(first: 100, after: "%d") { name callees { total complete } } } }`, after)
	}
	rd := pin.Internal().Reader
	whole, out := runStopped(t, rd, time.Minute, doc(0))
	require.Len(t, whole.Data["l"].Rows, 6, out)
	require.Empty(t, whole.Errors, out)
	require.True(t, whole.Data["l"].Complete, out)

	first, out := runStopped(t, &stoppingReader{Reader: rd, after: 3}, 2*time.Second, doc(0))
	l := first.Data["l"]
	require.NotNil(t, l, out)
	require.Equal(t, whole.Data["l"].Rows[:3], l.Rows, "whole rows, and no half one")
	require.Equal(t, 6, l.Total)
	require.False(t, l.Complete, "a list that was stopped is never complete: %s", out)
	require.Len(t, first.Errors, 1, out)
	require.Equal(t, "stopped", first.Errors[0].Extensions.Code)
	require.Equal(t, []any{"l", "rows"}, first.Errors[0].Path)
	require.Contains(t, first.Errors[0].Message, `stopped after 3 of 6 rows`)
	require.Contains(t, first.Errors[0].Message, `rows(after: "3")`)

	rest, out := runStopped(t, rd, time.Minute, doc(3))
	require.Equal(t, whole.Data["l"].Rows, append(l.Rows, rest.Data["l"].Rows...), out)

	later, out := runStopped(t, &stoppingReader{Reader: rd, after: 2}, 2*time.Second, doc(3))
	require.Len(t, later.Data["l"].Rows, 2, out)
	require.Contains(t, later.Errors[0].Message, `stopped after 5 of 6 rows`)
	require.Contains(t, later.Errors[0].Message, `rows(after: "5")`)
}

// In text the same is said in words.
func TestStopped_inText(t *testing.T) {
	t.Parallel()
	pin := pinned(t, sixCalls())
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(context.Background(), gql.Config{Reader: &stoppingReader{Reader: pin.Internal().Reader, after: 3}, Session: sess, Bound: 2 * time.Second},
		`{ functions(named: "f", in: "m.go") { rows(first: 100) { name callees { total } } } }`, gql.Text)
	require.NoError(t, err, out)
	require.Contains(t, out, "· 6 · INCOMPLETE")
	require.Contains(t, out, "a1.3")
	require.NotContains(t, out, "a1.4 ")
	require.Contains(t, out, "stopped after 3 of 6 rows")
}

// Where no row was ready, the list says that it found its rows and what it was reading of the first; one that was still
// looking for them says that. Both say how to ask for less, and neither gives an empty list.
func TestStopped_nothingReady(t *testing.T) {
	t.Parallel()
	pin := pinned(t, sixCalls())
	const doc = `{ l: functions(named: "f", in: "m.go") { total complete rows(first: 100) { name callees { total complete } } } }`
	a, out := runStopped(t, &stoppingReader{Reader: pin.Internal().Reader}, time.Second, doc)
	require.NotNil(t, a.Data["l"], out)
	require.Nil(t, a.Data["l"].Rows, out)
	require.Equal(t, 6, a.Data["l"].Total)
	require.False(t, a.Data["l"].Complete, out)
	require.Len(t, a.Errors, 1, out)
	require.Contains(t, a.Errors[0].Message, "none of its 6 rows was ready")
	require.Contains(t, a.Errors[0].Message, "callees")
	require.Contains(t, a.Errors[0].Message, "in:")

	a, out = runStopped(t, &stoppingReader{Reader: pin.Internal().Reader}, time.Second, strings.Replace(doc, `named: "f", in: "m.go"`, `calls: ["last"]`, 1))
	require.Nil(t, a.Data["l"], out)
	require.Len(t, a.Errors, 1, out)
	require.Contains(t, a.Errors[0].Message, "still looking for its rows")
	require.Contains(t, a.Errors[0].Message, "in:")
}

// A list of one row keeps it with what was ready of it: what is missing in it is null, with its own error.
func TestStopped_theOnlyRow(t *testing.T) {
	t.Parallel()
	pin := pinned(t, sixCalls())
	a, out := runStopped(t, &stoppingReader{Reader: pin.Internal().Reader}, time.Second,
		`{ l: functions(named: "f3") { total complete rows { name callees { total complete } } } }`)
	require.NotNil(t, a.Data["l"], out)
	require.Len(t, a.Data["l"].Rows, 1, out)
	require.Nil(t, a.Data["l"].Rows[0].Callees, out)
	require.Len(t, a.Errors, 1, out)
	require.Equal(t, "stopped", a.Errors[0].Extensions.Code)
}

// One slow list takes no other with it: those after it are answered whole, and it keeps the rows it has.
func TestStopped_theOtherListsAreAnswered(t *testing.T) {
	t.Parallel()
	pin := pinned(t, sixCalls())
	const doc = `{ slow: functions(named: "f", in: "m.go") { total complete rows(first: 100) { name callees { total complete } } }
		b: functions(named: "f1") { total complete rows { name } } c: functions(named: "f2") { total complete rows { name } } }`
	a, out := runStopped(t, &stoppingReader{Reader: pin.Internal().Reader, after: 2}, 3*time.Second, doc)
	require.Len(t, a.Data["slow"].Rows, 2, out)
	require.False(t, a.Data["slow"].Complete, out)
	for _, name := range []string{"b", "c"} {
		require.NotNil(t, a.Data[name], out)
		require.Len(t, a.Data[name].Rows, 1, out)
		require.True(t, a.Data[name].Complete, out)
	}
	require.Len(t, a.Errors, 1, out)

	// one that does not even find its rows
	a, out = runStopped(t, &stoppingReader{Reader: pin.Internal().Reader}, 3*time.Second, strings.Replace(doc, `named: "f", in: "m.go"`, `calls: ["last"]`, 1))
	require.Nil(t, a.Data["slow"], out)
	require.True(t, a.Data["b"].Complete, out)
	require.True(t, a.Data["c"].Complete, out)
	require.Len(t, a.Errors, 1, out)
}

// onceSlow holds one question, the after-th from one node, until its context ends, and answers every other.
type onceSlow struct {
	query.Reader
	at    int32
	asked atomic.Int32
}

func (r *onceSlow) Run(ctx context.Context, w query.Written) (*query.Section, error) {
	if len(w.Starts) == 1 && r.asked.Add(1) == r.at {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return r.Reader.Run(ctx, w)
}

// The time that the other lists leave goes to the one that was stopped for them: it goes on after its last row, and where it
// comes to the end it is as if it had never been stopped.
func TestStopped_theTimeThatIsLeft(t *testing.T) {
	t.Parallel()
	pin := pinned(t, sixCalls())
	const doc = `{ slow: functions(named: "f", in: "m.go") { total complete rows(first: 100) { name callees { total complete } } }
		b: functions(named: "f1") { total complete rows { name } } }`
	whole, _ := runStopped(t, pin.Internal().Reader, time.Minute, doc)
	a, out := runStopped(t, &onceSlow{Reader: pin.Internal().Reader, at: 3}, 5*time.Second, doc)
	require.Empty(t, a.Errors, out)
	require.Equal(t, whole.Data, a.Data, out)
}

// The caller's own end is no limit of the document: it is an error, and no answer that looks like one.
func TestStopped_theCallersEndIsAnError(t *testing.T) {
	t.Parallel()
	pin := pinned(t, sixCalls())
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	out, err := gql.Run(ctx, gql.Config{Reader: &stoppingReader{Reader: pin.Internal().Reader, after: 3}, Session: sess, Bound: time.Minute},
		`{ functions(named: "f", in: "m.go") { total complete rows(first: 100) { name callees { total } } } }`, gql.JSON)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Empty(t, out)
}

// manyStarts holds one question that is asked from many nodes, the at-th, until its context ends, and answers every other.
type manyStarts struct {
	query.Reader
	at    int32
	asked atomic.Int32
}

func (r *manyStarts) Run(ctx context.Context, w query.Written) (*query.Section, error) {
	if len(w.Starts) > 1 && r.asked.Add(1) == r.at {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return r.Reader.Run(ctx, w)
}

// With a time bound a long page reads what its rows ask together in parts. The answer is the same as read at once; one whose time runs
// out in the third part has the rows of the first two; and one that goes on with a part that was stopped has the same answer again.
func TestStopped_aLongPageIsReadInParts(t *testing.T) {
	t.Parallel()
	const calls = 1000
	text := "package m\n\nfunc last(n int) int { return n }\n\nfunc other(n int) int { return n }\n\nfunc all(n int) int {\n"
	for i := range calls {
		text += "\tn = " + []string{"last", "other"}[i%2] + "(n)\n"
	}
	pin := pinned(t, map[string]string{"go.mod": sixCalls()["go.mod"], "m.go": text + "\treturn n\n}\n"})
	rd := pin.Internal().Reader
	const doc = `{ l: ops(op: [Call]) { total complete rows(first: 5000) { place callee { name } owner { name } } } b: functions(named: "last") { total complete rows { name } } }`
	run := func(rd query.Reader, bound time.Duration) (string, int) {
		t.Helper()
		sess, err := gql.OpenSession("")
		require.NoError(t, err)
		out, err := gql.Run(context.Background(), gql.Config{Reader: rd, Session: sess, Bound: bound}, doc, gql.JSON)
		require.NoError(t, err, out)
		var a stoppedAnswer
		require.NoError(t, json.Unmarshal([]byte(out), &a), out[:min(len(out), 2000)])
		return out, len(a.Data["l"].Rows)
	}
	once, rows := run(rd, 0)
	require.Equal(t, calls, rows)
	counted := &manyStarts{Reader: rd}
	parts, _ := run(counted, time.Minute)
	require.Equal(t, once, parts)
	require.EqualValues(t, 3, counted.asked.Load(), "256, 512 and the 232 that are left")

	again, _ := run(&manyStarts{Reader: rd, at: 3}, 10*time.Second)
	require.Equal(t, once, again, "it goes on where it was stopped")

	alone := strings.Replace(doc, ` b: functions(named: "last") { total complete rows { name } }`, "", 1)
	a, out := runStopped(t, &manyStarts{Reader: rd, at: 3}, 5*time.Second, alone)
	require.NotNil(t, a.Data["l"], out)
	require.Len(t, a.Data["l"].Rows, 256+512)
	require.False(t, a.Data["l"].Complete)
}
