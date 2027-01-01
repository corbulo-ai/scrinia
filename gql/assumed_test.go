package gql_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
)

// TestVerdict_assumed: a verdict that rests on many calls says how many, and of which libraries, in one line; it lists them where they are
// asked. The call that the question starts at has a line of its own.
func TestVerdict_assumed(t *testing.T) {
	t.Parallel()
	cfg := gql.Config{Session: newSession(t), Pin: pinned(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": `package m

import (
	"net/http"
	"os"
	"sync"
)

func F(mu *sync.Mutex, r *http.Request) {
	mu.Lock()
` + strings.Repeat("\tos.Getwd()\n", 26) + strings.Repeat("\tr.UserAgent()\n", 4) + "\tprintln(os.Getpid())\n" + `	mu.Unlock()
}
`})}
	ask := func(selection string, f gql.Format) string {
		t.Helper()
		out, err := gql.Run(t.Context(), cfg, `{ at(place: "m.go:11", op: [Call]) { rows { then(effect: [LockRelease], claim: EveryPath, assume: [OutsideReturns]) `+selection+` } } }`, f)
		require.NoError(t, err)
		return out
	}
	lines := regexp.MustCompile(`(?m)^\s*assumed.*$`)
	require.Equal(t, []string{"assumed: 30 calls into code outside the graph return (os 26, net/http 4): ask assumed { place callee } for all"},
		trimmed(lines.FindAllString(ask(`{ result }`, gql.Text), -1)))
	all := trimmed(lines.FindAllString(ask(`{ result assumed { kind place callee } }`, gql.Text), -1))
	require.Len(t, all, 30)
	require.Contains(t, all, "assumed returns: m.go:12 os.Getwd")

	require.Equal(t, `{"data":{"at":{"rows":[{"then":{"result":"Holds","assumedTotal":30}}]}}}`, ask(`{ result }`, gql.JSON))
	require.Equal(t, 30, strings.Count(ask(`{ assumed { place } }`, gql.JSON), `"place"`))
	require.NotContains(t, ask(`{ assumed { place } }`, gql.JSON), "assumedTotal")
	require.Contains(t, ask(`{ assumedTotal }`, gql.JSON), `{"assumedTotal":30}`)
}

func trimmed(lines []string) []string {
	for i, l := range lines {
		lines[i] = strings.TrimSpace(l)
	}
	return lines
}

// TestVerdict_assumedStart: the call that a question starts at keeps a line of its own.
func TestVerdict_assumedStart(t *testing.T) {
	t.Parallel()
	cfg := gql.Config{Session: newSession(t), Reader: languageReader(t, "solidity", map[string]string{"src/A.sol": `pragma solidity ^0.8.20;

interface Token { function pay(address to) external; }

contract A {
    uint256 public paid;

    function f(Token t) external {
        t.pay(msg.sender);
        paid = 1;
    }
}
`})}
	out, err := gql.Run(t.Context(), cfg, `{ at(place: "src/A.sol:9", op: [Call]) { rows { then(op: [FieldWrite], claim: EveryPath, assume: [OutsideReturns]) { result } } } }`, gql.Text)
	require.NoError(t, err)
	require.Regexp(t, `then: Holds.*\n.*\n\s+assumed returns \(the start's call\): src/A.sol:9 \S*Token.pay`, out)
}
