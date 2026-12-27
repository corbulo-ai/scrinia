package catalog

import (
	"path"
	"slices"
	"strings"
)

// BuildForm is how a tool that builds the programs of the modules around it is called: it names a
// configuration, modules and programs, and the files it makes stand where the configuration's name says. A flag is written
// with its value joined by = or in the next word, one of a single letter also joined to it (-pnode).
type BuildForm struct {
	Works []BuildWork
	// Lead starts a word before the subcommand that picks the version of the tool, "" for a tool that has none.
	Lead     string
	File     string   // the module's manifest: the nearest one at or above the directory it runs in
	Manifest []string // the flags naming another
	Profile  []string // the flags naming the configuration
	Release  []string // the flags that stand for the configuration Optimised
	// Optimised is that configuration, and Plain the flags of a subcommand that installs which stand for Unoptimised.
	Optimised, Unoptimised string
	Plain                  []string
	Module                 []string // the flags naming a module to build: its name, with * and ?, and a version after @
	All                    []string // the flags that name every module of the workspace
	Except                 []string // the flags naming one that All leaves out
	Program                []string // the flags naming a program, with * and ?
	Example                []string // the flags naming an example
	Programs, Examples     []string // the flags that ask for every program, and every example
	Others                 []string // the flags that ask for something else than programs alone
	Features               []string // the flags naming features, separated by commas or blanks
	EveryFeature           []string
	Bare                   []string // the flags that leave out the feature on without being asked (model.UsualFeature)
	// SetsSetting is the setting of the root's manifest that says how the features are worked out: with OneSet each module has one set
	// for all that ask for it (featureset.Ask.Joined).
	SetsSetting, OneSet string
	Machine             []string // the flags naming the machine built for: a directory of the name is put before the configuration's
	Into                []string // the flags naming the directory written to
	Settings            []string // the flags that give a setting (NAME=value) or a file of them
	Alone, Values       []string // the flags that change nothing of which program is made where, without and with a value

	Dir     string            // the directory written to, in the workspace's root
	Dirs    map[string]string // the directory of a configuration that is not its name's
	Samples string            // the directory of the examples, below the configuration's
	Bin     string            // the directory of the programs installed, below the one of Root, RootEnv or, where none is said, each of Roots
	Root    []string
	RootEnv []string
	Roots   []string

	IntoEnv, MachineEnv []string // the variables for Into and Machine, the one that wins first
	FlagsEnv            []string // the variables that hold flags of the compiler
	// SettingEnv is what the variable of a configuration's setting starts with: the configuration's name follows in capitals, its
	// dashes underscores, then the setting's. Decides are the settings that say what the configuration's stored rows say.
	SettingEnv string
	Decides    []string
	// Words are the texts one of which a compiler's flag or a setting holds that may change the same.
	Words []string
	// Configs are the files of settings read from the directory it runs in and those above it, the first of a directory alone, and
	// HomeConfigs those of the directory one of HomeEnv names, or one of Roots, which any of the others wins over.
	Configs, HomeConfigs, HomeEnv []string
	// IntoSetting and MachineSetting are their settings for Into, relative to the directory above the file's, and Machine. Places
	// are the texts one of which a setting that says either holds.
	IntoSetting, MachineSetting string
	Places                      []string
	// ChosenSetting is the setting of a module's manifest naming the program that is run where a command names none, and
	// ModulesSetting that of the root's naming the modules built there where it names none.
	ChosenSetting, ModulesSetting string
}

// BuildWork is a subcommand: the configuration it takes where none is named, and whether it runs the program it makes, puts
// it where programs are installed (of the module in the directory From names), or makes none.
type BuildWork struct {
	Names   []string
	Profile string
	Runs    bool
	From    []string
	Nothing bool
}

// BuildCall is a call of a tool of a BuildForm. A word that is not exactly known is kept as written.
type BuildCall struct {
	Form     *BuildForm
	Work     *BuildWork
	Manifest string // the one named, "" for none
	From     string
	Profile  CommandWord
	Machine  CommandWord // "" for the one it runs on
	Into     CommandWord
	Root     CommandWord
	Modules  []CommandWord
	Except   []CommandWord
	All      bool
	// Programs and Examples are those named; with Every and Shown all of them are asked for, and with none of the four and
	// not Others, every program.
	Programs, Examples   []CommandWord
	Every, Shown, Others bool
	Features             []CommandWord
	EveryFeature, Bare   bool
	Changed              []CommandWord // the settings the words give that may change what the configuration's rows say
	Placed               []CommandWord // those that may say where it writes
}

// build is what the words after the tool's name say; ok is false for a subcommand or a flag the rule does not say the meaning
// of.
func (f *BuildForm) build(words []CommandWord) (c *BuildCall, args []CommandWord, ok bool) {
	c = &BuildCall{Form: f}
	word := func(p *CommandWord) func(CommandWord) {
		return func(v CommandWord) { *p = v }
	}
	add := func(p *[]CommandWord) func(CommandWord) {
		return func(v CommandWord) { *p = append(*p, v) }
	}
	set := func(p *bool) func() { return func() { *p = true } }
	manifest, from := CommandWord{Exact: true}, CommandWord{Exact: true}
	alone := []struct {
		flags []string
		do    func()
	}{
		{f.Release, func() { c.Profile = CommandWord{Text: f.Optimised, Exact: true} }},
		{f.All, set(&c.All)}, {f.Programs, set(&c.Every)}, {f.Examples, set(&c.Shown)}, {f.Others, set(&c.Others)},
		{f.EveryFeature, set(&c.EveryFeature)}, {f.Bare, set(&c.Bare)}, {f.Alone, func() {}},
	}
	values := []struct {
		flags []string
		do    func(CommandWord)
	}{
		{f.Manifest, word(&manifest)}, {f.Profile, word(&c.Profile)}, {f.Module, add(&c.Modules)}, {f.Except, add(&c.Except)}, {f.Program, add(&c.Programs)},
		{f.Example, add(&c.Examples)}, {f.Features, add(&c.Features)}, {f.Machine, word(&c.Machine)}, {f.Into, word(&c.Into)}, {f.Root, word(&c.Root)},
		{f.Settings, func(v CommandWord) {
			if !v.Exact || !strings.Contains(v.Text, "=") || f.May(v.Text) {
				c.Changed = append(c.Changed, v)
			}
			if !v.Exact || !strings.Contains(v.Text, "=") || slices.ContainsFunc(f.Places, func(p string) bool { return strings.Contains(v.Text, p) }) {
				c.Placed = append(c.Placed, v)
			}
		}},
		{f.Values, func(CommandWord) {}},
	}
	first := true
next:
	for len(words) > 0 {
		w := words[0]
		words = words[1:]
		lead := first && f.Lead != "" && strings.HasPrefix(w.Text, f.Lead)
		first = false
		if lead {
			continue
		}
		if !strings.HasPrefix(w.Text, "-") {
			if c.Work == nil {
				i := slices.IndexFunc(f.Works, func(k BuildWork) bool { return w.Exact && slices.Contains(k.Names, w.Text) })
				if i < 0 {
					return c, nil, false
				}
				c.Work = &f.Works[i]
				if c.Profile.Text == "" {
					c.Profile = CommandWord{Text: c.Work.Profile, Exact: true}
				}
				continue
			}
			if !c.Work.Runs {
				return c, nil, false
			}
			args = append([]CommandWord{w}, words...)
			break
		}
		if w.Exact && w.Text == "--" {
			args = words
			break
		}
		name, value, joined := strings.Cut(w.Text, "=")
		if c.Work != nil && len(c.Work.From) > 0 {
			if slices.Contains(f.Plain, name) {
				c.Profile = CommandWord{Text: f.Unoptimised, Exact: true}
				continue
			}
			if slices.Contains(c.Work.From, name) {
				values = append(values, struct {
					flags []string
					do    func(CommandWord)
				}{c.Work.From, word(&from)})
			}
		}
		for _, a := range alone {
			if !joined && slices.Contains(a.flags, name) {
				a.do()
				continue next
			}
		}
		for _, v := range values {
			i := slices.IndexFunc(v.flags, func(flag string) bool {
				return flag == name || len(flag) == 2 && len(w.Text) > 2 && w.Text[1] != '-' && strings.HasPrefix(w.Text, flag)
			})
			switch {
			case i < 0:
				continue
			case v.flags[i] != name:
				v.do(CommandWord{Text: strings.TrimPrefix(w.Text[2:], "="), Exact: w.Exact})
			case joined:
				v.do(CommandWord{Text: value, Exact: w.Exact})
			case len(words) == 0:
				return c, nil, false
			default:
				v.do(words[0])
				words = words[1:]
			}
			continue next
		}
		return c, nil, false
	}
	c.Manifest, c.From = manifest.Text, from.Text
	return c, args, c.Work != nil && manifest.Exact && from.Exact && (len(c.Work.From) == 0 || c.From != "")
}

// May reports that a text of flags or settings may change what the rows of a configuration say.
func (f *BuildForm) May(text string) bool {
	return slices.ContainsFunc(f.Words, func(w string) bool { return strings.Contains(text, w) })
}

// Sets reports that a variable gives a setting that may change what the rows of configuration profile say: of the
// configuration itself, or, for one that is not the tool's own and so takes what it does not state from another, of any.
func (f *BuildForm) Sets(variable, profile string) bool {
	rest, ok := strings.CutPrefix(variable, f.SettingEnv)
	if !ok || f.SettingEnv == "" {
		return false
	}
	_, own := f.Dirs[profile]
	own = own || profile == f.Optimised
	name := strings.ToUpper(strings.ReplaceAll(profile, "-", "_")) + "_"
	return slices.ContainsFunc(f.Decides, func(d string) bool {
		if !own {
			return strings.HasSuffix(rest, "_"+d)
		}
		return rest == name+d
	})
}

// DirOf is the directory, below the one written to, of the programs a call builds with its configuration.
func (c *BuildCall) DirOf(profile, machine string) string {
	dir, ok := c.Form.Dirs[profile]
	if !ok {
		dir = profile
	}
	return path.Join(machine, dir)
}

// BuildNames reports that a name is one of those a flag's words name; known is false where a word that is not known may.
func BuildNames(words []CommandWord, name string) (is, known bool) {
	known = true
	for _, w := range words {
		if !w.Exact && !strings.ContainsAny(w.Text, "*?") {
			known = false
			continue
		}
		if ok, err := path.Match(w.Text, name); err == nil && ok {
			is = true
		}
	}
	return is, known || is
}
