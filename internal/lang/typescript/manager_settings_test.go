package typescript

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang/npm"
)

// TestReadNpmrc: of a .npmrc only the settings that change which scripts run are kept, by name and line; of a token nothing is.
// A file that may state one in a way that is not read has no row.
func TestReadNpmrc(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ text, want string }{
		{"", ":0"},
		{"registry=https://r.example/\n//r.example/:_authToken=script-shell\n@a:registry=x\nnpm_abc123\n", ":0"},
		{"\r\n# script-shell=/x\r\nscript-shell = /x\r\n", ":0 script-shell:3"},
		{"ignoreScripts=true ; why\nnode_options=-r x\nworkspace[]=a", ":0 ignore-scripts:1 node-options:2 workspace:3"},
		{"ignore-scripts = false\nenable-pre-post-scripts=false\n", ":0 enable-pre-post-scripts:2"},
		{"ignore-scripts", ":0 ignore-scripts:1"},
		{"a=b\n[more]\nscript-shell=/x\n", ""},
		{"\"script-shell\"=/x\n", ""},
		{"scr\\ipt-shell=/x\n", ""},
		{"${NAME}=/x\n", ""},
		{"\ufeffscript-shell=/x\n", ""},
	} {
		var got []string
		for _, s := range readNpmrc("a/.npmrc", []byte(c.text)) {
			require.Equal(t, "a/.npmrc", s.file)
			require.Empty(t, s.value)
			got = append(got, fmt.Sprintf("%s:%d", s.name, s.line))
		}
		require.Equal(t, c.want, strings.Join(got, " "), "%q", c.text)
	}
}

// TestLockManager: yarn.lock tells which yarn wrote it, and no other lock file, nor one that says neither, tells a client.
func TestLockManager(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, text, want string }{
		{"yarn.lock", "# yarn lockfile v1\n\n\na@^1:\n  version \"1.0.0\"\n", "yarn@1"},
		{"yarn.lock", "__metadata:\n  version: 8\n\n\"a@npm:^1\":\n  version: 1.0.0\n", "yarn@2"},
		{"yarn.lock", "", ""},
		{"package-lock.json", "{\"lockfileVersion\": 3, \"packages\": {}}", ""},
	} {
		got := ""
		for _, s := range lockManager(npm.ReadLockfile(c.name, []byte(c.text)), []byte(c.text)) {
			require.Equal(t, managerField, s.name)
			got += s.value
		}
		require.Equal(t, c.want, got, c.text)
	}
}

// TestReadRegistries: where packages go, and the variable of a token, never a token.
func TestReadRegistries(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ text, want string }{
		{"", ""},
		{"registry=https://u:p@r.example/\n; registry=x\n@a:registry = \"https://a.example\"\n", "registry=https://r.example/:1 @a:registry=https://a.example:3"},
		{"//r.example/:_authToken=${NPM_TOKEN}\n//s.example/:_authToken=npm_abc123\n//t.example/:_password=x${T}\n//t.example/:username=me", "//r.example/:_authToken=NPM_TOKEN:1 //s.example/:_authToken=:2 //t.example/:_password=:3"},
		{"//r.example/:_authToken npm_abc123\n//s.example/:_password\tx\nregistry=https://r.example/", "registry=https://r.example/:3"},
		{"[more]\nregistry=x", ""},
	} {
		var got []string
		for _, s := range readRegistries("a/.npmrc", []byte(c.text)) {
			got = append(got, fmt.Sprintf("%s=%s:%d", s.name, s.value, s.line))
		}
		require.Equal(t, c.want, strings.Join(got, " "), "%q", c.text)
	}
}

// TestReadNpmrc_partly: what npm takes for settings of a file with a line that is not read is a row, and none of the rows says that the file was read
// to its end. By npm's own reading: a key below a [section] belongs to the section, one above it is a setting, and one after a name in quotes,
// with an escape or with a variable is a setting too.
func TestReadNpmrc_partly(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ text, scripts, registries string }{
		{"ignore-scripts=true\nregistry=https://r.example/\n[more]\nscript-shell=/x\n@a:registry=https://a.example/\n", "ignore-scripts:1", "registry:2"},
		{"\"script-shell\"=/x\nignore-scripts=true\nregistry=https://r.example/\n", "ignore-scripts:2", "registry:3"},
		{"ignore-scripts=true\n${NAME}=/x\n//r.example/:_authToken=${T}\n", "ignore-scripts:1", "//r.example/:_authToken:3"},
		{"node-options=-r x\nscr\\ipt-shell=/x\nregistry=https://r.example/\n", "node-options:1", "registry:3"},
		{"registry=https://r.example/\nignore-scripts=true\n", ":0 ignore-scripts:2", "registry:1"},
	} {
		of := func(rows []managerSetting) string {
			var got []string
			for _, s := range rows {
				got = append(got, fmt.Sprintf("%s:%d", s.name, s.line))
			}
			return strings.Join(got, " ")
		}
		require.Equal(t, c.scripts, of(readNpmrc("a/.npmrc", []byte(c.text))), "%q", c.text)
		require.Equal(t, c.registries, of(readRegistries("a/.npmrc", []byte(c.text))), "%q", c.text)
	}
}
