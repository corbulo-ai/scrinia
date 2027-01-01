package ruby

import (
	"regexp"
	"strings"
)

// The plural and singular of a name as ActiveSupport 8 forms them (active_support/inflections.rb): the last rule that
// matches is the one applied. A program's own (ActiveSupport::Inflector.inflections) are read by readInflections.

type inflection struct {
	re *regexp.Regexp
	to string
}

func inflections(rules ...string) []inflection {
	var out []inflection
	for i := len(rules) - 2; i >= 0; i -= 2 {
		out = append(out, inflection{regexp.MustCompile("(?i)" + rules[i]), rules[i+1]})
	}
	return out
}

var plurals = inflections(
	`$`, "s", `s$`, "s", `^(ax|test)is$`, "${1}es", `(octop|vir)us$`, "${1}i", `(octop|vir)i$`, "${1}i", `(alias|status)$`, "${1}es",
	`(bu)s$`, "${1}ses", `(buffal|tomat)o$`, "${1}oes", `([ti])um$`, "${1}a", `([ti])a$`, "${1}a", `sis$`, "ses",
	`(?:([^f])fe|([lr])f)$`, "${1}${2}ves", `(hive)$`, "${1}s", `([^aeiouy]|qu)y$`, "${1}ies", `(x|ch|ss|sh)$`, "${1}es",
	`(matr|vert|ind)(?:ix|ex)$`, "${1}ices", `^(m|l)ouse$`, "${1}ice", `^(m|l)ice$`, "${1}ice", `^(ox)$`, "${1}en", `^(oxen)$`, "${1}",
	`(quiz)$`, "${1}zes",
	`(p)(?:erson|eople)$`, "${1}eople", `(m)(?:an|en)$`, "${1}en", `(c)(?:hild|hildren)$`, "${1}hildren", `(s)(?:ex|exes)$`, "${1}exes",
	`(m)(?:ove|oves)$`, "${1}oves", `(z)(?:ombie|ombies)$`, "${1}ombies")

var singulars = inflections(
	`s$`, "", `(ss)$`, "${1}", `(n)ews$`, "${1}ews", `([ti])a$`, "${1}um",
	`((a)naly|(b)a|(d)iagno|(p)arenthe|(p)rogno|(s)ynop|(t)he)(sis|ses)$`, "${1}sis", `(^analy)(sis|ses)$`, "${1}sis", `([^f])ves$`, "${1}fe",
	`(hive)s$`, "${1}", `(tive)s$`, "${1}", `([lr])ves$`, "${1}f", `([^aeiouy]|qu)ies$`, "${1}y", `(s)eries$`, "${1}eries",
	`(m)ovies$`, "${1}ovie", `(x|ch|ss|sh)es$`, "${1}", `^(m|l)ice$`, "${1}ouse", `(bus)(es)?$`, "${1}", `(o)es$`, "${1}", `(shoe)s$`, "${1}",
	`(cris|test)(is|es)$`, "${1}is", `^(a)x[ie]s$`, "${1}xis", `(octop|vir)(us|i)$`, "${1}us", `(alias|status)(es)?$`, "${1}",
	`^(ox)en`, "${1}", `(vert|ind)ices$`, "${1}ex", `(matr)ices$`, "${1}ix", `(quiz)zes$`, "${1}", `(database)s$`, "${1}",
	`(p)(?:erson|eople)$`, "${1}erson", `(m)(?:an|en)$`, "${1}an", `(c)(?:hild|hildren)$`, "${1}hild", `(s)(?:ex|exes)$`, "${1}ex",
	`(m)(?:ove|oves)$`, "${1}ove", `(z)(?:ombie|ombies)$`, "${1}ombie")

// uncountable are the names whose plural is themselves.
var uncountable = regexp.MustCompile(`(?i)\b(equipment|information|rice|money|species|series|fish|sheep|jeans|police)$`)

func inflect(s string, rules []inflection) string {
	if s == "" || uncountable.MatchString(s) {
		return s
	}
	for _, r := range rules {
		if at := r.re.FindStringSubmatchIndex(s); at != nil {
			return s[:at[0]] + string(r.re.ExpandString(nil, r.to, s, at)) + s[at[1]:]
		}
	}
	return s
}

func plural(s string) string   { return inflect(s, plurals) }
func singular(s string) string { return inflect(s, singulars) }

// camelize is the constant path a name with slashes and underscores is (admin/user_items: Admin::UserItems).
func camelize(s string) string {
	var out []string
	for _, part := range strings.Split(s, "/") {
		var b strings.Builder
		for _, w := range strings.Split(part, "_") {
			if w != "" {
				b.WriteString(strings.ToUpper(w[:1]) + w[1:])
			}
		}
		out = append(out, b.String())
	}
	return strings.Join(out, "::")
}

// words are the inflections the program adds: names whose plural is themselves, pairs of a singular and a plural, and
// words that keep their letters (OAuth), by their lower case.
type words struct {
	same      []string
	one, many map[string]string
	acronyms  map[string]string
}

// readInflections reads the program's own inflections: the calls on the block's parameter of `inflections do |inflect|`. A
// rule given as a regular expression isn't read.
func (u *unit) readInflections() {
	u.words = &words{one: map[string]string{}, many: map[string]string{}, acronyms: map[string]string{}}
	var walk func(n *Node, in bool)
	walk = func(n *Node, in bool) {
		if n == nil {
			return
		}
		if n.T == "CallNode" {
			if n.Str("name") == "inflections" && blockOf(n) != nil {
				in = true
			} else if in && n.N("receiver") != nil {
				var args []string
				for _, a := range callArgs(n) {
					ts, _ := u.eval(a, scope{}).texts()
					args = append(args, ts...)
				}
				switch name := n.Str("name"); {
				case name == "uncountable":
					u.words.same = append(u.words.same, args...)
				case name == "irregular" && len(args) == 2, name == "singular" && len(args) == 2:
					one, many := args[0], args[1]
					if name == "singular" { // inflect.singular "data", "data"
						one, many = many, one
					}
					u.words.one[many] = one
					if name == "irregular" {
						u.words.many[one] = many
					}
				case name == "acronym" && len(args) == 1:
					u.words.acronyms[strings.ToLower(args[0])] = args[0]
				}
			}
		}
		for _, c := range children(n) {
			walk(c, in)
		}
	}
	for _, f := range u.files {
		if strings.Contains("/"+f.path, "/initializers") {
			walk(f.d.tree, false)
		}
	}
}

// own is what the program's words make of s, by the pairs to (ok false: they say nothing of it): of the last word of s, or
// of its last words together.
func (w *words) own(s string, to map[string]string) (string, bool) {
	if w == nil {
		return "", false
	}
	for _, u := range w.same {
		if endsWithWord(s, u) {
			return s, true
		}
	}
	for from, t := range to {
		if strings.HasSuffix(strings.ToLower(s), from) && (len(s) == len(from) || !isLetter(s[len(s)-len(from)-1])) {
			return s[:len(s)-len(from)] + t, true
		}
	}
	return "", false
}

// endsWithWord reports that s ends with word where a word begins, as Ruby's \b says (an underscore is a letter there).
func endsWithWord(s, word string) bool {
	if !strings.HasSuffix(strings.ToLower(s), strings.ToLower(word)) {
		return false
	}
	at := len(s) - len(word)
	return at == 0 || !isLetter(s[at-1]) && s[at-1] != '_'
}

func isLetter(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

func (u *unit) plural(s string) string {
	if t, ok := u.words.own(s, u.words.many); ok {
		return t
	}
	return plural(s)
}

func (u *unit) singular(s string) string {
	if t, ok := u.words.own(s, u.words.one); ok {
		return t
	}
	return singular(s)
}

func (u *unit) camelize(s string) string {
	parts := strings.Split(s, "/")
	for i, p := range parts {
		words := strings.Split(p, "_")
		for k, w := range words {
			if a, ok := u.words.acronyms[strings.ToLower(w)]; ok {
				words[k] = a
			} else {
				words[k] = camelize(w)
			}
		}
		parts[i] = strings.Join(words, "")
	}
	return strings.Join(parts, "::")
}

func (u *unit) underscore(s string) string {
	for _, a := range u.words.acronyms {
		for i := 0; i+len(a) <= len(s); i++ {
			end := i + len(a)
			if s[i:end] != a || end < len(s) && s[end] >= 'a' && s[end] <= 'z' {
				continue
			}
			low := strings.ToLower(a)
			if i > 0 && isLetter(s[i-1]) {
				low = "_" + low
			}
			s = s[:i] + low + s[end:]
			i += len(low) - 1
		}
	}
	return underscore(s)
}
