package docker

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog"
)

// TestReadOptions: the flags of NODE_OPTIONS as node reads them: a word ends at a blank outside double quotes; one that names a
// file by its path is a file to load, the required ones first; one no rule names, or a word that is no flag, is not read.
func TestReadOptions(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ value, want string }{
		{"--max-old-space-size=4096  --enable-source-maps", "loads nothing"},
		{"--import=./b.mjs -r ./a.js --require=../c", "../c.js before ./b.mjs, ./a.js first; also ./b.mjs ./a.js ../c"},
		{`--require "./my hook.js"`, "./my hook.js; also ./my hook.js"},
		{`--require "./a\\b.js"`, "./a" + `\` + "b.js; also ./a" + `\` + "b.js"},
		{"-r dotenv/config", "loads nothing; also dotenv/config"},
		{"-r .hidden/x", "loads nothing; also .hidden/x"},
		{"--loader ./x.mjs", "loads nothing; also ./x.mjs"},
		{"--env-file=.env", ""},
		{"server.js", ""},
		{"-r", ""},
		{`--title "a`, ""},
	} {
		p, ok := catalog.ReadOptions(programs, "NODE_OPTIONS", c.value)
		got := ""
		if ok {
			got = "loads nothing"
			var files []string
			for _, l := range p.Preloads {
				require.Contains(t, l.Files, l.Word)
				files = append(files, l.Word)
			}
			if len(files) > 0 {
				got = strings.Join(files, ", ")
			}
			if len(files) == 3 {
				got = fmt.Sprintf("%s.js before %s, %s first", files[1], files[2], files[0])
				require.Contains(t, p.Preloads[1].Files, files[1]+".js")
				require.Equal(t, []string{files[2]}, p.Preloads[2].Files)
			}
			if len(p.Also) > 0 {
				got += "; also " + strings.Join(p.Also, " ")
			}
		}
		require.Equal(t, c.want, got, c.value)
	}
	_, ok := catalog.ReadOptions(programs, "NODE_PATH", "x")
	require.False(t, ok)
}

// TestAround: which yarn runs the scripts around the one named, by the version stated.
func TestAround(t *testing.T) {
	t.Parallel()
	p, ok := catalog.ReadProgram(programs, wordsOf("yarn start"))
	require.True(t, ok)
	for manager, want := range map[string][2]bool{"yarn@1.22.22+sha1.ac": {true, true}, "yarn@1": {true, true}, "yarn@2": {false, true}, "yarn@4.1.0": {false, true}, "yarn@10.0.0": {false, true},
		"yarn@stable": {}, "yarn": {}, "": {}, "pnpm@1.0.0": {}} {
		runs, known := p.Scripts.Around(manager)
		require.Equal(t, want, [2]bool{runs, known}, manager)
	}
	p, ok = catalog.ReadProgram(programs, wordsOf("yarn install"))
	require.True(t, ok)
	_, known := p.Scripts.Around("yarn@1.22.22")
	require.False(t, known, "what an install runs differs by more than the scripts around one")
}
