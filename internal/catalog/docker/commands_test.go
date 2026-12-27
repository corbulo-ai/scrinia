package docker

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog"
)

// TestCommands: what each command makes, by the rules' own documentation (go help build), for a command run in some
// directory. A word between question marks is one the shell replaces a part of.
func TestCommands(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		line string
		want []catalog.CommandFile
		dir  string
	}{
		{"go build -trimpath -ldflags -s -o /bin/ ./cmd/api ./cmd/worker", []catalog.CommandFile{{To: "/bin/api", From: "./cmd/api"}, {To: "/bin/worker", From: "./cmd/worker"}}, ""},
		{"go build -o=/bin/x ./cmd/api", []catalog.CommandFile{{To: "/bin/x", From: "./cmd/api"}}, ""},
		{"go build --o out ./cmd/a ./cmd/b", []catalog.CommandFile{{To: "out/a", From: "./cmd/a"}, {To: "out/b", From: "./cmd/b"}}, ""},
		{"go build -C sub -o x", []catalog.CommandFile{{To: "x", From: "."}}, "sub"},
		{"go build ./cmd/api", []catalog.CommandFile{{To: "api", From: "./cmd/api"}}, ""},
		{"go build", []catalog.CommandFile{{To: "./", From: ""}}, ""},
		{"go build -o x main.go other.go", []catalog.CommandFile{{To: "x", From: "main.go"}}, ""},
		{"go build cmd/main.go", []catalog.CommandFile{{To: "main", From: "cmd/main.go"}}, ""},
		{"go build -o /bin/ ./...", []catalog.CommandFile{{To: "/bin/", From: ""}}, ""},
		{"go build -o /bin/ ./api/v2", []catalog.CommandFile{{To: "/bin/", From: ""}}, ""},
		{"go build -o x example.com/m/cmd/api", []catalog.CommandFile{{To: "x", From: ""}}, ""},
		{"go build -o ?/bin/$N? ?./cmd/$N?", []catalog.CommandFile{{To: "/bin/$N", From: ""}}, ""},
		{"cp -r a b /srv/c", []catalog.CommandFile{{To: "/srv/c", From: ""}}, ""},
		{"cp -t / other/api", []catalog.CommandFile{{To: "/", From: ""}}, ""},
		{"install -Dt /bin a", []catalog.CommandFile{{To: "/bin/", From: ""}}, ""},
		{"mv --target-directory=/x/ a", []catalog.CommandFile{{To: "/x/", From: ""}}, ""},
		{"install -d /a /b", nil, ""},
		{"tee -a out /a", []catalog.CommandFile{{To: "out", From: ""}, {To: "/a", From: ""}}, ""},
		{"rm -rf /a ?/lists/*? ?$X?", []catalog.CommandFile{{To: "/a", From: ""}, {To: "/lists/", From: ""}, {To: "$X", From: ""}}, ""},
		{"apt-get install x", nil, ""},
	} {
		var ws []catalog.CommandWord
		for _, w := range strings.Fields(tc.line) {
			text := strings.Trim(w, "?")
			ws = append(ws, catalog.CommandWord{Text: text, Exact: text == w})
		}
		got, ok := catalog.ReadCommand(commands, ws)
		require.True(t, ok, tc.line)
		require.Equal(t, catalog.Command{Dir: tc.dir, Files: tc.want}, got, tc.line)
	}
	_, ok := catalog.ReadCommand(commands, []catalog.CommandWord{{Text: "go", Exact: true}, {Text: "generate", Exact: true}})
	require.False(t, ok)
}

// TestCommands_keeps: which calls write nothing, and which may: those with a flag that names a file or runs a command, a
// script that does, and a word that is not known. By the manuals of GNU coreutils, findutils, sed and git, and as GNU
// sed 4.8 and sort run them.
func TestCommands_keeps(t *testing.T) {
	t.Parallel()
	for line, keeps := range map[string]bool{
		"sort -u a": true, "sort -k 2 a": true, "sort -o x a": false, "sort -uo x a": false, "sort a --output=x": false, "sort a --outp x": false,
		"sort ?$F?": false, "sort ?*.txt?": false, "sort ?a/*.txt?": true, "sort ?a/$F?": false, "sort -": true, "sort -- a": true,
		"find . -name x -print": true, "find . -delete": false, "find a -exec rm {} +": false, "find a -fprintf x %p": false, "find ?$D?": false,
		"git log --oneline -1": true, "git log --output=x": false, "git log --out x": false, "git describe ?$X?": true, "git fetch --tags": true,
		"which go": true, "command -v go": true, "command go build": false,
		// scripts
		"sed s/a/b/ x": true, "sed -n -E s,a,b,gp x": true, "sed -ne /a/p x": true, "sed -es/a/b/2;1,$d x": true, "sed --expression=s/a/b/ x": true,
		"sed --expression p x": true, "sed 1!d x": true, "sed /a/,/b/d x": true, "sed s/[[:space:]]*$// x": true, "sed s/a/\\/w/ x": true,
		"sed s/a/b/w x": false, "sed s/a/b/gw x": false, "sed s/a/b/e x": false, "sed s/a/b/;w x": false, "sed 1w x": false, "sed 1e x": false,
		"sed e x": false, "sed s/[/]w x": false, "sed s/[\\/]/a/ x": false, "sed s/a/b x": false, "sed sxaxbxw x": false, "sed y/a/b/ x": false,
		"sed -i s/a/b/ x": false, "sed -ni p x": false, "sed --in-pl p x": false, "sed p x -i": false, "sed -f a x": false, "sed -e p -e w x": false,
		"sed ?s/$A/b/? x": false, "sed p ?$F?": false, "sed": false, "sed -e": false, "sed s/a/b/}w x": false, "sed 1,w x": false, "sed s/[a/b/ x": false,
	} {
		var ws []catalog.CommandWord
		for _, w := range strings.Fields(line) {
			text := strings.Trim(w, "?")
			ws = append(ws, catalog.CommandWord{Text: text, Exact: text == w})
		}
		got, ok := catalog.ReadCommand(commands, ws)
		require.Equal(t, keeps, ok, line)
		require.Equal(t, catalog.Command{}, got, line)
	}
}

// TestCommands_make: what a call of make runs, by the options of GNU make manual §9.8; one that is not exact is not read.
func TestCommands_make(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]catalog.Command{
		"make":                   {Runs: &catalog.CommandRun{Exact: true}},
		"make -j4 a N=1":         {Runs: &catalog.CommandRun{Args: []string{"-j", "a", "N=1"}, Exact: true}},
		"make -j 4 a":            {Runs: &catalog.CommandRun{Args: []string{"-j", "a"}, Exact: true}},
		"make -j a":              {Runs: &catalog.CommandRun{Args: []string{"-j", "a"}, Exact: true}},
		"make --jobs=4 -sk a":    {Runs: &catalog.CommandRun{Args: []string{"-j", "a"}, Exact: true}},
		"make 4":                 {Runs: &catalog.CommandRun{Args: []string{"4"}, Exact: true}},
		"make -C sub -f b.mk a":  {Dir: "sub", Runs: &catalog.CommandRun{File: "b.mk", Args: []string{"a"}, Exact: true}},
		"make -Csub -fb.mk a":    {Dir: "sub", Runs: &catalog.CommandRun{File: "b.mk", Args: []string{"a"}, Exact: true}},
		"make -f a.mk -f b.mk":   {Runs: &catalog.CommandRun{File: "b.mk"}},
		"make -n a":              {Runs: &catalog.CommandRun{Args: []string{"a"}}},
		"make -t a":              {Runs: &catalog.CommandRun{Args: []string{"a"}}},
		"make -sn a":             {Runs: &catalog.CommandRun{Args: []string{"a"}}},
		"make -e a":              {Runs: &catalog.CommandRun{Args: []string{"a"}}},
		"make --directory=sub a": {Runs: &catalog.CommandRun{Args: []string{"a"}}},
		"make ?$T?":              {Runs: &catalog.CommandRun{Args: []string{"$T"}}},
	} {
		var ws []catalog.CommandWord
		for _, w := range strings.Fields(line) {
			text := strings.Trim(w, "?")
			ws = append(ws, catalog.CommandWord{Text: text, Exact: text == w})
		}
		got, ok := catalog.ReadCommand(commands, ws)
		require.True(t, ok, line)
		require.Equal(t, want, got, line)
	}
}

// TestCommands_adds: the paths a command makes only where there is none (POSIX mkdir, touch).
func TestCommands_adds(t *testing.T) {
	t.Parallel()
	for line, want := range map[string][]string{"mkdir -p /a b": {"/a", "b"}, "touch x": {"x"}, "install -d /a": {"/a"}, "install a /b": nil, "chmod +x a": nil} {
		var ws []catalog.CommandWord
		for _, w := range strings.Fields(line) {
			ws = append(ws, catalog.CommandWord{Text: w, Exact: true})
		}
		var got []string
		for _, w := range catalog.Added(commands, ws) {
			got = append(got, w.Text)
		}
		require.Equal(t, want, got, line)
	}
}
