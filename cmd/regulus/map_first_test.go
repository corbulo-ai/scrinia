package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/readcmd"
	"github.com/corbulo-ai/scrinia/verification"
)

// ordered is a server. Its longest function runs once, at the start; what outsiders reach is short.
const ordered = `package main

import (
	"net"
	"net/http"
	"os"
)

type book struct{ balances map[string]int }

var accounts = &book{balances: map[string]int{}}

func main() {
	setUp(os.Args)
	http.HandleFunc("/send", send)
	http.HandleFunc("/hello", hello)
	l, err := net.Listen("tcp", ":7000")
	if err != nil {
		return
	}
	go serve(l)
	_ = http.ListenAndServe(":80", nil)
}

func setUp(args []string) {
	n := 0
	for _, a := range args {
		if a == "a" {
			n++
		}
		if a == "b" {
			n--
		}
		if a == "c" || a == "d" {
			n += 2
		}
	}
	println(n)
}

func send(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		return
	}
	accounts.transfer(r.FormValue("from"), r.FormValue("to"))
}

func (b *book) transfer(from, to string) {
	if from != to {
		b.balances[from]--
		b.balances[to]++
	}
}

func hello(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		println("hello")
	}
}

func serve(l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		take(c)
	}
}

func take(c net.Conn) {
	b := make([]byte, 1)
	if n, _ := c.Read(b); n == 0 {
		panic("nothing came")
	}
}

func nobody(n int) {
	if n > 0 {
		println(n)
	}
}
`

func TestKindTimeFits(t *testing.T) {
	for command, want := range map[string]bool{"map": true, "map lock": true, "rules": false, "model lock": false} {
		if err := kindTimeFits(command, 1); (err == nil) != want {
			t.Errorf("%s: %v", command, err)
		}
	}
	if kindTimeFits("map", -1) == nil || kindTimeFits("rules", 0) != nil {
		t.Error("a time below 0 is refused, and none at all is not")
	}
}

func TestOrderFits(t *testing.T) {
	for _, tc := range []struct {
		command, order string
		want           bool
	}{{"map", "reach", true}, {"map lock", "reach-ways", true}, {"rules", "", true}, {"rules", "reach", false}, {"map", "size", false}} {
		if err := orderFits(tc.command, tc.order); (err == nil) != tc.want {
			t.Errorf("%s -order %q: %v", tc.command, tc.order, err)
		}
	}
}

func TestMap_whoReachesItAndWhatFalls(t *testing.T) {
	pin := pinnedOf(t, ordered)
	lim, err := capacity.Effective(1<<30, 2)
	ok(t, err)
	m, err := readMap(t.Context(), lim, verification.Reading{Order: verification.ByReach}, mapAsker(pin, readcmd.NewRoom(pin.ClaimLeft), fixedNow), "", "")
	ok(t, err)
	why := map[string]string{}
	var order []string
	for _, g := range m.Groups {
		for _, k := range g.Kinds {
			for _, c := range k.Candidates {
				if k.Name != "function" {
					continue
				}
				if c.First == nil {
					t.Fatalf("%s: nothing says why it stands there", c.Name)
				}
				name := c.Name[strings.LastIndexByte(c.Name, '.')+1:]
				why[name] = c.First.Why
				if c.Behind == "" {
					order = append(order, name)
				}
			}
		}
	}
	before := func(a, b string) {
		t.Helper()
		if i, j := slices.Index(order, a), slices.Index(order, b); i < 0 || j < 0 || i > j {
			t.Errorf("%s does not stand before %s: %q", a, b, order)
		}
	}
	before("send", "hello")
	before("transfer", "hello")
	before("take", "hello")
	before("hello", "setUp")
	for name, want := range map[string]string{
		"send":     "a request from outside comes in here; it touches money (m.book.transfer, 1 call further)",
		"transfer": "a request from outside reaches it in 1 call, from m.send, 1 test above them; it touches money",
		"take":     "a peer on a connection comes in here; it has a written panic that nobody on this way catches",
		"hello":    "a request from outside comes in here",
		"setUp":    "the start of the program reaches it in 1 call, from m.main, no tests above them",
		"nobody":   "nothing known reaches it",
	} {
		if got := why[name]; !strings.Contains(got, want) {
			t.Errorf("%s stands where it does because %q, want %q", name, got, want)
		}
	}

	if len(m.First) == 0 || len(m.First) > 10 {
		t.Fatalf("the map begins with %d places, want 1 to 10", len(m.First))
	}
	seen := map[string]bool{}
	for i, p := range m.First {
		if i > 0 && seen[p.Kind+p.Place] {
			t.Errorf("%s stands twice", p.Place)
		}
		seen[p.Kind+p.Place] = true
		if p.Why == "" || len(p.Rules) == 0 || p.Rules[0].Number < 1 {
			t.Errorf("%s does not say why, or no rule: %+v", p.Place, p)
		}
		words := strings.SplitN(strings.TrimPrefix(p.Next, "regulus map "), " ", 2)
		alone, err := readMap(t.Context(), lim, verification.Reading{}, mapAsker(pin, readcmd.NewRoom(pin.ClaimLeft), fixedNow), words[0], words[1])
		if err != nil || len(alone.Groups[0].Kinds[0].Candidates) == 0 {
			t.Errorf("the next command %q finds nothing: %v", p.Next, err)
		}
	}
	text := m.Text()
	if !strings.HasPrefix(text, "Read these first.") || !strings.Contains(text, "\nEverything, by kind:\n\nLanguages the graph reads here: Go.") {
		t.Errorf("the map does not begin with its first page:\n%.600s", text)
	}
	written := ""
	how := verification.Reading{ListTime: mapKindTime, Write: func(text string) error { written += text; return nil }}
	_, err = readMap(t.Context(), lim, how, mapAsker(pin, readcmd.NewRoom(pin.ClaimLeft), fixedNow), "", "")
	ok(t, err)
	if !strings.HasPrefix(written, "Languages the graph reads here: Go.") || !strings.Contains(written, "The places to read first are at the end") ||
		strings.Index(written, "\nRead these first.") < strings.LastIndex(written, "What to look for:") {
		t.Errorf("what is written while the map is read does not end with the places to read first:\n%s", written)
	}
}
