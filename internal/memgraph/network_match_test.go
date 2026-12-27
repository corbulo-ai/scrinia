package memgraph

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestURLTemplateMatcher (url-template-matcher): the normaliser and the matcher of the network run, written from the
// route syntaxes of chi ({id}, {id:regexp}, *), net/http 1.22 ({id}, {rest...}), express/gin/echo (:id, *name),
// Flask (<id>, <int:id>, <path:rest>), Starlette/FastAPI ({id}, {rest:path}) and the URL forms a client writes.
func TestURLTemplateMatcher(t *testing.T) {
	t.Parallel()
	type tok struct {
		text  string
		value bool
	}
	c := func(text string) tok { return tok{text: text} }
	v := tok{value: true}
	ex := newExprArena()
	shape := func(ts []tok) texpr {
		var parts []texpr
		for _, t := range ts {
			if t.value {
				parts = append(parts, valueText)
				continue
			}
			parts = append(parts, ex.lit(t.text))
		}
		return ex.cat(parts...)
	}
	tests := []struct {
		name   string
		call   []tok
		route  string
		suffix bool
		want   model.MatchForm
	}{
		{"constant equal", []tok{c("/users/me")}, "/users/me", false, model.MatchConstant},
		{"constant differs", []tok{c("/users/me")}, "/users/you", true, model.MatchInvalid},
		{"brace parameter", []tok{c("/users/"), v}, "/users/{id}", false, model.MatchTemplate},
		{"brace parameter with a pattern", []tok{c("/users/"), v}, "/users/{id:[0-9]+}", false, model.MatchTemplate},
		{"colon parameter", []tok{c("/orders/"), v}, "/orders/:id", false, model.MatchTemplate},
		{"constant at a parameter", []tok{c("/users/42")}, "/users/{id}", false, model.MatchTemplate},
		{"a value at a constant segment is no match", []tok{c("/users/"), v}, "/users/me", true, model.MatchInvalid},
		{"one segment more", []tok{c("/users/"), v, c("/orders")}, "/users/{id}", false, model.MatchInvalid},
		{"star catch-all", []tok{c("/static/css/"), v}, "/static/*", false, model.MatchTemplate},
		{"brace catch-all", []tok{c("/files/a/b/c")}, "/files/{path...}", false, model.MatchTemplate},
		{"double-star catch-all", []tok{c("/files/a/b")}, "/files/**", false, model.MatchTemplate},
		{"named star catch-all", []tok{c("/assets/x.css")}, "/assets/*filepath", false, model.MatchTemplate},
		{"angle parameter", []tok{c("/users/"), v}, "/users/<id>", false, model.MatchTemplate},
		{"angle parameter with a converter", []tok{c("/users/42")}, "/users/<int:id>", false, model.MatchTemplate},
		{"angle parameter is one segment", []tok{c("/users/"), v, c("/orders")}, "/users/<id>", false, model.MatchInvalid},
		{"angle path converter catch-all", []tok{c("/files/a/b/c")}, "/files/<path:rest>", false, model.MatchTemplate},
		{"brace path converter catch-all", []tok{c("/files/a/b/c")}, "/files/{rest:path}", false, model.MatchTemplate},
		{"trailing slash not compared", []tok{c("/users/")}, "/users", false, model.MatchConstant},
		{"trailing slash on the route", []tok{c("/users")}, "/users/", false, model.MatchConstant},
		{"scheme and host dropped", []tok{c("https://api.example.com/users/"), v}, "/users/{id}", false, model.MatchTemplate},
		{"a base value before the path dropped", []tok{v, c("/users/"), v}, "/users/{id}", false, model.MatchTemplate},
		{"query and fragment dropped", []tok{c("/search?q="), v}, "/search", false, model.MatchConstant},
		{"a value inside a segment", []tok{c("/files/"), v, c(".json")}, "/files/{name}", false, model.MatchTemplate},
		{"root", []tok{c("http://h")}, "/", false, model.MatchConstant},
		{"suffix of a longer constant path", []tok{c("/projects/p1/users/7")}, "/users/{id}", true, model.MatchSuffix},
		{"suffix not asked", []tok{c("/projects/p1/users/7")}, "/users/{id}", false, model.MatchInvalid},
		{"no suffix of a path holding a value", []tok{c("/projects/"), v, c("/users/7")}, "/users/{id}", true, model.MatchInvalid},
		{"dynamic prefix: its constant end", []tok{c("/v1/x")}, "<dynamic>/x", true, model.MatchSuffix},
		{"dynamic prefix never from the start", []tok{c("/x")}, "<dynamic>/x", false, model.MatchInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, matchShape(ex, shape(tt.call), routePath(tt.route), tt.suffix))
		})
	}
	require.False(t, hasConstantPath(ex, shape([]tok{v, c("/"), v})), "a path of values only has no constant segment")
	require.False(t, hasConstantPath(ex, shape([]tok{v})))
	require.True(t, hasConstantPath(ex, shape([]tok{c("http://h")})), "the root")
	require.True(t, hasConstantPath(ex, shape([]tok{v, c("/users/"), v})))
	// n branches each appending one of two parts are one template, n values long: never 2^n texts
	seg := ex.join(ex.lit("/x"), ex.lit("/y"))
	require.Equal(t, ex.cat(ex.lit("/"), valueText), seg)
	parts := []texpr{ex.lit("/orders")}
	params := "/orders"
	for i := 0; i < 40; i++ {
		parts = append(parts, seg)
		params += "/:p" + strconv.Itoa(i)
	}
	require.Equal(t, model.MatchTemplate, matchShape(ex, ex.cat(parts...), routePath(params), false))
	require.Equal(t, model.MatchInvalid, matchShape(ex, ex.cat(parts...), routePath("/orders/:id"), false))
	for text, want := range map[string]model.RequestMethod{"DELETE": model.MethodDelete, "put": model.MethodPut, "get": model.MethodGet} {
		m, ok := methodNamed(text)
		require.True(t, ok, text)
		require.Equal(t, want, m)
	}
	_, ok := methodNamed("FETCH")
	require.False(t, ok)
	require.True(t, methodMatches(model.MethodAny, model.MethodPost))
	require.True(t, methodMatches(model.MethodGet, model.MethodAny))
	require.False(t, methodMatches(model.MethodGet, model.MethodPost))
}

// TestJoin (text templates): the ways a text is made joined into one template, segment by segment.
func TestJoin(t *testing.T) {
	t.Parallel()
	ex := newExprArena()
	l, v := ex.lit, valueText
	h := ex.hole(7, 3, "")
	tests := []struct {
		name string
		ways []texpr
		want texpr
	}{
		{"no way", nil, noWay},
		{"one way", []texpr{l("/a")}, l("/a")},
		{"equal ways kept once", []texpr{l("/a"), l("/a"), noWay}, l("/a")},
		{"the differing segment a value", []texpr{l("/v1/kv/a"), l("/v1/kv/b")}, ex.cat(l("/v1/kv/"), v)},
		{"each differing segment a value", []texpr{l("/v1/kv/a"), l("/v1/sys/a"), l("/v1/kv/b")}, ex.cat(l("/v1/"), v, l("/"), v)},
		{"a hole shared by all kept", []texpr{ex.cat(l("/a/"), h), ex.cat(l("/b/"), h)}, ex.cat(l("/"), v, l("/"), h)},
		{"a hole and a text a value", []texpr{ex.cat(l("/a/"), h), l("/a/x")}, ex.cat(l("/a/"), v)},
		{"different lengths: shared head and tail, one value between", []texpr{l("/a/x/z"), l("/a/y/w/z")}, ex.cat(l("/a/"), v, l("/z"))},
		{"a value alone gives way to a known way", []texpr{v, ex.cat(l("/a/"), h)}, ex.cat(l("/a/"), h)},
		{"a value alone gives way to the empty text", []texpr{v, emptyText}, emptyText},
		{"a value alone is the value when it is the only way", []texpr{v, noWay}, v},
		{"a base value and a path", []texpr{ex.cat(v, l("/users")), l("https://h/users")}, ex.cat(v, l("/users"))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, ex.join(tt.ways...))
		})
	}
}
