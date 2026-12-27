package ported

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

var passNames = map[c.PassKind]string{c.PassValue: "value", c.PassBelow: "below", c.PassMade: "made", c.PassExternal: "external"}

// partNames name a passed value of an input's part as the record does (kind element or key).
var partNames = map[c.Part]string{c.PartElem: "element", c.PartKey: "key"}

func endpointText(e c.Endpoint) string {
	if e.Kind == model.PositionReceiver {
		return "recv"
	}
	return fmt.Sprintf("%s %d", map[model.PositionKind]string{model.PositionArg: "arg", model.PositionResult: "res"}[e.Kind], e.Index)
}

// callbackText prints a callback in the oracle file's columns: invoked input (and the method called on it)|later|
// passed per parameter (and where its results go).
func callbackText(cb c.Callback) string {
	var ps []string
	for _, p := range cb.Params {
		s := passNames[p.Kind]
		if p.From != nil {
			if name, ok := partNames[p.From.Part]; ok && p.Kind == c.PassValue {
				s = name
			}
			s += " from " + endpointText(*p.From)
		}
		if p.Derived {
			s += " derived"
		}
		if p.Kind == c.PassExternal {
			s += " " + p.Source.String()
		}
		ps = append(ps, s)
	}
	later := ""
	if cb.When.Later() {
		later = "later"
	}
	function := endpointText(cb.Function)
	if cb.Method != nil {
		function += " method " + cb.Method.String()
		if cb.Optional {
			function += " optional"
		}
	}
	passed := strings.Join(ps, ";")
	var rs []string
	for _, r := range cb.Results {
		to := "consumed"
		if r.To != nil {
			to = endpointText(*r.To)
		}
		rs = append(rs, to+" "+map[c.How]string{c.HowCopy: "copy", c.HowDerived: "derived", c.HowTransformed: "transformed"}[r.How])
	}
	if len(rs) > 0 {
		passed += " returns " + strings.Join(rs, ";")
	}
	return function + "|" + later + "|" + strings.TrimSpace(passed)
}

// Every callback of an old record has an oracle line read from the library source, and every oracle line is a
// callback of its callee, old or read again: what the invocation passes each parameter of the function it invokes.
func TestCallbackOracles(t *testing.T) {
	raw, err := os.ReadFile("testdata/callback_oracles.txt")
	require.NoError(t, err)
	want, oracles := map[string]string{}, map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.SplitN(line, "|", 5)
		require.Len(t, f, 5, line)
		require.NotEmpty(t, f[4], "%s: an oracle line cites the library lines", f[0])
		want[f[0]+"|"+f[1]] = strings.Join(f[1:4], "|")
		oracles[f[0]] = true
	}
	recs, err := Records()
	require.NoError(t, err)
	p, err := Load()
	require.NoError(t, err)
	got := map[string]string{}
	for i, e := range p.Entries {
		if e.Summary == nil {
			continue
		}
		old := !reread(recs[i])
		oracled := oracles[e.Callee.String()]
		if !old && !oracled {
			continue // a re-read record's callback is checked against its library's declaration by the validator
		}
		for _, cb := range e.Summary.Callbacks {
			text := callbackText(cb)
			key := e.Callee.String() + "|" + strings.SplitN(text, "|", 2)[0]
			_, dup := got[key]
			require.False(t, dup, "%s: one oracle line per callee and invoked input (and method)", key)
			got[key] = text
			if old {
				require.Contains(t, e.Summary.Invokes, cb.Function, "%s: the invoked input stays in Invokes until callbacks are read", e.Callee)
				require.Equal(t, c.StandardModule, e.Module, e.Callee.String())
			}
			require.False(t, e.Versions.IsZero(), "%s: a callback's rule names the versions it was read from", e.Callee)
		}
	}
	require.Equal(t, want, got)
}

// fmt's Sprint, Sprintf and Errorf call their operands' Format, Error, String and GoString under a deferred catchPanic
// (src/fmt/print.go handleMethods), so their rules catch: no invocation's raise leaves the call (no Unwinds). Every
// other callee of the ported rules with a callback before it returns lets the raise leave (sort.Slice's less,
// encoding/json.Unmarshal's UnmarshalJSON: neither recovers it).
func TestCatchingCallees(t *testing.T) {
	p, err := Load()
	require.NoError(t, err)
	catching := map[c.Callee]bool{c.Fn("fmt", "Sprint"): true, c.Fn("fmt", "Sprintf"): true, c.Fn("fmt", "Errorf"): true}
	got := map[c.Callee]bool{}
	for i := range p.Entries {
		e := &p.Entries[i]
		if e.Catches {
			got[e.Callee] = true
		}
		if e.Summary == nil {
			continue
		}
		for _, cb := range c.Raises(e).Callbacks {
			before := !cb.When.Later() && !cb.Awaited && cb.Rejects == nil
			require.Equal(t, before && !catching[e.Callee], cb.Unwinds, "%s", e.Callee)
		}
	}
	require.Equal(t, catching, got)
}

// The standard library's rule sets are ranges of its release versions: a lookup at a release inside the range a rule
// was read from finds the rule; one outside it of the same major line finds it too, said to be assumed; a version
// of another spelling is the typed miss.
func TestLookupAtToolchainVersion(t *testing.T) {
	p, err := Load()
	require.NoError(t, err)
	cat, err := c.New(p)
	require.NoError(t, err)
	walk := c.Fn("path/filepath", "Walk")
	for required, want := range map[string]struct{ found, assumed bool }{"go1.25.7": {true, false}, "go1.25.6": {true, true},
		"go1.26": {true, true}, "go1.22.0": {true, true}, "v1.25.7": {false, false}} {
		got := cat.LookupAt(walk, required)
		require.Equal(t, want.found, got.Missing == nil, required)
		require.Equal(t, want.found, len(got.Entries) == 1, required)
		require.Equal(t, want.assumed, got.Assumed != nil, required)
	}
	require.Len(t, cat.Lookup(walk), 1, "a lookup that states no version takes the callee's one set")
}
