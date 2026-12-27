package catalog

import (
	"slices"
	"strings"
)

// writes reports that a call of a command that Keeps, of the words after the rule's own, may write a file after all: by a
// flag of WritesWith, by a script that holds more than the commands of Script, or by a word that is not known.
func (r *CommandRule) writes(words []CommandWord) bool {
	if r.Script != "" {
		return r.scriptWrites(words)
	}
	if len(r.WritesWith) == 0 {
		return false
	}
	return slices.ContainsFunc(words, func(w CommandWord) bool {
		return maybeFlag(w) || slices.ContainsFunc(r.WritesWith, func(flag string) bool { return givesFlag(w.Text, flag) })
	})
}

// maybeFlag reports a word that is not known and may be a flag, or hold one: a variable's value is split at its spaces.
func maybeFlag(w CommandWord) bool {
	return !w.Exact && (w.Text == "" || strings.IndexByte(w.Text, '$') >= 0 || strings.IndexByte("-*?[{~`", w.Text[0]) >= 0)
}

// givesFlag reports that word gives the flag: one of a single letter also among others (-uo), a long one also shortened
// (--out) and with its value (--output=x).
func givesFlag(word, flag string) bool {
	if len(word) < 2 || word[0] != '-' {
		return false
	}
	switch {
	case flag[1] == '-':
		name, _, _ := strings.Cut(word, "=")
		_, is := strings.CutPrefix(flag, name)
		return len(name) > 2 && is
	case len(flag) == 2:
		return word[1] != '-' && strings.IndexByte(word, flag[1]) > 0
	}
	return word == flag
}

// scriptWrites is writes for a command whose words hold a script: after a flag of Values, or its first operand where no
// such flag is given. A flag that is not Plain may be one that writes.
func (r *CommandRule) scriptWrites(words []CommandWord) bool {
	var operands, scripts []CommandWord
	for i := 0; i < len(words); i++ {
		w := words[i]
		if maybeFlag(w) {
			return true
		}
		if len(w.Text) < 2 || w.Text[0] != '-' {
			operands = append(operands, w)
			continue
		}
		value, given, next := r.script(w.Text)
		switch {
		case given && !next:
			scripts = append(scripts, CommandWord{Text: value, Exact: w.Exact})
		case given && i+1 < len(words):
			i++
			scripts = append(scripts, words[i])
		case given:
			return true
		default:
			if plain, _ := r.plain(w.Text); !plain {
				return true
			}
		}
	}
	if len(scripts) == 0 {
		if len(operands) == 0 {
			return true
		}
		scripts = operands[:1]
	}
	return slices.ContainsFunc(scripts, func(w CommandWord) bool { return !w.Exact || !onlyCommands(w.Text, r.Script) })
}

// script is the script a flag gives: joined to it, also after plain flags of one letter (-nes/a/b/), or, next, the word
// after it.
func (r *CommandRule) script(word string) (value string, given, next bool) {
	if word[1] == '-' {
		name, value, joined := strings.Cut(word, "=")
		return value, slices.Contains(r.Values, name), !joined
	}
	for i := 1; i < len(word); i++ {
		flag := "-" + word[i:i+1]
		if slices.Contains(r.Values, flag) {
			return word[i+1:], true, i+1 == len(word)
		}
		if !slices.Contains(r.Plain, flag) {
			break
		}
	}
	return "", false, false
}

// onlyCommands reports that a script of the form of POSIX sed holds only the commands given, each a letter: addresses, a
// ! and the command, separated by semicolons or line ends. A substitution (s) has the flags g, p, i, I and a number: w
// writes a file and e runs a command. A form it does not know is taken to hold more.
func onlyCommands(script, commands string) bool {
	for {
		script = strings.TrimLeft(script, " \t\n;")
		if script == "" {
			return true
		}
		var ok bool
		if script, ok = afterAddress(script); ok && script != "" && script[0] == ',' {
			if second, is := afterAddress(script[1:]); is && len(second) < len(script)-1 {
				script = second
			}
		}
		script = strings.TrimLeft(script, " \t!")
		if !ok || script == "" || strings.IndexByte(commands, script[0]) < 0 {
			return false
		}
		command := script[0]
		script = script[1:]
		if command == 's' {
			if script == "" || strings.IndexByte("/,|#:@!%+~_;", script[0]) < 0 {
				return false
			}
			delimiter := script[0]
			if script, ok = afterDelimiter(script[1:], delimiter, true); !ok {
				return false
			}
			if script, ok = afterDelimiter(script, delimiter, false); !ok {
				return false
			}
			script = strings.TrimLeft(script, "gpiI0123456789")
		}
		if script = strings.TrimLeft(script, " \t"); script != "" && script[0] != ';' && script[0] != '\n' {
			return false
		}
	}
}

// afterAddress is a script without the address it starts with: a line's number, $ for the last, or /pattern/.
func afterAddress(script string) (rest string, ok bool) {
	switch {
	case script == "":
		return "", true
	case script[0] == '$':
		return script[1:], true
	case script[0] == '/':
		return afterDelimiter(script[1:], '/', true)
	}
	return strings.TrimLeft(script, "0123456789"), true
}

// afterDelimiter is what follows the first delimiter of s that no backslash stands before. Of a pattern, one in brackets
// is not read: whether it ends the pattern is not the same for every sed.
func afterDelimiter(s string, delimiter byte, pattern bool) (rest string, ok bool) {
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\':
			i++
		case s[i] == delimiter:
			return s[i+1:], true
		case s[i] == '[' && pattern:
			n := brackets(s[i:])
			if n < 0 || strings.IndexByte(s[i:i+n], delimiter) >= 0 {
				return "", false
			}
			i += n - 1
		}
	}
	return "", false
}

// brackets is the length of the bracket expression s starts with (POSIX, Base Definitions 9.3.5); -1 for one that does
// not end.
func brackets(s string) int {
	i := 1
	if i < len(s) && s[i] == '^' {
		i++
	}
	if i < len(s) && s[i] == ']' { // the first is a character of it
		i++
	}
	for ; i < len(s); i++ {
		switch {
		case s[i] == ']':
			return i + 1
		case s[i] == '[' && i+1 < len(s) && strings.IndexByte(":.=", s[i+1]) >= 0: // a class: [:space:]
			n := strings.Index(s[i+2:], s[i+1:i+2]+"]")
			if n < 0 {
				return -1
			}
			i += n + 3
		}
	}
	return -1
}
