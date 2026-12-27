package settingedit

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSed(t *testing.T) {
	t.Parallel()
	for script, want := range map[string]Edit{
		`s/timeout_commit = "5s"/timeout_commit = "1s"/g`:          {Key: "timeout_commit", Part: End, Asks: true, Was: "5s", Value: "1s"},
		`s/^timeout_commit = "5s"/timeout_commit = "1s"/`:          {Key: "timeout_commit", Part: Name, Asks: true, Was: "5s", Value: "1s"},
		`s/^timeout_commit = .*/timeout_commit = "1s"/`:            {Key: "timeout_commit", Part: Name, Value: "1s"},
		`s/^timeout_commit *=.*$/timeout_commit = "1s"/;`:          {Key: "timeout_commit", Part: Name, Value: "1s"},
		`s/timeout_commit\s*=\s*".*"/timeout_commit = "1s"/`:       {Key: "timeout_commit", Part: End, Value: "1s"},
		`s/timeout_commit = "[^"]*"/timeout_commit = "1s"/`:        {Key: "timeout_commit", Part: End, Value: "1s"},
		`s|laddr = "tcp://127.0.0.1:1"|laddr = "tcp://0.0.0.0:1"|`: {Key: "laddr", Part: End, Asks: true, Was: "tcp://127.0.0.1:1", Value: "tcp://0.0.0.0:1"},
		`s/laddr = "tcp:\/\/.*:1"/laddr = "tcp:\/\/0.0.0.0:1"/`:    {Key: "laddr", Part: End, Asks: true, Was: "tcp://.*:1", Value: "tcp://0.0.0.0:1"},
		`s/enable = false/enable = true/`:                          {Key: "enable", Part: End, Asks: true, Was: "false", Value: "true"},
		`s/seeds = "a"/seeds = ""/`:                                {Key: "seeds", Part: End, Asks: true, Was: "a", Value: ""},
		`s/seeds = ""/seeds = "a\&b"/`:                             {Key: "seeds", Part: End, Asks: true, Was: "", Value: "a&b"},
	} {
		got, ok := Sed(script, false, FormSections)
		require.True(t, ok, script)
		require.Equal(t, []Edit{want}, got, script)
	}
	got, ok := Sed("s/a = 1/a = 2/; s/b = 1/b = 2/\ns/c = 1/c = 2/", false, FormSections)
	require.True(t, ok)
	require.Len(t, got, 3)
	got, ok = Sed(`s/"voting_period": "172800s",/"voting_period": "30s",/`, false, FormQuoted)
	require.True(t, ok)
	require.Equal(t, []Edit{{Key: "voting_period", Part: Name, Asks: true, Was: "172800s", Value: "30s"}}, got)
	got, ok = Sed(`s/^PORT=.*/PORT=/`, false, FormFlat)
	require.True(t, ok)
	require.Equal(t, []Edit{{Key: "PORT"}}, got)
	got, ok = Sed(`s/^  port:\s+.*$/  port: 80/`, true, FormIndented)
	require.True(t, ok)
	require.Equal(t, []Edit{{Key: "port", Part: Name, Value: "80"}}, got)
}

func TestSed_notRead(t *testing.T) {
	t.Parallel()
	for _, script := range []string{
		`s/127.0.0.1/0.0.0.0/`, `/a/s/b = 1/b = 2/`, `s/\(a = \)1/\12/`, `s/a = 1/b = 2/`, `s/a = 1/a = &/`, `s/a = 1/a = 2/p`, `s/a = 1/a = 2/2`, `s/a = 1/a = 2/I`,
		`s/a = 1/a = 2\nb = 3/`, `d`, `s/a = "1/a = "2/`, `s/^a = /a = 1/`, `s/a = 1/a = 2`, ``, `s/a = 1/a = 2/; d`, `s/.*= 1/x = 2/`, `s/# a = 1/a = 1/`, `s/a = 1/a = 2 # b/`, `s/[ab] = 1/a = 2/`,
	} {
		got, ok := Sed(script, false, FormSections)
		require.False(t, ok, "%s: %v", script, got)
	}
	_, ok := Sed(`s/(a|b) = 1/a = 2/`, true, FormSections)
	require.False(t, ok)
	_, ok = Sed(`s/voting_period": "1"/voting_period": "2"/`, false, FormQuoted) // the end of a name: expedited_voting_period has it too
	require.False(t, ok)
}

func TestJQ(t *testing.T) {
	t.Parallel()
	of := func(name string) (Variable, bool) {
		v, ok := map[string]Variable{"a": {Text: "x"}, "j": {Text: "[1]", JSON: true}, "s": {Text: `"q"`, JSON: true}, "o": {Open: "$V decides it"}}[name]
		return v, ok
	}
	for filter, want := range map[string][]Edit{
		`.app_state["gov"]["params"]["min_deposit"][0]["denom"]="atest"`: {{Key: "app_state.gov.params.min_deposit[0].denom", Value: "atest"}},
		`.a.b = 1 | .c |= "x y"`:                            {{Key: "a.b", Value: "1"}, {Key: "c", Value: "x y"}},
		`.a=[{contract_owner:1,"d":"e",on:true}]`:           {{Key: "a", Value: `[{"contract_owner":1,"d":"e","on":true}]`}},
		`.["a-b"].c = null`:                                 {{Key: "a-b.c", Value: "null"}},
		`."a" = {}`:                                         {{Key: "a", Value: "{}"}},
		`.a = $a | .b = $j | .c = [$a] | .d = $s | .e = $o`: {{Key: "a", Value: "x"}, {Key: "b", Value: "[1]"}, {Key: "c", Value: `["x"]`}, {Key: "d", Value: "q"}, {Key: "e", Open: "$V decides it"}},
		`.a += [1] | .b = 2`:                                {{Key: "a", Open: "what += makes of it"}, {Key: "b", Value: "2"}},
		`.a = (.b | tostring) | .c = 1`:                     {{Key: "a", Open: "what the filter works out"}, {Key: "c", Value: "1"}},
		`.a = .b`:                                           {{Key: "a", Open: "what the filter works out"}},
		`.a = "\(.b)"`:                                      {{Key: "a", Open: "what the filter works out"}},
		`del(.a, .b[1])`:                                    {{Key: "a", Removes: true}, {Key: "b[1]", Removes: true}},
	} {
		got, ok := JQ(filter, of)
		require.True(t, ok, filter)
		require.Equal(t, want, got, filter)
	}
	for _, filter := range []string{`.a`, `.`, `.a | .b = 1`, `.a = 1, .b = 2`, `.a[] = 1`, `.a == 1`, `.a? = 1`, `if .a then .b = 1 else . end`, `.a = 1 |`, `.. = 1`, `.a = "x`, `. = 1`, ``, `.a = 1 as $x | .b = 2`, `.a = if .c then 1 | 2 else 3 end | .b = 1`} {
		got, ok := JQ(filter, of)
		require.False(t, ok, "%s: %v", filter, got)
	}
}

// TestGrowth: a text ten times as long is read in about ten times the allocations.
func TestGrowth(t *testing.T) {
	long := func(one string, n int) string {
		s := one
		for range n - 1 {
			s += " | " + one
		}
		return s
	}
	for _, one := range []string{`.a.b = [1,{x:"y"}]`, `.a = (.b | f(1))`} {
		read := func(n int) float64 {
			filter := long(one, n)
			return testing.AllocsPerRun(1, func() { _, _ = JQ(filter, nil) })
		}
		require.InDelta(t, 10, read(2000)/read(200), 3, one)
	}
}
