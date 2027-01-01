package gql_test

import (
	"cmp"
	"context"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

// An origin that must be found: where the value comes from, and whether that is all.
type cameFrom struct {
	Places   []string
	Complete bool
}

// sinkOrigins are, by the function that calls sink, the places of the literals its argument comes from, and whether they are all.
func sinkOrigins(t *testing.T, language string, files map[string]string) map[string]cameFrom {
	t.Helper()
	rd := languageReader(t, language, files)
	var res struct {
		Ops struct {
			Rows []struct {
				Owner   struct{ Name string }
				Origins struct {
					Complete bool
					Rows     []struct {
						Kind string
						At   *struct{ Place string }
					}
				}
			}
		}
	}
	askGQL(context.Background(), t, rd, newSession(t), `{ ops(op: [Call], callee: ["sink"]) { rows { owner { name } origins(argument: 0) { complete rows { kind at { place } } } } } }`, &res)
	out := map[string]cameFrom{}
	for _, r := range res.Ops.Rows {
		f := cameFrom{Complete: r.Origins.Complete}
		for _, o := range r.Origins.Rows {
			if o.Kind == "Literal" {
				f.Places = append(f.Places, o.At.Place)
			}
		}
		slices.SortFunc(f.Places, cmp.Compare[string])
		_, name, _ := cutLast(r.Owner.Name)
		out[name] = f
	}
	return out
}

// cutLast is name before and after its last separator.
func cutLast(name string) (before, last string, ok bool) {
	for i := len(name) - 1; i >= 0; i-- {
		if name[i] == '.' || name[i] == ':' {
			return name[:i], name[i+1:], true
		}
	}
	return "", name, false
}

// TestOrigins_behindAPointer: what a pointer in an object points at, read in a function that gets the object, comes from where the
// caller made it.
func TestOrigins_behindAPointer(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		language string
		files    map[string]string
		want     map[string]cameFrom
	}{
		"go": {"go", map[string]string{"go.mod": "module m\n\ngo 1.22\n", "a.go": `package m

type P struct {
	Ptr, Other *string
	In         *I
}
type I struct{ S string }

func sink(id string)    {}
func byPointer(q *P)    { sink(*q.Ptr) }
func byValue(q P)       { sink(*q.Ptr) }
func written(q *P)      { sink(*q.Ptr) }
func twice(pp **string) { sink(**pp) }
func whole(q *P) {
	x := *q.In
	sink(x.S)
}
func perhaps(q *P) {
	id := "none given"
	if q.Ptr != nil {
		id = *q.Ptr
	}
	sink(id)
}

func Run() {
	s := "s"
	other := "never"
	byPointer(&P{Ptr: &s, Other: &other})
	v := "v"
	byValue(P{Ptr: &v})
	q := P{}
	w := "w"
	q.Ptr = &w
	written(&q)
	p := "p"
	pp := &p
	twice(&pp)
	whole(&P{In: &I{S: "in"}})
	o := "o"
	perhaps(&P{Ptr: &o})
}
`}, map[string]cameFrom{
			"byPointer": {[]string{"a.go:27"}, true}, "byValue": {[]string{"a.go:30"}, true}, "written": {[]string{"a.go:33"}, true},
			"twice": {[]string{"a.go:36"}, true}, "whole": {[]string{"a.go:39"}, true}, "perhaps": {[]string{"a.go:19", "a.go:40"}, true}}},
		"rust": {"rust", map[string]string{"Cargo.toml": "[package]\nname = \"m\"\nversion = \"0.1.0\"\nedition = \"2021\"\n", "src/lib.rs": `pub struct P<'a> {
    ptr: &'a u32,
    other: &'a u32,
}

fn sink(_id: u32) {}
fn by_pointer(q: &P) {
    sink(*q.ptr);
}
fn by_value(q: P) {
    sink(*q.ptr);
}

pub fn run() {
    let s = 11;
    let other = 99;
    by_pointer(&P { ptr: &s, other: &other });
    let v = 22;
    by_value(P { ptr: &v, other: &other });
}
`}, map[string]cameFrom{"by_pointer": {[]string{"src/lib.rs:15"}, true}, "by_value": {[]string{"src/lib.rs:18"}, true}}},
		"c++": {"c++", map[string]string{"a.cpp": `struct P { int *ptr; int *other; };
static void sink(int id) {}
static void by_pointer(P *q) { sink(*q->ptr); }
static void by_value(P q) { sink(*q.ptr); }
int main() {
  int s = 11;
  int other = 99;
  P p;
  p.ptr = &s;
  p.other = &other;
  by_pointer(&p);
  int v = 22;
  P r;
  r.ptr = &v;
  by_value(r);
}
`}, map[string]cameFrom{"by_pointer": {[]string{"a.cpp:6"}, false}, "by_value": {[]string{"a.cpp:12"}, false}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, sinkOrigins(t, tt.language, tt.files))
		})
	}
}

// TestOrigins_behindAPointerWritten: a write through a pointer replaces what was there when the function was called, and where another
// write may have come between the list is not complete.
func TestOrigins_behindAPointerWritten(t *testing.T) {
	t.Parallel()
	got := sinkOrigins(t, "go", map[string]string{"go.mod": "module m\n\ngo 1.22\n", "a.go": `package m

type P struct {
	Ptr *string
	In  *I
}
type I struct{ S string }

func sink(id string) {}
func through(q *P) {
	*q.Ptr = "w"
	sink(*q.Ptr)
}
func object(q *P) {
	*q.In = I{S: "w"}
	sink(q.In.S)
}
func reads(q *P) { sink(*q.Ptr) }

func Run() {
	s := "s"
	through(&P{Ptr: &s})
	object(&P{In: &I{S: "in"}})
	r := "r"
	reads(&P{Ptr: &r})
}
`})
	require.Equal(t, []string{"a.go:11"}, got["through"].Places)
	require.Equal(t, []string{"a.go:15"}, got["object"].Places)
	require.False(t, got["reads"].Complete, "*q.Ptr is written in through")
}

// TestOrigins_behindAPointerNotAll: what the pointer points at is never said to be known whole where a write of it is not followed, and
// what the pointer itself is (an address, a made object, nil) is no origin of what it points at.
func TestOrigins_behindAPointerNotAll(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		run  string
		want cameFrom
	}{
		"set again":        {`func Run() { s := "s"; q := P{Ptr: &s}; s = "later"; reads(&q) }`, cameFrom{[]string{"a.go:9", "a.go:9"}, true}},
		"a closure writes": {`func Run() { s := "s"; f := func() { s = "in f" }; q := P{Ptr: &s}; f(); reads(&q) }`, cameFrom{[]string{"a.go:9"}, false}},
		"a field":          {`func Run() { s := S{N: "field"}; q := P{Ptr: &s.N}; s.N = "later"; reads(&q) }`, cameFrom{nil, false}},
		"an element":       {`func Run() { l := []string{"e"}; q := P{Ptr: &l[0]}; l[0] = "later"; reads(&q) }`, cameFrom{nil, false}},
		"made":             {`func Run() { q := P{Ptr: new(string)}; reads(&q) }`, cameFrom{nil, false}},
		"nil in one call":  {`func Run() { s := "s"; reads(&P{Ptr: &s}); reads(&P{Ptr: nil}) }`, cameFrom{[]string{"a.go:9"}, true}},
		"nil":              {`func Run() { q := P{}; reads(&q) }`, cameFrom{nil, false}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{"go.mod": "module m\n\ngo 1.22\n", "a.go": `package m

type P struct{ Ptr *string }
type S struct{ N string }

func sink(id string) {}
func reads(q *P)     { sink(*q.Ptr) }

` + tt.run + "\n"}
			require.Equal(t, tt.want, sinkOrigins(t, "go", files)["reads"])
			require.Zero(t, otherRows(t, files), "a row that is no literal")
		})
	}
}

// otherRows is how many origins of sink's argument are no literal.
func otherRows(t *testing.T, files map[string]string) int {
	t.Helper()
	var res struct {
		Ops struct {
			Rows []struct {
				Origins struct{ Rows []struct{ Kind string } }
			}
		}
	}
	askGQL(context.Background(), t, languageReader(t, "go", files), newSession(t), `{ ops(op: [Call], callee: ["sink"]) { rows { origins(argument: 0) { rows { kind } } } } }`, &res)
	n := 0
	for _, r := range res.Ops.Rows {
		for _, o := range r.Origins.Rows {
			if o.Kind != "Literal" {
				n++
			}
		}
	}
	return n
}

// TestOrigins_behindAPointerWithOtherWrites: where a write through a pointer cannot be ruled out, what the caller put there is still
// found, and nobody takes it for all there is: the list is not complete, a gap states the read and the writes, a cohort is
// not known, and a call of the function has no closed set of callees.
func TestOrigins_behindAPointerWithOtherWrites(t *testing.T) {
	t.Parallel()
	rd := languageReader(t, "go", map[string]string{"go.mod": "module m\n\ngo 1.22\n", "a.go": `package m

import "os"

type P struct {
	Name *string
	F    *func()
}

func sink(id string) {}
func set(p *string)  { *p = os.Getenv("X") }
func one()           {}
func reads(q *P)     { sink(*q.Name) }
func calls(q *P)     { (*q.F)() }

func Run() {
	s := "s"
	f := one
	reads(&P{Name: &s})
	calls(&P{F: &f})
}
`})
	var res struct {
		Ops struct {
			Rows []struct {
				Origins struct {
					Complete bool
					Gaps     []struct{ Kind, Place, Read string }
					Rows     []struct {
						Kind string
						At   struct{ Place string }
						Path struct{ Rows []struct{ Via string } }
					}
				}
			}
			Cohorts []struct{ Key string }
		}
		Functions struct {
			Rows []struct{ Callees struct{ Complete bool } }
		}
	}
	askGQL(context.Background(), t, rd, newSession(t), `{
		ops(op: [Call], callee: ["sink"]) {
			rows { origins(argument: 0, path: true) { complete gaps { kind place read } rows { kind at { place } path { rows { via } } } } }
			cohorts(along: Origins, argument: 0, target: {callee: "os.Getenv"}) { key }
		}
		functions(named: "calls") { rows { callees { complete } } }
	}`, &res)
	require.Len(t, res.Ops.Rows, 1)
	o := res.Ops.Rows[0].Origins
	require.Len(t, o.Rows, 1)
	require.Equal(t, "a.go:17", o.Rows[0].At.Place)
	require.Contains(t, o.Rows[0].Path.Rows, struct{ Via string }{"what it held when the function was called"})
	require.False(t, o.Complete)
	require.Len(t, o.Gaps, 1, "one gap for each read")
	require.Contains(t, o.Gaps[0].Read, "what is read at a.go:13 is followed as it was when the function was called; ")
	require.Contains(t, o.Gaps[0].Read, "1 write that may change it is not followed: a.go:11")
	require.Len(t, res.Ops.Cohorts, 1)
	require.Equal(t, "incomplete", res.Ops.Cohorts[0].Key)
	require.Len(t, res.Functions.Rows, 1)
	require.False(t, res.Functions.Rows[0].Callees.Complete)
}

// TestOrigins_behindAPointerDecoded: an optional field of a decoded request comes from the request's body, or from what the function
// makes where it is not given.
func TestOrigins_behindAPointerDecoded(t *testing.T) {
	t.Parallel()
	rd := languageReader(t, "go", map[string]string{"go.mod": "module m\n\ngo 1.22\n", "a.go": `package m

import (
	"encoding/json"
	"net/http"
)

type Req struct{ ID *string }

func fresh() string  { return "fresh" }
func sink(id string) {}
func Handle(w http.ResponseWriter, r *http.Request) {
	var q Req
	if json.NewDecoder(r.Body).Decode(&q) == nil {
		enroll(&q)
	}
}
func enroll(q *Req) {
	id := fresh()
	if q.ID != nil {
		id = *q.ID
	}
	sink(id)
}
`})
	var res struct {
		Ops struct {
			Rows []struct {
				Origins struct {
					Complete bool
					Rows     []struct {
						Kind string
						At   struct{ Place string }
					}
				}
			}
		}
	}
	askGQL(context.Background(), t, rd, newSession(t), `{ ops(op: [Call], callee: ["sink"]) { rows { origins(argument: 0) { complete rows { kind at { place } } } } } }`, &res)
	require.Len(t, res.Ops.Rows, 1)
	require.False(t, res.Ops.Rows[0].Origins.Complete)
	places := map[string]string{}
	for _, r := range res.Ops.Rows[0].Origins.Rows {
		places[r.At.Place] = r.Kind
	}
	require.Equal(t, "Literal", places["a.go:10"], "what fresh gives")
	require.Equal(t, "EntryInput", places["a.go:12"], "the request")
}

// TestOrigins_calledThroughAField: what a function reads of its parameter's object comes from the call that runs the function through
// a field, whose object is not known: so never all of it. The
// receiver of a method held there is not the object that holds it: where it is made is not followed.
func TestOrigins_calledThroughAField(t *testing.T) {
	t.Parallel()
	got := sinkOrigins(t, "go", map[string]string{"go.mod": "module m\n\ngo 1.22\n", "a.go": `package m

type P struct {
	S   string
	Ptr *string
}
type H struct {
	S string
	f func(*P)
}
type K struct{ hs map[string]*H }
type T struct{ S string }

func sink(id string)      {}
func member(q *P)         { sink(q.S) }
func pointee(q *P)        { sink(*q.Ptr) }
func (t *T) receiver(*P)  { sink(t.S) }
func (t *T) method(q *P)  { sink(q.S) }

func (k *K) add() {
	t := &T{S: "of t"}
	k.hs["a"] = &H{S: "of h", f: member}
	k.hs["b"] = &H{S: "of h", f: pointee}
	k.hs["c"] = &H{S: "of h", f: t.receiver}
	k.hs["d"] = &H{S: "of h", f: t.method}
}
func (k *K) Run(n string) {
	s := "s"
	h := k.hs[n]
	h.f(&P{S: "in", Ptr: &s})
}
func New() *K { k := &K{hs: map[string]*H{}}; k.add(); return k }
`})
	require.Equal(t, map[string]cameFrom{
		"member": {[]string{"a.go:30"}, false}, "method": {[]string{"a.go:30"}, false},
		"pointee": {[]string{"a.go:28"}, false}, "receiver": {nil, false},
	}, got)
}
