package link

import (
	"path"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// A data file and a manifest are stored as written. What this stage records of them it copies out of the commands and settings
// it follows: a chain's address, a container's variable, a changed setting, the words of a gap. So it reads each text without the secrets in it
// (Secrets), and no row of its own can hold one. A shell script's commands are stored so already.

// startCut reads the texts of data files without their secrets, by the options a command gives one by.
type startCut struct{ options withheld.Options }

// command is a command's text.
func (c startCut) command(text string) string { return c.options.Command(withoutHeres(text, false)) }

// setting is the value a file gives to name, "" for a text that is no one's.
func (c startCut) setting(name, text string) string {
	return c.options.Setting(name, withoutHeres(text, false))
}

// words are the words of a command given as a list, after those of before; one of them may be a script (sh -c).
func (c startCut) words(before, words []string) []string {
	texts := make([]string, len(words))
	for i, w := range words {
		texts[i] = withoutHeres(w, false)
	}
	return c.options.Words(before, texts)
}

// given are the words ws of a build's command.
func (c startCut) given(ws []catalog.CommandWord) []catalog.CommandWord {
	texts := make([]string, len(ws))
	for i, w := range ws {
		texts[i] = w.Text
	}
	out := slices.Clone(ws)
	for i, text := range c.words(nil, texts) {
		out[i].Text = text
	}
	return out
}

// recipe are the lines of a recipe. A here-document is of several lines where one shell gets them all (.ONESHELL); one that the recipe does not
// end has none: each line after it is a command.
func (c startCut) recipe(lines []string) []string {
	out := make([]string, len(lines))
	left := strings.Split(withoutHeres(strings.Join(lines, "\n"), true), "\n")
	for i, l := range lines {
		n := strings.Count(l, "\n") + 1
		line := strings.Join(left[:n], "\n")
		command := strings.TrimLeft(line, "@-+ \t") // what make reads of it itself
		out[i], left = line[:len(line)-len(command)]+c.options.Command(command), left[n:]
	}
	return out
}

// withoutHeres is text without what the here-documents in it hold (shellline.WithoutHeres); ended: those alone that it ends.
func withoutHeres(text string, ended bool) string {
	return shellline.WithoutHeres(text, withheld.Mark, ended, withheld.Left)
}

// startRows is data file f as this stage reads it: text has the text of each row, "" for none.
type startRows struct {
	*model.FileFragment
	cut  startCut
	text []string
}

// rows reads data file f.
func (c startCut) rows(f *model.FileFragment) *startRows {
	d := &f.Data
	r := &startRows{FileFragment: f, cut: c, text: make([]string, len(d.Role))}
	key := func(i int) string {
		if d.Key[i] == model.NoStr {
			return ""
		}
		return f.Strings.At(d.Key[i])
	}
	for i := range r.text {
		if d.Lit[i] != model.NoLit {
			r.text[i] = f.Strings.At(f.Lits.Text[d.Lit[i]])
		}
	}
	// lines and lists are the rows of each recipe, and of each command that is a list of words, by the scope and the member it is
	type member struct {
		scope uint32
		role  model.KeyRole
		key   string
	}
	lines, lists, commands := map[uint32][]int{}, map[member][]int{}, []member{}
	workflow := slices.ContainsFunc(f.Scopes.Kind, func(k model.ScopeKind) bool { return k == model.DataScopeJob || k == model.DataScopeAction })
	for i, role := range d.Role {
		text := r.text[i]
		switch {
		case role == model.KeyRunEntrypoint || role == model.KeyRunCommand:
			at := strings.LastIndex(key(i), "[")
			if at < 0 {
				r.text[i] = c.command(text)
				continue
			}
			m := member{d.Scope[i], role, key(i)[:at]}
			if lists[m] == nil {
				commands = append(commands, m)
			}
			lists[m] = append(lists[m], i)
		case role == model.KeyRecipe:
			if f.Scopes.Kind[d.Scope[i]] != model.DataScopeScript {
				lines[d.Scope[i]] = append(lines[d.Scope[i]], i)
			}
		case role == model.KeyImportsAll && ofMake(f, i): // a line of a makefile's own, as its path has it
			r.text[i] = c.setting("", f.Strings.At(d.Path[i]))
		case ofMake(f, i):
			name := key(i)
			if op, _, _ := strings.Cut(strings.TrimPrefix(f.Strings.At(d.Path[i]), name+" "), " "); role != model.KeySets || slices.Contains([]string{"prefix", "if", "export", "unexport"}, op) {
				name = "" // a condition, or a line that is no variable's value
			}
			r.text[i] = c.setting(name, text)
		case role == model.KeyBrings || role == model.KeyMakes || role == model.KeyMayMake:
			r.text[i] = withheld.Addresses(text)
		case !workflow:
		case role == model.KeySets:
			r.text[i] = c.setting(key(i), text)
		case role == model.KeyRunInput:
			r.text[i] = c.setting(inputName(key(i)), text)
		case role == model.KeyRunUses || role == model.KeyRunImage:
			r.text[i] = c.setting("", text)
		case role == model.KeyRunCondition:
			r.text[i] = withheld.Text(text)
		case role == model.KeyData:
			if name, is := strings.CutSuffix(key(i), ".default"); is { // of an input
				r.text[i] = c.setting(strings.TrimPrefix(path.Ext(name), "."), text)
			}
		}
	}
	texts := func(rows []int) []string {
		out := make([]string, len(rows))
		for i, n := range rows {
			out[i] = r.text[n]
		}
		return out
	}
	put := func(rows []int, texts []string) {
		for i, n := range rows {
			r.text[n] = texts[i]
		}
	}
	for _, rows := range lines {
		put(rows, c.recipe(texts(rows)))
	}
	entrypoint := map[uint32][]string{} // an image's entrypoint is given the words of its command
	for _, m := range commands {
		if m.role == model.KeyRunEntrypoint {
			entrypoint[m.scope] = append(entrypoint[m.scope], texts(lists[m])...)
		}
	}
	for _, m := range commands {
		var before []string
		if m.role == model.KeyRunCommand {
			before = entrypoint[m.scope]
		}
		put(lists[m], c.words(before, texts(lists[m])))
	}
	return r
}

// inputName is the name the author of a step gives what key hands on: with.token, secrets.token, or an action's own input. All of a caller's
// secrets (secrets: inherit) are handed on by no name.
func inputName(key string) string {
	if key == "secrets" {
		return ""
	}
	return strings.TrimPrefix(strings.TrimPrefix(key, "with."), "secrets.")
}

// runWords are the words a build's command runs, without their secrets.
func (r *startRows) runWords(run *startRun) {
	run.words, run.args = r.cut.given(run.words), r.cut.words(nil, run.args)
	run.sets = r.cut.words(nil, run.sets)
}
