package typescript

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestTsNodeSettings: of a configuration the options that change what ts-node runs are kept, each at the line of the file
// that states it or extends the one that does; the nearest statement counts.
func TestTsNodeSettings(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		files map[string]string
		want  string
	}{
		{map[string]string{"tsconfig.json": "{}"}, ":0"},
		{map[string]string{"tsconfig.json": "{/* a\n */\n\"ts-node\": {\n\"swc\": true, // why\n\"require\": [\"a\"],}}"}, ":0 require:5 swc:4"},
		{map[string]string{"tsconfig.json": "{\"ts-node\": {\"compiler\": \"typescript\", \"transpiler\": null, \"require\": []}}"}, ":0"},
		{map[string]string{"tsconfig.json": "{\"ts-node\": {\"swc\": true, \"swc\": false}}"}, ":0"}, // the last of two counts
		{map[string]string{"tsconfig.json": "{\n\"extends\": \"./a\"}", "a.json": "{\"extends\": \"./b.json\", \"ts-node\": {\"swc\": false}}",
			"b.json": "{\"ts-node\": {\"swc\": true, \"transpiler\": \"x\"}}"}, ":0 transpiler:2"},
		{map[string]string{"tsconfig.json": "{\"extends\": \"./a\"}", "a.json": "{\"extends\": \"./tsconfig.json\"}"}, ""},
		{map[string]string{"tsconfig.json": "{\"extends\": [\"./a\"]}", "a.json": "{}"}, ""},
		{map[string]string{"tsconfig.json": "{\"extends\": \"gone\"}"}, ""},
		{map[string]string{"tsconfig.json": "{"}, ""},
	} {
		m := &manifests{raw: map[string]*rawConfig{}}
		for p, s := range c.files {
			m.raw[p] = readRawConfig(p, []byte(s))
		}
		var got []string
		for _, s := range m.tsNodeSettings("tsconfig.json") {
			require.Equal(t, "tsconfig.json", s.file)
			got = append(got, fmt.Sprintf("%s:%d", s.name, s.line))
		}
		require.Equal(t, c.want, strings.Join(got, " "), "%v", c.files)
	}
}
