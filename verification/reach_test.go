package verification

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

const orderRules = `{
	"ways": [{"who": "an outsider", "points": 4, "entries": ["Open"]}, {"who": "a block", "points": 4, "entries": ["Hook"], "uncaught": true},
		{"who": "a peer", "points": 4, "calls": ["Accept"]}, {"who": "the start", "points": 1, "entries": ["Main", "Init"]}],
	"falls": [{"what": "stops", "points": 3, "panics": true, "languages": ["L"]}, {"what": "stops", "points": 3, "exits": true}, {"what": "touches money", "points": 3, "words": ["coin", "money"]},
		{"what": "gives out what is stored", "points": 2, "reads": ["Store"], "wayPoints": 3},
		{"what": "changes a store", "points": 2, "writes": ["Store"], "words": ["set"], "of": ["db"]},
		{"what": "lets a secret out", "points": 2, "words": ["private key"], "beside": ["Log"]},
		{"what": "runs what is not known", "points": 2, "unknown": true}, {"what": "changes memory", "points": 1, "changes": true}],
	"alone": ["L"], "beside": ["fixtures"], "reads": ["get"]}`

// program is what the questions of the order are answered with: a function by its name and place, and what it has.
type program map[string][]string

func (p program) function(name string, line int, more string) program {
	p["functions"] = append(p["functions"], fmt.Sprintf(`{"name": "m.%s", "place": "src/a.x:%d", "kind": "Function", "language": "L", "endLine": %d, "complexity": 1, "entry": [], "exits": {"total": 0}}`, name, line, line+8))
	last := len(p["functions"]) - 1
	for member := range strings.SplitSeq(more, ";") {
		if key, value, ok := strings.Cut(strings.TrimSpace(member), "="); ok {
			at := strings.Index(p["functions"][last], `"`+key+`": `)
			end := strings.IndexAny(p["functions"][last][at+len(key)+4:], ",}") + at + len(key) + 4
			p["functions"][last] = p["functions"][last][:at] + `"` + key + `": ` + value + p["functions"][last][end:]
		}
	}
	return p
}

func ref(name string, line int) string {
	return fmt.Sprintf(`{"name": "m.%s", "place": "src/a.x:%d"}`, name, line)
}

func (p program) call(owner string, at int, callee string) program {
	p["calls"] = append(p["calls"], fmt.Sprintf(`{"place": "src/a.x:%d", "owner": %s, "callee": [%s], "callbacks": []}`, at, owner, callee))
	return p
}

// readOrdered reads the kind k, whose candidates are all functions of the program, in their order.
func readOrdered(t *testing.T, p program) []*Candidate {
	t.Helper()
	return readOrderedBy(t, p, ByReach)
}

func readOrderedBy(t *testing.T, p program, order Ordering) []*Candidate {
	t.Helper()
	files := oneKind(`"lists": ["opened"], "named": "name", "place": "place", "isFunction": true`)
	files[reachFile] = oneFile(orderRules)
	kinds, err := loadKinds(files)
	if err != nil {
		t.Fatal(err)
	}
	lists := map[string][]string{"calls": nil, "entries": nil, "connections": nil, "tests": nil, "stops": nil, "catches": nil, "effects": nil, "changes": nil}
	maps.Copy(lists, p)
	for _, f := range p["functions"] {
		lists["opened"] = append(lists["opened"], strings.Replace(f, `{`, `{"id": "1", "fileClass": "Source", "reached": true, "testOnly": false, `, 1))
	}
	s := kindService(lists)
	s.answers["named"] = named
	m, err := readKinds(t.Context(), limits(t, 1), Reading{Order: order}, kinds, s.asker)
	if err != nil {
		t.Fatal(err)
	}
	return m.Groups[0].Kinds[0].Candidates
}

func wantOrder(t *testing.T, got []*Candidate, want ...string) {
	t.Helper()
	var lines []string
	for _, c := range got {
		lines = append(lines, fmt.Sprintf("%s %d: %s", c.Name, c.First.Points, c.First.Why))
	}
	if !slices.Equal(lines, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
}

// Whoever can come in counts, then how near, and how many tests stand above the calls.
func TestOrder_whoReachesIt(t *testing.T) {
	p := program{}.function("start", 10, `entry=["Main"]`).function("open", 20, `entry=["Open"]`).
		function("near", 30, "").function("far", 40, "").function("alone", 50, "")
	p.call(ref("open", 20), 27, ref("near", 30)).call(ref("near", 30), 31, ref("far", 40)).call(ref("start", 10), 11, ref("far", 40))
	p["tests"] = []string{`{"place": "src/a.x:21"}`, `{"place": "src/a.x:21"}`, `{"place": "src/a.x:23"}`, `{"place": "src/a.x:28"}`}
	wantOrder(t, readOrdered(t, p),
		"m.open 7: an outsider comes in here",
		"m.near 6: an outsider reaches it in 1 call, from m.open, 2 tests above them",
		"m.far 5: an outsider reaches it in 2 calls, from m.open, 2 tests above them",
		"m.start 4: the start comes in here",
		"m.alone 0: nothing known reaches it")
}

// What falls is known by the names that are called, by the effects of calls and by what is written; a name that only reads
// says nothing, nor what stands more than three calls away.
func TestOrder_whatFalls(t *testing.T) {
	p := program{}
	for i, name := range []string{"pays", "asks", "stores", "keeps", "makes", "logs", "one", "two", "three", "four", "five"} {
		entry := `entry=["Open"]`
		if i > 5 {
			entry = ""
		}
		p.function(name, 10*(i+1), entry)
	}
	p.call(ref("pays", 10), 11, `{"name": "lib.Bank.SendCoins", "place": null}`).call(ref("asks", 20), 21, `{"name": "lib.Bank.GetCoins", "place": null}`)
	p.call(ref("stores", 30), 31, `{"name": "lib.DB.Set", "place": null}`).call(ref("logs", 60), 61, `{"name": "lib.PrivateKey", "place": null}`)
	p["changes"] = []string{`{"op": "FieldWrite", "owner": ` + ref("keeps", 40) + `, "field": {"name": "m.T.n"}, "access": {"root": {"op": "Param"}}}`,
		`{"op": "FieldWrite", "owner": ` + ref("makes", 50) + `, "field": {"name": "m.T.n"}, "access": {"root": {"op": "ConstructObject"}}}`}
	p["effects"] = []string{`{"effect": ["Log"], "writes": [], "owner": ` + ref("logs", 60) + `, "callee": [{"name": "log.Print"}]}`}
	got := readOrdered(t, p)
	wantOrder(t, got[:6],
		"m.pays 10: an outsider comes in here; it touches money (lib.Bank.SendCoins)",
		"m.stores 9: an outsider comes in here; it changes a store (lib.DB.Set)",
		"m.logs 9: an outsider comes in here; it lets a secret out (lib.PrivateKey)",
		"m.keeps 8: an outsider comes in here; it changes memory (m.T.n)",
		"m.asks 7: an outsider comes in here",
		"m.makes 7: an outsider comes in here")

	p = program{}.function("a", 10, `entry=["Open"]`).function("b", 20, "").function("c", 30, "").function("d", 40, "").function("e", 50, "")
	p.call(ref("a", 10), 11, ref("b", 20)).call(ref("b", 20), 21, ref("c", 30)).call(ref("c", 30), 31, ref("d", 40)).call(ref("d", 40), 41, ref("e", 50))
	p.call(ref("e", 50), 51, `{"name": "lib.Bank.SendCoins", "place": null}`)
	for _, c := range readOrdered(t, p) {
		if falls := len(c.First.Falls) > 0; falls != (c.Name != "m.a") {
			t.Errorf("%s: %+v", c.Name, c.First)
		}
	}
}

// A panic stops the program where no library and no function on the way catches it.
func TestOrder_whatStops(t *testing.T) {
	for _, tc := range []struct {
		name, entry, catches string
		stops                bool
	}{
		{"every block runs it", "Hook", "", true},
		{"a library catches it", "Open", "", false},
		{"the way catches it", "Hook", ref("in", 10), false},
		{"a function made on the way catches it", "Hook", ref("in.func1", 12), false},
	} {
		p := program{}.function("in", 10, `entry=["`+tc.entry+`"]`).function("in.func1", 12, "").function("does", 20, `total=1`)
		p.call(ref("in", 10), 12, ref("in.func1", 12)).call(ref("in", 10), 15, ref("does", 20))
		if tc.catches != "" {
			p["catches"] = []string{`{"owner": ` + tc.catches + `}`}
		}
		for _, c := range readOrdered(t, p) {
			if got := strings.Contains(c.First.Why, "it stops"); c.Name == "m.does" && got != tc.stops {
				t.Errorf("%s: %s", tc.name, c.First.Why)
			}
		}
	}
	between := program{}.function("in", 10, `entry=["Hook"]`).function("mid", 20, "").function("does", 30, `total=1`)
	between.call(ref("in", 10), 11, ref("mid", 20)).call(ref("mid", 20), 21, ref("does", 30))
	between["catches"] = []string{`{"owner": ` + ref("mid", 20) + `}`}
	for _, c := range readOrdered(t, between) {
		if strings.Contains(c.First.Why, "it stops") {
			t.Errorf("caught between the entry and the panic, and %s: %s", c.Name, c.First.Why)
		}
	}
	p := program{}.function("in", 10, `entry=["Open"]`)
	p["stops"] = []string{`{"owner": ` + ref("in", 10) + `}`}
	wantOrder(t, readOrdered(t, p), "m.in 10: an outsider comes in here; it stops")
}

// A peer comes in where a connection is taken; a constructor and what stands beside the program are nobody's way in.
func TestOrder_whoComesIn(t *testing.T) {
	p := program{}.function("takes", 10, "").function("made", 20, `kind="Constructor";entry=["Open"]`).
		function("shown", 30, `entry=["Open"];place="src/fixtures/b.x:30"`).function("used", 40, "")
	p.call(`{"name": "m.shown", "place": "src/fixtures/b.x:30"}`, 31, ref("used", 40))
	p["connections"] = []string{`{"owner": ` + ref("takes", 10) + `}`}
	wantOrder(t, readOrdered(t, p),
		"m.takes 7: a peer comes in here",
		"m.made 0: nothing known reaches it",
		"m.used 0: nothing known reaches it",
		"m.shown 0: it stands beside the program, in a folder fixtures")
}

// An entry that the graph has no function for is called by what is handed over at its place, and is an entry all the same.
func TestOrder_whatHasNoName(t *testing.T) {
	files := oneKind(`"lists": ["opened"], "named": "name", "place": "place", "file": "place", "functions": ["owner"]`)
	files[reachFile] = oneFile(orderRules)
	kinds, err := loadKinds(files)
	if err != nil {
		t.Fatal(err)
	}
	s := kindService(map[string][]string{"opened": {`{"id": "1", "name": null, "place": "src/a.x:7", "owner": null}`}, "functions": nil, "calls": nil,
		"entries": {`{"kind": "Hook", "place": "src/a.x:7", "handler": null}`}, "connections": nil, "tests": nil, "stops": nil, "catches": nil, "effects": nil, "changes": nil})
	made := `"callee": [{"name": "lib/base.Default.Handler"}]`
	s.answers["named"] = `{"data": {"at": {"rows": [{"op": "Call", "owner": {"name": "m.New"}, ` + made + `, "arguments": []},
		{"op": "Call", "owner": {"name": "m.New"}, "callee": [{"name": "lib/base.App.SetHandler"}], "arguments": [{"op": {"op": "Call", ` + made + `, "type": "lib/base.Func", "local": null, "field": null}}]}]}}}`
	m, err := readKinds(t.Context(), limits(t, 1), Reading{}, kinds, s.asker)
	if err != nil {
		t.Fatal(err)
	}
	wantOrder(t, m.Groups[0].Kinds[0].Candidates, "base.Default.Handler, handed to base.App.SetHandler 9: a block comes in here; it runs what is not known")
	if text := m.Text(); !strings.Contains(text, "1. base.Default.Handler, handed to base.App.SetHandler  src/a.x:7\n   T\n   why: a block comes in here") ||
		!strings.Contains(text, "ask: A thing is given back, once. (rule 1)\n   next: regulus map k src/a.x:7\n") {
		t.Errorf("the first page is\n%s", text)
	}
}

// Where a function of the program makes what is run, the entry is that function's, and what stands in it is one call away.
func TestOrder_whatIsMadeForTheEntry(t *testing.T) {
	p := program{}.function("NewHandler", 10, "").function("NewHandler.func1", 12, "").function("run", 30, `entry=["Registered"]`)
	p.call(ref("NewHandler", 10), 12, ref("NewHandler.func1", 12))
	p["entries"] = []string{`{"kind": "Hook", "place": "src/a.x:70", "handler": null}`, `{"kind": "Open", "place": "src/a.x:71", "handler": ` + ref("run", 30) + `}`}
	named = `{"data": {"at": {"rows": [{"op": "Call", "owner": {"name": "m.New"}, "callee": [{"name": "lib.App.SetHandler", "place": null}],
		"arguments": [{"op": {"op": "Call", "callee": [` + ref("NewHandler", 10) + `], "type": null, "local": null, "field": null}}]}]}}}`
	t.Cleanup(func() { named = "" })
	wantOrder(t, readOrdered(t, p),
		"m.NewHandler 7: a block comes in here",
		"m.NewHandler.func1 7: a block reaches it in 1 call, from m.NewHandler, no tests above them",
		"m.run 7: an outsider comes in here")
}

var named string // what stands at every place that is asked

func TestNameAt(t *testing.T) {
	owner := map[string]any{"owner": map[string]any{"name": "x/m.New"}, "op": "ChanMake"}
	call := map[string]any{"op": "Call", "callee": []any{map[string]any{"name": "lib.Go"}}, "arguments": []any{
		map[string]any{"op": map[string]any{"op": "Literal", "type": "String"}}, map[string]any{"op": map[string]any{"op": "Use", "local": "work", "type": "Func"}}}}
	for want, ops := range map[string][]map[string]any{"": nil, "in m.New": {owner}, "work, handed to lib.Go": {owner, call}} {
		if got, _ := nameAt(ops); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestWordsOf(t *testing.T) {
	for name, want := range map[string]string{"SendCoins": "send coins", "send_coins": "send coins", "HTTPServer": "http server", "userID": "user id", "x2y": "x y", "": ""} {
		if got := strings.Join(wordsOf(name), " "); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if !hasWord(wordsOf("rotatePrivateKeys"), []string{"private key"}) || hasWord(wordsOf("Coincidence"), []string{"coin"}) {
		t.Error("a word is one of the name's own, and two follow one another")
	}
}

func TestReachRules_check(t *testing.T) {
	for _, text := range []string{`{}`, `{"ways": [{"who": "x", "points": 1}], "falls": [{"what": "y", "points": 1, "exits": true}]}`,
		`{"ways": [{"who": "x", "points": 1, "entries": ["E"]}], "falls": [{"what": "y", "points": 1}]}`} {
		files := oneKind(opened)
		files[reachFile] = oneFile(text)
		if _, err := loadKinds(files); err == nil {
			t.Errorf("%s is taken", text)
		}
	}
}

// The program's own rules: which ways in are caught by the library that they come through.
func TestReachRules_whoCatches(t *testing.T) {
	kinds, err := kindsIn(kindFiles)
	if err != nil {
		t.Fatal(err)
	}
	for entry, uncaught := range map[string]bool{"HTTPRoute": false, "Message": false, "Query": false, "Proposer": false,
		"RPC": true, "Consumer": true, "Scheduled": true, "BlockHook": true} {
		for _, w := range kinds.reach.Ways {
			if slices.Contains(w.Entries, entry) && w.Uncaught != uncaught {
				t.Errorf("%s: uncaught is %t", entry, w.Uncaught)
			}
		}
	}
}

func whyOf(t *testing.T, p program, name string) string {
	t.Helper()
	for _, c := range readOrdered(t, p) {
		if c.Name == name {
			return c.First.Why
		}
	}
	t.Fatalf("no candidate %s", name)
	return ""
}

// Nobody who catches above a function that is started beside the rest catches its panic; one that it catches itself is caught.
func TestOrder_aPanicBesideTheRest(t *testing.T) {
	spawned := func(owner string, at int, callee string) string {
		return fmt.Sprintf(`{"place": "src/a.x:%d", "mode": "Spawn", "owner": %s, "callee": [%s], "callbacks": []}`, at, owner, callee)
	}
	handed := func(owner string, at int, function string) string {
		return fmt.Sprintf(`{"place": "src/a.x:%d", "mode": "Plain", "effect": ["Spawn"], "owner": %s, "callee": [], "callbacks": [{"function": %s}]}`, at, owner, function)
	}
	for _, start := range []func(string, int, string) string{spawned, handed} {
		p := program{}.function("in", 10, `entry=["Open"]`).function("does", 20, `total=1`)
		p["calls"] = []string{start(ref("in", 10), 12, ref("does", 20))}
		for _, name := range []string{"m.in", "m.does"} {
			if why := whyOf(t, p, name); !strings.Contains(why, "it stops") {
				t.Errorf("%s: %s", name, why)
			}
		}
		p["catches"] = []string{`{"owner": ` + ref("does", 20) + `}`}
		if why := whyOf(t, p, "m.in"); strings.Contains(why, "it stops") {
			t.Errorf("it catches its own: %s", why)
		}
	}
}

// "go func() {...}()" makes the function and starts it: it is started, in whichever order the two are read.
func TestOrder_whatIsMadeAndStarted(t *testing.T) {
	made := `{"op": "Closure", "place": "src/a.x:12", "owner": ` + ref("in", 10) + `, "callee": [` + ref("in.func1", 12) + `], "callbacks": []}`
	started := `{"op": "Call", "mode": "Spawn", "place": "src/a.x:12", "owner": ` + ref("in", 10) + `, "callee": [` + ref("in.func1", 12) + `], "callbacks": []}`
	for _, calls := range [][]string{{made, started}, {started, made}} {
		p := program{}.function("in", 10, `entry=["Open"]`).function("in.func1", 12, `total=1`)
		p["calls"] = calls
		for _, name := range []string{"m.in", "m.in.func1"} {
			if why := whyOf(t, p, name); !strings.Contains(why, "it stops") {
				t.Errorf("%s: %s", name, why)
			}
		}
	}
	p := program{}.function("in", 10, `entry=["Open"]`).function("in.func1", 12, `total=1`)
	p["calls"] = []string{made}
	if why := whyOf(t, p, "m.in"); strings.Contains(why, "it stops") {
		t.Errorf("only made there: %s", why)
	}
}

// A panic near by that is caught does not hide one further on that nobody catches, and two of them are said once.
func TestOrder_twoPanics(t *testing.T) {
	for entry, further := range map[string]string{"Open": "2 calls further", "Hook": "1 call further"} {
		p := program{}.function("in", 10, `entry=["`+entry+`"]`).function("near", 20, `total=1`).function("mid", 30, "").function("far", 40, `total=1`)
		p.call(ref("in", 10), 11, ref("near", 20)).call(ref("in", 10), 12, ref("mid", 30))
		p["calls"] = append(p["calls"], `{"op": "Call", "mode": "Spawn", "place": "src/a.x:31", "owner": `+ref("mid", 30)+`, "callee": [`+ref("far", 40)+`], "callbacks": []}`)
		why := whyOf(t, p, "m.in")
		if strings.Count(why, "stops") != 1 || !strings.Contains(why, further) {
			t.Errorf("%s: %s", entry, why)
		}
	}
}

// A function that is deferred and catches is as good as one that is written on the spot; one that is only called is not.
func TestOrder_aDeferredHelperCatches(t *testing.T) {
	for mode, stops := range map[string]bool{"Defer": false, "Plain": true} {
		p := program{}.function("in", 10, `entry=["Hook"]`).function("does", 20, `total=1`).function("helper", 30, "")
		p["calls"] = []string{fmt.Sprintf(`{"place": "src/a.x:11", "mode": %q, "owner": %s, "callee": [%s], "callbacks": []}`, mode, ref("in", 10), ref("helper", 30))}
		p.call(ref("in", 10), 12, ref("does", 20))
		p["catches"] = []string{`{"owner": ` + ref("helper", 30) + `}`}
		if why := whyOf(t, p, "m.does"); strings.Contains(why, "it stops") != stops {
			t.Errorf("%s: %s", mode, why)
		}
	}
}

// What is stored is given out to whoever comes from outside, and not to who starts the program.
func TestOrder_whatIsGivenOut(t *testing.T) {
	for entry, given := range map[string]bool{"Open": true, "Main": false} {
		p := program{}.function("in", 10, `entry=["`+entry+`"]`).function("load", 20, "").call(ref("in", 10), 12, ref("load", 20))
		p["effects"] = []string{`{"effect": ["Store"], "writes": [], "reads": ["Store"], "owner": ` + ref("load", 20) + `, "callee": [{"name": "lib.Query"}]}`}
		if why := whyOf(t, p, "m.in"); strings.Contains(why, "gives out what is stored (lib.Query, 1 call further)") != given {
			t.Errorf("%s: %s", entry, why)
		}
	}
}

// The words of the program's own rules, on names that begin as one that only reads.
func TestReachRules_words(t *testing.T) {
	kinds, err := kindsIn(kindFiles)
	if err != nil {
		t.Fatal(err)
	}
	r := &reached{rules: kinds.reach}
	for name, want := range map[string]string{"Bank.mustTransfer": "touches money, weak", "Shop.makePayment": "touches money", "User.logIn": "touches accounts or rights",
		"Cart.checkOut": "touches money", "Log.logUserCount": "", "Bank.getBalance": "", "Limiter.Refund": "touches money, weak", "x.stripTrailingSlash": "touches money, weak"} {
		n := &reachNode{falls: map[int]knownBy{}}
		r.named(n, name)
		got := ""
		for rule, by := range n.falls {
			got = kinds.reach.Falls[rule].What
			if by.weak {
				got += ", weak"
			}
		}
		if got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

// Fewer than ten places are better than a list that is filled up, and where nobody is known to come in the map says so.
func TestFirstPlaces_onlyWhatStandsOut(t *testing.T) {
	for want, f := range map[bool][]First{true: {{way: 4}, {way: 3}, {way: 2, fall: 2}}, false: {{}, {way: 2}, {way: 2, fall: 1}, {way: 1, fall: 3}}} {
		for _, f := range f {
			if f.standsOut() != want {
				t.Errorf("%+v: %t", f, !want)
			}
		}
	}
	text := (&KindMap{NobodyKnown: true, whole: true}).Text()
	if !strings.Contains(text, "the order cannot tell what outsiders reach") {
		t.Error(text)
	}
}

// With the ways through a function, the tenth that has the most gets a point; all with the number at the border are of it,
// and what stands beside the program is not counted.
func TestOrder_waysThroughAFunction(t *testing.T) {
	p := program{}
	for i := range 11 {
		p.function(fmt.Sprintf("f%d", i), 10*(i+1), fmt.Sprintf(`complexity=%d`, []int{9, 7, 7, 6, 1, 1, 1, 1, 1, 1, 1}[i]))
	}
	p.function("beside", 200, `place="src/fixtures/b.x:200";complexity=50`)
	points := func(order Ordering) (out []string) {
		for _, c := range readOrderedBy(t, p, order) {
			if c.First.Points > 0 {
				out = append(out, fmt.Sprintf("%s %d: %s", c.Name, c.First.Points, c.First.Why))
			}
		}
		return out
	}
	if got, want := points(ByReachAndWays), []string{"m.f0 1: nothing known reaches it; 9 ways lead through its function",
		"m.f1 1: nothing known reaches it; 7 ways lead through its function", "m.f2 1: nothing known reaches it; 7 ways lead through its function"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := points(ByReach); got != nil {
		t.Errorf("without them %q", got)
	}
}

// The usual order of a kind is its own. The reasons stand there all the same, and the places to begin with are by them.
func TestOrder_theKindsOwnIsTheUsual(t *testing.T) {
	p := program{}.function("start", 10, `entry=["Main"]`).function("open", 20, `entry=["Open"]`)
	wantOrder(t, readOrderedBy(t, p, ByKind), "m.start 4: the start comes in here", "m.open 7: an outsider comes in here")
	wantOrder(t, readOrderedBy(t, p, ByReach), "m.open 7: an outsider comes in here", "m.start 4: the start comes in here")
	owned := &KindRead{Name: "k", Candidates: readOrderedBy(t, p, ByKind)}
	places := (&kindSet{reach: &reachRules{}}).firstPlaces([]*KindRead{owned})
	if len(places) != 1 || places[0].Name != "m.open" || owned.Candidates[0].Name != "m.start" {
		t.Errorf("the places to begin with are %+v", places)
	}
}
