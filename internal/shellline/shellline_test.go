package shellline

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// show is the commands as text: the directory, then the words, one that is not exact between question marks.
func show(cs []Command) []string {
	out := []string{}
	for _, c := range cs {
		ws := []string{c.Dir + ":"}
		for _, w := range c.Words {
			if !w.Exact {
				w.Text = "?" + w.Text + "?"
			}
			ws = append(ws, w.Text)
		}
		out = append(out, strings.Join(ws, " "))
	}
	return out
}

// TestCommands: what each line runs, worked out by the POSIX shell's rules (XCU 2.2, 2.3, 2.6, 2.7, 2.9).
func TestCommands(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		line string
		want []string
		all  bool
	}{
		{`cc build -o /bin/ ./cmd/api ./cmd/worker && touch /bin/api`, []string{"/app: cc build -o /bin/ ./cmd/api ./cmd/worker", "/app: touch /bin/api"}, true},
		{`OS=linux A_1=0 cc build .`, []string{"/app: cc build ."}, true},
		{`cd cmd/api && cc build; cd /srv; ls`, []string{"/app/cmd/api: cc build", "/srv: ls"}, true},
		{`cd "$X" && make`, []string{": make"}, true},
		{`echo "a b" 'c $d' e\ f`, []string{"/app: echo a b c $d e f"}, true},
		{`cc build -o /bin/$NAME "./cmd/${NAME}"`, []string{"/app: cc build -o ?/bin/$NAME? ?./cmd/${NAME}?"}, true},
		{`cp dist/* /srv`, []string{"/app: cp ?dist/*? /srv"}, true},
		{`make >out.txt 2>&1 && ls`, []string{"/app: make", "/app: ls"}, true},
		{`make a 2>err b`, []string{"/app: make a b"}, true},
		{`make || exit 1`, []string{"/app: make"}, false},
		{`cat x | sh`, []string{}, false},
		{`serve &`, []string{}, false},
		{`ls && if true; then make; fi`, []string{"/app: ls"}, false},
		{`ls; (cd x && make)`, []string{"/app: ls"}, false},
		{`echo "open`, []string{}, false},
		{"set -e\nmake # all of it\nls", []string{"/app: set -e", "/app: make", "/app: ls"}, true},
		{``, []string{}, true},
	} {
		got, _, all := Commands(c.line, "/app")
		require.Equal(t, c.want, show(got), c.line)
		require.Equal(t, c.all, all, c.line)
	}
}

// TestCommandsSites: a word is where the line has it, its quotes with it.
func TestCommandsSites(t *testing.T) {
	t.Parallel()
	line := `A=1 cc  "build" x`
	got, _, _ := Commands(line, "")
	require.Len(t, got, 1)
	var at []string
	for _, w := range got[0].Words {
		at = append(at, line[w.I:w.J])
	}
	require.Equal(t, []string{"cc", `"build"`, "x"}, at)
	require.Empty(t, Join("", "x"))
	require.Equal(t, "/x", Join("", "/a/../x"))
}

// TestCommands_perhaps: the files a command's redirections write, after its words, and the commands of the part the line
// alone does not decide, by the same rules.
func TestCommands_perhaps(t *testing.T) {
	t.Parallel()
	written := func(cs []Command) []string {
		out := show(cs)
		for i, c := range cs {
			for _, f := range c.Into {
				if !f.Exact {
					f.Text = "?" + f.Text + "?"
				}
				out[i] += " >" + f.Text
			}
		}
		return out
	}
	for _, c := range []struct {
		line    string
		want    []string
		perhaps []string
	}{
		{`make >out.txt 2>&1 && ls <in`, []string{"/app: make >out.txt", "/app: ls"}, nil},
		{`make a 2>err b >>"$L" >&2 >&-`, []string{"/app: make a b >err >?$L?"}, nil},
		{`> /etc/x`, []string{"/app: >/etc/x"}, nil},
		{`make || exit 1`, []string{"/app: make"}, []string{"/app: exit 1"}},
		{`test -z "$D" || make x; ls`, []string{"/app: test -z ?$D?"}, []string{"/app: make x", "/app: ls"}},
		{`cat x | sh`, []string{}, []string{"/app: cat x", "/app: sh"}},
		{`serve &`, []string{}, []string{"/app: serve"}},
		{`ls && if [ -n "$D" ]; then make a; else make b >c; fi`, []string{"/app: ls"}, []string{"/app: [ -n ?$D? ]", "/app: make a", "/app: make b >c"}},
		{`for x in a b; do cp $x /y; done`, []string{}, []string{"/app: cp ?$x? /y"}},
		{`case $x in a) make a;; b) make b;; esac`, []string{}, []string{"/app: make a", "/app: b", "/app: make b"}},
		{`f() { make; }; f`, []string{}, []string{"/app: f", "/app: make", "/app: f"}},
		{`ls; (cd x && make); cat y`, []string{"/app: ls"}, []string{"/app/x: make", ": cat y"}},
		{`ls; echo "open`, []string{"/app: ls"}, []string{":"}},
		{`exit 0; make`, []string{"/app: exit 0"}, []string{"/app: make"}},
		{`ls && exit`, []string{"/app: ls", "/app: exit"}, nil},
		{`test -f x && make`, []string{"/app: test -f x", "/app: make"}, nil},
		{`test -f x && make; ls`, []string{"/app: test -f x"}, []string{"/app: make", "/app: ls"}},
		{`test -f x && make || ls`, []string{"/app: test -f x"}, []string{"/app: make", "/app: ls"}},
		{`test -f x && make && if a; then b; fi`, []string{"/app: test -f x"}, []string{"/app: make", "/app: a", "/app: b"}},
		{"set -e\nmake # all of it\nls", []string{"/app: set -e", "/app: make", "/app: ls"}, nil},
		{`if a; then X=1; b; else Y=2 c; fi`, []string{}, []string{"/app: a", "/app: b", "/app: c"}},
		{`X=(a "b c") Y[$i]=1; make`, []string{"/app: make"}, nil},
		{`[[ -z $X && $Y == 1 ]] && make`, []string{}, []string{"/app: [[ -z ?$X? && ?$Y? == 1 ]]", "/app: make"}},
		{`[[ -z $X ]] && make`, []string{"/app: [[ -z ?$X? ]]", "/app: make"}, nil},
		{`read a < <(b)`, []string{"/app: b", "/app: read a"}, nil},
		{"cat <<EOF >x\nmake\n EOF\nEOF\nls", []string{"/app: cat >x", "/app: ls"}, nil},
		{"cat <<-'E F' && a\n\tmake\n\tE F\nls", []string{"/app: cat", "/app: a", "/app: ls"}, nil},
		{"cat <<A <<B\nmake\nA\nmake\nB\nls", []string{"/app: cat", "/app: ls"}, nil},
		{"cat <<A | sh\nmake\nA\nls", []string{}, []string{"/app: cat", "/app: sh", "/app: ls"}},
		{"if a; then cat <<A\nmake\nA\nfi", []string{}, []string{"/app: a", "/app: cat"}},
		{`a=(make $x "b)c"); ls`, []string{"/app: ls"}, nil},
		{"a+=(--x 1)\nb+=c\nls", []string{"/app: ls"}, nil},
		{"cat <<<EOF\nmake", []string{"/app: cat", "/app: make"}, nil},
		{"ls\ncat <<A\nmake", []string{"/app: ls"}, []string{":"}},
		{"ls\ncat <<A\n", []string{"/app: ls"}, []string{":"}},
		{"ls\ncat <<A && make", []string{"/app: ls", "/app: cat", "/app: make"}, nil},
		{``, []string{}, nil},
	} {
		got, perhaps, all := Commands(c.line, "/app")
		require.Equal(t, c.want, written(got), c.line)
		require.Equal(t, append([]string{}, c.perhaps...), written(perhaps), c.line)
		require.Equal(t, len(c.perhaps) == 0, all, c.line)
	}
}

// placed is a word without what it is made of.
type placed struct {
	text  string
	exact bool
	i, j  int
}

func places(ws []Word) []placed {
	var out []placed
	for _, w := range ws {
		out = append(out, placed{w.Text, w.Exact, w.I, w.J})
	}
	return out
}

// TestCommands_within: the commands a line's substitutions run, before the command that holds them (POSIX 2.6.3; bash
// manual §3.5.6), by the shell's own rules: in single quotes there is none, in a sum only those written in it.
func TestCommands_within(t *testing.T) {
	t.Parallel()
	deep := strings.Repeat("$(echo ", 20) + "x" + strings.Repeat(")", 20)
	for _, c := range []struct {
		line          string
		want, perhaps []string
	}{
		{"echo $(cc build -o x y) z", []string{"(/app: cc build -o x y)", "/app: echo ?$(cc build -o x y)? z"}, nil},
		{"echo \"a `cc \\\"b\\\" \\`one\\``\"; ls", []string{"(/app: one)", "(/app: cc b ?`one`?)", "/app: echo ?a `cc \\\"b\\\" \\`one\\``?", "/app: ls"}, nil},
		{"cd x && V=$(cd y; make)", []string{"(/app/x/y: make)"}, nil},
		{"V=$(one) && W=`two` three", []string{"(/app: one)", "(/app: two)", "/app: three"}, nil},
		{"echo '$(one)' \\$x", []string{"/app: echo $(one) $x"}, nil},
		{"sort <(one | two) >$(three)", []string{"(/app: one)", "(/app: two)", "(/app: three)", "/app: sort ?<(one | two)?"}, nil},
		{"echo ${V:-$(one)} $((1 + $(two))) $((three) && (four))", []string{"(/app: one)", "(/app: two)", "(/app: three)", "(/app: four)",
			"/app: echo ?${V:-$(one)}? ?$((1 + $(two)))? ?$((three) && (four))?"}, nil},
		{"$(one) || a $(two)", []string{"(/app: one)", "/app: ?$(one)?"}, []string{"(/app: two)", "/app: a ?$(two)?"}},
		{"if [ -z \"$(one)\" ]; then a; fi", []string{}, []string{"(/app: one)", "/app: [ -z ?$(one)? ]", "/app: a"}},
		{"for x in $(one); do a; done", []string{}, []string{"(/app: one)", "/app: a"}},
		{"echo $(<x) $()", []string{"/app: echo ?$(<x)? ?$()?"}, nil},
		{"echo $(one \"x)", []string{"(:)", "/app: echo ?$(one \"x)?"}, nil},
		{"echo $(one", []string{}, []string{":"}},
		{"a ${{ b.c }} \"${{ d || 'e' }}\" && f", []string{"/app: a ?${{ b.c }}? ?${{ d || 'e' }}?", "/app: f"}, nil},
		{"a ${{ $(one) }}", []string{"(:)", "/app: a ?${{ $(one) }}?"}, nil},
		{"cat <<A\na $(one)\nA\nls <<'A'\n$(two)\nA", []string{"(/app: one)", "/app: cat", "/app: ls"}, nil},
		{"A=($(one) \"$(two)\"); [[ -n $(three) ]]", []string{"(/app: one)", "(/app: two)", "(/app: three)", "/app: [[ -n ?$(three)? ]]"}, nil},
		{"A[$(one)]=1; ls", []string{"(:)", "/app: ls"}, nil},
		{"case $(one) in $(two)) a;; esac", []string{}, []string{"(/app: one)", "(/app: two)", "/app: a"}},
	} {
		got, perhaps, all := Commands(c.line, "/app")
		mark := func(cs []Command) []string {
			out := show(cs)
			for i := range cs {
				if cs[i].Within {
					out[i] = "(" + out[i] + ")"
				}
			}
			return out
		}
		require.Equal(t, c.want, mark(got), c.line)
		require.Equal(t, append([]string{}, c.perhaps...), mark(perhaps), c.line)
		require.Equal(t, len(c.perhaps) == 0, all, c.line)
	}
	got, _, _ := Commands("a; echo $(one two)", "")
	require.Equal(t, []placed{{"one", true, 10, 13}, {"two", true, 14, 17}}, places(got[1].Words))
	got, _, _ = Commands("a `b \\`c d\\` e` $(f `g h`)", "") // where a backslash is taken off, no word's own place is known
	require.Equal(t, []placed{{"c", true, 3, 14}, {"d", true, 14, 14}}, places(got[0].Words))
	require.Equal(t, []placed{{"g", true, 21, 22}, {"h", true, 23, 24}}, places(got[2].Words))
	got, _, _ = Commands("export A=1; b $(C=2 d)", "")
	require.Equal(t, []placed{{"A=1", true, 7, 10}, {"C=2", true, 16, 19}}, places(got[1].Sets))
	got, _, _ = Commands("export A=1; b $(\"x)", "") // one that cannot be read has no words, nor what the line sets
	require.Equal(t, Command{Within: true}, got[1])
	got, _, _ = Commands(deep, "")
	require.Empty(t, got[0].Words, "one nested deeper than is read is not known")
	require.True(t, got[0].Within)
}

// TestCommands_sets: the variables a command gets from the line, by POSIX 2.9.1 (an assignment before a command is that
// command's alone) and 2.14 (export, set -a).
func TestCommands_sets(t *testing.T) {
	t.Parallel()
	for line, want := range map[string][]string{
		"A=1 B=$C make":                      {"A=1", "?B=$C?"},
		"A=1 ls && make":                     {},
		"export A=1 && make":                 {"A=1"},
		"export A=1; A=2 make":               {"A=1", "A=2"},
		"A=1; make":                          {"?A=$?"},
		"A=1; export A; make":                {"?A=$?", "?A=$?"},
		"set -a; make":                       {"?$?"},
		"export A=1; A+=2; make":             {"A=1", "?A=$?"},
		"set -e; make":                       {},
		"export A=1; V=$(B=2 make)":          {"A=1", "B=2"},
		"V=$(export A=1); make":              {"?V=$?"},
		". ./env && make":                    {"?$?"},
		"unset A; make":                      {"?$?"},
		"export A=1; if x; then make; fi":    {"A=1"},
		"export A=1; if B=2 x; then make;fi": {"A=1"},
	} {
		out, perhaps, _ := Commands(line, "/app")
		all := append(out, perhaps...)
		got := []string{}
		for _, c := range all {
			if len(c.Words) == 0 || c.Words[0].Text != "make" {
				continue
			}
			for _, w := range c.Sets {
				if !w.Exact {
					w.Text = "?" + w.Text + "?"
				}
				got = append(got, w.Text)
			}
		}
		require.Equal(t, want, got, line)
	}
}

// TestCommands_otherwise: of the commands the line leaves open, those that run only where the one before them fails.
func TestCommands_otherwise(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{
		"a || b":            "b",
		"a && b || c":       "c",
		"a || b && c || d":  "b d", // c runs where a succeeds too,
		"a || b ; c":        "b",
		"a || b | c":        "b",
		"a || (b)":          "",
		"a || ! b":          "",
		"a & b":             "",
		"if a; then b; fi":  "",
		"a || { b || c; }":  "c",
		"a | b || c":        "c",
		"a || export X=1":   "export",
		"a || cd /x && b":   "",
		"a || if b; then c": "",
	} {
		_, perhaps, _ := Commands(line, "/app")
		var got []string
		for _, c := range perhaps {
			if c.Otherwise {
				got = append(got, c.Words[0].Text)
			}
		}
		require.Equal(t, want, strings.Join(got, " "), line)
	}
}

// TestCommands_setsPerhaps: what a command sets that may not run is not known after it, one behind then or else too; a value set
// for one command alone is that command's.
func TestCommands_setsPerhaps(t *testing.T) {
	t.Parallel()
	of := func(line string) string {
		_, perhaps, _ := Commands(line, "/app")
		last := perhaps[len(perhaps)-1]
		require.Equal(t, "cc", last.Words[0].Text, line)
		var sets []string
		for _, w := range last.Sets {
			sets = append(sets, w.Text)
		}
		return strings.Join(sets, " ")
	}
	require.Equal(t, "F=$", of("if test $A; then export F=1; fi && cc"))
	require.Equal(t, "F=1", of("if test $A; then make; else F=1 cc; fi"))
	require.Equal(t, "F=$", of("make || F+=1 cc"))
	require.Empty(t, of("if test $A; then F=1 make; fi; cc"))
}
