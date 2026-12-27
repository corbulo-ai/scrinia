package gql

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// fileSettings answers the keys the configuration files whose path begins with in state, the ones of the name key. A value is shown as that of a
// variable code reads is (ConfigRead), and withheld too where the key or the text says that it is a secret (secretSetting). Which
// variables hold a key is asked of the code only where a field of a value is asked: the keys, their places and their number do not need it.
// literalVariables asks for the variables of programs alone to which a line gives a text of its own. A row whose file was stored before the index
// recorded which files are examples has no answer to example: the list says so where the document asks its rows for it.
func (e *Engine) fileSettings(ctx context.Context, c call) (any, error) {
	in, key, stating := strArg(c.args, "in"), strArg(c.args, "key"), boolArg(c.args, "literalVariables")
	fs, err := e.rn.rd.FileSettings(ctx, in)
	if err != nil {
		return nil, fmt.Errorf("gql: the settings the files under %q state: %w", in, err)
	}
	var rows []query.FileSetting
	stated := query.ConfigEnd{Key: "any"}
	for _, r := range fs.Rows {
		if (key == "" || r.Key == key) && (!stating || r.Variable && (r.Withheld || r.Value != "")) {
			rows, stated.Values = append(rows, r), append(stated.Values, r.ConfigValue)
		}
	}
	texts := make([]listed, len(rows))
	for i, r := range rows {
		texts[i] = listed{r.Path + "\n" + r.Scope, r.Key, r.Value}
	}
	for i, text := range e.wordsIn(texts, func(listed) []string { return nil }) {
		rows[i].Value = text
	}
	var absent []query.ConfigAbsent
	for _, x := range fs.Absent {
		if strings.HasPrefix(x.Path, in) {
			absent = append(absent, x)
		}
	}
	gaps := append(absentConfig(absent), outOfScope(fs.OutOfScope, in)...)
	for _, p := range fs.NotLines {
		gaps = append(gaps, buildGap("OutsideCode", p+":0", "the lines of "+p+": it is no configuration file whose entries are stored; what a build file or a "+
			"manifest says is asked with builds and dependencies"))
	}
	if slices.ContainsFunc(rows, func(r query.FileSetting) bool { return r.Example == nil }) {
		asked := false
		c.below(func(path string, _ map[string]any) { asked = asked || path == "rows.example" })
		if asked {
			gaps = append(gaps, notRecorded("whether the file of a line is an example of one provided elsewhere: the generation does not record it of every file"))
		}
	}
	return pagedList("FileSettingList", rows, gaps, func(r query.FileSetting) *obj {
		o := newObj("FileSetting")
		o.vals["key"], o.vals["is"], o.vals["refersTo"] = nilIfEmpty(r.Key), r.Is, e.references(r.Refers)
		o.vals["example"] = nil
		if r.Example != nil {
			o.vals["example"] = *r.Example
		}
		o.vals["place"], o.vals["scope"] = fmt.Sprintf("%s:%d", r.Path, r.Line), nilIfEmpty(r.Scope)
		ofValue := func(field func(text string, literal, hidden, unknown bool) any) resolver {
			return func(ctx context.Context, _ call) (any, error) {
				if r.Value == "" {
					return field("", r.Literal, r.Withheld, false), nil
				}
				secrets, err := e.secretsOf(ctx, stated)
				if err != nil {
					return nil, err
				}
				return field(e.shown(secrets, r.Key, r.ConfigValue)), nil
			}
		}
		o.lazy["value"] = ofValue(func(text string, literal, hidden, _ bool) any {
			if text != "" || literal && !hidden {
				return text
			}
			return nil
		})
		o.lazy["literal"] = ofValue(func(_ string, literal, _, _ bool) any { return literal })
		o.lazy["withheld"] = ofValue(func(_ string, _, hidden, _ bool) any { return hidden })
		o.lazy["useUnknown"] = ofValue(func(_ string, _, _, unknown bool) any { return unknown })
		return o
	}), nil
}

// shown is value v, which a file or a field's default states for variable or key key, as an answer shows it: "" where it is withheld, as its use, its
// form (hides), its key or its text (secretSetting) says, and without the login or the provider's key of an address in it, and what a command in it
// is given as a secret. literal is v's where that is the value exactly. unknown is hides': it is false where only the key or the text withholds it.
func (e *Engine) shown(s *secretVariables, key string, v query.ConfigValue) (text string, literal, hidden, unknown bool) {
	if hidden, unknown = s.hides(key, v.Value); hidden {
		return "", false, true, unknown
	}
	left := e.commandIn(key, v.Value)
	if withheld.MarkOf(left) == left || secretSetting(key, left) {
		return "", false, true, false
	}
	text = withoutAddressKeys(left)
	return text, v.Literal && text == v.Value, false, false
}

// noValue is a text that states no secret whatever its name says: none or null, or one expression of a workflow without a text in it, which is a
// reference (${{ github.token }}). The empty text, yes, no, true, false, 0, 1, a path and a variable alone are none by internal/withheld.
var noValue = regexp.MustCompile(`^((?i:none|null)|\$\{\{[^'"{}]*\}\})$`)

// secretSetting reports that key, by the last part of its path (data.db.password, secret/db/password), or text itself says that text is a secret:
// internal/withheld decides, but that no name makes one of a text that states none (noValue). The part of an address that is one is cut where the
// value is shown (withoutAddressKeys), and its rest is not. An entry name:password of a list of logins (loginList) is one.
func secretSetting(key, text string) bool {
	name := settingName(key, text)
	if noValue.MatchString(text) {
		name = ""
	}
	if loginList.MatchString(key) && withheld.Password(text) >= 0 {
		return true
	}
	return withheld.Value(name, text) == withheld.ByName || withheld.Value(name, withheld.Without(text)) != withheld.No ||
		withheld.Inside(text) >= 0 || withheld.Given(text) >= 0
}

// loginList is the key of a text in a list of those who may log in.
var loginList = regexp.MustCompile(`(?i)(^|[./])(auth|basic[_-]?auth|htpasswd|users|accounts|logins|credentials)\[\d+\]$`)

// settingName is the name the author of a file gives the value at key: the last member of its path; of an input's default the input's, and none where a
// member of scripts or tasks holds several words, which is a command by that name.
func settingName(key, text string) string {
	name, up := key[strings.LastIndexAny(key, "./")+1:], ""
	if len(name) < len(key) {
		up = key[:len(key)-len(name)-1]
	}
	parent := up[strings.LastIndexAny(up, "./")+1:]
	switch {
	case name == "default" && parent != "":
		return parent
	case (parent == "scripts" || parent == "tasks") && strings.Contains(strings.TrimSpace(text), " "):
		return ""
	}
	return name
}
