package main

import (
	"cmp"
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/readcmd"
	"github.com/corbulo-ai/scrinia/verification"
)

// notInOneFile is, by kind, why the program everyKind has nothing of it.
var notInOneFile = map[string]string{
	"job": "it takes a library", "message": "it takes a library", "library": "it takes a library", "workflow": "it takes a file of its own",
	"copy": "it is of another language", "protection": "it has no question", "order": "it has no question",
	"assembly": "it is of another language", "foreign-call": "it is of another language", "contract-function": "it is of another language",
	"chain-entry": "it is of another language", "contract-state": "it is of another language", "deployment": "it is of another language",
}

// everyKind is a program of one file with something of every other kind.
const everyKind = `package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

type phase int

const (
	idle phase = iota
	busy
)

type worker struct {
	state phase
	done  bool
	runs  int
	open  int32
	seen  map[string]int
	wg    sync.WaitGroup
	mu    sync.Mutex
	asked chan string
}

var current *worker
var db *sql.DB

func main() {
	if current == nil {
		current = &worker{seen: map[string]int{}}
	}
	current.step(os.Args[0])
	if !current.done {
		current.wg.Wait()
	}
	http.HandleFunc("/work", current.serve)
	if err := http.ListenAndServe(os.Getenv("ADDRESS"), nil); err != nil {
		os.Exit(1)
	}
}

func (w *worker) serve(rw http.ResponseWriter, r *http.Request) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var signed struct{ Name, Sum, Kind string }
	if err := json.NewDecoder(r.Body).Decode(&signed); err != nil {
		return
	}
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	sum := hmac.New(sha256.New, key)
	if !hmac.Equal(sum.Sum(nil), []byte(signed.Sum)) {
		return
	}
	_ = os.WriteFile(filepath.Join("work", filepath.Base(signed.Name)), key, 0o600)
	resp, err := http.Get("https://example.com/" + signed.Name)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	_, _ = rw.Write([]byte("kind: " + signed.Kind + "\n"))
	w.asked <- signed.Kind
}

func (w *worker) step(name string) {
	w.state = busy
	w.runs++
	if atomic.LoadInt32(&w.open) < 3 {
		atomic.AddInt32(&w.open, 1)
	}
	w.seen[name] = w.seen[name] + 1
	w.done = time.Now().Hour() > 3
	w.wg.Add(1)
	go w.wg.Done()
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		return
	}
	_, _ = tx.Exec("UPDATE jobs SET state = 'busy'")
	_ = tx.Commit()
	w.state = idle
}
`

// Every kind's documents are answered by the schema a customer is served, the map is the same at any width, and a kind
// read alone has the candidates that it has in the whole map.
func TestMap_everyKindIsAnswered(t *testing.T) {
	pin := pinnedOf(t, everyKind)
	of := rolesAsker(t, pin)
	var maps []*verification.KindMap
	for _, width := range []int{1, 4} {
		lim, err := capacity.Effective(1<<30, width)
		ok(t, err)
		m, err := readMap(t.Context(), lim, verification.Reading{}, of, "", "")
		ok(t, err)
		maps = append(maps, m)
	}
	if testing.Verbose() {
		t.Log(maps[0].Text())
	}
	if maps[0].Text() != maps[1].Text() {
		t.Errorf("the map at width 1 is\n%s\nand at width 4\n%s", maps[0].Text(), maps[1].Text())
	}
	lim, err := capacity.Effective(1<<30, 1)
	ok(t, err)
	for _, g := range maps[0].Groups {
		for _, k := range g.Kinds {
			if why := notInOneFile[k.Name]; (len(k.Candidates) == 0) != (why != "") {
				t.Errorf("the program has %d candidates of the kind %s; why it can have none: %q", len(k.Candidates), k.Name, why)
			}
			alone, err := readMap(t.Context(), lim, verification.Reading{}, of, k.Name, "")
			ok(t, err)
			for _, c := range k.Candidates {
				for i := range c.Functions {
					c.Functions[i].ShownAt = "" // only the whole map says it
				}
			}
			if got := alone.Groups[0].Kinds[0]; !reflect.DeepEqual(got, k) {
				t.Errorf("%s alone is\n%+v\nand in the map\n%+v", k.Name, got, k)
			}
			for _, c := range k.Candidates {
				one, err := readMap(t.Context(), lim, verification.Reading{}, of, k.Name, cmp.Or(c.Place, c.Name))
				ok(t, err)
				if len(one.Groups[0].Kinds[0].Candidates) == 0 {
					t.Errorf("%s: %s is not found again", k.Name, c.Name)
				}
			}
		}
	}
}

// A kind may ask by what a call is to security or to a lock, which the graph answers from the readers' role table.
func TestMap_aKindMayAskCallRoles(t *testing.T) {
	pin := pinned(t)
	ask, err := rolesAsker(t, pin)("check")
	ok(t, err)
	out, err := ask(context.Background(), `query calls { ops(callRole: [gate, guard], tests: true) { total complete } }`, "calls", nil)
	ok(t, err)
	if text := string(out); strings.Contains(text, "errors") || !strings.Contains(text, `"total":`) {
		t.Errorf("a question by the role of a call: got %s", text)
	}
}

// rolesAsker is mapAsker of a graph whose reader has a table of call roles.
func rolesAsker(t *testing.T, pin *held.Pin) func(kind string) (verification.Ask, error) {
	t.Helper()
	roles := testRoles(t)
	return askerWith(mapCommand, readcmd.NewRoom(pin.ClaimLeft), fixedNow, func(kept gql.HeldAnswers) (gql.Config, error) {
		cfg, err := readcmd.Asked(pin, "", kept)
		cfg.CallRoles = roles
		return cfg, err
	})
}

// The program itself has no table of call roles. The map is made all the same, and each kind that asks for one says that it was not
// answered: that it lists nothing does not read as that there is nothing.
func TestMap_withoutCallRoles(t *testing.T) {
	pin := pinnedOf(t, everyKind)
	lim, err := capacity.Effective(1<<30, 4)
	ok(t, err)
	m, err := readMap(t.Context(), lim, verification.Reading{}, mapAsker(pin, readcmd.NewRoom(pin.ClaimLeft), fixedNow), "", "")
	ok(t, err)
	var unanswered []string
	for _, g := range m.Groups {
		for _, k := range g.Kinds {
			for _, l := range k.Lists {
				if text, err := json.Marshal(l.Gaps); err != nil || strings.Contains(string(text), "no table of what calls are to security") {
					ok(t, err)
					unanswered = append(unanswered, k.Name+" "+l.Name)
					if l.Complete || l.Total != 0 {
						t.Errorf("%s %s: complete %t, total %d", k.Name, l.Name, l.Complete, l.Total)
					}
				}
			}
		}
	}
	slices.Sort(unanswered)
	if want := []string{"built-text sinks", "check checks", "secret credentials", "signature verified", "text-test cleaned"}; !slices.Equal(unanswered, want) {
		t.Errorf("not answered: %q, want %q", unanswered, want)
	}

	if !strings.Contains(m.Text(), "The graph says that candidates may be missing: search here too.") {
		t.Error("the text of the map does not say it")
	}
}

// The facts that the graph refused and nothing read are said beside the map, which does not show them.
func TestRefusedFacts(t *testing.T) {
	refused := verification.Refusals{Count: 3, Example: "the graph did not answer writers of a:7: not held"}
	m := &verification.KindMap{Groups: []*verification.GroupOfKinds{{Name: "G", Kinds: []*verification.KindRead{{Name: "a"}, {Name: "b", Refused: refused}}}}}
	const said = ": 3 facts refused and not read, the first: the graph did not answer writers of a:7: not held\n"
	for got, want := range map[string]string{refusedOfKinds(m): "event map kind \"b\"" + said, refusedOfRow(&verification.RowMap{Number: "9.1"}): "",
		refusedOfRow(&verification.RowMap{Number: "9.2", Refused: refused}): "event map row \"9.2\"" + said} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	text, err := json.Marshal(m)
	ok(t, err)
	if strings.Contains(string(text)+m.Text(), "not held") {
		t.Errorf("the map shows it: %s", text)
	}
}

// The map asks each callee of a function for its operations, a library's too, of which the graph has the name alone. Nothing is missing
// from it by that, so nothing is said.
func TestRefusedFacts_ofALibrary(t *testing.T) {
	t.Parallel()
	pin := pinnedOf(t, transactions)
	lim, err := capacity.Effective(1<<30, 2)
	ok(t, err)
	m, err := readMap(t.Context(), lim, verification.Reading{}, mapAsker(pin, readcmd.NewRoom(pin.ClaimLeft), fixedNow), "", "")
	ok(t, err)
	if said := refusedOfKinds(m); strings.Contains(said, `"transaction"`) {
		t.Error(said)
	}
}
