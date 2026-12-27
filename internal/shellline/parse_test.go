package shellline

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/corbulo-ai/scrinia/internal/testexec"
	"github.com/stretchr/testify/require"
)

// drawn writes commands as trees: (kind parts…), a word as its parts in ‹›, ' before what is quoted.
func drawn(l List) string {
	var out []string
	for _, st := range l {
		var b strings.Builder
		for i, pipe := range st.Pipes {
			if i > 0 {
				b.WriteString(" " + st.Ops[i-1] + " ")
			}
			if pipe.Not {
				b.WriteString("not ")
			}
			for k, n := range pipe.Commands {
				if k > 0 {
					b.WriteString(" | ")
				}
				b.WriteString(drawnNode(n))
			}
		}
		if st.Background {
			b.WriteString(" &")
		}
		out = append(out, b.String())
	}
	return strings.Join(out, "; ")
}

func drawnNode(n *Node) string {
	name := map[NodeKind]string{If: "if", Case: "case", For: "for", ForArith: "for((", While: "while", Until: "until", Group: "group", Subshell: "sub", Function: "function", Test: "test", Arith: "((", Select: "select"}[n.Kind]
	var out []string
	add := func(label string, text string) {
		if text != "" {
			out = append(out, label+text)
		}
	}
	add("", name)
	if n.Kind != Simple {
		add("", n.Name)
	}
	for _, w := range n.Sets {
		value := drawnParts(w.Set.Value)
		if w.Set.List {
			value = "(" + drawnWords(w.Set.Words) + ")"
		}
		plus := map[bool]string{true: "+"}[w.Set.Append]
		out = append(out, "set "+w.Set.Name+"["+w.Set.Index+"]"+plus+"="+value)
	}
	if n.Kind != Function {
		add("", drawnWords(n.Words))
	}
	add("", drawnTest(n.Test))
	add("when ", drawn(n.Cond))
	for _, a := range n.Arms {
		add("when ", drawn(a.Cond)+drawnWords(a.Patterns))
		if a.Else {
			out = append(out, "else")
		}
		out = append(out, "then "+drawn(a.Body)+a.Falls)
	}
	add("do ", drawn(n.Body))
	for _, r := range n.Redirects {
		out = append(out, r.Stream+r.Op+drawnParts(r.Target.Parts))
		if r.Here != nil {
			out = append(out, fmt.Sprintf("%q", drawnParts(r.Here.Parts)))
		}
	}
	return "(" + strings.Join(out, " ") + ")"
}

func drawnTest(c *Condition) string {
	switch {
	case c == nil:
		return ""
	case c.X == nil:
		return c.Op + " " + drawnWords(c.Words)
	}
	if c.Y == nil {
		return "[" + c.Op + " " + drawnTest(c.X) + "]"
	}
	return "[" + strings.TrimSpace(drawnTest(c.X)+" "+c.Op+" "+drawnTest(c.Y)) + "]"
}

func drawnWords(ws []Word) string {
	var out []string
	for _, w := range ws {
		out = append(out, "‹"+drawnParts(w.Parts)+"›")
	}
	return strings.Join(out, " ")
}

func drawnParts(parts []Part) string {
	var out []string
	for _, p := range parts {
		text := map[bool]string{true: "'"}[p.Quoted]
		switch p.Kind {
		case PartText, PartExt:
			text += p.Text
		case PartParam:
			text += "$" + map[bool]string{true: "#"}[p.Length] + map[bool]string{true: "!"}[p.Indirect] + p.Name
			if p.Indexed {
				text += "[" + drawnParts(p.Index) + "]"
			}
			if p.Op != "" {
				text += "{" + p.Op + drawnParts(p.Arg) + map[bool]string{true: "," + drawnParts(p.Arg2)}[p.Two] + "}"
			}
		case PartArith:
			text += "$((" + drawnParts(p.Arg) + "))"
		case PartCommand, PartProcess:
			text += p.Op + "$("
			for _, c := range p.Run {
				text += drawn(c.List)
			}
			text += ")"
		}
		out = append(out, text)
	}
	return strings.Join(out, "·")
}

// TestParse: what a script is made of, by the grammar of XCU 2.10 and of the bash manual (3.2, 3.5).
func TestParse(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ text, want string }{
		{"a 'b c'd \"e $f\" $g", "(‹a› ‹'b c·d› ‹'e ·'$f› ‹$g›)"},
		{`a \$b "\$c\d" x\` + "\ny", "(‹a› ‹'$·b› ‹'$c\\d› ‹xy›)"},
		{"A=1 B+=$x C=(1 \"2 3\") D[i + 1]=4 run E=5", "(set A[]=1 set B[]+=$x set C[]=(‹1› ‹'2 3›) set D[i + 1]=4 ‹run› ‹E=·5›)"},
		{"! a | b && c || d &\ne; f", "not (‹a›) | (‹b›) && (‹c›) || (‹d›) &\n(‹e›); (‹f›)"},
		{"if a; then b; elif c; then d; else e; fi >f", "(if when (‹a›) then (‹b›) when (‹c›) then (‹d›) else then (‹e›) >f)"},
		{"case $x in a|\"b*\") c;; (*) d;& e) ;;& f) g; esac", "(case ‹$x› when ‹a› ‹'b*› then (‹c›) when ‹*› then (‹d›)& when ‹e› then ;& when ‹f› then (‹g›))"},
		{"for x in a $b; do c; done; for y do d; done", "(for x ‹a› ‹$b› do (‹c›)); (for y do (‹d›))"},
		{"for ((i=0; i<3; i++)); do a; done", "(for(( ‹'i=0; i<3; i++› do (‹a›))"},
		{"while a; do\\\n b; done | until c; do d; done", "(while when (‹a›) do (‹b›)) | (until when (‹c›) do (‹d›))"},
		{"f() { a; }\nfunction g { (b); }", "(function f do (group do (‹a›)))\n(function g do (group do (sub do (‹b›))))"},
		{"[[ -n $a && ! ( $b == x* || c ) ]] && ((i > 1))", "(test [-n ‹$a› && [! [== ‹$b› ‹x*› || -n ‹c›]]]) && ((( ‹'i > 1›)"},
		{"[[ $a =~ ^(b|c )$ ]]", "(test =~ ‹$a› ‹^(b|c )$›)"},
		{"a 2>&1 >>b <\"$c\" &>d", "(‹a› 2>&1 >>b <'$c &>d)"},
		{`echo "${a#*.}" "${a%%"*"}" "${a:-*}" "${a/b*/c*}"`, "(‹echo› ‹'$a{#*.}› ‹'$a{%%'*}› ‹'$a{:-'*}› ‹'$a{/b*,'c*}›)"}, // a pattern has quotes of its own
		{"echo ${a:-b $c} ${#d} ${e%%.*} ${f/x/y} ${g[@]} ${h:1:2} ${!i} ${j^^}", "(‹echo› ‹$a{:-b ·$c}› ‹$#d› ‹$e{%%.*}› ‹$f{/x,y}› ‹$g[@]› ‹$h{:1,2}› ‹$!i› ‹$j{^^}›)"},
		{"a $(b; c \"$(d)\") `e \\`f\\`` $((1 + $g)) <(h)", "(‹a› ‹$((‹b›); (‹c› ‹'$((‹d›))›))› ‹$((‹e› ‹$((‹f›))›))› ‹$(('1 + ·'$g))› ‹<$((‹h›))›)"},
		{"a <<X; b <<-'Y'\n1 $c\n\\$2\nX\n\t3 $d\n\tY\ne", "(‹a› <<X \"'1 ·'$c·'\\n$2\\n\"); (‹b› <<-'Y \"'3 $d\\n\")\n(‹e›)"},
		{"a $'b\\n' @(c|d) # e\n# f", "(‹a› ‹'b\n› ‹@(c|d)›)"},
	} {
		got, unread := Parse(c.text)
		var lines []string
		for _, one := range got {
			lines = append(lines, drawn(one.List))
		}
		require.Equal(t, c.want, strings.Join(lines, "\n"), c.text)
		require.Equal(t, -1, unread, c.text)
	}
}

// TestParse_unread: a shell runs what stands before a command it cannot read, and nothing from its start on. A
// here-document is part of its command.
func TestParse_unread(t *testing.T) {
	t.Parallel()
	for text, want := range map[string][]string{
		"a\nif b; then\nc\n":        {"a"},
		"a\nb; fi\nc":               {"a"},
		"a\nb 'c":                   {"a"},
		"a\nb $(c\nd":               {"a"},
		"a\nb () c":                 {"a"},
		"a; )":                      {},
		"a\n${b":                    {"a"},
		"a\nb ||":                   {"a"},
		"a\ncase b in c) d":         {"a"},
		"a\n[[ b == ]]":             {"a"},
		"a\nx=(b":                   {"a"},
		"a\n{ { b; } }\n{ c; } d":   {"a", "{ { b; } }"},
		"a\nin b":                   {"a"},
		"a\n]] b":                   {"a"},
		"cat <<X\n$(b\nX\n":         {},
		"a # b\n\ncat <<X\nb\nX\nc": {"a", "cat <<X\nb\nX\n", "c"},
		"a <<X\nb":                  {"a <<X\nb"},
		strings.Repeat("(", 1000):   {},
	} {
		got, unread := Parse(text)
		rows := []string{}
		for _, c := range got {
			rows = append(rows, text[c.I:c.J])
		}
		require.Equal(t, want, rows, text)
		if whole := len(want) > 0 && strings.HasSuffix(text, want[len(want)-1]); whole {
			require.Equal(t, -1, unread, text)
		} else {
			require.GreaterOrEqual(t, unread, 0, text)
		}
	}
	got, _ := Parse("a <<X\nb")
	require.True(t, got[0].List[0].Pipes[0].Commands[0].Redirects[0].Here.Missing)
}

// grown are the ways a script gets long: many commands, one long one, and what a reader may read again at each step.
var grown = map[string]func(n int) string{
	"commands":     func(n int) string { return strings.Repeat("if a; then b \"$c\"; fi\n", n) },
	"one line":     func(n int) string { return strings.Repeat("a && ", n) + "b" },
	"words":        func(n int) string { return "a" + strings.Repeat(" ${b:-$c}$(d)", n) },
	"one word":     func(n int) string { return "a" + strings.Repeat("b\"c\"", n) },
	"brackets":     func(n int) string { return strings.Repeat("a[ ", n) },
	"arithmetic":   func(n int) string { return strings.Repeat("a $((b + (c)))\n", n) },
	"arith opened": func(n int) string { return "a" + strings.Repeat(" $((b", n) },
	"backquotes":   func(n int) string { return "a" + strings.Repeat(" `b $c`", n) },
	"here":         func(n int) string { return strings.Repeat("a <<X\n$b\nX\n", n) },
	"arms":         func(n int) string { return "case a in\n" + strings.Repeat("b|c) d;;\n", n) + "esac" },
	"names":        func(n int) string { return strings.Repeat("a{b}<c ", n) },
	"no end":       func(n int) string { return "if a; then\n" + strings.Repeat("b <<X\nX\n", n) },
}

// TestParse_growth: twice the text costs about twice the memory, and eight times the text about eight times the time (what
// is looked for again at each step makes it up to sixty-four). Not parallel: it counts what is allocated.
func TestParse_growth(t *testing.T) {
	const short, most, longer, mostTime = 1000, 3.0, 8, 16.0
	for name, text := range grown {
		bytes := func(n int) float64 {
			s := text(n)
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			Parse(s)
			Commands(s, "/")
			runtime.ReadMemStats(&after)
			return float64(after.TotalAlloc - before.TotalAlloc)
		}
		require.Less(t, bytes(2*short)/bytes(short), most, name)
	}
	op := func(n int) func() {
		var texts []string
		for _, name := range []string{"one line", "one word", "brackets", "arith opened", "names"} { // what a scan ahead may start at
			texts = append(texts, grown[name](n))
		}
		return func() {
			for _, s := range texts {
				Parse(s)
			}
		}
	}
	require.Less(t, testexec.ThreadCPUGrowth(t, op(short), op(longer*short)), mostTime)
}

func FuzzParse(f *testing.F) {
	for _, text := range grown {
		f.Add(text(2))
	}
	f.Fuzz(func(t *testing.T, text string) {
		got, unread := Parse(text)
		at := 0
		for _, c := range got {
			require.True(t, at <= c.I && c.I < c.J && c.J <= len(text))
			at = c.J
		}
		require.True(t, unread == -1 || at <= unread && unread <= len(text))
		Commands(text, "/")
	})
}
