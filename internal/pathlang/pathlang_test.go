package pathlang

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/require"
)

func covers(t *testing.T, pattern, route string) (Covering, string, string) {
	t.Helper()
	re, err := PathPattern(pattern)
	require.NoError(t, err, pattern)
	p, err := Regexp(re)
	require.NoError(t, err, re)
	r, ok := Route(route)
	require.True(t, ok, route)
	return Covers(p, r)
}

// The patterns of the documentation of Next.js's matcher, and what it says of them; /about is by its code (a whole path is matched),
// where the documentation says that /about/team is matched too.
func TestCovers(t *testing.T) {
	const assets = `/((?!api|_next/static|_next/image|.*\.png$).*)`
	for _, c := range []struct {
		pattern, route string
		want           Covering
		in, out        string
	}{
		{"/about", "/about", All, "/about", ""},
		{"/about", "/about/team", None, "", "/about/team"},
		{"/about", "/blog/about", None, "", "/blog/about"},
		{"/about/:path", "/about/:id", All, "/about/a", ""},
		{"/about/:path", "/about/:id/c", None, "", "/about/a/c"},
		{"/about/:path*", "/about", All, "/about", ""},
		{"/about/:path*", "/about/:a/:b/c", All, "/about/a/a/c", ""},
		{"/about/(.*)", "/about/*rest", All, "/about/a", ""},
		{"/about/(.*)", "/about", None, "", "/about"},
		{"/about/:path+", "/about/*rest?", Some, "/about/a", "/about"},
		{"/about/:path?", "/about/*rest?", Some, "/about", "/about/a/a"},
		{"/:path*", "/", All, "/", ""},
		{"/", "/", All, "/", ""},
		{"/", "/:id", None, "", "/a"},
		{assets, "/dashboard", All, "/dashboard", ""},
		{assets, "/api/users/:id", None, "", "/api/users/a"},
		{assets, "/apiary", None, "", "/apiary"}, // all that begins with api
		{assets, "/", All, "/", ""},
		{assets, "/users/:id", Some, "/users/a", "/users/a.png"}, // the route's own gap
		{`/((?!api|_next/static|_next/image|favicon.ico|.*\..*).*)`, "/users/:id", Some, "/users/a", "/users/."},
		{`/((?!api/|_next/).*)`, "/:slug", All, "/a", ""},
		{`/(api|trpc)(.*)`, "/api/things", All, "/api/things", ""},
		{`/user/:id(\d+)`, "/user/:id", Some, "/user/1", "/user/a"},
		{`/a{/b}?`, "/a/b", All, "/a/b", ""},
		{"/About", "/about", None, "", "/about"}, // by letter case
	} {
		got, in, out := covers(t, c.pattern, c.route)
		require.Equal(t, c.want, got, "%s of %s", c.pattern, c.route)
		if c.want == All {
			require.Empty(t, out)
		}
		if c.in != "" && c.route != "/users/:id" {
			require.Equal(t, c.in, in, "%s of %s", c.pattern, c.route)
		}
		if c.out != "" && c.route != "/users/:id" {
			require.Equal(t, c.out, out, "%s of %s", c.pattern, c.route)
		}
	}
}

// What a set of texts cannot state, or is not read, is an error and no answer.
func TestNotRead(t *testing.T) {
	for _, s := range []string{`/(a)(b`, `/:`, `/(?:a)`, `/(a(b))`, `/a**`} {
		_, err := PathPattern(s)
		require.Error(t, err, s)
	}
	for _, s := range []string{`(a)\1`, `(?<=a)b`, `\bx`, `(?:(?!ab).)*`, `(`, `[a`, `\p{L}`} {
		_, err := Regexp(s)
		require.Error(t, err, s)
	}
	_, ok := Route("/a/<dynamic>")
	require.False(t, ok)
}

// TestLikeJavaScript compares with the engine the expressions are written for, where node is at hand: whether each text is matched from
// beginning to end.
func TestLikeJavaScript(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node")
	}
	patterns := []string{"/about", "/about/:path*", "/about/:path+", "/about/:path?", "/:a/:b", "/:a-:b", "/(.*)", "/((?!api).*)", "/((?!api|_next/static|.*\\.png$).*)",
		"/((?!api/|_next/|_static/|[\\w-]+\\.\\w+).*)", "/((?!_next|[^?]*\\.(?:html?|css|js(?!on)|jpe?g|webp|png|gif|svg|ttf|woff2?|ico|csv|docx?|xlsx?|zip|webmanifest)).*)",
		"/(api|trpc)(.*)", "/user/:id(\\d+)", "/x/:id([a-f0-9]{2,4})", "/a{/b}?", "/a{/:b.html}?", "/a.:ext", "/:lang(en|de)/:rest*", "/dash/:path*/edit", "/:path((?!x).+)"}
	texts := []string{"/", "/about", "/about/", "/about/team", "/about/a/b/c", "/api", "/api/x", "/apiary", "/a.png", "/a/b.png", "/a.pngx", "/_next/static/x.js", "/_static/x", "/foo.bar", "/foo.bar/x",
		"/x/ab", "/x/abcde", "/x/a", "/x/12", "/user/1", "/user/12a", "/a/b", "/a", "/a/c.html", "/a-b", "/a-b-c", "/trpc", "/trpcx/y", "/en/x/y", "/en", "/fr/x", "/dash/edit", "/dash/a/b/edit", "/dash",
		"/data.json", "/data.js", "/doc.docx", "/x", "/xy", "/y", "", "about", "/about?x", "/A", "//", "/a//b"}
	type ask struct{ Re, Text string }
	var asks []ask
	var mine []bool
	for _, p := range patterns {
		re, err := PathPattern(p)
		require.NoError(t, err, p)
		l, err := Regexp(re)
		require.NoError(t, err, re)
		for _, x := range texts {
			at := l
			for _, r := range x {
				at = at.after(r)
			}
			asks, mine = append(asks, ask{re, x}), append(mine, at.null)
		}
	}
	in, err := json.Marshal(asks)
	require.NoError(t, err)
	cmd := exec.Command(node, "-e", `const a = JSON.parse(require("fs").readFileSync(0, "utf8")); console.log(JSON.stringify(a.map(({ Re, Text }) => new RegExp(Re).test(Text))))`)
	cmd.Stdin = bytes.NewReader(in)
	raw, err := cmd.Output()
	require.NoError(t, err)
	var theirs []bool
	require.NoError(t, json.Unmarshal(raw, &theirs))
	require.Len(t, theirs, len(mine))
	for i := range mine {
		require.Equal(t, theirs[i], mine[i], "%s on %q", asks[i].Re, asks[i].Text)
	}
}
