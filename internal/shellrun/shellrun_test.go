package shellrun

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/shellline"
	"github.com/corbulo-ai/scrinia/internal/testexec"
)

// shown writes an answer for a person: one line per run, its words, the variables given it beyond the caller's, and after -- what
// decides it; then the gaps.
type shown struct{ *Result }

func (s shown) value(v Value) string {
	var out strings.Builder
	for _, p := range v {
		switch p.Kind {
		case Text:
			out.WriteString(p.Text)
		case Outside:
			out.WriteString("${" + p.Name + "}")
		case Argument:
			out.WriteString("$" + p.Name)
		case Output:
			out.WriteString("$(" + p.Name + ")")
		case Unknown:
			out.WriteString("<" + p.Name + ">")
		case Choice:
			out.WriteString("{" + s.lit(p.If) + " ? " + s.value(p.X) + " : " + s.value(p.Y) + "}")
		}
	}
	return out.String()
}

func (s shown) words(ws []Word) string {
	out := []string{}
	for _, w := range ws {
		switch {
		case w.Group:
			out = append(out, "("+s.lit(w.If)+" ? "+s.words(w.X)+" : "+s.words(w.Y)+")")
		case w.Many:
			out = append(out, s.value(w.Value)+"...")
		case len(w.Value) == 0:
			out = append(out, "''")
		default:
			out = append(out, s.value(w.Value))
		}
	}
	return strings.Join(out, " ")
}

func (s shown) lit(l Lit) string {
	if l.Not {
		return "!" + s.lit(l.not())
	}
	c := s.Conds[l.Cond]
	switch c.Kind {
	case Always:
		return "always"
	case IsSet:
		return "set " + s.value(c.X)
	case NonEmpty:
		return s.value(c.X)
	case Same:
		return s.value(c.X) + "=" + s.value(c.Y)
	case Matches:
		return s.value(c.X) + "~" + fmt.Sprint(len(c.Pattern))
	case Compares:
		return s.value(c.X) + c.Test + s.value(c.Y)
	case File:
		return c.Test + " " + s.value(c.X)
	case Asked:
		return "[" + s.words(c.Words) + "]"
	case Succeeds:
		return "ok(" + s.words(s.Runs[c.Run].Words) + ")"
	case Reached:
		return "way" + s.way(c.Run)
	case Round:
		return "*"
	case Once:
		return "once(" + s.lit(c.A) + ")"
	case Both:
		return "(" + s.lit(c.A) + " & " + s.lit(c.B) + ")"
	case Either:
		return "(" + s.lit(c.A) + " | " + s.lit(c.B) + ")"
	}
	return c.Test + "?"
}

func (s shown) way(i int) string {
	var out []string
	for ; i != 0; i = s.Ways[i].Up {
		w := s.Ways[i]
		if w.Unless {
			out = append(out, "unless["+s.way(w.If.Cond)+"]")
			continue
		}
		out = append(out, s.lit(w.If))
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return strings.Join(out, " ")
}

func (s shown) String() string {
	var out []string
	for _, r := range s.Runs {
		line := ""
		seen := map[string]bool{}
		for e := r.Env; e != 0; e = s.Envs[e].Up {
			if v := s.Envs[e]; !v.Any && !seen[v.Name] && v.If == yes { // of another: only if the caller has it
				seen[v.Name] = true
				value := s.value(v.Value)
				if v.Unset {
					value = "(unset)"
				}
				line = v.Name + "=" + value + " " + line
			}
		}
		line += s.words(r.Words)
		switch r.How {
		case InPlace:
			line = "exec " + line
		case Beside:
			line = "& " + line
		case Read:
			line = "$ " + line
		}
		if w := s.way(r.Way); w != "" {
			line += " -- " + w
		}
		out = append(out, line)
	}
	for _, g := range s.Gaps {
		out = append(out, "gap: "+g.What)
	}
	return strings.Join(out, "\n")
}

func follow(t *testing.T, text string, call *Call) *Result {
	t.Helper()
	script, unread := shellline.Parse(text)
	require.Equal(t, -1, unread, text)
	return Follow(script, call)
}

// TestFollow: scripts beside what each runs, by hand. The arguments and variables are open: whoever runs it gives them.
func TestFollow(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, text, want string }{
		{"words", `a "b c" 'd' e\ f`, `a b c d e f`},
		{"a variable and its default", "P=\"${PORT:-80}\"\nrun --port \"$P\"", "run --port {${PORT} ? ${PORT} : 80}"},
		{"an empty value gives no word, and one in quotes an empty one", "E=\nrun $E \"$E\" x", "run '' x"},
		{"a group of words under a condition", "E=\nif [ -n \"$M\" ]; then E=\"--m 1\"; fi\nrun $E z", "run (${M} ? --m 1 : ) z"},
		{"a value in quotes is one word", "E=\nif [ -n \"$M\" ]; then E=\"--m 1\"; fi\nrun \"$E\" z", "run {${M} ? --m 1 : } z"},
		{"the same question has the same answer", "if [ -n \"$M\" ]; then X=1; fi\nif [ -n \"$M\" ]; then run $X; fi", "X=(unset) run 1 -- ${M}"},
		{"a text beside a choice", "[ b = \"${X+$X}\" ] && run", "run -- (set ${X} & ${X}=b)"},
		{"a number is one word", "for i in $((K * 2)) $((1 | 8)); do run \"$i\"; done", "run <$((…))>\nrun <$((…))>"},
		{"or", "[ -d /data/geth ] || geth init\ngeth", "geth init -- !-d /data/geth\ngeth"},
		{"exit under a condition", "[ -n \"$K\" ] || exit 1\nrun \"$K\"", "run ${K} -- unless[!${K}]"},
		{"exec ends it", "exec run \"$@\"\nafter", "exec run $@..."},
		{"exec under a condition", "if [ \"$1\" = x ]; then exec a; fi\nb", "exec a -- $1=x\nb -- unless[$1=x]"},
		{"case", "case \"$L\" in a) V=v;; b|c) V=vv;; *) V=vvv;; esac\nrun -$V", "run (${L}=a ? -v : ((${L}=b | ${L}=c) ? -vv : -vvv))"},
		{"what a failure decides", "if a; then b; else c; fi", "a\nb -- ok(a)\nc -- !ok(a)"},
		{"set -e and a command not decided", "set -e\na\nb", "a\nb -- unless[!ok(a)]"},
		{"set -e in a function and after it", "set -e\nf() { a; b; }\nf\nc", "a\nb -- unless[!ok(a)]\nc -- unless[!ok(a)] unless[unless[!ok(a)] !ok(b)]"},
		{"a directory that may not be there", "cd /x || mkdir /x\nrun", "mkdir /x -- !-d /x\nrun"},
		{"a directory that has to be there", "set -e\ncd /x\nrun", "run -- unless[!-d /x]"},
		{"a directory whose failure nobody looks at", "cd /x\n. ./y", "gap: a script that is not there"},
		{"arguments shifted by a guard", "while [ $# -gt 0 ]; do shift; done\nrun", "run"},
		{"one argument that may not be there", "N=$1; shift; run \"$N\" \"$@\"", "run $1 $@... -- unless[!($#-ge1 | the shell goes on after a shift past the last?)]"},
		{"one that is there", "[ $# -ge 2 ] || exit 1\nN=$1; shift 2; run \"$N\" \"$@\"", "run $1 $@... -- unless[!$#-ge2]"},
		{"two that may not be there", "shift 2; run \"$@\"", "run $@... -- unless[!($#-ge2 | the shell goes on after a shift past the last?)]"},
		{"set -e ends at what fails", "set -e\nfalse\nb", ""},
		{"set -e does not hold in a condition", "set -e\nif false; then :; fi\nfalse || true\n! true\nb", "b"},
		{"a subshell keeps what it sets", "X=1\n(X=2; a $X)\na $X", "a 2\na 1"},
		{"a side of a pipe keeps what it sets", "X=1\necho | X=2\na $X", "a 1"},
		{"exported to a program", "export A=1\nB=2 a\nb", "A=1 B=2 a\nA=1 b"},
		{"a function", "f() { local X=2; a \"$1\" $X; return; b; }\nX=1\nf y\na $X", "a y 2\na 1"},
		{"what a function set before it returned", "f() { if [ \"$K\" = 1 ]; then X=1; return; fi; X=2; }\nf\nrun $X", "run (${K}=1 ? 1 : 2)"},
		{"what a round set before it left the loop", "X=0\nfor i in a b; do if [ \"$K\" = $i ]; then X=$i; break; fi; done\nrun $X", "run (${K}=a ? a : (${K}=b ? b : 0))"},
		{"what a round set before the next", "for i in a b; do if [ \"$K\" = $i ]; then X=$i; continue; fi; X=9; done\nrun $X", "run (${K}=b ? b : 9)"},
		{"a loop left in its first round", "for a in $L c; do break; done\nrun $a", "a=(unset) run (way* ? <rounds>... : c)"},
		{"arguments shifted before the next round", "set -- a b c\nfor i in 1 2; do if [ \"$K\" = 1 ]; then shift; continue; fi; done\nrun $#", "run $# -- unless[${K}=1 !($#-ge1 | the shell goes on after a shift past the last?)]"},
		{"a trap set after an exit", "[ -n \"$K\" ] || exit 1\ntrap 'bye $X' EXIT\nX=1\nif [ -n \"$M\" ]; then X=2; exit; fi\nrun", "run -- unless[!${K}] unless[unless[!${K}] ${M}]\nbye (${M} ? 2 : 1) -- unless[!${K}]"},
		{"options read by getopts", "while getopts p: o; do case $o in p) P=$OPTARG;; esac; done\nrun $o", "OPTARG=(unset) OPTIND=(unset) P=(unset) o=(unset) run <rounds>..."},
		{"a loop over words", "for x in a b; do [ $x = b ] && break; run $x; done\nend", "run a\nend"},
		{"a loop over the arguments", "for a in \"$@\"; do case \"$a\" in -y) O=1;; esac; done\nif [ \"$O\" = 1 ]; then run; fi", "O=(unset) a=(unset) run -- (once((* & <one of>=-y)) | ${O}=1)"},
		{"a loop of unknown rounds", "until ready; do sleep 1; done\nrun", "ready -- *\nsleep 1 -- * !ok(ready)\nrun"},
		{"an endless loop", "while true; do run; done\nnever", "run -- *"},
		{"a loop that counts", "i=0\nwhile [ $i -lt 2 ]; do run $i; i=$((i+1)); done\nend $i", "run 0\nrun 1\nend 2"},
		{"output", "V=$(tool x | cut)\nrun \"$V\"", "& tool x\n$ cut\nrun $(cut)"},
		{"the directory of the script", "D=$(cd \"$(dirname \"$0\")\" && pwd)\nrun $D/x", "run /app/x"},
		{"at the end", "trap 'bye' EXIT\nrun\nexit 3", "run\nbye"},
		{"eval of what is not known", "X=1\neval \"$Y\"\nrun $X", "run <gap>...\ngap: eval"},
		{"a program that may be nothing", "$SUDO run", "${SUDO}... run -- ${SUDO}\nrun -- !${SUDO}"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			call := &Call{Shell: Any, Name: "/app/x.sh", ArgsOpen: true, EnvOpen: true, Dir: textValue("/app")}
			require.Equal(t, c.want, shown{follow(t, c.text, call)}.String())
		})
	}
}

// TestFollow_trapAfterManyExits: what every end left the same is known to the trap, what one of them changed is not: whichever side changed it, and
// before or after the first. An exit of a subshell is none of them.
func TestFollow_trapAfterManyExits(t *testing.T) {
	t.Parallel()
	const text = `Y=1; X=0; Z=0
trap 'bye $X $Y $Z' EXIT
(trap : EXIT; [ "$K" = a ] && exit; [ "$K" = b ] && exit; exit)
if [ "$K" = 0 ]; then Z=1; exit; fi
for i in 1 2 3 4 5 6; do if [ "$K" = $i ]; then X=$i; exit; fi; done
exec run`
	r := shown{follow(t, text, &Call{Shell: Any, Name: "/app/x.sh", ArgsOpen: true, EnvOpen: true, Dir: textValue("/app")})}
	last := r.Runs[len(r.Runs)-1]
	require.Equal(t, "bye <trap>... 1 <trap>...", r.words(last.Words))
	require.Equal(t, InPlace, r.Runs[len(r.Runs)-2].How)
}

// TestFollow_nameNotKnown: a variable of a name that is not known is any variable, and neither the directory nor an argument.
func TestFollow_nameNotKnown(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"export \"$N=1\"", "read \"$N\"", "unset $N"} {
		got := follow(t, "A=1\ncd sub\n"+line+"\nrun \"$1\" \"$A\"", &Call{Shell: Any, Name: "/app/x.sh", Dir: textValue("/app"), Args: []Value{textValue("a")}, EnvOpen: true})
		last := got.Runs[len(got.Runs)-1]
		dir, known := last.Dir.text()
		require.True(t, known, line)
		require.Equal(t, "/app/sub", dir, line)
		first, known := last.Words[1].Value.text()
		require.True(t, known, line)
		require.Equal(t, "a", first, line)
		_, known = last.Words[2].Value.text()
		require.False(t, known, line)
		e := last.Env
		for e != 0 && !got.Envs[e].Any {
			e = got.Envs[e].Up
		}
		require.NotZero(t, e, "the program is given what may be another: "+line)
	}
}

// TestFollow_known: the same for calls that say more: arguments, variables, which paths are there.
func TestFollow_known(t *testing.T) {
	t.Parallel()
	args := func(ws ...string) (out []Value) {
		for _, w := range ws {
			out = append(out, textValue(w))
		}
		return out
	}
	there := func(_, p string, _ int) (bool, bool) { return true, p == "/data/geth" }
	for _, c := range []struct {
		name, text, want string
		call             Call
	}{
		{"arguments", "run \"$@\" $#", "run a b c 2", Call{Args: args("a", "b c")}},
		{"a variable nobody sets", "run \"${P:-1}\" $Q", "run 1", Call{}},
		{"a variable the call states", "run \"${P:-1}\"", "run 2", Call{Env: map[string]Value{"P": textValue("2")}}},
		{"arguments taken one by one", "while [ $# -gt 0 ]; do case $1 in -p) P=$2; shift;; esac; shift; done\nrun $P", "run 80", Call{Args: args("-x", "-p", "80")}},
		{"a path a build step made", "[ -d /data/geth ] || init\nrun", "run", Call{File: there}},
		{"the same path under a mount, of which the caller says nothing", "[ -d /data/geth ] || init\nrun", "init -- !-d /data/geth\nrun", Call{File: func(string, string, int) (bool, bool) { return false, false }}},
		{"a division by zero", "run $((0 && 1/0))\nrun $((1/$#))\nafter", "run 0", Call{Shell: Dash}},
		{"exit and return end with the status of the command before", "f() { no; return; }\ng() { return; }\nf || a\nno || g || b\n(if no; then c; else exit; fi) || d", "no\na\nno\nb\nno\nd", Call{Status: func(ws []string) (bool, bool) { return ws[0] != "no", true }}},
		{"a default with quotes is given to the variable", ": ${Z:=\"b c\"}\nrun \"$Z\"", "run b c\ngap: quotes in ${…}", Call{}},
		{"cd with its failure looked at", "cd /x && a\nrun \"$PWD\"", "a -- -d /x\nrun {-d /x ? /x : /app}", Call{}},
		{"a loop that sets by a text, perhaps no round of it", "X=1\nwhile ask; do eval 'X=2'; done\nrun $X", "ask -- *\nX=(unset) run <gap>...\ngap: a round may set any variable", Call{}},
		{"the directory is asked for", "cd /x\nrun \"$PWD\" \"$OLDPWD\"", "run /x /app", Call{}},
		{"a read-only variable set again", "readonly X=1\nX=2\nrun $X", "run 1\ngap: a read-only variable set again", Call{}},
		{"a name that is an argument", "put() { export \"$1=$2\"; }\nput PORT 80\nrun $PORT", "PORT=80 run 80", Call{}},
		{"a name in parts, and a value of an = more", "p=DB\nexport \"${p}_URL=a=$p\" \"$p\"\nrun $DB_URL", "DB_URL=a=DB run a=DB", Call{}},
		{"a round that sets what an argument names", "P=1\nput() { export \"$1=2\"; }\nwhile ask; do run $P; put P; done", "ask -- *\nrun <gap>... -- * ok(ask)\ngap: a round may set any variable", Call{}},
		{"set -u", "set -u\nrun $X\nafter", "", Call{}},
		{"a value that is withheld is not empty text, nor any other", "K=\x00\n[ \"$K\" = x ] && a\nrun -k\x00", "a -- <withheld>=x\nrun <withheld>", Call{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if c.call.Shell == 0 {
				c.call.Shell = Any
			}
			c.call.Name, c.call.Dir = "/app/x.sh", textValue("/app")
			require.Equal(t, c.want, shown{follow(t, c.text, &c.call)}.String())
		})
	}
}

// TestFollow_doubling: what doubles in every round meets the bound of what one call may make, and not that of the machine.
func TestFollow_doubling(t *testing.T) {
	t.Parallel()
	for _, set := range []string{`X=$X$X`, `X="$X$X"`, `set -- "$@" "$@"`, `set -- $@ $@`, `X="$*$*"; set -- "$X" "$X"`} {
		r := follow(t, "X=a\nset -- a\nfor i in"+strings.Repeat(" 1", 60)+"; do "+set+"; done", &Call{Shell: Bash, Name: "/x", Dir: textValue("/")})
		require.Len(t, r.Gaps, 1, set)
		require.Equal(t, "size", r.Gaps[0].What, set)
	}
}

// TestFollow_bound: wherever the work runs out, the answer says so, and nothing after it is given as if it were known.
func TestFollow_bound(t *testing.T) {
	t.Parallel()
	for name, unit := range map[string]string{
		"ends":       "for i in 1 2; do X%[1]d=1; [ \"$A\" = %[1]d ] && break; Y=1; done\n",
		"states":     "f%[1]d() { X%[1]d=1; [ \"$A\" = %[1]d ] && return; Y=1; }; f%[1]d\nwhile [ \"$B\" = %[1]d ]; do X%[1]d=2; [ \"$C\" ] && break; done\n",
		"conditions": "if [ \"$A%[1]d$B%[1]d\" = \"$X\" ]; then X=$X$A%[1]d; else X=$B%[1]d$X; fi\n",
		"returns":    "f() { X%[1]d=1; [ \"$A%[1]d\" ] && return; X%[1]d=2; }; f\n",
	} {
		var text strings.Builder
		for i := range 40_000 {
			fmt.Fprintf(&text, unit, i)
		}
		r := follow(t, text.String()+"last", &Call{Shell: Bash, Name: "/x", ArgsOpen: true, EnvOpen: true, Dir: textValue("/")})
		require.True(t, slices.ContainsFunc(r.Gaps, func(g Gap) bool { return g.What == "size" && g.All && g.Ends }), name)
		require.Less(t, len(r.Conds), 4*longest, name)
	}
}

// growing are pieces of a script; many of one kind take as many times as long as there are.
var growing = map[string]string{
	"ifs":       "if [ -n \"$A%d\" ]; then X%[1]d=1; Y=$X%[1]d; fi\nrun $X%[1]d\n",
	"ends":      "[ -n \"$A%d\" ] || exit 1\nrun\n",
	"functions": "f%d() { [ -n \"$1\" ] || return 1; run \"$1\"; }\nf%[1]d a%[1]d\n",
	"choices":   "if [ -n \"$A%d\" ]; then X=\"$X a\"; Y=\"$X\"; fi\n[ \"$X\" = \"$Y\" ] && run \"$X\"\n",
	"traps":     "trap 'run $X1 $X2' EXIT\n[ -n \"$A%d\" ] || { X%[1]d=1; exit 1; }\nX%[1]d=2\n",
	"returns":   "f%d() { if [ -n \"$1\" ]; then X=%[1]d; Y=\"$X$Y\"; return; fi; X=0; }\nf%[1]d \"$A%[1]d\"\n",
	"exports":   "export A%d=1\nrun\n",
	"loops":     "for a in \"$@\"; do X%d=$a; done\n",
}

// TestFollow_growth: eight times the script takes about eight times the time.
func TestFollow_growth(t *testing.T) {
	const short, longer, most = 100, 8, 16.0
	for name, unit := range growing {
		op := func(n int) func() {
			var text strings.Builder
			for i := range n {
				fmt.Fprintf(&text, unit, i)
			}
			script, unread := shellline.Parse(text.String())
			require.Equal(t, -1, unread)
			return func() {
				Follow(script, &Call{Shell: Any, Name: "/x", ArgsOpen: true, EnvOpen: true, Dir: textValue("/")})
			}
		}
		require.Less(t, testexec.ThreadCPUGrowth(t, op(short), op(longer*short)), most, name)
	}
}

// FuzzFollow: whatever a script holds, it is followed to its end or to a gap.
func FuzzFollow(f *testing.F) {
	for _, s := range []string{"a $b \"$@\" ${c:-d} $(e)", "while [ $x ]; do shift; done", "f() { f; }; f", "for a; do break 2; done", "case $a in [a-z]*) b;; esac", "set -eu; trap 'a' EXIT; exec b", "X=(a b); c ${X[1]} ${#X[@]} $((1+2))"} {
		f.Add(s, true)
	}
	f.Fuzz(func(t *testing.T, text string, open bool) {
		script, _ := shellline.Parse(text)
		for shell := Any; shell <= Busybox; shell++ {
			r := Follow(script, &Call{Shell: shell, Name: "/x", ArgsOpen: open, EnvOpen: open, Dir: textValue("/")})
			for i, w := range r.Ways {
				if i > 0 {
					require.Less(t, w.Up, i)
				}
			}
			for _, run := range r.Runs {
				require.Less(t, run.Way, len(r.Ways))
				require.Less(t, run.Env, len(r.Envs))
			}
		}
	})
}

// TestFollow_source: the name of the file a line stands in, as bash 5.1 gives it: that of the script, of one it reads in as the line wrote it,
// and in a function that of the file it is in, wherever it is called from. A text given to the shell is of no file.
func TestFollow_source(t *testing.T) {
	t.Parallel()
	const (
		of  = "\"${BASH_SOURCE[0]}\" \"$BASH_SOURCE\"\n"
		lib = "f() { inF " + of + "}\ninLib " + of
		top = "g() { inG " + of + "}\ntop " + of + ". ./sub/lib.sh\nf\ng\nHERE=\"$(cd \"$(dirname \"${BASH_SOURCE[0]}\")/..\" && pwd)\"\ncd sub\nrun \"$HERE\"\n"
	)
	read := func(path string, _ int) ([]shellline.Complete, bool) {
		script, unread := shellline.Parse(lib)
		return script, unread == -1 && path == "/app/sub/lib.sh"
	}
	call := Call{Shell: Bash, Name: "/app/x.sh", Script: true, Dir: textValue("/app"), Read: read}
	require.Equal(t, "top /app/x.sh /app/x.sh\ninLib ./sub/lib.sh ./sub/lib.sh\ninF ./sub/lib.sh ./sub/lib.sh\ninG /app/x.sh /app/x.sh\nrun /", shown{follow(t, top, &call)}.String())
	for name, c := range map[string]Call{
		"a text given to bash":              {Shell: Bash, Name: "bash", Dir: textValue("/app")},
		"a shell that has no such variable": {Shell: Dash, Name: "x.sh", Script: true, Dir: textValue("/app")},
	} {
		require.NotContains(t, shown{follow(t, "run \"$BASH_SOURCE\"", &c)}.String(), c.Name, name)
	}
}
