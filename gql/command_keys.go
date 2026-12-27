package gql

import (
	"regexp"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/shellline"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// A command of a repository may state a key as an option's value or in a here-document, and an address the key its host is paid by. The index
// stores the files of data as they are written, and what a script or a row it derives holds without its secrets (Secrets): no answer
// shows one of either. withheldWord stands in a secret's place, the word a data file's withheld value is printed as.

const withheldWord = "withheld"

// publishedWord stands in the place of a key on the list of published keys (withheld.Published).
const publishedWord = "withheld (published)"

// WithoutKeys is command text with withheldWord for each secret withheld.Options.Command finds in it by the options of the table
// (NewCallRoleTable), for what a here-document in it holds, and for each the index stored without.
func (t *CallRoleTable) WithoutKeys(text string) string {
	return marked(t.commands.Command(withoutHeres(text)))
}

// withoutHeres is text with the mark for what the here-documents in it hold (shellline.WithoutHeres).
func withoutHeres(text string) string {
	return shellline.WithoutHeres(text, withheld.Mark, false, withheld.Left)
}

// withoutKeys is WithoutKeys by the table the reader is given; without one nothing of text is shown.
func (e *Engine) withoutKeys(text string) string {
	if e.cfg.CallRoles == nil {
		return withheldWord
	}
	return e.cfg.CallRoles.WithoutKeys(text)
}

// unitLead is what may stand before the program of a unit's command (systemd.service(5), Command Lines), and is none of its name.
const unitLead = "-@:+!|"

// commandIn is the value a file gives key with the mark for each secret it holds as a command, for a value that is one, or gives an option a secret
// (withheld.Options.CommandIn). Without the table nothing of it is shown.
func (e *Engine) commandIn(key, text string) string {
	if e.cfg.CallRoles == nil {
		return withheld.Mark
	}
	command := text
	if strings.HasPrefix(key[strings.LastIndex(key, ".")+1:], "Exec") {
		command = strings.TrimLeft(text, unitLead)
	}
	return text[:len(text)-len(command)] + e.cfg.CallRoles.commands.CommandIn(withoutHeres(command))
}

// references are what a value refers to, as an answer shows them: a name, a path, an address, or a line of a makefile that is known only once it runs.
func (e *Engine) references(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = withoutAddressKeys(e.commandIn("", n))
	}
	return out
}

// listed is one text of a file: by member list[n] of scope, one of those of a list.
type listed struct{ scope, key, text string }

// wordsIn are the texts of ts, each run of one list's read as the words of one command (withheld.Options.Words): what an option is given is the word
// after it. before are the words that stand in front of those of a list whose words another command is given.
func (e *Engine) wordsIn(ts []listed, before func(listed) []string) []string {
	out := make([]string, len(ts))
	list := func(i int) string {
		at := strings.LastIndexByte(ts[i].key, '[')
		if at < 0 || !strings.HasSuffix(ts[i].key, "]") {
			return ""
		}
		return ts[i].scope + "\n" + ts[i].key[:at]
	}
	for i := 0; i < len(ts); {
		if out[i] = ts[i].text; list(i) == "" || e.cfg.CallRoles == nil {
			i++
			continue
		}
		var words []string
		for to := i; to < len(ts) && list(to) == list(i); to++ {
			words = append(words, withoutHeres(ts[to].text))
		}
		i += copy(out[i:], e.cfg.CallRoles.commands.Words(before(ts[i]), words))
	}
	return out
}

// withoutAddressKeys is text with withheldWord for what only its owner may know in the addresses it holds (withheld.InAddresses): what an
// answer shows of a setting or an argument that is no command.
func withoutAddressKeys(text string) string { return marked(withheld.Addresses(text)) }

// cutExpression is a workflow's expression that holds a secret beside what it refers to.
var cutExpression = regexp.MustCompile(`\$\{\{[^}]*\x00[^}]*\}\}`)

// marked is a stored text as an answer shows it. An expression with a secret in it is withheld whole.
func marked(text string) string {
	if !strings.Contains(text, withheld.Mark) {
		return text
	}
	return strings.NewReplacer(withheld.Published, publishedWord, withheld.Unpublished, withheldWord, withheld.Mark, withheldWord).Replace(cutExpression.ReplaceAllString(text, withheldWord))
}
