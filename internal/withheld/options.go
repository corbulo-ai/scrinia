package withheld

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// Option states options whose value is a secret whatever it looks like, as a program's manual gives them; or, where Shown says so,
// options and words that are none though they are written or named as one.
type Option struct {
	Programs []string // the programs that take them; none: any program
	After    []string // words that stand between the program and them, in their order (docker login)
	Leads    bool     // they stand before the program's first word that is no option: what follows is another program's
	Flags    []string // options of a whole word: the value is the next one, or follows a =
	Letters  string   // options of a letter: the value is the next word, or the rest of this one
	Joined   string   // options of a letter whose value is only the rest of the word
	Alone    string   // options of a letter without a value, which may stand before one of those in one word (curl -sSu)
	Logins   bool     // it reads lines name:password from what is piped or passed to it (chpasswd)
	Several  bool     // each takes every word up to the next option (forge script --private-keys a b)
	Prefix   string   // what a value starts with that is itself the secret (openssl's pass:); another says where it is
	From     string   // the secret starts after the first of this in a value; one without it says where it is (curl -b: a file)
	Input    []string // options with which it reads the secret from what is piped or passed to it (docker login --password-stdin); "" for a command that always may
	Operand  bool     // the command's words that are no options are secrets (cargo login <token>)
	Others   []string // of Operand and Setting: options whose value is no such word
	Setting  bool     // the first two such words are a setting's name and its value (aws configure set <name> <value>): a secret where the name says so
	Shown    bool     // the value is known to be no secret: a hash, a file, a number
	Operands bool     // of Shown: so are the command's words that are no options (cast receipt <hash>)
}

// Options are the options of all programs.
type Options []Option

// Reader reads the words of one command in their order.
type Reader struct {
	all   Options
	rows  []*reading
	value *Option // the word to come is the value of one of these
	last  [3]string
	input bool // the command reads a secret from its input
}

// reading is an Option whose program was named.
type reading struct {
	*Option
	seen    int    // how many words of its After were seen
	operand int    // how many of the command's words after those
	setting string // the first of them
}

// takes is where the secret starts in word, one of the command after those of After that is no option, last being the one before it; -1 for none.
func (g *reading) takes(word, last string) int {
	if !g.Operand && !g.Setting || slices.Contains(g.Others, last) || redirected.MatchString(word) || redirected.FindString(last) == last && last != "" {
		return -1
	}
	g.operand++
	switch {
	case g.Operand, g.operand == 2 && Value(g.setting, word) == ByName:
		return g.secret(word, 0)
	case g.operand == 1:
		g.setting = word
	}
	return -1
}

// reads reports an option with which the program reads the secret from its input.
func (o *Option) reads(word string) bool {
	if slices.Contains(o.Input, word) {
		return true
	}
	if strings.HasPrefix(word, "--") {
		return false
	}
	for i := 1; i < len(word); i++ { // one letter among others: sudo -kS
		if slices.Contains(o.Input, "-"+word[i:i+1]) {
			return true
		}
		if strings.IndexByte(o.Alone, word[i]) < 0 {
			return false
		}
	}
	return false
}

func (g *reading) open() bool { return g.seen == len(g.After) }

// Reader starts a command.
func (o Options) Reader() *Reader {
	r := &Reader{all: o}
	r.reset()
	return r
}

// Input reports that the command, by its words so far, reads a secret from what is piped or passed to it.
func (r *Reader) Input() bool { return r.input }

func (r *Reader) reset() {
	r.rows, r.value, r.input = r.rows[:0], nil, false
	r.program("")
}

// program adds the options of name, a program's; "" for those of any.
func (r *Reader) program(name string) {
	for i := range r.all {
		if o := &r.all[i]; name == "" && len(o.Programs) == 0 || slices.Contains(o.Programs, name) {
			r.rows = append(r.rows, &reading{Option: o})
		}
	}
}

// Next is where in the command's next word a secret starts that an option gives, -1 for none; shown says that the word, or the value
// it gives an option, is known to be none: it is then the value of a name that says so (NoSecret).
func (r *Reader) Next(word string) (at int, shown bool) {
	before := r.last
	r.last = [3]string{before[1], before[2], word}
	if before[2] == "password" && (before[0] == "login" || before[0] == "account" || before[0] == "machine") { // a line of a .netrc
		return (&Option{}).secret(word, 0), false
	}
	if o := r.value; o != nil {
		if !strings.HasPrefix(word, "-") {
			if !o.Several {
				r.value = nil
			}
			return o.secret(word, 0), o.Shown
		}
		r.value = nil
	}
	if !strings.HasPrefix(word, "-") {
		r.rows = slices.DeleteFunc(r.rows, func(g *reading) bool { return g.Leads })
		shown = !strings.HasPrefix(before[2], "-") && // it may be the value of an option the table does not have
			slices.ContainsFunc(r.rows, func(g *reading) bool { return g.Operands && g.open() })
		secret := -1
		r.rows = slices.DeleteFunc(r.rows, func(g *reading) bool {
			if g.open() {
				if at := g.takes(word, before[2]); at >= 0 && secret < 0 {
					secret = at
				}
				return false
			}
			if g.After[g.seen] == word {
				g.seen++
				r.input = r.input || g.open() && slices.Contains(g.Input, "")
				return false
			}
			return g.Shown // what is known of a command is of no other whose words have its name among them
		})
		if name := programOf(word); slices.ContainsFunc(r.all, func(o Option) bool { return slices.Contains(o.Programs, name) }) {
			r.rows = r.rows[:0] // what runs another program (docker exec, sudo) has had its options
			r.program(name)     // before those of any: of two rows that have an option the first counts
			r.program("")
			shown = false
		}
		return secret, shown
	}
	for _, g := range r.rows {
		if !g.open() {
			continue
		}
		r.input = r.input || g.reads(word)
		at, next := g.of(word)
		if next {
			r.value = g.Option
			return -1, false
		}
		if at >= 0 {
			return g.secret(word, at), g.Shown
		}
	}
	return -1, false
}

// NoSecret is a name that says of its value that it is no secret, though written as one: Value(NoSecret, text).
const NoSecret = "HASH"

var flag = regexp.MustCompile(`^--?[A-Za-z][\w.-]*$`)

// Flag reports an option whose name says what the word after it is. One that takes no value says nothing of it.
func Flag(word string) bool {
	return flag.MatchString(word) && !strings.HasPrefix(word, "--no-") && !strings.HasSuffix(word, "-stdin") && word != "--passWithNoTests" // of jest and vitest
}

// of is where the value starts in a word that is one of the options, -1 where it holds none; next says that it is the next word.
func (o *Option) of(word string) (at int, next bool) {
	name, _, given := strings.Cut(word, "=")
	if slices.Contains(o.Flags, name) {
		if given {
			return len(name) + 1, false
		}
		return -1, true
	}
	if strings.HasPrefix(word, "--") {
		return -1, false
	}
	for i := 1; i < len(word); i++ {
		letter := word[i]
		switch {
		case strings.IndexByte(o.Letters, letter) >= 0 && i+1 == len(word):
			return -1, true
		case strings.IndexByte(o.Letters, letter) >= 0, strings.IndexByte(o.Joined, letter) >= 0 && i+1 < len(word):
			return i + 1, false
		case strings.IndexByte(o.Alone, letter) < 0:
			return -1, false
		}
	}
	return -1, false
}

var (
	// references are variables' values and what parts them (me:$PASSWORD is none, $USER:$PASSWORD is); a lone $ is what a command prints.
	references = regexp.MustCompile(`^[:/@.,_-]*(\$(\{!?\w+\}|\w+)?[:/@.,_-]*)+$`)
	// portsFrom are ports of a container (docker run --name mysql -p3306:3306): the program was the value of another option.
	portsFrom = regexp.MustCompile(`^([0-9.]+:)?[0-9-]+:[0-9-]+(/[a-z]+)?$`)
)

// secret is where the secret starts in the value that starts at at of word, -1 where it is none.
func (o *Option) secret(word string, at int) int {
	if o.Shown {
		return -1
	}
	if o.From != "" {
		i := strings.Index(word[at:], o.From)
		if i < 0 {
			return -1
		}
		at += i + len(o.From)
	}
	value, held := strings.CutPrefix(word[at:], o.Prefix)
	if !held || value == "" || plain(value) || references.MatchString(value) || o.Joined != "" && portsFrom.MatchString(value) {
		return -1
	}
	return at + len(o.Prefix)
}

var (
	field = regexp.MustCompile(`\\n|(?:[^\s\\]|\\[^n\s])+|\\`) // \n ends one too, as printf has it
	ends  = regexp.MustCompile(`^[;&|(){}]+$`)
)

// programOf is the program word names: its file's name, without what make takes off a recipe's line before the shell gets it (@docker).
func programOf(word string) string { return path.Base(strings.TrimLeft(word, "@+-")) }

// names reports a word that is a program some of the options are of.
func (o Options) names(word string) bool {
	return word != "" && slices.ContainsFunc(o, func(o Option) bool { return slices.Contains(o.Programs, programOf(word)) })
}

// Reads reports a program that reads lines name:password.
func (o Options) Reads(program string) bool {
	return slices.ContainsFunc(o, func(o Option) bool { return o.Logins && slices.Contains(o.Programs, programOf(program)) })
}

// prints are the programs that put out the words they are given, and printing what they are given beside: an option of echo, a format of
// printf.
var (
	prints   = []string{"echo", "printf"}
	printing = regexp.MustCompile(`^(-[neE]+|--|(%[sqdvb]|\\[nrt0])+)$`)
)

// Prints reports a program that puts out the words it is given.
func Prints(program string) bool { return slices.Contains(prints, programOf(program)) }

// Printed is where the secret starts in a word that is printed for a program that reads one from its input (Reader.Input), -1 where a
// variable gives it, or it says only how the others are printed.
func Printed(word string) int {
	if printing.MatchString(word) {
		return -1
	}
	return (&Option{}).secret(word, 0)
}

// Password is where the password starts in a text name:password, -1 where a variable gives it or there is none.
func Password(text string) int {
	name, _, ok := strings.Cut(text, ":")
	if !ok || strings.ContainsAny(name, " \t") {
		return -1
	}
	return (&Option{}).secret(text, len(name)+1)
}

// Inside is where the first such secret starts in a text of several words, as a shell is given one (sh -c "mysql -p…"); -1 for none.
func (o Options) Inside(text string) int {
	r := o.Reader()
	line, password := 0, -1    // the first password of what is piped on
	printed, puts := -1, false // the first word printed there, and whether the command prints its words
	begins, piped := true, false
	for _, f := range field.FindAllStringIndex(text, -1) {
		word := text[f[0]:f[1]]
		if word == `\n` {
			continue
		}
		if ends.MatchString(word) || strings.Contains(text[line:f[0]], "\n") {
			r.reset()
			begins = true
			if word != "|" && !piped {
				password, printed = -1, -1
			}
			if piped = word == "|"; ends.MatchString(word) {
				line = f[1]
				continue
			}
		}
		piped = false
		line = f[1]
		bare := strings.TrimLeft(word, `"'(\`+"`")
		from := f[0] + len(word) - len(bare)
		ended := strings.HasSuffix(bare, ";")
		bare = strings.TrimRight(bare, `"');\`+"`")
		if password >= 0 && o.Reads(bare) {
			return password
		}
		if at := Password(bare); at >= 0 && password < 0 {
			password = from + at
		}
		if begins {
			begins, puts = false, Prints(bare)
		} else if puts && printed < 0 && Printed(bare) >= 0 {
			printed = from
		}
		at, _ := r.Next(bare)
		if r.Input() && printed >= 0 {
			return printed
		}
		if at >= 0 {
			if quote := strings.TrimLeft(bare[at:], `"'\`); !strings.HasPrefix(quote, "<") && !plain(quote) && !references.MatchString(quote) { // <password> stands for one in a text on how to call it
				return from + at
			}
		}
		if ended {
			r.reset()
			begins, password, printed = true, -1, -1
		}
	}
	return -1
}
