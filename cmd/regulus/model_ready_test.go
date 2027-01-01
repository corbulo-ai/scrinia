package main

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/readcmd"
	"github.com/corbulo-ai/scrinia/verification"

	"encoding/json"
)

// slowly answers about the program, but what is asked of the function slow only when the context of the question ends, or when go on is closed.
func slowly(t *testing.T, h *heldfixture.Held, slow string, goOn <-chan struct{}) func(string) (verification.Ask, error) {
	t.Helper()
	roles := testRoles(t)
	return func(string) (verification.Ask, error) {
		sess, err := gql.OpenSession("")
		return withRoles(func(ctx context.Context, document, operation string, variables []byte) ([]byte, error) {
			if operation == "code" && strings.Contains(string(variables), slow) {
				select {
				case <-goOn:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			out, err := gql.Run(ctx, gql.Config{Reader: h.Reader, CallRoles: roles, Session: sess,
				Request: &gql.Request{Operation: operation, Variables: json.RawMessage(variables)}}, document, gql.JSON)
			return []byte(out), err
		}), err
	}
}

// written is what the command has written so far.
type written struct {
	sync.Mutex
	bytes.Buffer
}

func (w *written) Write(b []byte) (int, error) {
	w.Lock()
	defer w.Unlock()
	return w.Buffer.Write(b)
}

func (w *written) text() string {
	w.Lock()
	defer w.Unlock()
	return w.String()
}

// Two locks, of which the model of one takes long.
var twoLocks = map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": `package m

import "sync"

type quick struct{ mu sync.Mutex }

func (q *quick) Do() { q.mu.Lock(); q.mu.Unlock() }

type slow struct{ mu sync.Mutex }

func (s *slow) Wait() { s.mu.Lock(); s.mu.Unlock() }
`}

func TestModel_isWrittenWhenItIsMade(t *testing.T) {
	t.Parallel()
	h := hold(t, "go", twoLocks)
	lim, err := capacity.Effective(1<<30, 4)
	if err != nil {
		t.Fatal(err)
	}
	goOn, ended, out := make(chan struct{}), make(chan int, 1), &written{}
	go func() {
		ended <- writeModels(t.Context(), lim, options{}, slowly(t, h, "slow.Wait", goOn), 1, "lock", out)
	}()
	for i := 0; !strings.Contains(out.text(), "m.quick.Do"); i++ {
		if i == 600 {
			t.Fatalf("a minute, and the model that is made is not written:\n%s", out.text())
		}
		select {
		case code := <-ended:
			t.Fatalf("it ended with %d before the other model could be made:\n%s", code, out.text())
		case <-time.After(100 * time.Millisecond):
		}
	}
	if strings.Contains(out.text(), "m.slow.Wait") || strings.Contains(out.text(), " rows, ") {
		t.Errorf("written before it was made:\n%s", out.text())
	}
	close(goOn)
	if code := <-ended; code != readcmd.ExitAnswered || !strings.Contains(out.text(), "m.slow.Wait") || !strings.Contains(out.text(), "2 rows, 4 models\n") {
		t.Errorf("ended with %d and\n%s", code, out.text())
	}
}

func TestModel_whatTakesTooLongIsNamed(t *testing.T) {
	t.Parallel()
	h := hold(t, "go", twoLocks)
	lim, err := capacity.Effective(1<<30, 4)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		each time.Duration // for one row
		all  time.Duration // for the run
		why  string
	}{
		"of its own time":     {10 * time.Second, time.Hour, "its model takes more than 10s"},
		"at the end of a run": {0, 10 * time.Second, "the run was ended before its model was made"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			time.AfterFunc(c.all, cancel)
			out := &written{}
			code := writeModels(ctx, lim, options{placeTime: c.each}, slowly(t, h, "slow.Wait", nil), 1, "lock", out)
			if code != readcmd.ExitFault {
				t.Errorf("ended with %d, as if all were there", code)
			}
			text := out.text()
			if !strings.Contains(text, "m.quick.Do") || !strings.Contains(text, "2 rows, 2 models\n") || !strings.Contains(text, "not finished: SyncObject example.com/m.slow.mu m.go:9: "+c.why) {
				t.Errorf("want the model of quick, and slow named with %q:\n%s", c.why, text)
			}
		})
	}
}
