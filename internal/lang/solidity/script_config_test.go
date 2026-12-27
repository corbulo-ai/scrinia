package solidity

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// The version a configuration states for its compiler, "open" where the file does not state it as a constant and
// "none" where it states none.
func TestReadScriptConfig(t *testing.T) {
	for _, tt := range []struct{ name, src, want string }{
		{"a constant with a type", "const V = '0.8.24'\nconst c: Record<string, string> = { solidity: V }\nexport default c\n", "0.8.24 2"},
		{"a shorthand, a comment, a type after", "const solidity = `0.8.24` // 'x'\nmodule.exports = { /* { */ solidity } as const;\n", "0.8.24 2"},
		{"a text with a part computed elsewhere", "const u = (n) => `https://${n.map((x) => { return `${x}}` })}/\\``\nexport default {\n  url: `a${u}`,\n  solidity: '0.8.24' }\n", "0.8.24 4"},
		{"a spread before", "const base = { solidity: '0.7.6', a: 1 }\nmodule.exports = { ...base, solidity: '0.8.24' }\n", "0.8.24 2"},
		{"a spread after", "const base = { solidity: '0.7.6' }\nmodule.exports = { solidity: '0.8.24', ...base }\n", "0.7.6 1"},
		{"no compiler", "module.exports = { networks: {} }\n", "none"},
		{"a compiler computed", "module.exports = { solidity: process.env.V || '0.8.24' }\n", "open"},
		{"a compiler chosen", "module.exports = { solidity: fast ? '0.8.24' : '0.7.6' }\n", "open"},
		{"a compiler with a part computed", "module.exports = { solidity: `0.8.${n}` }\n", "open"},
		{"something open spread after", "module.exports = { solidity: '0.8.24', ...require('./base') }\n", "open"},
		{"a computed name after", "module.exports = { solidity: '0.8.24', [key]: '0.7.6' }\n", "open"},
		{"changed later", "const c = { solidity: '0.8.24' }\nif (ci) c.solidity = '0.7.6'\nmodule.exports = c\n", "open"},
		{"handed to a function", "const c = { solidity: '0.8.24' }\nsetup(c)\nexport default c\n", "open"},
		{"a constant text used elsewhere too", "const V = '0.8.24'\nlog(V)\nmodule.exports = { solidity: V, other: process.env.V || V }\n", "0.8.24 3"},
		{"a list used elsewhere too", "const l = ['a']\nl.push('b')\nmodule.exports = { solidity: '0.8.24', paths: l }\n", "open"},
		{"an open constant used elsewhere too", "const u = process.env.U || ''\nmodule.exports = { solidity: '0.8.24', url: u, other: process.env.O || u }\n", "0.8.24 2"},
		{"handed over within a text", "const c = { solidity: '0.8.24' }\nconst s = `${setup(c)}`\nexport default c\n", "open"},
		{"exported, then changed", "module.exports = { solidity: '0.8.24' }\nmodule.exports.solidity = '0.7.6'\n", "open"},
		{"a function's result", "export default defineConfig({ solidity: '0.8.24' })\n", "open"},
		{"a variable that may be set again", "let c = { solidity: '0.8.24' }\nexport default c\n", "open"},
		{"a constant of a function", "function f() { const V = '0.7.6'; return V }\nmodule.exports = { solidity: V }\n", "open"},
		{"a constant made of itself", "const c = { solidity: c }\nmodule.exports = c\n", "open"},
		{"a regular expression", "const r = /'/\nmodule.exports = { solidity: '0.8.24' }\n", "open"},
		{"a text without an end", "module.exports = { solidity: '0.8.24\n", "open"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := readScriptConfig(tt.src)
			got := "none"
			if v, ok := c.field("solidity"); ok && v.kind == litText {
				got = fmt.Sprintf("%s %d", v.text, v.line)
			} else if ok {
				got = "open"
			}
			require.Equal(t, tt.want, got)
		})
	}
}
