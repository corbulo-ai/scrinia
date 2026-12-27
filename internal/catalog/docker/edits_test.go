package docker

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
)

// editsOf is what the rules read of words: the file, the one written, and each change; "-" for no call that changes settings.
func editsOf(words ...string) string {
	ws := make([]c.CommandWord, len(words))
	for i, w := range words {
		ws[i] = c.CommandWord{Text: w, Exact: !strings.Contains(w, "$"), One: true}
	}
	x, ok := c.ReadEdit(commands, ws)
	if !ok {
		return "-"
	}
	out := fmt.Sprintf("%s>%s", x.File.Text, x.Into.Text)
	for _, m := range x.More {
		out += "," + m.Text
	}
	if x.Copy != "" {
		out += " copy " + x.Copy
	}
	if x.Other {
		out += " bsd"
	}
	if x.Home != "" {
		out += " home of " + x.Home
	}
	if !x.Read {
		return out + " unread"
	}
	for _, e := range x.Edits {
		out += fmt.Sprintf(" %s=%s%s", e.Key, e.Value, e.Open)
	}
	return out
}

func TestReadEdit(t *testing.T) {
	t.Parallel()
	const set, two = `s/a = 1/a = 2/`, `s/b = 1/b = 2/`
	for want, words := range map[string][]string{
		"f.toml>f.toml a=2":               {"sed", "-i", set, "f.toml"},
		"f.toml>f.toml copy .bak a=2":     {"sed", "-i.bak", set, "f.toml"},
		"f.toml>f.toml copy .old a=2 b=2": {"sed", "--in-place=.old", "-e", set, "--expression=" + two, "f.toml"},
		"f.toml>f.toml bsd a=2":           {"sed", "-i", "", set, "f.toml"},
		"g.toml>g.toml bsd a=2":           {"sed", "-i", "", "-e", set, "g.toml"},
		"f.toml>f.toml copy .bak bsd a=2": {"sed", "-i", ".bak", set, "f.toml"},
		"f.toml>f.toml,g.toml a=2":        {"sed", "-Ei", set, "f.toml", "g.toml"},
		"f.toml>f.toml,g.yaml unread":     {"sed", "-i", set, "f.toml", "g.yaml"},
		"f.toml> a=2":                     {"/bin/sed", set, "f.toml"},
		"h.toml>h.toml unread":            {"sed", "-n", "-i", set, "h.toml"},
		"f.toml>f.toml unread":            {"sed", "-i", "s/1/2/", "f.toml"},
		"-":                               {"sed", set},
		"g.json> a.b=x":                   {"jq", "-r", `.a.b="x"`, "g.json"},
		"g.json> a=v b=[1] c=$V":          {"jq", "-rc", "--arg", "v", "v", "--argjson", "j", "[1]", "--argjson", "k", "$V", `.a=$v|.b=$j|.c=$k`, "g.json"},
		"g.json> unread":                  {"jq", ".a", "g.json"},
		"n.json> unread":                  {"jq", "-n", ".a=1", "n.json"},
		"f.toml>f.toml c.t=1s":            {"dasel", "put", "-t", "string", "-v", "1s", "-f", "f.toml", ".c.t"},
		"f.toml>o.toml c[0].t=1s":         {"dasel", "put", "-v=1s", "-f", "f.toml", "-o", "o.toml", "-s", "c.[0].t"},
		"d.toml>d.toml unread":            {"dasel", "put", "-v", "1s", "-f", "d.toml", "all().a"},
		"$H/config/client.toml>$H/config/client.toml chain-id=1":       {"evmd", "config", "set", "client", "chain-id", "1", "--home", "$H"},
		"config/app.toml>config/app.toml home of evmd api.enable=true": {"evmd", "config", "set", "app", "api.enable", "true", "-s"},
	} {
		require.Equal(t, want, editsOf(words...), strings.Join(words, " "))
	}
	require.Equal(t, "-", editsOf("jq", ".a=1"))
	require.Equal(t, "-", editsOf("evmd", "config", "get", "client", "chain-id", "1"))
	require.Equal(t, "-", editsOf("cat", "f.toml"))
}
