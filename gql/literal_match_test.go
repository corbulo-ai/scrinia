package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

const slackGo = `package app

import "net/http"

const base = "https://slack.com/api/"
const odd = "@Slack.Com*"

func Post(path string) error {
	if path == "chat.postMessage" {
		_, err := http.Get("https://SLACK.com/hook")
		return err
	}
	_, err := http.Get(base + path)
	return err
}

func Star() string { return "a*b" }
`

// TestLiteral_byPart: a text is found by a part of it wherever one is asked for, in the case given or in any; without a
// match it is the whole text, as before.
func TestLiteral_byPart(t *testing.T) {
	h := heldfixture.Hold(t, map[string]string{"go.mod": "module app\n\ngo 1.22\n", "app.go": slackGo})
	places := func(doc string) []string {
		t.Helper()
		var got struct {
			L struct {
				Complete bool
				Rows     []struct{ Place string }
			}
		}
		askHeld(t, h, `{ l: `+doc+` { complete rows { place } } }`, &got)
		require.True(t, got.L.Complete, doc)
		out := []string{}
		seen := map[string]bool{}
		for _, r := range got.L.Rows {
			if !seen[r.Place] {
				seen[r.Place] = true
				out = append(out, r.Place)
			}
		}
		return out
	}
	for doc, want := range map[string][]string{
		`ops(literal: "slack.com")`:                                             {},
		`ops(literal: "https://slack.com/api/")`:                                {"app.go:13"},
		`ops(literal: "slack.com", match: Contains)`:                            {"app.go:13"},
		`ops(literal: "slack.com", match: Contains, ignoreCase: true)`:          {"app.go:10", "app.go:13"},
		`ops(literal: "HTTPS://slack.com/hook", ignoreCase: true)`:              {"app.go:10"},
		`ops(literal: "https://slack", match: StartsWith)`:                      {"app.go:13"},
		`ops(literal: "/api/", match: EndsWith)`:                                {"app.go:13"},
		`ops(literal: "slack.com", match: Exact)`:                               {},
		`ops(literal: "slack*com", match: Contains)`:                            {}, // the text's own star
		`ops(literal: "*", match: Contains)`:                                    {"app.go:17"},
		`ops(literal: "slackxcom", match: Contains)`:                            {},
		`ops(literal: "slack.com", owner: "app.Star", match: Contains)`:         {},
		`ops(literal: "slack.com", owner: "app.Po", match: Contains)`:           {"app.go:13"},
		`uses(literal: "slack.com", match: Contains)`:                           {"app.go:13"},
		`uses(literal: "https://slack.com/api/")`:                               {"app.go:13"},
		`conditions(literal: "postmessage", match: Contains, ignoreCase: true)`: {"app.go:9"},
		`conditions(literal: "chat.postMessage")`:                               {"app.go:9"},
		`conditions(literal: "postMessage")`:                                    {},
		`fields(value: "slack.com", match: Contains)`:                           {"app.go:5"},
		`fields(value: "slack.com", match: Contains, ignoreCase: true)`:         {"app.go:5", "app.go:6"},
		`fields(value: "@Slack.Com*")`:                                          {"app.go:6"},
		`fields(value: "https://slack.com/api/", named: "base")`:                {"app.go:5"},
	} {
		require.ElementsMatch(t, want, places(doc), doc)
	}
	// a document of before, whose variables are single texts, is answered as before
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(t.Context(), gql.Config{Reader: h.Reader, Session: sess, Request: &gql.Request{Variables: []byte(`{"x": "https://slack.com/api/", "y": "chat.postMessage"}`)}},
		`query q($x: String, $y: String) { ops(literal: $x) { total } uses(literal: $x) { total } fields(value: $x) { total } conditions(literal: $y) { total } }`, gql.JSON)
	require.NoError(t, err)
	require.JSONEq(t, `{"data": {"ops": {"total": 1}, "uses": {"total": 1}, "fields": {"total": 1}, "conditions": {"total": 1}}}`, out)
	// a name by a part and the whole text, which one match can't say: one answer within the other
	var in struct{ Ops struct{ Answer string } }
	askGQL(t.Context(), t, h.Reader, sess, `{ ops(owner: "Po", op: [Literal]) { answer } }`, &in)
	require.NotEmpty(t, in.Ops.Answer)
	for text, n := range map[string]int{"https://slack.com/api/": 1, "slack.com": 0} {
		var got struct{ Ops struct{ Total int } }
		askGQL(t.Context(), t, h.Reader, sess, `{ ops(within: "`+in.Ops.Answer+`", literal: "`+text+`") { total } }`, &got)
		require.Equal(t, n, got.Ops.Total, text)
	}
	for doc, says := range map[string]string{
		`{ ops(op: [Call], match: Contains) { total } }`:       "none is given; it goes with callee, field, literal, owner",
		`{ uses(name: "base", ignoreCase: true) { total } }`:   "ignoreCase is about literal",
		`{ ops(callee: "Get", ignoreCase: true) { total } }`:   "ignoreCase is about literal, and none is given",
		`{ fields(kind: [Constant], match: Exact) { total } }`: "it goes with named, of, value",
	} {
		sess, err := gql.OpenSession("")
		require.NoError(t, err)
		out, err := gql.Run(t.Context(), gql.Config{Reader: h.Reader, Session: sess}, doc, gql.JSON)
		if err != nil {
			out += err.Error()
		}
		require.Contains(t, out, says, doc)
	}
}
