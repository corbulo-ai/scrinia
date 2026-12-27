package gql_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/held"
)

// waitingFiles are four calls that may wait, one with a limit on every way, one with none, one with the context it is
// given and one through an interface, and n functions whose calls wait for nothing.
func waitingFiles(n int) map[string]string {
	files := map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "wait.go": `package m

import (
	"context"
	"net/http"
	"os/exec"
	"time"
)

func Limited(u string) (*http.Response, error) {
	c := &http.Client{Timeout: 5 * time.Second}
	return c.Get(u)
}

func Unlimited() error { return exec.Command("ls").Run() }

func Given(ctx context.Context) error { return exec.CommandContext(ctx, "ls").Run() }

type Doer interface {
	Do(*http.Request) (*http.Response, error)
}

func Through(d Doer, r *http.Request) (*http.Response, error) { return d.Do(r) }
`}
	for i := range n {
		files[fmt.Sprintf("idle%03d.go", i)] = fmt.Sprintf(`package m

func Idle%[1]d(a int) int { return step%[1]d(a) + step%[1]d(a+1) }

func step%[1]d(a int) int { return a * %[1]d }
`, i)
	}
	return files
}

// waitsAsked asks for the operations of pin that args name, and answers their functions, the places of the gaps, the nodes the reader made for it and the
// finds over the generation it ran.
func waitsAsked(t *testing.T, pin *held.Pin, args string) (owners, gaps []string, nodes, finds int) {
	t.Helper()
	fc := &findCounter{Reader: pin.Internal().Reader}
	rd := &nodeCounter{Reader: fc}
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(context.Background(), gql.Config{Reader: rd, Session: sess},
		`{ ops(`+args+`) { gaps { place } rows(first: 100) { owner { name } } } }`, gql.JSON)
	require.NoError(t, err, out)
	require.NotContains(t, out, `"errors"`, out)
	var a struct {
		Data struct {
			Ops struct {
				Gaps []struct {
					Place string `json:"place"`
				} `json:"gaps"`
				Rows []struct {
					Owner struct {
						Name string `json:"name"`
					} `json:"owner"`
				} `json:"rows"`
			} `json:"ops"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &a), out)
	for _, r := range a.Data.Ops.Rows {
		owners = append(owners, r.Owner.Name)
	}
	for _, g := range a.Data.Ops.Gaps {
		gaps = append(gaps, g.Place)
	}
	return owners, gaps, rd.nodes, fc.finds
}

// TestOpsWait_costIsTheWaitingCalls: which calls of the repository wait without a limit is asked of the calls that wait. The
// calls that wait for nothing are in no answer the question makes, however many there are, and the nodes of the generation are
// gone through a fixed few times, not once per condition of each state.
func TestOpsWait_costIsTheWaitingCalls(t *testing.T) {
	t.Parallel()
	small, large := pinned(t, waitingFiles(10)), pinned(t, waitingFiles(80))
	for states, want := range map[string][]string{
		"Limited":   {"example.com/m.Limited"},
		"Unlimited": {"example.com/m.Unlimited"},
		"Limited, PartLimited, Unlimited, Undecided": {"example.com/m.Given", "example.com/m.Limited", "example.com/m.Through", "example.com/m.Unlimited"},
	} {
		got, _, smallNodes, smallFinds := waitsAsked(t, small, "wait: ["+states+"]")
		require.ElementsMatch(t, want, got, states)
		same, _, largeNodes, largeFinds := waitsAsked(t, large, "wait: ["+states+"]")
		require.ElementsMatch(t, want, same, states)
		require.Equal(t, smallNodes, largeNodes, "%s: nodes the question makes: %d beside 20 calls that wait for nothing, %d beside 160", states, smallNodes, largeNodes)
		require.Equal(t, smallFinds, largeFinds, states)
		// one per kind of call that waits (waiting: three), one for the operands of every role, and one by name for the
		// library variables whose object may make the calls (http.DefaultClient)
		require.LessOrEqual(t, largeFinds, 5, "%s: finds over the generation", states)
	}
}

// TestOpsWait_byCallee: the calls of one function in any state are among the calls of it, and what is not known of them is the
// same: a call whose callee is open is a gap of both, and a row of neither.
func TestOpsWait_byCallee(t *testing.T) {
	t.Parallel()
	pin := pinned(t, waitingFiles(2))
	const states = ", wait: [Limited, PartLimited, Unlimited, Undecided]"
	for callee, want := range map[string][]string{
		"os/exec.Cmd.Run":     {"example.com/m.Given", "example.com/m.Unlimited"},
		"net/http.Client.Get": {"example.com/m.Limited"},
		"net/http.Client.Do":  nil,
	} {
		all, allGaps, _, _ := waitsAsked(t, pin, fmt.Sprintf("callee: %q", callee))
		require.ElementsMatch(t, want, all, callee)
		require.Equal(t, strings.HasSuffix(callee, ".Do"), len(allGaps) > 0, "%s: the call through the interface runs a Do", callee)
		got, gaps, _, _ := waitsAsked(t, pin, fmt.Sprintf("callee: %q", callee)+states)
		require.ElementsMatch(t, want, got, callee)
		require.Subset(t, gaps, allGaps, callee)
	}
}

// TestOpsWait_byCalleeKnown: a call whose callee is open and which is known to wait for nothing is a gap of the calls of a
// function, and none of those of them that wait: whatever it calls, it is in no state.
func TestOpsWait_byCalleeKnown(t *testing.T) {
	t.Parallel()
	pin := pinned(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "run.go": `package m

import (
	"net/http"
	"time"
)

func Limited(u string) (*http.Response, error) {
	c := &http.Client{Timeout: 5 * time.Second}
	return c.Get(u)
}

func Hook(f func(string) (*http.Response, error)) { _, _ = f("a") }
`})
	const callee = `callee: "net/http.Client.Get"`
	all, gaps, _, _ := waitsAsked(t, pin, callee)
	require.Equal(t, []string{"example.com/m.Limited"}, all)
	require.Equal(t, []string{"run.go:13"}, gaps)
	got, gaps, _, _ := waitsAsked(t, pin, callee+", wait: [Limited, PartLimited, Unlimited, Undecided]")
	require.Equal(t, []string{"example.com/m.Limited"}, got)
	require.Empty(t, gaps)
}
