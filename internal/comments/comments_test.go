package comments

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestOf: every C in a text of its language is in a comment, and no other letter N is.
func TestOf(t *testing.T) {
	for lang, texts := range map[string][]string{
		"Go":   {"x := \"// N\" // C\n/* C\nC */ N", "a := `// N\n/* N` // C", `r := '"' // C`, `s := "\"// N" + N // C`, "a / N // C"},
		"Java": {"String s = \"\"\"\n // N \" N\n\"\"\"; // C", "char c = '\"'; /* C */ N"},
		"TypeScript/JavaScript": {"const r = /\\/\\/N[/]N/g // C", "const a = N / 2 // C", "`// N ${ f(/* C */ '}') } // N` // C", "return /N\"/ // C", "x = `${`// N`}N` // C",
			"const s = 'it\\'s // N' // C"},
		"Rust":     {"/* C /* C */ C */ N", "let s = r#\"// N \" N\"#; // C", "fn f<'a>(x: &'a str) {} // C", "let q = '\"'; N // C", "let q = '\\\"'; N // C", "let s = \"// N\n// N\"; // C"},
		"C/C++":    {"auto s = R\"x(// N )\" N)x\"; // C", "#include <N> /* C */"},
		"Solidity": {"string s = '// N'; /// C"},
		"Python":   {"s = '''# N\n# N''' # C", "d = {'#N': N} # C", "\"\"\"N # N\"\"\"\nx = N # C"},
		"Ruby": {"a = \"#{N} # N\" # C", "x = <<~SQL # C\n  # N\n  SQL\nN # C", "=begin\nC\n=end\nN", "N\n=begin\nC\n=end\nN", "a = %w[# N] # C", "r = /# N/ # C",
			"x = y / N # C", "list << N # C", "c = ?# ; N # C"},
	} {
		for _, text := range texts {
			s, ok := Of(lang, []byte("\n"+text))
			require.True(t, ok, lang)
			for i, c := range "\n" + text {
				if c == 'C' || c == 'N' {
					require.Equal(t, c == 'C', s.Holds(i), "%s, byte %d of\n%s", lang, i, text)
				}
			}
		}
	}
	_, ok := Of("YAML", []byte("# x"))
	require.False(t, ok)
}

// TestOf_ends: a text that is cut anywhere is read to its end.
func TestOf_ends(t *testing.T) {
	text := "a = \"x#{y}\" /* ' ` ${ <<~A %w[ r#\" R\"( \n=begin\n ?# \\"
	for lang := range byLanguage {
		for i := range text {
			_, ok := Of(lang, []byte(text[:i]))
			require.True(t, ok)
			Of(lang, []byte(text[i:]))
		}
	}
}
