package catalog

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// PublishRule is a command that sends something out of the repository, or logs in where another then sends it: Words are
// its first words. Values are its flags that take the next word, Alone those that stand alone; with any other flag, where it goes is not known.
type PublishRule struct {
	Words, Values, Alone []string
	Login                bool              // it logs in: its server and its token are kept for the commands after it
	What                 model.PublishedAs // what it sends; unset for a Login
	Needs, Dry           []string          // the flags one of which it sends nothing without, and those with which it sends nothing
	Into                 []string          // the flags naming where it goes
	Operand              bool              // its first operand names it
	Env                  []string          // the variables naming it where no flag does, the one that wins first
	Default              string            // where it goes when nothing names it, "" where the files that decide it are not read
	Elsewhere            string            // what decides it then
	Image                bool              // the place is the name of an image: its host is where the one sending it has logged in
	// Package: the place is npm's to find, by the manifest of the package, the files of settings and an action that writes one. Manifest is that
	// file, or cargo's, whose own list of registries may name the place, and Files are those of settings, looked for from the directory up.
	Package         bool
	Manifest        string
	Files           []string
	Apart           []string // the flags that name another manifest
	Token, TokenEnv []string // the flags and the variables holding the credential, the one that wins first
	TokenOf         string   // the variable holding it for a place that has a name, a star standing for that (CARGO_REGISTRIES_*_TOKEN)
	Stdin           []string // the flags with which it reads the credential from what it is given
	Unsaid          string   // what holds the credential where none of these does
	Source          string
}

// PublishAction is an action that sends something out of the repository, or logs in, as PublishRule is a command. Inputs are named in
// lower case.
type PublishAction struct {
	Name     string
	Versions []string          // as ActionRule's
	Releases map[string]string // as ActionRule's
	Login    bool              // Into names the server, Token the password
	What     model.PublishedAs
	When     string   // the input that says whether it sends, "" for one that always does
	Outputs  string   // the input holding a build's outputs, of which one of the kind Sends or with Pushes sends too
	Into     []string // the inputs naming where it goes, one after another
	Default  string
	// Elsewhere is what else decides where it goes: with it, the place is not known.
	Elsewhere string
	Image     bool
	Package   bool // of a Login: it writes a file of settings of npm, for all packages, or those of the input Scope
	Scope     string
	Token     []string // the inputs holding the credential
	TokenEnv  []string // the variables of the step that may
	// TokenDefault is the expression the credential is where neither gives one.
	TokenDefault string
	Source       string
}

// NamingAction is an action one output of which, Outputs, holds the names of images that its input Images gives.
type NamingAction struct {
	Name, Images string
	Outputs      []string
	Source       string
}

// PublishRules are the rules by which what a workflow sends out is found.
type PublishRules struct {
	Commands []PublishRule
	Actions  []PublishAction
	Names    []NamingAction
	Keeps    []string // the programs that log in nowhere but by a command with a rule
	Prints   []string // those that print their words
}

// PublishCall is a call of a command with a PublishRule.
type PublishCall struct {
	Rule     *PublishRule
	Into     []CommandWord // the values of its flags naming the place
	Scoped   []CommandWord // npm's --@scope:registry=…, as written without the dashes
	Tokens   []CommandWord // the values of those naming the credential
	Operands []CommandWord
	Stdin    bool // it reads the credential from what it is given
	Loose    bool // a word of it may name another place
	Apart    bool // a flag names the manifest
}

// Same reports that name, a version of the action, is one the rule holds for; known is false for a commit of no release listed.
func (a *PublishAction) Same(ref string) (holds, known bool) {
	r := ActionRule{Versions: a.Versions, Releases: a.Releases}
	return r.Reads(ref)
}

// ReadPublish is the call the command words is, by the first of rules for it; ok is false for one that sends nothing and logs in nowhere.
func ReadPublish(rules []PublishRule, words []CommandWord) (call PublishCall, ok bool) {
	for i := range rules {
		r := &rules[i]
		rest, is := r.after(words)
		if !is {
			continue
		}
		call = PublishCall{Rule: r}
		needed := len(r.Needs) == 0
		for n := 0; n < len(rest); n++ {
			w := rest[n]
			flag, value, joined := strings.Cut(w.Text, "=")
			if !strings.HasPrefix(w.Text, "-") || w.Text == "-" {
				if !r.Operand && !w.Exact && mayBeFlags(w.Text) {
					call.Loose = true
				}
				call.Operands = append(call.Operands, w)
				continue
			}
			needed = needed || slices.Contains(r.Needs, flag)
			call.Apart = call.Apart || slices.Contains(r.Apart, flag)
			if slices.Contains(r.Dry, flag) && value != "false" {
				return PublishCall{}, false
			}
			call.Stdin = call.Stdin || slices.Contains(r.Stdin, flag)
			if r.Package && strings.HasPrefix(flag, "--@") {
				call.Scoped = append(call.Scoped, CommandWord{Text: w.Text[2:], Exact: w.Exact})
				continue
			}
			takes := slices.Contains(r.Values, flag) || slices.Contains(r.Into, flag) || slices.Contains(r.Token, flag)
			if !takes {
				call.Loose = call.Loose || !slices.Contains(r.Alone, flag) && !slices.Contains(r.Needs, flag) && !slices.Contains(r.Dry, flag) && !slices.Contains(r.Stdin, flag)
				continue
			}
			given := CommandWord{Text: value, Exact: w.Exact}
			if !joined {
				n++
				if n >= len(rest) {
					break
				}
				given = rest[n]
			}
			switch {
			case slices.Contains(r.Into, flag):
				call.Into = append(call.Into, given)
			case slices.Contains(r.Token, flag):
				call.Tokens = append(call.Tokens, given)
			}
		}
		return call, needed
	}
	return PublishCall{}, false
}

// after are the words of a command after the rule's own; a word +name after the first chooses a toolchain and is none.
func (r *PublishRule) after(words []CommandWord) (rest []CommandWord, is bool) {
	if len(words) == 0 || !words[0].Exact || path.Base(words[0].Text) != r.Words[0] {
		return nil, false
	}
	rest = words[1:]
	if len(rest) > 0 && strings.HasPrefix(rest[0].Text, "+") {
		rest = rest[1:]
	}
	for _, w := range r.Words[1:] {
		if len(rest) == 0 || !rest[0].Exact || rest[0].Text != w {
			return nil, false
		}
		rest = rest[1:]
	}
	return rest, true
}

// mayBeFlags reports that the text of a word a shell expands may become several words, or a flag.
func mayBeFlags(text string) bool {
	return strings.HasPrefix(text, "$(") || strings.HasPrefix(text, "`") || strings.HasSuffix(text, "[@]}") || strings.HasSuffix(text, "[*]}")
}

func (r *PublishRule) validate() error {
	switch {
	case len(r.Words) == 0 || r.Source == "":
		return errors.New("a rule of a command that publishes names its words and its source")
	case r.Login == r.What.Valid():
		return fmt.Errorf("publish rule %q: it logs in, or says what it sends", r.Words)
	case !r.Login && !r.Package && r.Default == "" && r.Elsewhere == "" && !r.Operand:
		return fmt.Errorf("publish rule %q: where it goes when nothing names it", r.Words)
	}
	return nil
}

func (a *PublishAction) validate() error {
	if a.Name != strings.ToLower(a.Name) || len(a.Versions) == 0 || a.Source == "" || a.Login == a.What.Valid() {
		return fmt.Errorf("publishing action %q: a name in lower case, its versions, its source, and what it sends or that it logs in", a.Name)
	}
	return nil
}

// Outputs are the names of images the text of a build's outputs states, and whether one of them is sent to a registry: of the kind
// registry, or with push=true.
func Outputs(text string) (names []string, sends bool) {
	for line := range strings.Lines(text) {
		for part := range strings.SplitSeq(strings.TrimSpace(line), ",") {
			key, value, _ := strings.Cut(strings.Trim(part, "\"' "), "=")
			switch {
			case key == "name" && value != "":
				names = append(names, value)
			case key == "push" && value == "true", key == "type" && value == "registry":
				sends = true
			}
		}
	}
	return names, sends
}

// Listed are the entries of a text that states a list, one a line or separated by commas, each once.
func Listed(text string) []string {
	var out []string
	for _, e := range strings.FieldsFunc(text, func(c rune) bool { return c == ',' || c == '\n' }) {
		if e = strings.TrimSpace(e); e != "" && !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	return out
}

// dockerHub is the registry of an image whose name states none.
const dockerHub = "docker.io"

// ImageHost is the registry of the image name; "" where a part that is not known decides it.
func ImageHost(name string) string {
	first, _, more := strings.Cut(name, "/")
	switch {
	case strings.HasPrefix(name, "$"):
		return ""
	case !more, !strings.ContainsAny(first, ".:$") && first != "localhost":
		return dockerHub
	}
	return ServerHost(first)
}

// ServerHost is the registry a login names; "" where a part that is not known decides it.
func ServerHost(server string) string {
	server = strings.TrimPrefix(strings.TrimPrefix(server, "https://"), "http://")
	server, _, _ = strings.Cut(server, "/")
	switch {
	case strings.Contains(server, "$"):
		return ""
	case server == "", server == "index.docker.io", server == "registry-1.docker.io":
		return dockerHub
	}
	return strings.ToLower(server)
}

// npm's settings: a scope's registry, and what ends the name of one that holds a credential.
const (
	registrySetting = "registry"
	scopeSetting    = ":registry"
)

// RegistrySettings are the names of the settings that say where the package name goes, the one that wins first.
func RegistrySettings(name string) []string {
	if scope, _, is := strings.Cut(name, "/"); is && strings.HasPrefix(scope, "@") {
		return []string{scope + scopeSetting, registrySetting}
	}
	return []string{registrySetting}
}

// ScopeSetting is the setting for the packages of scope, which is written with its sign or without.
func ScopeSetting(scope string) string {
	if scope == "" {
		return registrySetting
	}
	return "@" + strings.TrimPrefix(scope, "@") + scopeSetting
}

// TokenSetting reports that name is a setting of npm holding a credential for the registry at place, any where place is "".
func TokenSetting(name, place string) bool {
	at, _, is := strings.Cut(name, ":_")
	if !is || !strings.HasPrefix(at, "//") {
		return false
	}
	_, host, _ := strings.Cut(place, ":")
	return place == "" || strings.HasPrefix(strings.TrimSuffix(host, "/")+"/", strings.TrimSuffix(at, "/")+"/")
}

// TokenVariable is the variable of a registry's token, by the pattern r gives.
func (r *PublishRule) TokenVariable(registry string) string {
	if r.TokenOf == "" {
		return ""
	}
	return strings.Replace(r.TokenOf, "*", strings.ToUpper(strings.ReplaceAll(registry, "-", "_")), 1)
}

// OutputOf is the step and the output an expression naming one reads (steps.ID.outputs.NAME).
func OutputOf(expression string) (id, output string, is bool) {
	parts := strings.Split(expression, ".")
	if len(parts) != 4 || parts[0] != "steps" || parts[2] != "outputs" {
		return "", "", false
	}
	return parts[1], parts[3], true
}
