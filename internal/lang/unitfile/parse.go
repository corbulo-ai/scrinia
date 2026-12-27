package unitfile

import (
	"cmp"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// templated is a statement or an expression of a template a unit is made from.
var templated = regexp.MustCompile(`^(\{%|\{\{|<%)|\{\{-?\s*[A-Za-z_][^{}]*\}\}`)

// errNotLoaded is of a text the service manager does not load the unit for.
var errNotLoaded = errors.New("the service manager does not load the unit")

// unitsKey is the member of the root that holds, by its name, the unit a file speaks of.
const unitsKey = "units"

// unitOf is the service the file at p speaks of, "" when p is no file of the format: itself, the one its directory of
// changes is named after, or the one a timer of its name starts (systemd.unit(5), systemd.timer(5)).
func unitOf(p string) string {
	const service, timer = ".service", ".timer"
	base := path.Base(p)
	switch path.Ext(base) {
	case service:
		return base
	case timer:
		return strings.TrimSuffix(base, timer) + service
	case ".conf":
		if unit, ok := strings.CutSuffix(path.Base(path.Dir(p)), ".d"); ok && path.Ext(unit) == service {
			return unit
		}
	}
	return ""
}

// Parse reads the file at p into a key tree: a map of its sections, each a map of settings. Those of a service (a section
// Service), of a change of one and of a timer (a section Timer) stand below the member unitsKey, in one of the service's name;
// of a timer that is the service it starts, which its setting Unit names. A file of another program that has the ending (a
// D-Bus service, whose section is another; one in XML, which has none) states no unit.
//
// The value of a setting read as words, lines or commands is a list; any other's is the text stated last (settings). An empty
// value takes back the ones before it in the file, and a text the service manager does not take changes nothing. A text is as
// the service manager reads it, its quotes and escapes resolved, and quoted single; one it completes when it starts the
// service (a specifier, %i, or a variable of a command) is not quoted.
//
// skipped are the places it cannot read and goes on after, and those only a later version of it reads (later). What it does
// not load, and a template something else makes a unit from, is an error.
func Parse(p string, content []byte) (_ *lang.DataNode, skipped []model.Site, _ error) {
	src := string(content)
	root := &lang.DataNode{Kind: lang.DataMap, Site: model.Site{End: uint32(len(src))}}
	if head := strings.TrimSpace(src); strings.HasPrefix(head, "<") && !templated.MatchString(head) {
		return root, nil, nil
	}
	sections := map[string]*section{}
	var in *section
	skip := func(at model.Site) {
		if n := len(skipped); n == 0 || skipped[n-1] != at {
			skipped = append(skipped, at)
		}
	}
	err := eachLine(src, func(text string, at model.Site) error {
		fail := func(err error) error { return fmt.Errorf("line %d: %w", lineAt(src, int(at.Start)), err) }
		if templated.MatchString(text) {
			return fail(errors.New("a template of a unit: what makes the unit from it is not in the file"))
		}
		if text[0] == '[' {
			name, ends := strings.CutSuffix(text[1:], "]")
			if !ends {
				return fail(fmt.Errorf("a section's name does not end: %w", errNotLoaded))
			}
			if in = sections[name]; in == nil { // a section may be written in parts
				in = &section{name: name, at: map[string]*lang.DataNode{}, node: &lang.DataNode{Kind: lang.DataMap, Key: name, Site: at}}
				sections[name] = in
				root.Members = append(root.Members, in.node)
			}
			return nil
		}
		key, value, ok := strings.Cut(text, "=")
		if key = strings.TrimRight(key, blank); !ok || key == "" || in == nil {
			skip(at)
			return nil
		}
		names := []string{key}
		if key == "TimeoutSec" && in.name == "Service" {
			names = []string{"TimeoutStartSec", "TimeoutStopSec"} // what it is short for (systemd.service(5))
		}
		for _, name := range names {
			whole, err := in.set(name, strings.TrimLeft(value, blank), at)
			if err != nil {
				return fail(err)
			}
			if !whole || later(in.name, name, value) {
				skip(at)
			}
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	for _, s := range sections {
		s.finish(path.Ext(p) == ".service")
	}
	name := unitOf(p)
	switch path.Ext(p) {
	case ".service":
		s := sections["Service"]
		if s == nil {
			return root, skipped, nil
		}
		if at := s.refused(acts(sections["Unit"])); at != nil {
			skip(at.Site)
		}
		if at := s.at["RuntimeMaxSec"]; at != nil && s.kind() == oneshot && at.Text != "infinity" {
			skip(at.Site) // it limits no service of this type
			s.reset("RuntimeMaxSec")
			s.finish(true)
		}
		slices.SortFunc(skipped, func(a, b model.Site) int { return cmp.Compare(a.Start, b.Start) })
	case ".timer":
		t := sections["Timer"]
		if t == nil {
			return root, skipped, nil
		}
		if u, ok := t.node.Member("Unit"); ok {
			name = u.Text
		}
	}
	root.Key = name
	units := &lang.DataNode{Kind: lang.DataMap, Key: unitsKey, Site: root.Site, Members: []*lang.DataNode{root}}
	return &lang.DataNode{Kind: lang.DataMap, Site: root.Site, Members: []*lang.DataNode{units}}, skipped, nil
}

// section is a section in the making: at are its settings by name, gone those of its node that no longer count.
type section struct {
	name string
	node *lang.DataNode
	at   map[string]*lang.DataNode
	sets map[string]*lang.DataNode // the assignment that counts of each variable
	gone map[*lang.DataNode]bool
}

// drop takes n, a setting or an assignment of one, out.
func (s *section) drop(n *lang.DataNode) {
	if s.gone == nil {
		s.gone = map[*lang.DataNode]bool{}
	}
	s.gone[n] = true
}

// refused is the setting for which the service manager does not start the service as its own file has it, nil for none: what
// does not go with its type, or with PAM (systemd.service(5)). A drop-in may put it right. withoutCommand is the other reason.
// acts says that the unit has an action at its end.
func (s *section) refused(acts bool) *lang.DataNode {
	is := func(key string, texts ...string) bool {
		return s.at[key] != nil && slices.Contains(texts, s.at[key].Text)
	}
	kind := s.kind()
	list := s.at["ExecStart"]
	switch {
	case s.at["Type"] == nil && kind == oneshot && s.at["ExecStop"] == nil && !acts:
		return nil // it has no command: that is the reason
	case kind != oneshot && list != nil && len(list.Members) > 1 && list.Members[1].Kind == lang.DataList:
		return list.Members[1]
	case kind == oneshot && is("Restart", "always", "on-success"):
		return s.at["Restart"]
	case kind == oneshot && s.at["RestartForceExitStatus"] != nil:
		return s.at["RestartForceExitStatus"]
	case kind == "dbus" && s.at["BusName"] == nil:
		return s.at["Type"]
	case s.at["PAMName"] != nil && is("KillMode", "process", "none"):
		return s.at["KillMode"]
	}
	return nil
}

// acts reports a unit, of section Unit, with an action when the service has ended.
func acts(unit *section) bool {
	return unit != nil && unit.at["SuccessAction"] != nil && unit.at["SuccessAction"].Text != "none"
}

// oneshot is the type of a service that is a run with an end, and no program that stays.
const oneshot = "oneshot"

// kind is the service's type: the one it states, or what follows from a name on the bus and from a command.
func (s *section) kind() string {
	list := s.at["ExecStart"]
	switch {
	case s.at["Type"] != nil:
		return s.at["Type"].Text
	case s.at["BusName"] != nil:
		return "dbus"
	case list != nil && len(list.Members) > 0:
		return "simple"
	}
	return oneshot
}

// withoutCommand is the section of a service that the service manager does not start, since the file states no command to
// start it with and is not of the few that need none: with a type other than oneshot, one needs ExecStart; without it, a
// command that stops the service and RemainAfterExit, or an action at its end (systemd.service(5), ExecStart). root is the
// tree of the service's own file (Parse); a drop-in may put it right.
func withoutCommand(root *lang.DataNode) (model.Site, bool) {
	units, ok := root.Member(unitsKey)
	if !ok {
		return model.Site{}, false
	}
	unit, _ := units.Members[0].Member("Unit")
	service, ok := units.Members[0].Member("Service")
	if !ok {
		return model.Site{}, false
	}
	text := func(n *lang.DataNode, key string) string {
		if m, ok := n.Member(key); ok {
			return m.Text
		}
		return ""
	}
	_, starts := service.Member("ExecStart")
	_, stops := service.Member("ExecStop")
	_, bus := service.Member("BusName")
	kind, action := text(service, "Type"), text(unit, "SuccessAction")
	acts := action != "" && action != "none"
	stays := kind != "" && kind != oneshot || kind == "" && bus
	refused := !starts && (stays || !acts && (!stops || text(service, "RemainAfterExit") != "yes"))
	return service.Site, refused
}

// finish leaves in the section what counts of what its lines stated; own says that the file declares the service, and does
// not change it: DynamicUser=no is then what holds without it.
func (s *section) finish(own bool) {
	if d := s.at["DynamicUser"]; own && s.name == "Service" && d != nil && d.Text == "no" {
		s.reset("DynamicUser")
	}
	for _, name := range []string{"OnClockChange", "OnTimezoneChange"} {
		if c := s.at[name]; c != nil && s.name == "Timer" && c.Text == "no" {
			s.reset(name)
		}
	}
	if list := s.at["UnsetEnvironment"]; list != nil && s.name == "Service" {
		s.unset(list)
	}
	left := func(n *lang.DataNode) {
		n.Members = slices.DeleteFunc(n.Members, func(m *lang.DataNode) bool { return s.gone[m] || m.Kind == lang.DataList && len(m.Members) == 0 })
	}
	for _, key := range []string{"Environment", "PassEnvironment"} {
		if given := s.at[key]; given != nil && given.Kind == lang.DataList {
			left(given)
		}
	}
	left(s.node)
}

// unset takes the variables list names out of those the section gives the service, whatever line gives them; of an assignment
// in list only that one is taken out (systemd.exec(5), UnsetEnvironment).
func (s *section) unset(list *lang.DataNode) {
	gone := map[string]bool{}
	for _, m := range list.Members {
		gone[m.Text] = true
	}
	for _, key := range []string{"Environment", "PassEnvironment"} {
		given := s.at[key]
		if given == nil {
			continue
		}
		for _, m := range given.Members {
			if name, _, _ := strings.Cut(m.Text, "="); gone[name] || gone[m.Text] {
				s.drop(m)
			}
		}
	}
}

// state adds setting n of the section, in the place of the one of its name.
func (s *section) state(n *lang.DataNode) {
	if before := s.at[n.Key]; before != nil {
		s.drop(before)
	}
	s.at[n.Key] = n
	s.node.Members = append(s.node.Members, n)
}

// reset takes back what was stated of setting key.
func (s *section) reset(key string) {
	if before := s.at[key]; before != nil {
		s.drop(before)
		delete(s.at, key)
	}
}

// set states setting key of the section; whole is false when the service manager skips a part of the value.
func (s *section) set(key, value string, site model.Site) (whole bool, _ error) {
	how := settings[s.name+"."+key]
	if value == "" && (how.kind != single || how.resets) {
		switch how.kind {
		case units: // nothing is taken back
		case times:
			for name := range s.at {
				if settings[s.name+"."+name].kind == times {
					s.reset(name)
				}
			}
		case assignments:
			s.sets = nil
			s.reset(key)
		case other, names, unsets, files, command, single:
			s.reset(key)
		}
		return true, nil
	}
	list := func() *lang.DataNode {
		n := s.at[key]
		if n == nil {
			n = &lang.DataNode{Kind: lang.DataList, Key: key, Site: site}
			s.state(n)
		}
		return n
	}
	add := func(text string) *lang.DataNode {
		text, exact := completed(text, false)
		n, l := scalar("", text, exact, site), list()
		l.Members = append(l.Members, n)
		return n
	}
	switch how.kind {
	case other:
		all := true // of a command, every part is taken
		if how.runs {
			run := &lang.DataNode{Kind: lang.DataList}
			var err error
			if all, err = commands(run, value, site); err != nil || len(run.Members) == 0 {
				return all, err
			}
		}
		text, exact := completed(value, false)
		n := scalar(key, text, exact, site)
		before := s.at[key]
		if before == nil {
			s.state(n)
			return all, nil
		}
		if before.Kind == lang.DataScalar { // the second line of it
			first := *before
			first.Key = ""
			s.state(&lang.DataNode{Kind: lang.DataList, Key: key, Site: first.Site, Members: []*lang.DataNode{&first}})
		}
		add(value)
		return all, nil
	case single:
		text, exact, known := expanded(value, false)
		if !known || exact && !how.accepts(text) {
			if how.fatal && (!how.minus || !strings.HasPrefix(value, "-")) {
				return false, fmt.Errorf("%s of %q: %w", key, value, errNotLoaded)
			}
			return false, nil
		}
		if exact && how.becomes != nil {
			text = how.becomes(text)
		}
		s.state(scalar(key, text, exact, site))
		return true, nil
	case times:
		if text, exact, known := expanded(value, false); !known || exact && !how.accepts(text) {
			return false, nil
		}
		add(value)
		return true, nil
	case files:
		value = strings.TrimPrefix(value, "-")
		text, exact, known := expanded(value, false)
		if !known || exact && !isPath(text) {
			return false, nil
		}
		if exact {
			value = strings.ReplaceAll(path.Clean(text), "%", "%%")
		}
		add(value)
		return true, nil
	case command:
		return commands(list(), value, site)
	case units:
		whole = true
		for _, name := range strings.Fields(value) {
			if _, _, known := expanded(name, false); !known || !unitName.MatchString(name) {
				whole = false
				continue
			}
			if n := add(name); strings.Contains(name, "@.") {
				n.Quote = lang.QuoteNone // a template: which instance of it depends on the unit that names it
			}
		}
		return whole, nil
	case assignments, names, unsets:
	}
	ws, whole := split(value, how.kind)
	for _, w := range ws {
		_, _, known := expanded(w.text, false)
		switch assigns := assignment.MatchString(w.text); how.kind {
		case names:
			known = known && how.accepts(w.text)
		case unsets:
			known = known && (assigns || variable.MatchString(w.text))
		default:
			known = known && assigns
		}
		if !known {
			whole = false
			continue
		}
		n := add(w.text)
		if how.kind == assignments { // of two for one variable the last counts
			name, _, _ := strings.Cut(w.text, "=")
			if s.sets == nil {
				s.sets = map[string]*lang.DataNode{}
			}
			if before := s.sets[name]; before != nil {
				s.drop(before)
			}
			s.sets[name] = n
		}
	}
	return whole, nil
}

func scalar(key, text string, exact bool, site model.Site) *lang.DataNode {
	n := &lang.DataNode{Kind: lang.DataScalar, Key: key, Text: text, Site: site}
	if exact {
		n.Quote = lang.QuoteSingle
	}
	return n
}

// specifiers are the letters after a percent that systemd.unit(5) documents; the ones later versions added are among them.
const (
	specifiers   = "aAbBcCdDEfgGhHiIjJlLmMnNopPqrRsStTuUvVwWyY"
	alphanumeric = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
)

// completed is text with %% as a percent and, of a command's word, $$ as a dollar; exact is false when the service
// manager puts something in its place: the text is then as written. ${NAME} is a variable anywhere in the word, $NAME only
// where it is the whole word (systemd.service(5), command lines).
func completed(text string, ofCommand bool) (string, bool) {
	out, exact, _ := expanded(text, ofCommand)
	return out, exact
}

// expanded is completed, and known is false where a percent stands before a letter or a digit that is no specifier: the
// service manager does not take the text. Before anything else a percent is one.
func expanded(text string, ofCommand bool) (_ string, exact, known bool) {
	var b strings.Builder
	exact, known = true, true
	for i := 0; i < len(text); i++ {
		c, next := text[i], byte(0)
		if i+1 < len(text) {
			next = text[i+1]
		}
		switch {
		case (c == '%' || c == '$' && ofCommand) && next == c:
			i++
		case c == '%' && strings.IndexByte(alphanumeric, next) >= 0:
			exact = false
			known = known && strings.IndexByte(specifiers, next) >= 0
		case c == '$' && ofCommand && (next == '{' || i == 0):
			exact = false
		}
		b.WriteByte(c)
	}
	if !exact {
		return text, false, known
	}
	return b.String(), true, true
}
