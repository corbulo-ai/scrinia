package withheld

import (
	"regexp"
	"strings"
)

// put is a variable another program puts the value of in a text, as make and a workflow write one: with brackets round its name. A name without
// them may be a part of a password.
var put = regexp.MustCompile(`^(\$?\$\{\w+\}|\$\(\w+\))`)

// parts are what may stand between such variables and is none.
var parts = regexp.MustCompile(`^[\s:/@.,_"'-]*$`)

// unnamed is Setting of a text whose name says of no secret. In one of several words each is looked at alone, so that of a command the rest stays,
// and then what is one only over several.
func (o Options) unnamed(name, text string) string {
	if !strings.ContainsAny(text, " \t\n") || has(wordsOf(name), hashes) {
		return withoutSecrets(name, o.CommandIn(text))
	}
	left := o.Command(text)
	if phrase.MatchString(left) || pem.MatchString(left) {
		return cut(left)
	}
	if at := Inside(left); at >= 0 {
		return left[:at] + cut(left[at:])
	}
	return left
}

// Setting is text, the value a file gives to name, with Mark for each secret in it. Where the name says a secret, all that the text itself holds is
// one: the variables, the commands and the expressions in it stay, for they say where it comes from. Else it is what Value finds, and what
// CommandIn does.
func (o Options) Setting(name, text string) string {
	if variableForm.MatchString(text) || references.MatchString(text) {
		return text
	}
	if Value(name, text) != ByName {
		return o.unnamed(name, text)
	}
	var out, held strings.Builder // held: the text since the last of what stays
	end := func() {
		if s := held.String(); parts.MatchString(s) {
			out.WriteString(s)
		} else {
			out.WriteString(MarkOf(s))
		}
		held.Reset()
	}
	for text = o.Command(text); text != ""; {
		if v := put.FindString(text); v != "" {
			end()
			out.WriteString(v)
			text = text[len(v):]
			continue
		}
		part, runs := substitution(text)
		if runs {
			end()
			out.WriteString(cut(part))
		} else {
			held.WriteString(part)
		}
		text = text[len(part):]
	}
	end()
	return out.String()
}
