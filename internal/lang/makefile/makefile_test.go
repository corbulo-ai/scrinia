package makefile

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// shown is the tree, one line per assignment and target: "name op value", and "target < needs | recipe lines", a line
// below a conditional between question marks, and the condition an entry stands below after a slash.
func shown(root *lang.DataNode) []string {
	var out []string
	text := func(n *lang.DataNode, key string) string {
		if m, ok := n.Member(key); ok {
			return m.Text
		}
		return ""
	}
	when := func(n *lang.DataNode) string {
		if w := text(n, "when"); w != "" {
			return " / " + w
		}
		return ""
	}
	vars := func(n *lang.DataNode, before string) {
		if l, ok := n.Member("variables"); ok {
			for _, v := range l.Members {
				out = append(out, before+text(v, "name")+" "+text(v, "op")+" "+text(v, "value")+when(v))
			}
		}
	}
	vars(root, "")
	if l, ok := root.Member("targets"); ok {
		for _, t := range l.Members {
			s := text(t, "name")
			if n, ok := t.Member("needs"); ok {
				s += " <"
				for _, m := range n.Members {
					s += " " + m.Text
				}
			}
			if n, ok := t.Member("recipe"); ok {
				for _, m := range n.Members {
					q := ""
					if m.Quote == lang.QuoteNone {
						q = "?"
					}
					s += " | " + q + m.Text + q
				}
			}
			out = append(out, s+when(t))
			vars(t, text(t, "name")+": ")
		}
	}
	if l, ok := root.Member("unread"); ok {
		for _, m := range l.Members {
			out = append(out, "unread "+m.Text)
		}
	}
	return out
}

// TestParse: each file by the GNU make manual (§3 Writing Makefiles, §4 Rules, §5 Recipes, §6 Variables, §7 Conditionals).
func TestParse(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, in string
		want     []string
	}{
		{"the operators, a value with one of them in it", "A = 1\nB:=$(A) x\nC ?= a=b\nD += y # said\nE != date\nF ::= 2\nG = a\\#b\n",
			[]string{"A = 1", "B := $(A) x", "C ?= a=b", "D += y ", "E != date", "F := 2", "G = a#b"}},
		{"a value on two lines", "A = x \\\n   y\n", []string{"A = x y"}},
		{"targets, needs and recipe", ".PHONY: all\nall: a b | c ## does it\n\t@echo hi # kept\n\n\tcc -o x \\\n\t  y\nb: ; touch b\n",
			[]string{".PHONY < all", "all < a b c | @echo hi # kept | cc -o x \\\n  y", "b | touch b"}},
		{"two targets of one rule", "a b: c\n\tmk $@\n", []string{"a < c | mk $@", "b < c | mk $@"}},
		{"references hold separators and spaces", "$(X:.c=.o): %.o: $(call f, a b)\nY = $(Z:a=b)\n", []string{"Y = $(Z:a=b)", "$(X:.c=.o) < %.o: $(call f, a b)"}},
		{"a target's own variable", "t: A := 1\nt: b\n", []string{"t", "t: A := 1", "t < b"}},
		{"below a conditional", "ifeq ($(OS),x)\nA = 1\nelse\nA = 2\nendif\nt:\nifdef V\n\tone\nendif\n\ttwo\n",
			[]string{"A = 1 / ifeq ($(OS),x)", "A = 2 / else", "t | ?one? | two"}},
		{"prefixes and names alone", "export A = 1\noverride B := 2\nexport C D\nunexport E\n", []string{"A = 1", "B := 2"}},
		{"a definition of lines", "define R\nx: y\n\tz\nendef\nB = 1\n", []string{"R = x: y\n\tz", "B = 1"}},
		{"what may set anything", "include a.mk\n-include b.mk\n$(eval $(call R))\n", []string{"unread include a.mk", "unread -include b.mk", "unread $(eval $(call R))"}},
		{"another recipe prefix", ".RECIPEPREFIX = >\na:\n>one\n", []string{"a | one"}},
		{"line ends of another system", "a: b\r\n\tone\r\n", []string{"a < b | one"}},
		{"nothing", "# only words\n\n", nil},
		{"the text after a semicolon is the shell's", "b: a # ; c\nb: a; echo a#b; touch c\n", []string{"b < a", "b < a | echo a#b; touch c"}},
		{"a recipe that runs nothing", "a: ;\nb:\n\t\n\tone\n\t\n", []string{"a | ", "b |  | one"}},
		{"a # in a reference, and after two backslashes", "A = $(B#c)\nD = 1\\\\# x\n", []string{"A = $(B#c)", `D = 1\`}},
		{"a variable named as a directive is", "export = 1\n", []string{"export = 1"}},
		{"a recipe's line in a definition", "define R\n\tendef\nendef\n", []string{"R = \tendef"}},
		{"a recipe prefix a condition decides", "ifdef A\n.RECIPEPREFIX = >\nendif\n", []string{"unread .RECIPEPREFIX = >"}},
		{"a rule that a conditional may have ended", "a:\n\tone\nifdef V\nA = 1\nendif\n\tinclude two\nb:\n\tthree\n", []string{"A = 1 / ifdef V", "a | one", "b | three", "unread include two"}},
		{"a rule on one side", "a:\n\tone\nifdef V\nb:\n\ttwo\nelse\n\tthree\nendif\n\tB=1 four\nB = 2\n",
			[]string{"B = 2", "a | one | ?three?", "b | ?two? / ifdef V", "unread B=1 four"}},
		{"a side within a side", "a:\nifdef V\nifdef W\nb:\nendif\nendif\n\tone\n", []string{"a", "b / ifdef W", "unread one"}},
		{"sides that end no rule", "a:\nifdef V\n\tone\nelse ifdef W\n\ttwo\nendif\n\tthree\n", []string{"a | ?one? | ?two? | three"}},
		{"names a command gives", "export $(shell one) B\n", nil},
		{"a line of a message", "a:\n$(info x)\n\tB=1 one\n$(info)\n$(info x) y\n$(error x)\n", []string{"B = 1 one", "a", "unread $(info)", "unread $(info x) y", "unread $(error x)"}},
		{"a semicolon in a target's own variable", "t: A = x; y\n", []string{"t", "t: A = x; y"}},
	} {
		root, err := Parse([]byte(c.in))
		require.NoError(t, err, c.name)
		require.Equal(t, c.want, shown(root), c.name)
	}
}

// TestParse_given: the variables a file gives the commands make runs (§5.7.2), a rule of two colons (§4.13), and the texts
// its conditionals compare (§7).
func TestParse_given(t *testing.T) {
	t.Parallel()
	root, err := Parse([]byte("export A = 1\nexport B C\nunexport D\nexport\nifdef X\nexport E\nendif\na:: b\nifeq ($(A),1)\nelse ifneq ($(B),2)\n$(error no: B = 2)\nendif\n$(info a; b) ${warning\tc}\n"))
	require.NoError(t, err)
	var got []string
	text := func(n *lang.DataNode, key string) string {
		m, ok := n.Member(key)
		if !ok {
			return ""
		}
		return " " + m.Text
	}
	for _, key := range []string{"exports", "conditions", "targets"} {
		l, ok := root.Member(key)
		require.True(t, ok, key)
		for _, n := range l.Members {
			got = append(got, key+n.Text+text(n, "name")+text(n, "op")+text(n, "when"))
		}
	}
	require.Equal(t, []string{"exports A export", "exports B export", "exports C export", "exports D unexport", "exports * export",
		"exports E export ifdef X", "conditionsifeq ($(A),1)", "conditionsifneq ($(B),2)",
		"conditions$(error no: B = 2)", "conditions$(info a; b) ${warning\tc}", "targets a ::"}, got)
}

// TestParse_carriageReturn: one that ends no line is part of the text, in whatever place an operator is looked for.
func TestParse_carriageReturn(t *testing.T) {
	t.Parallel()
	for _, in := range []string{" 0:\r=", "a:\r b", "a\r:= 1", "a::\r=\r;", "define\r=\n"} {
		_, err := Parse([]byte(in))
		require.NoError(t, err, "%q", in)
	}
}

// TestParse_errors: what make itself refuses, with the line it is on.
func TestParse_errors(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"A = 1\nifdef A\n":      "line 2: a conditional that does not end",
		"endif\n":               "line 1: endif with no conditional before it",
		"A = 1\ndefine B\nx\n":  "line 2: a definition that does not end",
		"A = 1\n\nwords only\n": "line 3: a line that is no rule, assignment or directive",
		"define\r=\nendef\n":    "line 2: a line that is no rule, assignment or directive",
	} {
		_, err := Parse([]byte(in))
		require.EqualError(t, err, want, in)
	}
}

// TestSites: a recipe's line is where the file has it, a target's own bytes run to its last line.
func TestSites(t *testing.T) {
	t.Parallel()
	in := "A = 1\nt: a\n\tone \\\n\t two\nB = 2\n"
	root, err := Parse([]byte(in))
	require.NoError(t, err)
	l, _ := root.Member("targets")
	target := l.Members[0]
	require.Equal(t, "t: a\n\tone \\\n\t two", in[target.Site.Start:target.Site.End])
	r, _ := target.Member("recipe")
	require.Equal(t, "\tone \\\n\t two", in[r.Members[0].Site.Start:r.Members[0].Site.End])
}

func TestClaims(t *testing.T) {
	t.Parallel()
	for p, want := range map[string]bool{"Makefile": true, "a/makefile": true, "GNUmakefile": true, "build/common.mk": true,
		"Makefile.am": false, "Makefile.in": false, "makefile.go": false, "MAKEFILE": false} {
		require.Equal(t, want, (&Format{}).Claims(p), p)
	}
}

// TestParse_reads: a line that includes a file below a conditional is marked, and one that sets the mark of a recipe's lines
// is kept: it holds for the files read after it too.
func TestParse_reads(t *testing.T) {
	t.Parallel()
	root, err := Parse([]byte("include a.mk\nifdef A\ninclude b.mk\nendif\n.RECIPEPREFIX = >\na:\n>one\n"))
	require.NoError(t, err)
	unread, ok := root.Member("unread")
	require.True(t, ok)
	require.Len(t, unread.Members, 2)
	require.Equal(t, lang.QuoteSingle, unread.Members[0].Quote)
	require.Equal(t, lang.QuoteNone, unread.Members[1].Quote)
	prefix, ok := root.Member("prefix")
	require.True(t, ok)
	require.Len(t, prefix.Members, 1)
	require.Equal(t, ".RECIPEPREFIX = >", prefix.Members[0].Text)
}
