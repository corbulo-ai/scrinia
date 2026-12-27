package shellscript

import (
	"cmp"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/shellline"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// Withheld stands in a stored command for what is not stored: a value the script holds that is, or looks like, a secret, or the
// commands in the lines of a here-document. No script holds this byte.
const Withheld = withheld.Mark

// edit puts text in the place of the bytes i to j.
type edit struct {
	i, j int
	text string
}

// cutter finds what of a script is not stored.
type cutter struct {
	text    string
	options withheld.Options
	asides  []edit   // the comments and the lines of here-documents, in their order
	edits   []edit   // the words written anew
	kept    []string // texts written as a secret is that the name they are given to says are none
	apart   int      // in commands the script holds another way than they are read (`…\`…\`…`): what is found there is
	logins  bool     // in what a command prints that is piped to one reading name:password
	secret  bool     // in what one prints that is piped to one reading a secret
	found   bool     // only found, and the whole of them is cut
}

// stored is complete command c as it is stored: its text without comments and the lines of here-documents, with Withheld for each
// secret. Its lines stay as many, and it reads as the same command.
func stored(text string, c shellline.Complete, options withheld.Options) string {
	k := &cutter{text: text, options: options}
	for _, a := range c.Asides {
		k.asides = append(k.asides, edit{i: a.I, j: a.J, text: a.Without(text, Withheld)})
	}
	slices.SortStableFunc(k.asides, func(a, b edit) int { return cmp.Compare(a.i, b.i) })
	k.list(c.List)
	out := k.raw(c.I, c.J)
	drop := []string{withheld.Published, "$", withheld.Unpublished, "$", Withheld, "$"} // as a variable's value: nothing that is there
	for _, t := range k.kept {
		drop = append(drop, t, "")
	}
	if left := strings.NewReplacer(drop...).Replace(out); withheld.Value("", left) != withheld.No || withheld.Inside(left) >= 0 { // it is there only over several words, or where no value is looked for
		return Withheld + strings.Repeat("\n", strings.Count(out, "\n"))
	}
	return out
}

// raw is the text from i to j with the edits made in it: of two one of which holds the other, the outer.
func (k *cutter) raw(i, j int) string {
	var in []edit
	for _, e := range slices.Backward(k.edits) { // those within a word were made last: the first one before it ends the search
		if e.i >= i && e.j <= j {
			in = append(in, e)
		} else if e.j <= i {
			break
		}
	}
	first, _ := slices.BinarySearchFunc(k.asides, i, func(e edit, i int) int { return cmp.Compare(e.i, i) })
	for _, e := range k.asides[first:] {
		if e.j > j {
			break
		}
		in = append(in, e)
	}
	slices.SortStableFunc(in, func(a, b edit) int { return cmp.Or(cmp.Compare(a.i, b.i), cmp.Compare(b.j, a.j)) })
	var out strings.Builder
	for _, e := range in {
		if e.i < i {
			continue
		}
		out.WriteString(k.text[i:e.i])
		out.WriteString(e.text)
		i = e.j
	}
	out.WriteString(k.text[i:j])
	return out.String()
}

func (k *cutter) list(l shellline.List) {
	for _, st := range l {
		for _, p := range st.Pipes {
			before, secret, last := k.logins, k.secret, 0 // last: the last command that takes a secret
			for i, n := range p.Commands {
				if k.takes(n) {
					last = i
				}
			}
			for i, n := range p.Commands {
				k.logins = before || slices.ContainsFunc(p.Commands[i:], k.reads)
				k.secret = secret || i < last
				k.node(n)
			}
			k.logins, k.secret = before, secret
		}
	}
}

// reads reports a command that reads lines name:password.
func (k *cutter) reads(n *shellline.Node) bool {
	return n.Kind == shellline.Simple && slices.ContainsFunc(n.Words, func(w shellline.Word) bool { return k.options.Reads(w.Text) })
}

// takes reports a command that reads a secret from its input.
func (k *cutter) takes(n *shellline.Node) bool {
	if n.Kind != shellline.Simple {
		return false
	}
	options := k.options.Reader()
	for _, w := range n.Words {
		options.Next(literal(w.Parts))
	}
	return options.Input()
}

func (k *cutter) node(n *shellline.Node) {
	for _, w := range n.Sets {
		k.word("", w, -1)
	}
	flag, options := "", k.options.Reader()
	for i, w := range n.Words {
		name, at, shown := "", -1, false
		switch {
		case n.Kind == shellline.For, n.Kind == shellline.Select:
			name = n.Name
		case n.Kind == shellline.Simple && n.Words[0].Text != "[" && n.Words[0].Text != "test":
			name, flag = flag, ""
			at, shown = options.Next(literal(w.Parts))
			if at < 0 && k.logins {
				at = withheld.Password(literal(w.Parts))
			}
			if at < 0 && k.secret && i > 0 && withheld.Prints(n.Words[0].Text) {
				at = withheld.Printed(literal(w.Parts))
			}
			if strings.HasPrefix(w.Text, "-") { // no value of the flag before it
				name = ""
				if at < 0 && withheld.Flag(w.Text) { // one that holds its value (-psecret) says nothing of the next word
					flag = w.Text
				}
			}
			if shown {
				name = withheld.NoSecret
			}
		}
		k.word(name, w, at)
	}
	for _, r := range n.Redirects {
		at := -1
		if k.logins && r.Op == "<<<" {
			at = withheld.Password(literal(r.Target.Parts))
		} else if options.Input() && r.Op == "<<<" {
			at = withheld.Printed(literal(r.Target.Parts))
		}
		k.word("", r.Target, at)
	}
	k.list(n.Cond)
	for _, a := range n.Arms {
		k.list(a.Cond)
		for _, w := range a.Patterns {
			k.word("", w, -1)
		}
		k.list(a.Body)
	}
	k.list(n.Body)
	k.test(n.Test)
}

func (k *cutter) test(c *shellline.Condition) {
	if c == nil {
		return
	}
	k.test(c.X)
	k.test(c.Y)
	for _, w := range c.Words {
		k.word("", w, -1)
	}
}

// gives are the operators of a parameter whose argument is a value of it, or stands in its place.
var gives = map[string]bool{":-": true, "-": true, ":=": true, "=": true, ":+": true, "+": true}

// word looks at a word that is the value of name ("" for none), or that gives one itself: NAME=value, --flag=value. What starts
// at at is a secret in any case (-1: nothing is).
func (k *cutter) word(name string, w shellline.Word, at int) {
	if w.Set != nil && w.Set.List {
		for _, x := range w.Set.Words {
			k.word(w.Set.Name, x, -1)
		}
		return
	}
	k.within(w.Parts)
	if at >= 0 {
		k.write(w, k.from(w.Parts, at))
		return
	}
	formed, kept := withheld.Value("", withheld.Without(literal(w.Parts))) != withheld.No, false
	for i, p := range w.Parts {
		if p.Kind != shellline.PartText {
			continue
		}
		for _, n := range withheld.Names(p.Text) {
			as, at := p.Text[n.I:n.J], n.J+len("=")
			if name == withheld.NoSecret && i == 0 && n.I == 0 && strings.HasPrefix(as, "-") { // the option it is known of
				as = name
			}
			if named := withheld.Named(as); !named && !formed || strings.HasPrefix(p.Text[at:], "=") { // a comparison
				continue
			}
			before, after := p, p
			before.Text, after.Text = p.Text[:at], p.Text[at:]
			value := append([]shellline.Part{after}, w.Parts[i+1:]...)
			text := withheld.Without(literal(value))
			if withheld.Value(as, text) != withheld.No {
				k.cut(w, as, slices.Concat(w.Parts[:i], []shellline.Part{before}, value), i+1)
				return
			}
			if formed = withheld.Value("", text) != withheld.No || withheld.Peers(text); formed && !kept { // a hash, by its name; where nothing is written as one, nothing after it is
				k.kept, kept = append(k.kept, text), true
			}
		}
	}
	if kept {
		return
	}
	k.cut(w, name, w.Parts, 0)
}

// cut writes word w anew without its secrets, when it has one: its parts from the one at from on are the value of name.
func (k *cutter) cut(w shellline.Word, name string, parts []shellline.Part, from int) {
	value, changed := k.value(name, parts[from:])
	if changed {
		k.write(w, k.written(parts[:from])+value)
	}
}

// write puts text in the place of w, on as many lines.
func (k *cutter) write(w shellline.Word, text string) {
	if k.apart > 0 {
		k.found = true
		return
	}
	if n := strings.Count(k.text[w.I:w.J], "\n") - strings.Count(text, "\n"); n > 0 {
		text += strings.Repeat("\\\n", n)
	}
	k.edits = append(k.edits, edit{i: w.I, j: w.J, text: text})
}

// value writes parts, the value of name, anew without its secrets; changed is false where it has none.
func (k *cutter) value(name string, parts []shellline.Part) (text string, changed bool) {
	places := withheld.InAddresses(literal(parts))
	parts, changed = without(parts, places), len(places) > 0
	switch whole := literal(parts); {
	case withheld.Value(name, whole) != withheld.No:
		withhold(parts)
		return k.written(parts), true
	case withheld.Inside(whole) >= 0:
		return k.from(parts, withheld.Inside(whole)), true
	case k.options.Inside(whole) >= 0:
		return k.from(parts, k.options.Inside(whole)), true
	case withheld.Value("", whole) != withheld.No, withheld.Peers(whole):
		k.kept = append(k.kept, whole)
	}
	for i, p := range parts {
		if p.Kind != shellline.PartParam || p.Op == "" {
			continue
		}
		for _, arg := range []*[]shellline.Part{&parts[i].Arg, &parts[i].Arg2} {
			as := ""
			if gives[p.Op] {
				as = p.Name
			}
			if _, held := k.value(as, *arg); held {
				*arg, changed = hidden(*arg), true
			}
		}
	}
	if !changed {
		return "", false
	}
	return k.written(parts), true
}

// without are parts with Withheld in the places of their literal text. Of a variable there its name stays.
func without(parts []shellline.Part, places []withheld.Span) []shellline.Part {
	out, at := slices.Clone(parts), 0
	for i, p := range parts {
		n := len(literal(parts[i : i+1]))
		for _, s := range slices.Backward(places) {
			from, to := max(s.I-at, 0), min(s.J-at, n)
			if from >= to {
				continue
			}
			if p.Kind != shellline.PartText {
				withhold(out[i : i+1])
				break
			}
			out[i].Text = out[i].Text[:from] + Withheld + out[i].Text[to:]
		}
		at += n
	}
	return out
}

// from writes parts anew without the secret that starts at at of their literal text.
func (k *cutter) from(parts []shellline.Part, at int) string {
	for i, p := range parts {
		n := len(literal(parts[i : i+1]))
		if at > n || at == n && i+1 < len(parts) {
			at -= n
			continue
		}
		rest := slices.Clone(parts[i:])
		var before []shellline.Part
		if at > 0 && p.Text != "" { // p is the text the secret starts in
			before = []shellline.Part{p}
			before[0].Text, rest[0].Text = p.Text[:at], p.Text[at:]
		}
		withhold(rest)
		return k.written(slices.Concat(parts[:i], before, rest))
	}
	return k.written(parts)
}

// withhold takes out of parts what the script itself holds of their value. What they take from elsewhere stays.
func withhold(parts []shellline.Part) {
	if m := withheld.MarkOf(literal(parts)); m != Withheld {
		at := max(0, slices.IndexFunc(parts, func(p shellline.Part) bool { return p.Text != "" })) // an empty one may stand before a quote
		for i := range parts {
			parts[i] = shellline.Part{Kind: shellline.PartText, Quoted: parts[i].Quoted}
		}
		parts[at].Text = m
		return
	}
	for i := range parts {
		if parts[i].Kind == shellline.PartText || parts[i].Kind == shellline.PartExt {
			if parts[i].Text != "" {
				parts[i] = shellline.Part{Kind: shellline.PartText, Quoted: parts[i].Quoted, Text: Withheld}
			}
			continue
		}
		if slices.ContainsFunc(parts[i].Run, says) {
			parts[i] = shellline.Part{Kind: shellline.PartText, Quoted: parts[i].Quoted, Text: Withheld}
			continue
		}
		if gives[parts[i].Op] {
			parts[i].Arg = hidden(parts[i].Arg)
		}
	}
}

// says reports a command that puts out what is written in it: echo and printf, alone or into a pipe.
func says(c shellline.Complete) bool {
	return slices.ContainsFunc(c.List, func(st shellline.Statement) bool {
		return slices.ContainsFunc(st.Pipes, func(p shellline.Pipeline) bool {
			return slices.ContainsFunc(p.Commands, func(n *shellline.Node) bool {
				return n.Kind == shellline.Simple && len(n.Words) > 0 && (n.Words[0].Text == "echo" || n.Words[0].Text == "printf")
			})
		})
	})
}

// hidden are parts with nothing of them left.
func hidden(parts []shellline.Part) []shellline.Part {
	if len(parts) == 0 {
		return parts
	}
	return []shellline.Part{{Kind: shellline.PartText, Quoted: parts[0].Quoted, Text: withheld.MarkOf(literal(parts))}}
}

// literal is the text of parts, with $NAME for what stands for a variable's value and $ for anything else put in.
func literal(parts []shellline.Part) string {
	var out strings.Builder
	for _, p := range parts {
		switch p.Kind {
		case shellline.PartText, shellline.PartExt:
			out.WriteString(p.Text)
		case shellline.PartParam:
			if name := p.Name; p.Op == "" && !p.Length {
				out.WriteString("${" + name + "}")
				continue
			}
			out.WriteByte('$')
		case shellline.PartCommand, shellline.PartArith, shellline.PartProcess:
			out.WriteByte('$')
		}
	}
	return out.String()
}

// written are parts as a script holds them. A part with its place in the script is written as it stands there.
func (k *cutter) written(parts []shellline.Part) string {
	var out strings.Builder
	for _, p := range parts {
		text := ""
		switch {
		case p.Kind == shellline.PartText && p.Text == "" && len(parts) > 1:
			continue
		case p.Kind == shellline.PartText:
			text = escaped(p)
		case p.Kind == shellline.PartParam && p.Op != "":
			text = "${"
			if p.Indirect {
				text += "!"
			}
			text += p.Name
			if p.Indexed {
				text += "[" + k.written(p.Index) + "]"
			}
			text += p.Op + k.written(p.Arg)
			if p.Two {
				text += p.Op[:1] + k.written(p.Arg2)
			}
			text += "}"
		case p.Kind == shellline.PartParam: // it holds nothing an edit is made in
			text = k.text[p.I:p.J]
		default:
			text = k.raw(p.I, p.J)
		}
		if p.Quoted {
			text = `"` + text + `"`
		}
		out.WriteString(text)
	}
	return out.String()
}

// escaped is the text of p such that a shell reads it as p has it.
func escaped(p shellline.Part) string {
	set := "$`\"\\"
	if !p.Quoted {
		set = "$`\"\\'"
	}
	var out strings.Builder
	for i := 0; i < len(p.Text); i++ {
		if strings.IndexByte(set, p.Text[i]) >= 0 {
			out.WriteByte('\\')
		}
		out.WriteByte(p.Text[i])
	}
	return out.String()
}

// within looks at the commands parts run.
func (k *cutter) within(parts []shellline.Part) {
	for _, p := range parts {
		k.within(p.Index)
		k.within(p.Arg)
		k.within(p.Arg2)
		for _, c := range p.Run {
			if !apart(c) {
				k.list(c.List)
				continue
			}
			before := k.found
			k.found = false
			k.apart++
			k.list(c.List)
			k.apart--
			if k.found && k.apart == 0 {
				k.edits = append(k.edits, k.whole(p.I, p.J))
			}
			k.found = before || k.found && k.apart > 0
		}
	}
}

// whole puts one Withheld in the place of the command `…` from i to j.
func (k *cutter) whole(i, j int) edit {
	return edit{i: i, j: j, text: shellline.Aside{I: i, J: j, Apart: true}.Without(k.text, Withheld)}
}

// apart reports commands that are read from another text than the script's own: they have no places in it.
func apart(c shellline.Complete) bool {
	return len(c.List) > 0 && c.List[0].Pipes[0].Commands[0].I == c.List[0].Pipes[0].Commands[0].J
}
