package catalog

import (
	"path"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/settingedit"
)

// EditForm is a tool that changes the settings a file holds, by the text or the words it is given.
type EditForm struct {
	By     EditBy
	Alone  []string // the flags that change nothing of what is read here
	Values []string // those of the same that take the next word
}

// EditBy is what tells such a tool what to change.
type EditBy uint8

// What tells it.
const (
	EditByInvalid  EditBy = iota
	EditBySed             // a script of sed
	EditByFilter          // a filter of jq
	EditBySelector        // a selector and a value (dasel)
	EditByCopy            // its operands: the last gets what the ones before hold (ReadCarry)
	EditByMove            // the same, and those are gone
)

// EditCall is a call of such a tool. Where Read is false it changes the file in a way that is not known.
type EditCall struct {
	Tool    string
	File    CommandWord   // the file it reads; of no text where that is not known
	Into    CommandWord   // the file it writes; of no text where it prints what comes of it
	More    []CommandWord // further files it changes the same way
	Copy    string        // the ending of a copy it leaves of the file as it was, "" for none
	Other   bool          // only the sed of macOS and the BSDs reads the words so
	Read    bool
	Edits   []settingedit.Edit
	Program bool   // it is a program like any other, that has such a subcommand
	Home    string // the program below whose own home File is, where no word names the home
}

// ReadEdit reads words as a call of the first of rules that is of such a tool; ok is false for one that changes no file of settings and
// prints none.
func ReadEdit(rules []CommandRule, words []CommandWord) (c EditCall, ok bool) {
	if c, ok = readConfigSet(words); ok || len(words) == 0 || !words[0].Exact {
		return c, ok
	}
	name := path.Base(words[0].Text)
	i := slices.IndexFunc(rules, func(r CommandRule) bool {
		return r.Edits != nil && r.Words[0] == name && len(words) >= len(r.Words) && slices.EqualFunc(r.Words[1:], words[1:len(r.Words)], func(a string, w CommandWord) bool { return w.Exact && w.Text == a })
	})
	if i < 0 {
		return c, false
	}
	r := &rules[i]
	c.Tool = name
	call := editWords{form: r.Edits, words: words[len(r.Words):]}
	switch r.Edits.By {
	case EditBySed:
		ok := call.sed(&c)
		return c, ok
	case EditByFilter:
		ok := call.filter(&c)
		return c, ok
	case EditBySelector:
		ok := call.selector(&c)
		return c, ok
	case EditByCopy, EditByMove, EditByInvalid:
	}
	return c, false
}

// CarryCall is a call of a tool that puts the files From where To is, or in it. All is false where a flag of it is not read: it may then leave
// what is there.
type CarryCall struct {
	From  []CommandWord
	To    CommandWord
	Moves bool // they are gone from where they were
	All   bool
}

// ReadCarry reads words as such a call.
func ReadCarry(rules []CommandRule, words []CommandWord) (c CarryCall, ok bool) {
	r := fitting(rules, words)
	if r == nil || r.Edits == nil || r.Edits.By != EditByCopy && r.Edits.By != EditByMove {
		return c, false
	}
	e := editWords{form: r.Edits, words: words[len(r.Words):]}
	e.split(func(flag string) (string, int, string, bool) {
		if name, value, joined := strings.Cut(flag, "="); slices.Contains(r.Into, name) {
			return r.Into[0], 1, value, joined
		}
		return e.lettered(flag)
	})
	c.Moves, c.All, c.From = r.Edits.By == EditByMove, !e.odd, e.rest
	if to := e.given[r.Into[0]]; len(to) > 0 {
		c.To = to[0]
	} else if n := len(e.rest) - 1; n > 0 {
		c.To, c.From = e.rest[n], e.rest[:n]
	}
	return c, c.To.Text != "" && len(c.From) > 0
}

type editWords struct {
	form  *EditForm
	words []CommandWord
	given map[string][]CommandWord
	rest  []CommandWord // the operands
	odd   bool          // a flag that is not read
}

// text is w as it may be stored: a mark stands in it for each part that is not.
func (w CommandWord) text() string {
	if w.Withheld {
		return w.Stored
	}
	return w.Text
}

// split parts the words into flags with their values and operands. value says how many words a flag takes, -1 for one that is not read; the
// flag comes without the value joined to it.
func (e *editWords) split(value func(flag string) (name string, takes int, joined string, has bool)) {
	e.given = map[string][]CommandWord{}
	for i := 0; i < len(e.words); i++ {
		w := e.words[i]
		if !w.One && !w.Exact {
			e.odd = true
		}
		if len(w.Text) < 2 || w.Text[0] != '-' {
			e.rest = append(e.rest, w)
			continue
		}
		if w.Text == "--" {
			e.rest = append(e.rest, e.words[i+1:]...)
			return
		}
		name, takes, joined, has := value(w.Text)
		switch {
		case takes < 0 || i+takes >= len(e.words) && !has:
			e.odd = true
		case has:
			e.given[name] = append(e.given[name], CommandWord{Text: joined, Exact: w.Exact, One: true})
		case takes == 0:
			e.given[name] = append(e.given[name], CommandWord{Exact: true})
		default:
			e.given[name] = append(e.given[name], e.words[i+1:i+1+takes]...)
			i += takes
		}
	}
}

// listed is split's value for a tool whose flags the form lists.
func (e *editWords) listed(flag string) (name string, takes int, joined string, has bool) {
	name, joined, has = strings.Cut(flag, "=")
	switch {
	case slices.Contains(e.form.Values, name):
		return name, 1, joined, has
	case slices.Contains(e.form.Alone, flag):
		return flag, 0, "", false
	}
	return flag, -1, "", false
}

// lettered is listed for a tool that takes several flags of one letter in one word.
func (e *editWords) lettered(flag string) (name string, takes int, joined string, has bool) {
	name, takes, joined, has = e.listed(flag)
	if takes >= 0 || len(flag) < 3 || flag[1] == '-' {
		return name, takes, joined, has
	}
	for _, l := range flag[1:] {
		if !slices.Contains(e.form.Alone, "-"+string(l)) {
			return flag, -1, "", false
		}
	}
	return flag, 0, "", false
}

// The flags of sed that say how its script is read, or where it is.
const (
	sedInPlace  = "--in-place"
	sedExtended = "--regexp-extended"
	sedScript   = "--expression"
)

func (e *editWords) sedFlag(flag string) (name string, takes int, joined string, has bool) {
	if long, value, is := strings.Cut(flag, "="); strings.HasPrefix(flag, "--") {
		switch {
		case long == sedInPlace:
			return long, 0, value, is
		case long == sedScript:
			return long, 1, value, is
		case flag == sedExtended:
			return flag, 0, "", false
		}
		return e.listed(flag)
	}
	for i := 1; i < len(flag); i++ {
		switch flag[i] {
		case 'E', 'r':
			e.given[sedExtended] = append(e.given[sedExtended], CommandWord{Exact: true})
		case 'i': // the rest is the copy's ending
			return sedInPlace, 0, flag[i+1:], i+1 < len(flag)
		case 'e':
			return sedScript, 1, flag[i+1:], i+1 < len(flag)
		case 's', 'u':
		default:
			return flag, -1, "", false
		}
	}
	return flag, 0, "", false
}

// sed reads a call of sed: of one that changes no file and prints none of settings ok is false.
func (e *editWords) sed(c *EditCall) bool {
	e.split(e.sedFlag)
	place, in := e.given[sedInPlace]
	if in {
		c.Copy = place[len(place)-1].Text
	}
	scripts := e.given[sedScript]
	files := e.rest
	script := min(len(scripts), 1)
	if in && c.Copy == "" && len(files) > 0 && files[0].Exact && // the ending is a word of its own there, and an empty one says that no copy is left
		(files[0].Text == "" || files[0].Text[0] == '.' && len(files) > 2-script) {
		c.Other, c.Copy, files = true, files[0].Text, files[1:]
	}
	if script == 0 && len(files) > 0 {
		scripts, files = files[:1], files[1:]
	}
	if len(files) == 0 || !in && len(files) > 1 {
		return false
	}
	c.File = files[0]
	if in {
		c.Into, c.More = files[0], files[1:]
	}
	form := settingedit.FormOf(c.File.Text)
	c.Read = !e.odd && !slices.ContainsFunc(c.More, func(w CommandWord) bool { return settingedit.FormOf(w.Text) != form })
	_, extended := e.given[sedExtended]
	for _, s := range scripts {
		edits, ok := settingedit.Sed(s.text(), extended, form)
		c.add(edits, ok, s)
	}
	return true
}

// add adds the changes a text w makes.
func (c *EditCall) add(edits []settingedit.Edit, ok bool, w CommandWord) {
	if !ok || !w.One && !w.Exact {
		c.Read = false
		return
	}
	for _, d := range edits {
		if strings.ContainsRune(d.Key, '$') && !w.Exact {
			c.Read = false
			return
		}
		c.Edits = append(c.Edits, d)
	}
}

// filter reads a call of jq on one file: it prints what comes of it.
func (e *editWords) filter(c *EditCall) bool {
	e.split(func(flag string) (string, int, string, bool) {
		if flag == "--arg" || flag == "--argjson" {
			return flag, 2, "", false
		}
		return e.lettered(flag)
	})
	if len(e.rest) != 2 {
		return false // it reads what it is given, or several files
	}
	filter := e.rest[0]
	c.File = e.rest[1]
	edits, ok := settingedit.JQ(filter.text(), func(name string) (settingedit.Variable, bool) {
		for _, flag := range []string{"--arg", "--argjson"} {
			all := e.given[flag]
			for i := len(all) - 2; i >= 0; i -= 2 {
				if all[i].Text != name {
					continue
				}
				v := settingedit.Variable{Text: all[i+1].text(), JSON: flag == "--argjson"}
				if v.JSON && !all[i+1].Exact {
					v.Open = v.Text
				}
				return v, true
			}
		}
		if !filter.Exact {
			return settingedit.Variable{Open: "$" + name}, true
		}
		return settingedit.Variable{}, false
	})
	c.Read = !e.odd
	c.add(edits, ok, filter)
	return true
}

// selector reads a call of dasel put.
func (e *editWords) selector(c *EditCall) bool {
	e.split(e.listed)
	last := func(names ...string) (w CommandWord, is bool) {
		for _, n := range names {
			if all := e.given[n]; len(all) > 0 {
				return all[len(all)-1], true
			}
		}
		return w, false
	}
	file, is := last("-f", "--file")
	if !is {
		return false
	}
	c.File, c.Into = file, file
	if out, is := last("-o", "--out"); is {
		c.Into = out
	}
	sel, given := last("-s", "--selector")
	if !given && len(e.rest) == 1 {
		sel = e.rest[0]
	}
	value, has := last("-v", "--value")
	key := strings.ReplaceAll(strings.TrimPrefix(sel.Text, "."), ".[", "[")
	if c.Read = !e.odd && has && sel.Exact && key != "" && !strings.ContainsAny(key, "()*?:#$ \"\\"); c.Read {
		c.Edits = []settingedit.Edit{{Key: key, Value: value.text()}}
	}
	return true
}

// configs are the files a program of the Cosmos SDK keeps below its home (cosmossdk.io/tools/confix@v0.1.1/cmd/mutate.go:22, :36: `config set
// [config] [key] [value]` writes HOME/config/CONFIG.toml, one key given by its whole path, and fails where the file has none).
const configs = "config"

// readConfigSet reads words as PROGRAM config set FILE KEY VALUE. The program is any: what it is called says nothing.
func readConfigSet(words []CommandWord) (c EditCall, ok bool) {
	if len(words) < 6 || !words[0].Exact || words[1].Text != configs || words[2].Text != "set" {
		return c, false
	}
	var home CommandWord
	var rest []CommandWord
	for i := 3; i < len(words); i++ {
		w := words[i]
		name, value, joined := strings.Cut(w.Text, "=")
		switch {
		case name == "--home" && joined:
			home = CommandWord{Text: value, Exact: w.Exact, One: true}
		case name == "--home" && i+1 < len(words):
			i++
			home = words[i]
		case w.Text == "-s", w.Text == "--skip-validate", w.Text == "-v", w.Text == "--verbose":
		case w.Text != "" && w.Text[0] == '-':
			return c, false
		default:
			rest = append(rest, w)
		}
	}
	if len(rest) != 3 || !rest[0].Exact || !rest[1].Exact {
		return c, false
	}
	c.Tool, c.Program, c.Read = path.Base(words[0].Text), true, true
	if home.Text == "" {
		c.Home, home = c.Tool, CommandWord{Text: ".", Exact: true}
	}
	c.File = CommandWord{Text: path.Join(home.Text, configs, rest[0].Text+".toml"), Exact: home.Exact, One: true}
	c.Into = c.File
	c.Edits = []settingedit.Edit{{Key: rest[1].Text, Value: rest[2].text()}}
	return c, true
}
