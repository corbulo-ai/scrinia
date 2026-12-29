package smt

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/corbulo-ai/scrinia/verification/function"
)

// TestNoAnswer: a program that says anything but its answer has not answered.
func TestNoAnswer(t *testing.T) {
	holds := function.Value{Does: function.Constant, Of: function.Domain{Kind: function.Truth}, Constant: "true"}
	of := &function.Function{Values: []function.Value{holds}, Blocks: []function.Block{{ID: "entry"}}}
	q := function.Question{Of: of, Place: function.Failure{Place: "f:1"}}
	for name, program := range map[string]string{
		"it says nothing":          "exit 0",
		"it fails":                 "echo unsat; exit 1",
		"it says an error first":   `echo '(error "line 1: wrong")'; echo unsat`,
		"it says another word":     "echo unsatisfied",
		"it says half":             "echo '(error'",
		"it is no program":         "",
		"it has no values to give": "echo sat",
	} {
		path := filepath.Join(t.TempDir(), "engine")
		if program != "" {
			if err := os.WriteFile(path, []byte("#!/bin/sh\nread line\n"+program+"\n"), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		if program == "echo sat" {
			of.Values[0] = function.Value{Does: function.Parameter, Of: function.Domain{Kind: function.Truth}}
		}
		if a, err := (Engine{Path: path, Time: time.Second, Memory: mega}).Ask(context.Background(), q); err == nil || a.Verdict != "" {
			t.Errorf("%s: %v, %v", name, a, err)
		}
	}
	path := filepath.Join(t.TempDir(), "engine")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nread line\necho unknown\nread line\necho '(:reason-unknown \"incomplete\")'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if a, err := (Engine{Path: path, Time: time.Second, Memory: mega}).Ask(context.Background(), q); err != nil || a.Verdict != function.Undecided || !strings.Contains(a.Why, "incomplete") {
		t.Errorf("it does not know: %v, %v", a, err)
	}
}

// TestAsk_allWays: what the engine's one general way does not decide is asked of all it has.
func TestAsk_allWays(t *testing.T) {
	holds := function.Value{Does: function.Constant, Of: function.Domain{Kind: function.Truth}, Constant: "true"}
	q := function.Question{Of: &function.Function{Values: []function.Value{holds}, Blocks: []function.Block{{ID: "entry"}}}, Place: function.Failure{Place: "f:1"}}
	path := filepath.Join(t.TempDir(), "engine")
	program := "#!/bin/sh\nread line\ncase \"$*\" in *" + quick + "*) echo unknown; read line; echo '(:reason-unknown \"incomplete\")';; *) echo unsat;; esac\n"
	if err := os.WriteFile(path, []byte(program), 0o700); err != nil {
		t.Fatal(err)
	}
	if a, err := (Engine{Path: path, Time: time.Second, Memory: mega}).Ask(context.Background(), q); err != nil || a.Verdict != function.Impossible {
		t.Errorf("%v, %v", a, err)
	}
}

// TestProcess: a process forgets a question before the next one, and may wait for that longer than a question may take.
func TestProcess(t *testing.T) {
	t.Parallel()
	holds := function.Value{Does: function.Constant, Of: function.Domain{Kind: function.Truth}, Constant: "true"}
	q := function.Question{Of: &function.Function{Values: []function.Value{holds}, Blocks: []function.Block{{ID: "entry"}}}, Place: function.Failure{Place: "f:1"}}
	engine := func(before string, within time.Duration) Engine {
		path := filepath.Join(t.TempDir(), "engine")
		if err := os.WriteFile(path, []byte(`#!/bin/sh
asked=no
while read -r line; do
	case "$line" in
	"(reset)") asked=no ;;
	"(check-sat)") `+before+`; [ $asked = no ] && echo unsat || echo "it was asked before"; asked=yes ;;
	esac
done
`), 0o700); err != nil {
			t.Fatal(err)
		}
		return Engine{Path: path, Time: within, Memory: mega}
	}
	p, err := engine(":", 400*time.Millisecond).Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	asks := func() {
		if a, err := p.Ask(q); err != nil || a.Verdict != function.Impossible {
			t.Errorf("%v, %v", a, err)
		}
	}
	asks()
	if a, err := engine("sleep 1", time.Minute).Ask(context.Background(), q); err != nil || a.Verdict != function.Impossible { // p waits as long
		t.Errorf("another: %v, %v", a, err)
	}
	asks()
	if err := p.End(); err != nil {
		t.Error(err)
	}
	if a, err := engine("exec sleep 60", 50*time.Millisecond).Ask(context.Background(), q); err != nil || a.Verdict != function.Undecided || a.Why != "no answer in 50ms" {
		t.Errorf("a question that takes too long: %v, %v", a, err)
	}
}
