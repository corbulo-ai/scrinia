package shellrun

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/corbulo-ai/scrinia/internal/shellline"
)

// item is a piece of a word before it is split: split says that a text of it may give several words, or none.
type item struct {
	value Value
	split bool
	ends  bool // a word ends here ("$@")
	whole bool // the arguments not known, in quotes
	is    bool // it makes a word even when it is empty: it stood in quotes
}

// most is how many choices of one word are told apart, and longestTrim the text a pattern is tried on at every place of.
const most, longestTrim = 4, 4096

// textOfOne is how much text counts as one piece of work.
const textOfOne = 64

// value is what parts give where nothing is split: an assignment, a word looked at by case.
func (r *runner) value(parts []shellline.Part) Value {
	var out Value
	for i, p := range parts {
		if p.Kind == shellline.PartParam && (p.Name == "@" || p.Name == "*") && !p.Indexed && p.Op == "" && !p.Length {
			out = join(out, r.allArgs())
			continue
		}
		if p.Kind == shellline.PartText && !p.Quoted && i == 0 && p.I < p.J && strings.HasPrefix(p.Text, "~") {
			out = join(out, r.home(p))
			continue
		}
		out = join(out, r.part(p))
	}
	return r.made(parts, out)
}

// made is v, whose text counts as work: a script can double it with every round.
func (r *runner) made(parts []shellline.Part, v Value) Value {
	n := len(v)
	for _, p := range v {
		n += len(p.Text)
	}
	if n >= textOfOne && !r.spend(parts[0].I, n/textOfOne) {
		return nil
	}
	return v
}

// allArgs are the arguments as one text, a blank between them.
func (r *runner) allArgs() Value {
	if r.split {
		return r.unknownValue("IFS")
	}
	var out Value
	for i, a := range r.args {
		if i > 0 {
			out = join(out, textValue(" "))
		}
		out = join(out, a)
	}
	if r.argsOpen {
		out = join(out, Value{{Kind: Argument, Name: "*", N: r.inRound, Text: strconv.Itoa(r.skipped)}})
	}
	return out
}

// rest are the arguments that are not known, from the first of them that was not shifted out.
func (r *runner) rest() Value {
	return Value{{Kind: Argument, Name: "@", N: r.inRound, Text: strconv.Itoa(r.skipped)}}
}

// home is a text that starts with ~.
func (r *runner) home(p shellline.Part) Value {
	if rest := p.Text[1:]; rest == "" || rest[0] == '/' {
		return join(r.get("HOME").value, textValue(rest))
	}
	return r.unread(p.I, "~name", "~name")
}

// words are the words a list of them gives.
func (r *runner) words(ws []shellline.Word) []Word {
	var out []Word
	for _, w := range ws {
		if r.dead || !r.spend(w.I, 1) {
			return out
		}
		made := r.word(w)
		if len(made) > 1 && !r.spend(w.I, len(made)) {
			return nil
		}
		for i := range made {
			made[i].Value = r.made(w.Parts, made[i].Value)
		}
		out = append(out, made...)
	}
	return out
}

func (r *runner) word(w shellline.Word) []Word {
	var items []item
	for i, p := range w.Parts {
		switch {
		case p.Kind == shellline.PartText && !p.Quoted:
			if i == 0 && strings.HasPrefix(p.Text, "~") {
				items = append(items, item{value: r.home(p), is: true})
				continue
			}
			if p.Bash && r.call.Shell != Bash {
				r.differs(p.I)
			}
			if strings.ContainsAny(p.Text, "*?[") && w.Parts != nil && (len(w.Parts) != 1 || p.Text != "[") {
				if r.globs.Off && !r.globs.Unsure {
					items = append(items, item{value: r.written(p.Text), is: true})
					continue
				}
				r.unread(p.I, "which files", Files)
				globs := r.globs
				globs.Unsure = globs.Unsure || r.vars["GLOBIGNORE"] != nil
				items = append(items, item{value: Value{{Kind: Unknown, Name: Files, Text: p.Text, N: p.I + 1, X: r.here(r.dir), Globs: globs}}, split: true})
				continue
			}
			if r.call.Shell != Dash && strings.Contains(p.Text, "{") && (strings.Contains(p.Text, ",") || strings.Contains(p.Text, "..")) {
				items = append(items, item{value: r.unread(p.I, "braces", "braces"), split: true})
				continue
			}
			items = append(items, item{value: r.written(p.Text), is: p.Text != ""})
		case p.Kind == shellline.PartParam && p.Name == "@" && !p.Indexed && p.Op == "" && !p.Length && p.Quoted:
			for k, a := range r.args {
				items = append(items, item{value: a, is: true, ends: k+1 < len(r.args) || r.argsOpen})
			}
			if r.argsOpen {
				items = append(items, item{value: r.rest(), split: true, whole: true})
			}
		case p.Kind == shellline.PartParam && (p.Name == "@" || p.Name == "*") && !p.Indexed && p.Op == "" && !p.Length && !p.Quoted:
			for k, a := range r.args {
				items = append(items, item{value: a, split: true, ends: k+1 < len(r.args) || r.argsOpen})
			}
			if r.argsOpen {
				items = append(items, item{value: r.rest(), split: true})
			}
		case p.Kind == shellline.PartParam && p.Indexed && p.Op == "" && !p.Length && !p.Indirect && isAll(p.Index):
			c := r.get(p.Name)
			list := c.words()
			if p.Quoted && len(w.Parts) == 1 { // its words are those of the array
				return slices.Clone(list)
			}
			for k, a := range list {
				if a.Group || a.Many {
					items = append(items, item{value: Value{{Kind: Unknown, Name: "array", Text: p.Name, N: r.next()}}, split: true})
					continue
				}
				items = append(items, item{value: a.Value, is: p.Quoted, split: !p.Quoted, ends: k+1 < len(list)})
			}
		case p.Kind == shellline.PartParam && !p.Quoted && slices.ContainsFunc(p.Arg, func(a shellline.Part) bool { return a.Quoted }) && strings.Trim(p.Op, ":-=+") == "":
			r.part(p)                                                                                  // it may set the variable
			items = append(items, item{value: r.unread(p.I, "quotes in ${…}", "quotes"), split: true}) // what stands in them is not split, and the rest is
		default:
			items = append(items, item{value: r.part(p), split: !p.Quoted && p.Name != "#" && p.Kind != shellline.PartArith, is: p.Quoted || p.Kind == shellline.PartArith})
		}
	}
	if len(w.Parts) == 1 && len(items) == 1 && !items[0].split && !items[0].ends { // most words
		return []Word{{Value: items[0].value}}
	}
	return r.fields(w.I, items, most)
}

func (r *runner) next() int {
	r.unknown++
	return r.unknown
}

func isAll(index []shellline.Part) bool {
	return len(index) == 1 && index[0].Kind == shellline.PartText && (index[0].Text == "@" || index[0].Text == "*")
}

// fields splits a word: a choice that may give more or fewer words gives two lists of them.
func (r *runner) fields(at int, items []item, choices int) []Word {
	if !r.spend(at, 1) {
		return nil
	}
	for i, it := range items {
		if !it.split || !slices.ContainsFunc(it.value, func(p Piece) bool { return p.Kind == Choice }) {
			continue
		}
		if choices == 0 {
			items = slices.Clone(items)
			items[i].value = r.unknownValue("choices")
			continue
		}
		k := slices.IndexFunc(it.value, func(p Piece) bool { return p.Kind == Choice })
		c := it.value[k]
		side := func(v Value) []Word {
			with := slices.Clone(items)
			with[i].value = join(join(it.value[:k:k], v), it.value[k+1:])
			return r.fields(at, with, choices-1)
		}
		return []Word{{Group: true, If: c.If, X: side(c.X), Y: side(c.Y)}}
	}
	var out []Word
	var cur Word
	has := false
	end := func() {
		if has {
			out = append(out, cur)
		}
		cur, has = Word{}, false
	}
	for _, it := range items {
		if !it.split {
			cur.Value = join(cur.Value, it.value)
			has = has || it.is || len(it.value) > 0
		} else {
			for _, p := range it.value {
				if p.Kind != Text {
					if p.Split = true; r.split && (p.By > 0 || p.Name == OneOf) {
						p = r.unknownValue("IFS")[0]
						p.Split = true
					}
					cur.Value, cur.Many, cur.Whole, has = join(cur.Value, Value{p}), true, it.whole, true
					continue
				}
				if r.split {
					cur.Value, cur.Many, has = join(cur.Value, r.unknownValue("IFS")), true, true
					continue
				}
				if strings.ContainsAny(p.Text, "*?[") {
					r.gap(at, "which files", false, false)
					cur.Many = true
				}
				for k, f := range strings.FieldsFunc(" "+p.Text+" ", blank) {
					if k > 0 || blank(rune(p.Text[0])) {
						end()
					}
					cur.Value, has = join(cur.Value, textValue(f)), true
				}
				if blank(rune(p.Text[len(p.Text)-1])) {
					end()
				}
			}
		}
		if it.ends {
			end()
		}
	}
	end()
	return out
}

func blank(c rune) bool { return c == ' ' || c == '\t' || c == '\n' }

// part is the value of one part of a word.
func (r *runner) part(p shellline.Part) Value {
	switch p.Kind {
	case shellline.PartText:
		if p.Bash && r.call.Shell != Bash {
			r.differs(p.I)
		}
		return r.written(p.Text)
	case shellline.PartParam:
		return r.param(p)
	case shellline.PartCommand:
		return r.output(p)
	case shellline.PartArith:
		return r.arith(p.I, p.Arg)
	}
	what := "extglob"
	if p.Kind == shellline.PartProcess {
		what = "process substitution"
		c, before := &capture{way: r.way}, r.capture
		r.capture = c
		r.beside(func() Lit { return r.script(p.Run) })
		r.capture = before
		v := r.unread(p.I, what, what)
		if p.Op == "<" {
			v[0].X = r.printed(c)
		}
		return v
	}
	return r.unread(p.I, what, what)
}

// written is text as the script has it. A NUL, which no script can hold, stands for what is withheld of it.
func (r *runner) written(text string) Value {
	if strings.Contains(text, "\x00") {
		v := r.unknownValue(WithheldText)
		v[0].X = textValue(text)
		return v
	}
	return textValue(text)
}

// differs is the gap of a construct the shell the script is run by may read otherwise.
func (r *runner) differs(at int) { r.gap(at, "read as bash has it", false, false) }

// param is the value of a parameter.
func (r *runner) param(p shellline.Part) Value {
	if (p.Indexed || p.Indirect || strings.ContainsAny(p.Op, "/^,@") || p.Two) && r.call.Shell != Bash {
		r.gap(p.I, "a parameter as bash has it", false, true)
		return r.unknownValue(p.Name)
	}
	if p.Length && !p.Indexed && (p.Name == "@" || p.Name == "*") {
		p.Name, p.Length = "#", false
	}
	if p.Op == ":" {
		return r.unread(p.I, "a part of a value by its place", p.Name)
	}
	c := r.parameter(p)
	if p.Indirect {
		name, ok := c.value.text()
		if !ok || c.set != yes || name == "" || p.Name == "@" {
			return r.unread(p.I, "${!…}", p.Name)
		}
		c = r.get(name)
	}
	if p.Length {
		return r.over(c.value, most, func(v Value) Value {
			if s, ok := v.text(); ok && ascii(s) {
				return textValue(strconv.Itoa(len(s)))
			}
			return r.unknownValue("length")
		})
	}
	op := strings.TrimPrefix(p.Op, ":")
	is := c.set
	if op != p.Op && op != "" {
		is = r.filled(c.value)
	}
	switch op {
	case "", "#", "##", "%", "%%":
		if r.nounset && p.Name != "@" && p.Name != "*" {
			r.must(p.I, c.set)
		}
	}
	switch op {
	case "":
		return c.value
	case "-":
		return r.eitherValue(is, c.value, r.sideValue(p, is.not()))
	case "+":
		return r.eitherValue(is, r.sideValue(p, is), nil)
	case "=":
		if r.now(is) == yes {
			return c.value
		}
		v := r.eitherValue(is, c.value, r.sideValue(p, is.not()))
		c.value, c.set = v, yes
		if r.isFixed(p.Name) {
			return v
		}
		r.set(p.Name, c)
		return v
	case "?":
		r.must(p.I, is)
		return c.value
	case "#", "##", "%", "%%":
		pattern, ok := r.pattern(p.Arg)
		return r.over(c.value, most, func(v Value) Value {
			if s, exact := v.text(); ok && exact && len(s) <= longestTrim && ascii(s) && r.spend(p.I, 1+len(s)/64) {
				return textValue(trim(op, pattern, s))
			}
			if len(v) == 0 {
				return nil
			}
			return r.unknownValue("cut")
		})
	case "^^", ",,":
		if len(p.Arg) > 0 {
			break
		}
		return r.over(c.value, most, func(v Value) Value {
			s, exact := v.text()
			switch {
			case !exact:
				return r.unknownValue("letters")
			case op == "^^":
				return textValue(strings.ToUpper(s))
			}
			return textValue(strings.ToLower(s))
		})
	}
	return r.unread(p.I, "${"+p.Name+p.Op+"…}", p.Name)
}

// sideValue is the argument of p where l holds: what its commands run, they run then alone.
func (r *runner) sideValue(p shellline.Part, l Lit) Value {
	if !slices.ContainsFunc(p.Arg, func(a shellline.Part) bool { return a.Kind != shellline.PartText }) {
		return r.value(p.Arg)
	}
	var out Value
	r.branch(p.I, l, func() Lit { out = r.value(p.Arg); return yes }, func() Lit { return yes })
	return out
}

// must ends the script where l does not hold.
func (r *runner) must(at int, l Lit) {
	r.branch(at, l, func() Lit { return yes }, func() Lit { r.leave(exits, 0, no); return no })
}

func ascii(s string) bool {
	return !strings.ContainsFunc(s, func(c rune) bool { return c > unicode.MaxASCII })
}

// isSource reports the first element of BASH_SOURCE, alone or by its index: the name by which the file was called that the line, or the
// function it is of, stands in. A text given to the shell stands in none.
func (r *runner) isSource(p shellline.Part) bool {
	if p.Name != "BASH_SOURCE" || r.call.Shell != Bash || r.file == 0 && !r.call.Script || r.vars[p.Name] != nil {
		return false
	}
	if !p.Indexed {
		return true
	}
	n, known := r.value(p.Index).text()
	return known && n == "0"
}

// parameter is what p names, before its operator.
func (r *runner) parameter(p shellline.Part) cell {
	switch {
	case p.Name == "#":
		if !r.argsOpen {
			return cell{value: textValue(strconv.Itoa(len(r.args))), set: yes}
		}
		return cell{value: Value{{Kind: Argument, Name: "#", N: r.inRound, Text: strconv.Itoa(r.skipped - len(r.args))}}, set: yes}
	case p.Name == "0":
		return cell{value: textValue(r.name), set: yes}
	case r.isSource(p):
		return cell{value: textValue(r.sources[r.file]), set: yes}
	case p.Name == "@", p.Name == "*":
		v := r.allArgs()
		if r.argsOpen {
			return cell{value: v, set: r.cond(Cond{Kind: IsSet, X: v})}
		}
		return cell{value: v, set: litOf(len(r.args) > 0)}
	case strings.IndexByte("123456789", p.Name[0]) >= 0:
		n, err := strconv.Atoi(p.Name)
		if err != nil {
			return cell{set: no}
		}
		if n <= len(r.args) {
			return cell{value: r.args[n-1], set: yes}
		}
		if !r.argsOpen {
			return cell{set: no}
		}
		v := Value{{Kind: Argument, Name: strconv.Itoa(n - len(r.args) + r.skipped), N: r.inRound}}
		return cell{value: v, set: r.cond(Cond{Kind: IsSet, X: v})}
	case strings.ContainsAny(p.Name, "?!$-_") && len(p.Name) == 1, p.Name == "RANDOM", p.Name == "SECONDS", p.Name == "LINENO":
		return cell{value: r.unread(p.I, "$"+p.Name, p.Name), set: yes}
	case p.Indexed:
		n, ok := r.value(p.Index).text()
		k, err := strconv.Atoi(n)
		c := r.get(p.Name)
		list := c.words()
		if p.Length && isAll(p.Index) || !ok || err != nil || k < 0 || slices.ContainsFunc(list, func(w Word) bool { return w.Group || w.Many }) {
			if p.Length && isAll(p.Index) && !slices.ContainsFunc(list, func(w Word) bool { return w.Group || w.Many }) {
				return cell{value: textValue(strings.Repeat("x", len(list))), set: yes} // its length is asked
			}
			return cell{value: r.unread(p.I, "an element of an array", p.Name), set: yes}
		}
		if k < len(list) {
			return cell{value: list[k].Value, set: yes}
		}
		return cell{set: no}
	}
	c := r.get(p.Name)
	if c.array {
		if len(c.list) == 0 {
			return cell{set: no}
		}
		if c.list[0].Group || c.list[0].Many {
			return cell{value: r.unknownValue(p.Name), set: yes}
		}
		c.value = c.list[0].Value
	}
	return c
}

// over is f of v without its choices: at most that many of them are taken apart.
func (r *runner) over(v Value, choices int, f func(Value) Value) Value {
	k := slices.IndexFunc(v, func(p Piece) bool { return p.Kind == Choice })
	if k < 0 || choices == 0 {
		return f(v)
	}
	c := v[k]
	x := r.over(join(join(v[:k:k], c.X), v[k+1:]), choices-1, f)
	y := r.over(join(join(v[:k:k], c.Y), v[k+1:]), choices-1, f)
	if sameValue(x, y) {
		return x
	}
	return r.choice(c.If, x, y)
}

// each is how many choices of a and of b are taken apart where the two are asked together.
func each(a, b Value) int {
	choice := func(p Piece) bool { return p.Kind == Choice }
	if slices.ContainsFunc(a, choice) && slices.ContainsFunc(b, choice) {
		return most / 2
	}
	return most
}

// asked is f of v without its choices, a condition.
func (r *runner) asked(v Value, choices int, f func(Value) Lit) Lit {
	k := slices.IndexFunc(v, func(p Piece) bool { return p.Kind == Choice })
	if k < 0 || choices == 0 {
		return f(v)
	}
	c := v[k]
	x := func() Lit { return r.asked(join(join(v[:k:k], c.X), v[k+1:]), choices-1, f) }
	y := func() Lit { return r.asked(join(join(v[:k:k], c.Y), v[k+1:]), choices-1, f) }
	switch r.now(c.If) {
	case yes:
		return x()
	case no:
		return y()
	}
	return r.either(c.If, x(), y())
}

// filled is whether v is not empty.
func (r *runner) filled(v Value) Lit {
	return r.asked(v, most, func(v Value) Lit {
		if len(v) == 0 {
			return no
		}
		if slices.ContainsFunc(v, func(p Piece) bool { return p.Kind == Text }) {
			return yes
		}
		return r.cond(Cond{Kind: NonEmpty, X: v})
	})
}

// pattern reads the parts of a pattern; ok is false where not all of it is known.
func (r *runner) pattern(parts []shellline.Part) (out []Pattern, ok bool) {
	for _, p := range parts {
		s, exact := r.part(p).text()
		if !exact || !ascii(s) {
			return nil, false
		}
		if p.Quoted {
			out = append(out, Pattern{Text: s})
			continue
		}
		more, read := patternOf(s)
		if !read {
			return nil, false
		}
		out = append(out, more...)
	}
	return out, true
}

// output is what the commands of $(…) print.
func (r *runner) output(p shellline.Part) Value {
	c := &capture{}
	before, how := r.capture, r.how
	r.apart(func() Lit {
		r.capture, r.how = c, Read
		c.way = r.way
		if r.errexit && r.call.Shell == Bash {
			r.errexit = false
		} else if r.errexit && r.call.Shell == Any {
			r.differs(p.I)
		}
		r.last = r.script(p.Run)
		if r.dead {
			r.last = no
		}
		return r.last
	})
	r.capture, r.how = before, how
	if c.lost != "" {
		return r.printed(c)
	}
	v := slices.Clone(c.value)
	for len(v) > 0 && v[len(v)-1].Kind == Text { // the lines' ends at its end are left out
		if v[len(v)-1].Text = strings.TrimRight(v[len(v)-1].Text, "\n"); v[len(v)-1].Text != "" {
			break
		}
		v = v[:len(v)-1]
	}
	return v
}

// prints notes a text the shell itself prints.
func (r *runner) prints(v Value, known bool) {
	if c := r.capture; c != nil && c.lost != "" {
		c.mixed = true
	} else if c != nil {
		if !known || r.way != c.way {
			c.lost = "echo"
			return
		}
		c.value = join(c.value, v)
	}
}

// valueSet is a value not known (\x01) that an expression sets as a variable, and divides what is after its / and %.
var (
	valueSet = regexp.MustCompile("\x01\\s*(([-+*/%&|^]|<<|>>)?=([^=]|$)|\\+\\+|--)|(\\+\\+|--)\\s*\x01")
	divides  = regexp.MustCompile(`[/%]=?\s*(0*[1-9]\d*\b)?`)
)

// arith is an expression of whole numbers; one that sets a variable, or holds a number not known, is not decided. A value in it that
// is not known is taken for a number.
func (r *runner) arith(at int, parts []shellline.Part) Value {
	v := r.value(parts)
	s, ok := v.text()
	if !ok {
		var b strings.Builder
		for _, p := range v {
			if p.Kind == Text {
				b.WriteString(p.Text)
			} else {
				b.WriteString("\x01")
			}
		}
		s = b.String()
	}
	if ok {
		n := numbers{text: s, get: func(name string) (string, bool) {
			c := r.get(name)
			if r.now(c.set) == no {
				return "0", true
			}
			v, exact := c.value.text()
			return v, exact && r.now(c.set) == yes
		}}
		if v, read := n.whole(); read {
			return textValue(strconv.FormatInt(v, 10))
		}
		switch {
		case n.zero && (r.call.Shell == Dash || r.call.Shell == Busybox):
			r.must(at, no)
			return nil
		case n.zero: // bash goes on after the command
			r.gap(at, "a division by zero", false, true)
			return r.unknownValue("$((…))")
		}
	}
	names := assigned(s)
	for _, name := range names {
		if r.isFixed(name) {
			continue
		}
		r.set(name, cell{value: r.unknownValue("$((…))"), set: yes, exported: r.get(name).exported})
	}
	if slices.ContainsFunc(divides.FindAllStringSubmatch(s, -1), func(m []string) bool { return m[1] == "" }) {
		r.gap(at, "a division by a value that is not known", false, true)
	}
	if valueSet.MatchString(s) {
		r.sets(at, "$((…))")
	} else if len(names) > 0 {
		return r.unread(at, "$((…))", "$((…))")
	}
	return r.unknownValue("$((…))")
}
