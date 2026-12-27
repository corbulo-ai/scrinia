package shellrun

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/shellline"
)

// example is a script beside what a shell printed for it. The programs it runs are three: say and ok succeed, no fails; each prints
// its name, its arguments in brackets, and the variable A as it was given to it.
type example struct {
	Shell, Text string
	Log         bool // Prints is what each program wrote to a file: with X, Y, Z and its directory, and wherever its output went
	Open        bool // the answer is made without the arguments and the variables, and then looked at for each of the calls
	Calls       []struct {
		Args   []string
		Env    map[string]string
		Prints string
	}
}

// succeeds is whether a program does. Another than the three is not there: nothing is printed, and it fails.
func succeeds(program string) bool { return program == "say" || program == "ok" }

// world is one call of a script: it decides what an answer leaves open.
type world struct {
	*Result
	args []string
	env  map[string]string
	dash bool
	log  bool
	bad  string // a condition or a piece the call does not decide
}

// TestAgainstShells: for scripts made at random (testdata/shells-*.json), the runs the answer gives are those the shell made, in
// their order and with their words. A round of a loop that is not followed one by one may be made any number of times.
func TestAgainstShells(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("testdata/shells-*.json")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	var said []string
	complete, decided, claimed, gaps, wrong := 0, 0, 0, map[string]int{}, 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		require.NoError(t, err)
		var cases []example
		require.NoError(t, json.Unmarshal(b, &cases))
		for _, c := range cases {
			script, unread := shellline.Parse(c.Text)
			require.Equal(t, -1, unread, c.Text)
			for _, run := range c.Calls {
				call := &Call{
					Shell: map[string]Shell{"dash": Dash, "bash": Bash, "busybox": Busybox, "sh": Any}[c.Shell], Name: "./t.sh", ArgsOpen: c.Open, EnvOpen: c.Open, Dir: textValue("/case"),
					Status: func(ws []string) (bool, bool) { return succeeds(ws[0]), true },
				}
				if !c.Open {
					call.Env = map[string]Value{}
					for name, v := range run.Env {
						call.Env[name] = textValue(v)
					}
					for _, a := range run.Args {
						call.Args = append(call.Args, textValue(a))
					}
				}
				r := Follow(script, call)
				loose := false // something that runs may not be named: what is, was run, in its order
				if i := slices.IndexFunc(r.Gaps, func(g Gap) bool { return !g.Shown }); i >= 0 {
					gaps[r.Gaps[i].What]++
					if loose = true; slices.ContainsFunc(r.Gaps, func(g Gap) bool { return g.Ends || g.What == "read as bash has it" && c.Shell != "bash" }) {
						continue
					}
				}
				w := &world{Result: r, args: run.Args, env: run.Env, dash: c.Shell == "dash", log: c.Log}
				want := w.pattern(loose)
				if loose {
					claimed++
				} else if complete++; w.bad == "" {
					decided++
				}
				if !regexp.MustCompile(want).MatchString(run.Prints) {
					wrong++
					said = append(said, fmt.Sprintf("%s with %q %q\n%s\n--- the shell\n%s--- the answer\n%s\n%s", c.Shell, run.Args, run.Env, c.Text, run.Prints, shown{r}, w.bad))
				}
			}
		}
	}
	slices.SortFunc(said, func(a, b string) int { return len(a) - len(b) })
	for _, s := range said[:min(5, len(said))] { // the shortest
		t.Error(s)
	}
	t.Logf("%d answers without a gap, %d of them wrong, %d decided to the last word; %d with one, for what they say; with a gap, by the first: %v", complete, wrong, decided, claimed, gaps)
	require.Zero(t, wrong)
	require.Greater(t, complete, 100)
}

// pattern is what the shell prints when the answer is right; loose: with any lines between those it says.
func (w *world) pattern(loose bool) string {
	var out strings.Builder
	between := ""
	if loose {
		between = `(?:[^\n]*\n)*?`
	}
	out.WriteString(`\A`)
	round := []int{} // the rounds the last run stood in
	for _, r := range w.Runs {
		in, holds := w.way(r.Way)
		if holds == no || r.How == Read && !w.log { // what it prints the script reads
			continue
		}
		same := 0
		for same < len(in) && same < len(round) && in[same] == round[same] {
			same++
		}
		out.WriteString(strings.Repeat(")*", len(round)-same) + strings.Repeat("(?:", len(in)-same))
		round = in
		line := w.line(r)
		if holds != yes {
			line = "(?:" + line + ")?"
		}
		out.WriteString(between + line)
	}
	out.WriteString(strings.Repeat(")*", len(round)) + between + `\z`)
	return out.String()
}

var maybeSo = Lit{Cond: -1}

// way is whether a way is taken, and the rounds of loops it is in from the outermost.
func (w *world) way(i int) (rounds []int, holds Lit) {
	holds = yes
	for ; i != 0; i = w.Ways[i].Up {
		x := w.Ways[i]
		var h Lit
		switch {
		case x.Unless:
			_, h = w.way(x.If.Cond)
			h = contrary(h)
		case w.Conds[x.If.Cond].Kind == Round:
			rounds = append(rounds, x.If.Cond)
			if holds == yes {
				holds = maybeSo
			}
			continue
		default:
			h = w.lit(x.If)
		}
		if h == no {
			return nil, no
		}
		if h != yes {
			holds = maybeSo
		}
	}
	slices.Reverse(rounds)
	return rounds, holds
}

func contrary(l Lit) Lit {
	if l == maybeSo {
		return l
	}
	return l.not()
}

func (w *world) lit(l Lit) Lit {
	h := w.cond(w.Conds[l.Cond])
	if l.Not {
		return contrary(h)
	}
	return h
}

func (w *world) cond(c Cond) Lit {
	x, xOK := w.text(c.X)
	y, yOK := w.text(c.Y)
	switch c.Kind {
	case Always:
		return yes
	case Both, Either:
		a, b := w.lit(c.A), w.lit(c.B)
		stop, on := no, yes
		if c.Kind == Either {
			stop, on = yes, no
		}
		switch {
		case a == stop || b == stop:
			return stop
		case a == on && b == on:
			return on
		}
	case Reached:
		_, h := w.way(c.Run)
		return h
	case IsSet:
		if len(c.X) == 1 && c.X[0].N == 0 {
			switch p := c.X[0]; p.Kind {
			case Outside:
				_, ok := w.env[p.Name]
				return litOf(ok)
			case Argument:
				if n, err := strconv.Atoi(p.Name); err == nil {
					return litOf(n <= len(w.args))
				}
			}
		}
	case NonEmpty:
		if xOK {
			return litOf(x != "")
		}
	case Same:
		if xOK && yOK {
			return litOf(x == y)
		}
	case Matches:
		if xOK {
			return litOf(match(c.Pattern, x))
		}
	case Compares:
		a, errA := strconv.ParseInt(x, 10, 64)
		b, errB := strconv.ParseInt(y, 10, 64)
		if xOK && yOK {
			return litOf(errA == nil && errB == nil && compare(c.Test, a, b))
		}
	case Succeeds:
		first := w.Runs[c.Run].Words[0]
		if ws, ok := w.words([]Word{first}); ok && len(ws) > 0 { // what it is given says nothing of how it ends
			return litOf(succeeds(ws[0]))
		}
	case Holds:
		if c.Test == pastLast {
			return litOf(!w.dash)
		}
	}
	w.bad = shown{w.Result}.lit(Lit{Cond: slices.IndexFunc(w.Conds, func(d Cond) bool { return d.Kind == c.Kind && d.At == c.At })})
	return maybeSo
}

// text is a value in this call.
func (w *world) text(v Value) (string, bool) {
	var out strings.Builder
	for _, p := range v {
		s, ok := "", true
		switch p.Kind {
		case Text:
			s = p.Text
		case Outside:
			s = w.env[p.Name]
		case Argument:
			before, _ := strconv.Atoi(p.Text)
			switch n, err := strconv.Atoi(p.Name); {
			case p.N != 0:
				ok = false
			case err == nil && n <= len(w.args):
				s = w.args[n-1]
			case p.Name == "#":
				s = strconv.Itoa(max(len(w.args)-before, 0))
			case p.Name == "@", p.Name == "*":
				s = strings.Join(w.args[min(before, len(w.args)):], " ")
			}
		case Choice:
			switch w.lit(p.If) {
			case yes:
				s, ok = w.text(p.X)
			case no:
				s, ok = w.text(p.Y)
			default:
				ok = false
			}
		default:
			ok = false
		}
		if !ok {
			return "", false
		}
		out.WriteString(s)
	}
	return out.String(), true
}

func (w *world) words(ws []Word) ([]string, bool) {
	var out []string
	for _, x := range ws {
		switch {
		case x.Group:
			side := x.X
			if h := w.lit(x.If); h == no {
				side = x.Y
			} else if h != yes {
				return nil, false
			}
			more, ok := w.words(side)
			if !ok {
				return nil, false
			}
			out = append(out, more...)
		case x.Many && len(x.Value) == 1 && x.Value[0].Kind == Argument && x.Value[0].Name == "@" && x.Value[0].N == 0:
			before, _ := strconv.Atoi(x.Value[0].Text)
			for _, a := range w.args[min(before, len(w.args)):] {
				if x.Whole {
					out = append(out, a)
				} else {
					out = append(out, strings.Fields(a)...)
				}
			}
		default:
			cur, has := "", !x.Many
			for _, p := range x.Value {
				s, ok := w.text(Value{p})
				if !ok {
					return nil, false
				}
				if !p.Split {
					cur, has = cur+s, true
					continue
				}
				for i, f := range strings.FieldsFunc(s, blank) {
					if has && (i > 0 || blank(rune(s[0]))) {
						out, cur = append(out, cur), ""
					}
					cur, has = cur+f, true
				}
				if has && s != "" && blank(rune(s[len(s)-1])) {
					out, cur, has = append(out, cur), "", false
				}
			}
			if has {
				out = append(out, cur)
			}
		}
	}
	return out, true
}

// given is the pattern of a variable as a run is given it.
func (w *world) given(r Run, name string) string {
	v, set := w.env[name]
	for e := r.Env; e != 0; e = w.Envs[e].Up {
		x := w.Envs[e]
		if x.Any {
			return `[^\n]*`
		}
		if x.Name != name {
			continue
		}
		if h := w.lit(x.If); h == no {
			continue
		} else if h != yes {
			return `[^\n]*`
		}
		if set = !x.Unset; set {
			var known bool
			if v, known = w.text(x.Value); !known {
				return `[^\n]*`
			}
		}
		break
	}
	if !set {
		v = "unset"
	}
	return regexp.QuoteMeta(v)
}

// line is the pattern of what a run prints.
func (w *world) line(r Run) string {
	if program, ok := w.text(r.Words[0].Value); ok && !r.Words[0].Many && !r.Words[0].Group && !succeeds(program) && program != "no" {
		return ""
	}
	ws, ok := w.words(r.Words)
	if !ok {
		return `[^\n]*\n`
	}
	if len(ws) == 0 || !succeeds(ws[0]) && ws[0] != "no" {
		return ""
	}
	out := ws[0]
	for _, s := range ws[1:] {
		out += " [" + s + "]"
	}
	out = regexp.QuoteMeta(out) + " A=" + w.given(r, "A")
	if !w.log {
		return out + `\n`
	}
	for _, name := range []string{"X", "Y", "Z"} {
		out += " " + name + "=" + w.given(r, name)
	}
	dir, ok := w.text(r.Dir)
	if out += " in "; ok {
		return out + regexp.QuoteMeta(dir) + `\n`
	}
	return out + `[^\n]*\n`
}
