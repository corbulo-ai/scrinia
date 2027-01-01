package tlc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/corbulo-ai/scrinia/verification/component"
)

// standIn is an engine whose program is a script of the shell in place of the machine with TLC.
func standIn(t *testing.T, limit time.Duration, script string) Engine {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "machine")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return Engine{Machine: path, Jar: "jar", Dir: dir, Time: limit, Memory: 1 << 30}
}

// TestAsk_isLimitedByTheProcessorTimeItTakes: a run that stands still has its answer, however long that is, and one that computes is
// ended. The clock ends a run that never goes on, and it is made once more before that is said.
func TestAsk_isLimitedByTheProcessorTimeItTakes(t *testing.T) {
	const done = `printf '@!@!@STARTMSG 2193:0 @!@!@\nModel checking completed.\n@!@!@ENDMSG 2193 @!@!@\n'`
	const forEver = "exec tail -f /dev/null"
	type stand struct {
		script string
		cut    []string // what it says where there is no answer; empty: an answer
		in     Engine
	}
	stands := map[string]stand{
		"waits for longer than the limit":      {script: "sleep 2\n" + done},
		"computes for longer than the limit":   {script: "while :; do :; done", cut: []string{"no answer in 1s of processor time"}},
		"waits for ever":                       {script: forEver, cut: []string{"no answer in 5s by the clock, twice", "the 1s of processor time"}},
		"got no processor the first time only": {script: "if [ ! -e ../again ]; then : > ../again; " + forEver + "; fi\n" + done},
	}
	for name, c := range stands { // all are written before one is started: a program that is open to be written cannot be
		c.in = standIn(t, time.Second, c.script)
		stands[name] = c
	}
	for name, c := range stands {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			q := &component.Question{Functions: aFunction, Cases: []component.Case{{Known: true, Begins: []int{0}, Actors: 2, Objects: 2, States: 1, Locks: []int{1}}}}
			got, err := c.in.Ask(t.Context(), q)
			if err != nil {
				t.Fatal(err)
			}
			cut := got.Cases[0].Cut
			if (cut == "") != (len(c.cut) == 0) {
				t.Errorf("got %q, want %q", cut, c.cut)
			}
			for _, says := range c.cut {
				if !strings.Contains(cut, says) {
					t.Errorf("got %q, want %q in it", cut, says)
				}
			}
		})
	}
}
