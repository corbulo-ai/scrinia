package shellrun

import (
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/shellline"
)

func parseDecimal(s string) (int64, error) { return strconv.ParseInt(s, 10, 64) }

// special are the builtins before which a variable stays set in some shells.
var special = map[string]bool{":": true, ".": true, "break": true, "continue": true, "eval": true, "exec": true, "exit": true, "export": true, "readonly": true, "return": true, "set": true, "shift": true, "times": true, "trap": true, "unset": true}

var builtins map[string]func(*runner, *shellline.Node, []Word) Lit

func init() { // the builtins call what looks them up
	builtins = map[string]func(*runner, *shellline.Node, []Word) Lit{
		":": holds(yes), "true": holds(yes), "false": holds(no), "umask": holds(yes), "ulimit": maybe,
		"kill": func(r *runner, n *shellline.Node, ws []Word) Lit {
			r.out.Kills = append(r.out.Kills, Kill{Runs: len(r.out.Runs), File: r.file, At: n.I})
			return maybe(r, n, ws)
		},
		"type": maybe, "hash": maybe, "jobs": maybe, "times": holds(yes), "bg": maybe, "fg": maybe, "disown": maybe,
		"[": func(r *runner, n *shellline.Node, ws []Word) Lit {
			if s, ok := ws[len(ws)-1].Value.text(); !ok || s != "]" {
				r.gap(n.I, "[ without ]", false, false)
				return no
			}
			return r.bracket(n.I, ws[1:len(ws)-1])
		},
		"test": func(r *runner, n *shellline.Node, ws []Word) Lit { return r.bracket(n.I, ws[1:]) },
		"wait": func(r *runner, n *shellline.Node, ws []Word) Lit {
			if len(ws) == 1 {
				return yes
			}
			return maybe(r, n, ws) // what it waited for says it
		},
		"echo":   echo,
		"printf": printf,
		"pwd": func(r *runner, _ *shellline.Node, _ []Word) Lit {
			r.prints(join(r.here(r.dir), textValue("\n")), true)
			return yes
		},
		"dirname":  func(r *runner, n *shellline.Node, ws []Word) Lit { return r.ofPath(n, ws, path.Dir) },
		"basename": func(r *runner, n *shellline.Node, ws []Word) Lit { return r.ofPath(n, ws, path.Base) },
		"cd":       cd,
		"pushd":    pushd,
		"popd":     pushd,
		"exit":     func(r *runner, n *shellline.Node, ws []Word) Lit { r.leave(exits, 0, r.given(ws)); return no },
		"return": func(r *runner, n *shellline.Node, ws []Word) Lit {
			if len(r.calls) == 0 && len(r.reading) == 0 {
				r.gap(n.I, "return outside a function", false, true)
			}
			r.leave(returns, 0, r.given(ws))
			return no
		},
		"break":    func(r *runner, n *shellline.Node, ws []Word) Lit { return r.leaves(n, ws, breaks) },
		"continue": func(r *runner, n *shellline.Node, ws []Word) Lit { return r.leaves(n, ws, continues) },
		"exec":     exec,
		"eval": func(r *runner, n *shellline.Node, ws []Word) Lit {
			var v Value
			for i, w := range ws[1:] {
				if w.Many || w.Group {
					v = r.unknownValue("eval")
					break
				}
				if i > 0 {
					v = join(v, textValue(" "))
				}
				v = join(v, w.Value)
			}
			return r.eval(n.I, v)
		},
		".": (*runner).source, "source": (*runner).source,
		"export": declare, "readonly": declare, "local": declare, "declare": declare, "typeset": declare,
		"unset": unset, "shift": shift, "set": set, "trap": trap, "read": read, "command": command,
		"getopts": func(r *runner, n *shellline.Node, ws []Word) Lit {
			if len(ws) > 2 {
				r.opened(n.I, ws[2:3], "getopts")
			}
			for _, name := range []string{"OPTARG", "OPTIND"} {
				r.assign(name, r.unknownValue("getopts"))
			}
			return r.cond(Cond{Kind: Holds, Test: "getopts", At: n.I})
		},
		"let": func(r *runner, n *shellline.Node, ws []Word) Lit {
			r.opened(n.I, ws[1:], "let")
			return maybe(r, n, ws)
		},
		"alias": alias, "shopt": shopt, "enable": unread("enable"), "builtin": command, "coproc": unread("coproc"),
		"mapfile": mapfile,
	}
	builtins["readarray"] = builtins["mapfile"]
}

func holds(l Lit) func(*runner, *shellline.Node, []Word) Lit {
	return func(*runner, *shellline.Node, []Word) Lit { return l }
}

// maybe is a builtin whose status is not known.
func maybe(r *runner, n *shellline.Node, ws []Word) Lit {
	r.prints(nil, false)
	name, _ := ws[0].Value.text()
	return r.cond(Cond{Kind: Holds, Test: name, Words: ws, At: n.I})
}

func unread(what string) func(*runner, *shellline.Node, []Word) Lit {
	return func(r *runner, n *shellline.Node, _ []Word) Lit {
		r.gap(n.I, what, true, false)
		return yes
	}
}

// pushd is popd too: the directory is another, and nothing else is.
func pushd(r *runner, n *shellline.Node, ws []Word) Lit {
	r.gap(n.I, mustText(ws[0].Value), false, false)
	r.changes++
	r.old, r.dir = r.here(r.dir), r.unknownValue("pushd")
	return maybe(r, n, ws)
}

// alias gives a command another meaning: in bash not in a script, where shopt has not asked for it.
func alias(r *runner, n *shellline.Node, _ []Word) Lit {
	r.gap(n.I, "alias", r.call.Shell != Bash, false)
	return yes
}

// matching are the options of shopt that say only which files a pattern is (Globs), or nothing of a script.
var matching = map[string]func(g *Globs, on bool){
	"nullglob": func(g *Globs, on bool) { g.None = on }, "dotglob": func(g *Globs, on bool) { g.Dots = on }, "globstar": func(g *Globs, on bool) { g.Deep = on },
	"nocaseglob": func(g *Globs, _ bool) { g.Unsure = true }, "extglob": func(*Globs, bool) {}, "checkwinsize": func(*Globs, bool) {}, "histappend": func(*Globs, bool) {},
}

func shopt(r *runner, n *shellline.Node, ws []Word) Lit {
	sets, on := false, false
	for _, w := range ws[1:] {
		s, ok := w.Value.text()
		if !ok || w.Many || w.Group || matching[s] == nil && s != "-s" && s != "-u" {
			r.gap(n.I, "shopt", true, false)
			r.globs.Unsure = true
			return maybe(r, n, ws)
		}
		if matching[s] == nil {
			sets, on = true, s == "-s"
		} else if sets {
			matching[s](&r.globs, on)
		}
	}
	r.globs.Unsure = r.globs.Unsure || r.call.Shell != Bash // of the others most have no such builtin
	return yes
}

// listed makes the variable a word names an array of any length.
func (r *runner) listed(at int, w Word, why string) {
	s, ok := w.Value.text()
	if !ok || w.Many || w.Group || !isName(s) {
		r.sets(at, why)
		return
	}
	r.set(s, cell{array: true, list: []Word{{Value: r.unknownValue(why), Many: true}}, set: yes, exported: r.get(s).exported})
}

// mapfile reads lines into an array, MAPFILE where it names none.
func mapfile(r *runner, n *shellline.Node, ws []Word) Lit {
	to, end, cut, plain := Word{Value: textValue("MAPFILE")}, "\n", false, true
	for i := 1; i < len(ws); i++ {
		s := mustText(ws[i].Value)
		switch {
		case !strings.HasPrefix(s, "-"):
			to = ws[i]
		case s == "-t":
			cut = true
		case (s == "-d" || s == "-td") && i+1 < len(ws):
			i++
			cut = cut || s == "-td"
			d, ok := ws[i].Value.text()
			plain = plain && ok && d == ""
			end = "\x00"
		default:
			plain = false
			if strings.IndexByte("dnOsuCc", s[len(s)-1]) >= 0 {
				i++ // its value
			}
		}
	}
	r.took++
	r.listed(n.I, to, "mapfile")
	if name, _ := to.Value.text(); plain && cut && r.reads.by() > 0 && isName(name) {
		c := r.get(name)
		line := Value{{Kind: Unknown, Name: OneOf, Text: end, N: r.next(), X: r.reads}}
		c.list = []Word{{Many: true, Value: Value{{Kind: Unknown, Name: EachOf, N: r.next(), X: line}}}}
		r.set(name, c)
	}
	return maybe(r, n, ws)
}

// opened are variables a builtin sets to what is not known.
func (r *runner) opened(at int, ws []Word, why string) {
	for _, w := range ws {
		s, ok := w.Value.text()
		if !ok || w.Many || w.Group {
			r.sets(at, why)
			return
		}
		if m := word.FindString(s); isName(m) {
			r.assign(m, r.unknownValue(why))
		}
	}
}

// given is the status exit and return are given: that of the last command without one.
func (r *runner) given(ws []Word) Lit {
	if len(ws) < 2 {
		return r.now(r.last)
	}
	if s, ok := ws[1].Value.text(); ok && !ws[1].Many && !ws[1].Group {
		return litOf(strings.Trim(s, "0") == "" || s == "256")
	}
	return r.cond(Cond{Kind: Compares, Test: "-eq", X: ws[1].Value, Y: textValue("0")})
}

// leaves leaves loops.
func (r *runner) leaves(n *shellline.Node, ws []Word, kind leaving) Lit {
	loops := 1
	if len(ws) > 1 {
		k, err := strconv.Atoi(mustText(ws[1].Value))
		if err != nil || k < 1 {
			r.gap(n.I, "break", true, true)
			return yes
		}
		loops = k
	}
	if r.depth == 0 {
		r.gap(n.I, "break outside a loop", false, true) // or in a subshell of one, which some leave
		return yes
	}
	r.leave(kind, min(loops, r.depth), yes)
	return yes
}

func echo(r *runner, n *shellline.Node, ws []Word) Lit {
	ws = ws[1:]
	end := "\n"
	if len(ws) > 0 && !ws[0].Group && mustText(ws[0].Value) == "-n" {
		ws, end = ws[1:], ""
	}
	var v Value
	for i, w := range ws {
		s, exact := w.Value.text()
		if w.Many || w.Group || !exact || strings.Contains(s, `\`) || i == 0 && strings.HasPrefix(s, "-") {
			if w.Many || w.Group || exact {
				r.prints(nil, false)
				return yes
			}
		}
		if i > 0 {
			v = join(v, textValue(" "))
		}
		v = join(v, w.Value)
	}
	r.prints(join(v, textValue(end)), true)
	return yes
}

// printf puts words in the places %s of a format; another is not read.
func printf(r *runner, n *shellline.Node, ws []Word) Lit {
	if len(ws) > 2 && mustText(ws[1].Value) == "-v" {
		if r.call.Shell != Bash {
			r.differs(n.I)
		}
		r.opened(n.I, ws[2:3], "printf -v")
		return yes
	}
	format, ok := "", len(ws) > 1 && !ws[1].Many && !ws[1].Group
	if ok {
		format, ok = ws[1].Value.text()
	}
	format = strings.ReplaceAll(format, `\n`, "\n")
	parts := strings.Split(format, "%s")
	if !ok || strings.ContainsAny(strings.Join(parts, ""), `%\`) || strings.HasPrefix(format, "-") || len(ws)-2 != len(parts)-1 {
		r.prints(nil, false)
		return yes
	}
	v := textValue(parts[0])
	for i, w := range ws[2:] {
		if w.Many || w.Group {
			r.prints(nil, false)
			return yes
		}
		v = join(join(v, w.Value), textValue(parts[i+1]))
	}
	r.prints(v, true)
	return yes
}

// ofPath is dirname or basename of one path; with more words, or one not known, it is a program like any other.
func (r *runner) ofPath(n *shellline.Node, ws []Word, f func(string) string) Lit {
	if len(ws) == 2 && !ws[1].Many && !ws[1].Group {
		if s, ok := ws[1].Value.text(); ok && s != "" && !strings.HasPrefix(s, "-") {
			r.prints(textValue(f(s)+"\n"), true)
			return yes
		}
	}
	return r.run(n, ws, r.how)
}

func cd(r *runner, n *shellline.Node, ws []Word) Lit {
	for len(ws) > 1 && !ws[1].Group && (mustText(ws[1].Value) == "--" || mustText(ws[1].Value) == "-P" || mustText(ws[1].Value) == "-L") {
		ws = slices.Delete(slices.Clone(ws), 1, 2)
	}
	was, is := r.here(r.dir), yes
	r.changes++
	switch {
	case len(ws) == 1 && len(n.Sets) > 0: // HOME=/x cd
		r.dir = r.unknownValue("cd")
	case len(ws) == 1:
		r.dir = r.get("HOME").value
	case len(ws) > 2 || ws[1].Many || ws[1].Group:
		r.dir, is = r.unknownValue("cd"), r.cond(Cond{Kind: Holds, Test: "cd", Words: ws, At: n.I})
	case mustText(ws[1].Value) == "-":
		if r.dir = r.here(r.old); r.dir == nil {
			r.dir = r.unknownValue("cd -")
		}
		r.prints(join(r.here(r.dir), textValue("\n")), true)
	case len(ws[1].Value) == 0: // "": the shells differ
		r.gap(n.I, `cd ""`, false, false)
	default:
		is = r.one(n.I, "-d", ws[1].Value)
		if p, ok := r.path(ws[1]); ok {
			if d, known := was.text(); known && (d == p || strings.HasPrefix(d, strings.TrimSuffix(p, "/")+"/")) { // it stands in it
				is = yes
			}
			r.dir = textValue(p)
			if s := mustText(ws[1].Value); !path.IsAbs(s) && !strings.HasPrefix(s, ".") && r.vars["CDPATH"] != nil {
				r.dir = r.unknownValue("CDPATH") // looked for there first
			}
		} else if s := ws[1].Value[0]; s.Kind == Text && strings.HasPrefix(s.Text, "/") {
			r.dir = ws[1].Value
		} else if s.Kind == Text || s.Name == OneOf { // an OneOf may be absolute
			r.dir = join(join(r.here(r.dir), textValue("/")), ws[1].Value)
		} else {
			r.dir = r.unknownValue("cd")
		}
	}
	before := r.old
	if r.old = was; is != yes {
		if r.old = r.unknownValue("cd"); before != nil {
			r.old = r.eitherValue(is, was, before)
		}
	}
	if is != yes && !sameValue(r.dir, was) {
		if r.dir, r.went = r.eitherValue(is, r.dir, was), is; r.tested {
			r.went = no // cd x && …: what follows is said to run where it arrived, and the rest is not
		}
	}
	return is
}

// arrived goes on in the directory the last cd names, where the script looks at no failure of it.
func (r *runner) arrived() {
	if !r.tested && len(r.dir) == 1 && r.dir[0].Kind == Choice && r.dir[0].If == r.went {
		r.dir, r.old = r.dir[0].X, r.dir[0].Y
	}
}

// exec runs a program in the place of the shell; without one it is its redirections alone.
func exec(r *runner, n *shellline.Node, ws []Word) Lit {
	if len(ws) == 1 {
		r.redirect(n.Redirects)
		return yes
	}
	for len(ws) > 1 && !ws[1].Group && strings.HasPrefix(mustText(ws[1].Value), "-") {
		r.gap(n.I, "an option of exec", false, false)
		options := 1
		if strings.HasSuffix(mustText(ws[1].Value), "a") { // the name it is to go by
			options = 2
		}
		ws = append(ws[:1:1], ws[min(1+options, len(ws)):]...)
	}
	if len(ws) == 1 {
		return yes
	}
	how := InPlace
	if r.how != Waited {
		how = r.how
	}
	at := len(r.out.Runs)
	status := r.run(n, ws[1:], how)
	if r.dead {
		return no
	}
	if len(r.out.Runs) > at {
		r.leave(replaced, 0, status)
	}
	return status
}

// command runs a program or a builtin, never a function; with -v it asks whether there is one.
func command(r *runner, n *shellline.Node, ws []Word) Lit {
	if len(ws) == 1 {
		return yes
	}
	name, ok := ws[1].Value.text()
	if ok && (name == "-v" || name == "-V") {
		r.prints(nil, false)
		return r.cond(Cond{Kind: Holds, Test: "command -v", Words: ws[2:], At: n.I})
	}
	if ok && strings.HasPrefix(name, "-") { // what follows may be cd
		r.gap(n.I, "an option of command", true, false)
		return yes
	}
	if build := builtins[name]; ok && build != nil && !ws[1].Group {
		return build(r, n, ws[1:])
	}
	return r.run(n, ws[1:], r.how)
}

// declare is export, readonly, local, declare and typeset.
func declare(r *runner, n *shellline.Node, ws []Word) Lit {
	name := mustText(ws[0].Value)
	if (name == "declare" || name == "typeset") && r.call.Shell != Bash {
		r.differs(n.I)
	}
	fixes := name == "readonly"
	own := name != "export" && name != "readonly" && r.locals != nil
	exported, off, list := name == "export", false, false
	for _, w := range n.Words[1:] { // as they are written: a value is not split here
		if s := w.Text; strings.HasPrefix(s, "-") || strings.HasPrefix(s, "+") {
			switch {
			case name == "export" && s == "-n":
				off = true
			case name == "export" && s == "-p":
			case strings.ContainsAny(s, "aA"):
				list = true
				exported = exported || strings.Contains(s, "x")
			case strings.Trim(s, "-rgx") == "":
				exported = exported || strings.Contains(s, "x")
				own = own && !strings.Contains(s, "g")
				fixes = fixes || strings.Contains(s, "r")
			default:
				r.sets(n.I, name+" "+s)
			}
			continue
		}
		at, value, set, appends := splitAssign(r.namedBy(w))
		if !isName(at) {
			r.gap(n.I, name, false, r.call.Shell != Bash) // of a name that is none the others end
			r.anyVariable()
			continue
		}
		was := r.get(at)
		if own {
			*r.locals = append(*r.locals, change{name: at, was: &was})
		}
		c := was
		switch {
		case w.Set != nil && w.Set.List:
			c = cell{array: true, list: r.words(w.Set.Words), set: yes, exported: was.exported}
		case set:
			v := r.value(value)
			if appends {
				v = join(was.value, v)
			}
			c = cell{value: v, set: yes, exported: was.exported}
		case list:
			c = cell{array: true, set: yes, exported: no}
		case own && r.call.Shell == Any:
			r.gap(n.I, "local without a value", false, false)
			c.value, c.set = r.unknownValue("local"), r.cond(Cond{Kind: Holds, Test: "local", At: n.I})
		case own && r.call.Shell != Dash:
			c = cell{set: no, exported: was.exported}
		}
		if exported || r.export && set {
			c.exported = yes
		}
		if off {
			c.exported = no
		}
		if set || !was.fixed {
			r.give(at, c)
		} else {
			r.set(at, c)
		}
		if fixes {
			c.fixed = true
			r.set(at, c)
		}
	}
	return yes // whatever a $(…) in it said
}

// namedBy is w, a word given to a builtin, with the parts its name is made of as the text they are ("$name=$value"). Unquoted ones stay:
// the shells differ in what they split there.
func (r *runner) namedBy(w shellline.Word) shellline.Word {
	if len(w.Parts) == 0 || w.Set != nil || slices.ContainsFunc(w.Parts, func(p shellline.Part) bool { return !p.Quoted }) {
		return w
	}
	name := ""
	for i, p := range w.Parts {
		text := p.Text
		if p.Kind != shellline.PartText {
			var ok bool
			if text, ok = r.part(p).text(); !ok {
				return w
			}
		}
		name += text
		if strings.Contains(text, "=") || i == len(w.Parts)-1 {
			at := p
			at.Kind, at.Text = shellline.PartText, name
			w.Parts = append([]shellline.Part{{Kind: at.Kind, Text: at.Text, Quoted: true, I: at.I, J: at.J}}, w.Parts[i+1:]...)
			return w
		}
	}
	return w
}

// splitAssign is NAME=value or NAME+=value of a word given to a builtin.
func splitAssign(w shellline.Word) (name string, value []shellline.Part, set, appends bool) {
	if len(w.Parts) == 0 || w.Parts[0].Kind != shellline.PartText {
		return "", nil, false, false
	}
	first := w.Parts[0]
	name, rest, set := strings.Cut(first.Text, "=")
	if !set {
		if len(w.Parts) > 1 {
			return "", nil, false, false
		}
		return name, nil, false, false
	}
	name, appends = strings.CutSuffix(name, "+")
	first.Text = rest
	value = append(value, first)
	return name, append(value, w.Parts[1:]...), true, appends
}

func unset(r *runner, n *shellline.Node, ws []Word) Lit {
	functions := false
	for _, w := range ws[1:] {
		s, ok := w.Value.text()
		switch {
		case !ok || w.Many || w.Group:
			r.gap(n.I, "unset", false, r.call.Shell != Bash)
			r.anyVariable()
			return yes
		case s == "-f":
			functions = true
		case s == "-v":
		case functions:
			r.define(s, nil)
		case strings.HasSuffix(s, "]") && isName(s[:max(strings.IndexByte(s, '['), 0)]):
			r.listed(n.I, Word{Value: textValue(s[:strings.IndexByte(s, '[')])}, "unset")
		case !isName(s):
			r.gap(n.I, "unset "+s, false, r.call.Shell != Bash)
		case r.isFixed(s):
		default:
			if s == "IFS" {
				r.split = false
			}
			r.set(s, cell{set: no, exported: no})
		}
	}
	return yes
}

// pastLast is what a condition says of the shell where a script shifts more arguments than there are: dash ends there.
const pastLast = "the shell goes on after a shift past the last"

func shift(r *runner, n *shellline.Node, ws []Word) Lit {
	by := 1
	if len(ws) > 1 {
		k, err := strconv.Atoi(mustText(ws[1].Value))
		if err != nil || k < 0 {
			r.gap(n.I, "shift", false, true)
			r.args, r.argsOpen, r.skipped, r.inRound = nil, true, 0, r.next()
			return yes
		}
		by = k
	}
	r.changes++
	if by <= len(r.args) {
		r.args = r.args[by:]
		return yes
	}
	if !r.argsOpen {
		r.gap(n.I, "shift past the last", false, true)
		return no
	}
	enough := r.enough(by)
	if enough != yes {
		switch r.call.Shell {
		case Dash:
			r.must(n.I, enough)
		case Any: // dash ends there, the others go on
			r.must(n.I, r.or(enough, r.cond(Cond{Kind: Holds, Test: pastLast, At: n.I})))
		}
		if r.dead {
			return no
		}
		if by > 1 && r.now(enough) != yes { // it shifts nothing where there are fewer
			r.args, r.argsOpen, r.skipped, r.inRound = nil, true, 0, r.next()
			return enough
		}
	}
	r.skipped += by - len(r.args)
	r.args = nil
	return enough
}

// enough is whether there are that many arguments, by what the way here says of how many there are, or of the first.
func (r *runner) enough(by int) Lit {
	if by <= len(r.args) {
		return yes
	}
	l := r.count(by - len(r.args))
	if by-len(r.args) > 1 {
		return l
	}
	first := Value{{Kind: Argument, Name: strconv.Itoa(1 + r.skipped), N: r.inRound}}
	for _, h := range r.held {
		c := &r.out.Conds[h.Cond]
		if h.Not || !sameValue(c.X, first) {
			continue
		}
		if t, ok := c.Y.text(); c.Kind == IsSet || c.Kind == NonEmpty || c.Kind == Same && ok && t != "" {
			return yes
		}
	}
	return l
}

// count is whether there are at least n of the arguments that are not known.
func (r *runner) count(n int) Lit {
	if n <= 0 {
		return yes
	}
	of := func(n int) Cond {
		return Cond{Kind: Compares, Test: "-ge", X: Value{{Kind: Argument, Name: "#", N: r.inRound, Text: strconv.Itoa(r.skipped)}}, Y: textValue(strconv.Itoa(n))}
	}
	for more := n + 1; more < n+most; more++ {
		if i, ok := r.index[of(more).key()]; ok && r.now(Lit{Cond: i}) == yes {
			return yes
		}
	}
	return r.now(r.cond(of(n)))
}

func set(r *runner, n *shellline.Node, ws []Word) Lit {
	for i := 1; i < len(ws); i++ {
		s, ok := ws[i].Value.text()
		if v := ws[i].Value; ws[i].Group || !ok && (len(v) == 0 || v[0].Kind != Text || strings.ContainsAny(v[0].Text[:1], "-+")) {
			r.gap(n.I, "set", false, true) // the value may be an option or the first argument
			r.args, r.argsOpen, r.skipped, r.inRound = nil, true, 0, r.next()
			return yes
		}
		if !ok || ws[i].Many || s == "" || s[0] != '-' && s[0] != '+' {
			r.arguments(ws[i:])
			return yes
		}
		if s == "--" {
			r.arguments(ws[i+1:])
			return yes
		}
		on := s[0] == '-'
		for _, c := range s[1:] {
			switch c {
			case 'e':
				r.errexit = on
			case 'u':
				r.nounset = on
			case 'a':
				r.export = on
			case 'x', 'v', 'm', 'b', 'h', 'E', 'T':
			case 'f':
				r.globs.Off = on
			case 'o':
				i++
				if i >= len(ws) {
					return yes
				}
				switch name := mustText(ws[i].Value); name {
				case "errexit":
					r.errexit = on
				case "nounset":
					r.nounset = on
				case "allexport":
					r.export = on
				case "pipefail":
					if r.call.Shell == Any || r.call.Shell == Dash {
						r.gap(n.I, "set -o pipefail", false, true)
					}
					r.pipefail = on
				case "noglob":
					r.globs.Off = on
				case "xtrace", "verbose", "monitor", "errtrace", "functrace":
				default:
					r.gap(n.I, "set -o "+name, true, true)
				}
			default:
				r.gap(n.I, "set "+s, true, true)
			}
		}
	}
	return yes
}

func trap(r *runner, n *shellline.Node, ws []Word) Lit {
	if len(ws) > 1 && mustText(ws[1].Value) == "--" {
		ws = slices.Delete(slices.Clone(ws), 1, 2)
	}
	if len(ws) < 3 {
		return yes
	}
	s, ok := ws[1].Value.text()
	for _, w := range ws[2:] {
		switch signal := strings.TrimPrefix(mustText(w.Value), "SIG"); signal {
		case "EXIT", "0":
			if !ok || ws[1].Many || ws[1].Group {
				r.gap(n.I, "trap", false, false)
				continue
			}
			if r.trap = s; s == "-" {
				r.trap = ""
			}
		case "ERR", "DEBUG", "RETURN", "":
			r.gap(n.I, "trap "+signal, false, false)
			fallthrough
		default: // it may run at any time
			if !ok || s == "" || s == "-" {
				continue
			}
			r.beside(func() Lit {
				r.way = r.where(r.way, r.cond(Cond{Kind: Round, Test: signal, At: n.I}))
				return r.eval(n.I, textValue(s))
			})
		}
	}
	return yes
}

func read(r *runner, n *shellline.Node, ws []Word) Lit {
	some := false
	if name, end, ok := lineOf(ws); ok && r.lines.by() > 0 {
		r.assign(name, Value{{Kind: Unknown, Name: OneOf, Text: end, N: r.next(), X: r.lines}})
		return r.cond(Cond{Kind: Holds, Test: "read", At: n.I})
	}
	r.took++
	for i := 1; i < len(ws); i++ {
		s, ok := ws[i].Value.text()
		if ok && strings.HasPrefix(s, "-") {
			if len(s) > 1 && strings.IndexByte("dnNptu", s[len(s)-1]) >= 0 {
				i++ // its value
			} else if strings.Contains(s, "a") && i+1 < len(ws) {
				i++
				if r.call.Shell != Bash {
					r.differs(n.I)
				}
				some = true
				r.listed(n.I, ws[i], "read -a")
			}
			continue
		}
		some = true
		r.opened(n.I, ws[i:i+1], "typed or read")
	}
	if !some {
		r.assign("REPLY", r.unknownValue("typed or read"))
	}
	return r.cond(Cond{Kind: Holds, Test: "read", At: n.I})
}

// lineOf is the one variable a read of ws puts a line in, and what ends the line; ok is false where it reads another way.
func lineOf(ws []Word) (name, end string, ok bool) {
	end = "\n"
	for i := 1; i < len(ws); i++ {
		s, exact := ws[i].Value.text()
		switch {
		case !exact || ws[i].Many || ws[i].Group:
			return "", "", false
		case s == "-r":
		case (s == "-d" || s == "-rd") && i+1 < len(ws):
			i++
			if d, exact := ws[i].Value.text(); !exact || d != "" || ws[i].Many {
				return "", "", false
			}
			end = "\x00"
		case isName(s) && i+1 == len(ws):
			name = s
		default:
			return "", "", false
		}
	}
	return name, end, name != ""
}
