package catalog

import (
	"path"
	"slices"
	"strings"
)

// LoadForm is one way a tool is told the file it runs: the value of Flag, or, with no flag, the first
// word that is none. Names are the files tried for it, in order, a star standing for the word; Dotted says that the word
// is a module's name, its dots separating directories.
type LoadForm struct {
	Flag   string
	Names  []string
	Dotted bool
	// Marks is the file that makes a directory a package, for a Dotted form: where a directory of the name holds none, a
	// package of the name installed elsewhere is taken before it.
	Marks string
	// Kept are the names the tool keeps for something of its own: a file of one is not what it runs.
	Kept []string
}

// PreloadForm is one way a tool is told a file it runs before the one of Loads: the value of one of Flags.
// Names are the files tried for a value that is a path (from the root, or from . or ..), a star standing for it; any other
// value names a package, or a file no rule finds.
type PreloadForm struct{ Flags, Names []string }

// ModulePaths is the variable that names the directories a tool looks for modules in, after the one a program
// named by its module is first looked for in. First are the names of the module the tool runs before any program, in the
// order they are tried in a directory, Maybe those of one it runs before it only by another setting.
type ModulePaths struct {
	Env          string
	First, Maybe []string
	Without      []string // the flags with which the tool does not look at Env, or not for First
}

// ScriptForms is how a tool runs the scripts a package's manifest states. A subcommand is the tool's
// first word that is no flag, "" when it has none.
type ScriptForms struct {
	File    string   // the name of the manifest
	Above   bool     // the manifest is looked for in the directories above too
	Run     []string // the subcommands the next word of which names the script
	Named   []string // the subcommands that are the name of the script they run
	Install []string // the subcommands that install what the package needs: with no word more, they run the scripts of Installs
	// Installs are the scripts an install runs, in order, each where the manifest states it.
	Installs []string
	// Builds are the files beside the manifest that have an install run a build where no script says so.
	Builds []string
	// Works are the subcommands that do something else with a package and run scripts of its own around that.
	Works []ScriptWork
	// Own are the tool's other subcommands. With Others, one that is none of these is the name of a script, or, where the
	// manifest states no such script, a program an installed package brings.
	Own    []string
	Others bool
	// Around marks a tool known to run a script's pre and post scripts, and an install's; of another it is not known.
	Around bool
	// Lock is the file that tells the tool's version where the manifest does not (model.ManagerSettings), and Majors the
	// major versions that run a script's pre and post scripts, where Around leaves it open.
	Lock   string
	Majors []string
	// OwnShell says that any other major version runs scripts by a shell of its own, in whose patterns two stars stand for any number
	// of directories; the others, and every other tool, have sh run them.
	OwnShell bool
	// ArgsFollow marks a tool that hands the script every word after its name, flags too.
	ArgsFollow bool
	// Skips are the flags that keep every script but the one named from being run.
	Skips []string
	// Start is the line the script start is where the manifest states none, "" when the tool has no such rule.
	Start string
}

// ScriptWork is a subcommand run on a package: the one in the directory it runs in, none above it and wherever the tool's flags
// lead, or in the directory the next word names, which begins with a dot or a slash.
type ScriptWork struct {
	Name   string
	Runs   []string // the scripts, in order, each where the manifest states it
	Alone  []string // the flags of this subcommand that change nothing of that
	Values []string // the same that take a value
	Packed []string // what the name of a package made before ends in: no script of it is run
}

// CompileForm is how a tool that compiles a package by a configuration file is called.
type CompileForm struct {
	Config  []string // the flags naming the configuration file, or the directory holding it
	File    string   // the name of the one it looks for
	Nothing []string // the flags with which it writes nothing
}

// ProjectForm is the configuration file of a project a tool reads before the program: the nearest named File
// at or above the program's directory, or the one it runs in, unless a flag names it. What it states may have the tool run more.
type ProjectForm struct {
	File  string
	Flags []string // the flags naming it, or the directory holding it
}

// ContractForm is how a tool that runs functions of a contract is told which: the first word that is no
// flag is the file, the contract's name after a colon.
type ContractForm struct {
	Name     []string // the flags naming the contract
	Function []string // the flags naming the function: a name, or a name with its parameters' types
	Default  string   // the function run when none is named
	First    string   // the function run before it where the contract has one of the name
	Sends    []string // the flags with which its transactions are sent
	Holds    []string // the flags with which they are not, whatever else is said
	Resumes  []string // the flags with which no function is run, and what an earlier run saved is sent
}

// NetworkForm is how a tool is told the network it runs on: by Flags, else by Settings, the one that wins first. Sends
// says that it sends what the program it runs makes: it has no dry run.
type NetworkForm struct {
	Flags    []string
	Settings []string
	Sends    bool
}

// Program is what a command that runs something else runs, by its rule. One of Files, Rest, Scripts, Compiles,
// Builds, Contract and Tests is set.
type Program struct {
	Name      string        // the tool, as written; set where a rule is for it, also when the command is not read
	Dir       string        // the directory below the one the command runs in that it changes to, "" for none
	Files     []string      // the names the file it runs may have, in the order they are tried
	Also      []string      // the files or modules it runs before that, as written
	Preloads  []Preload     // those of Also that name a file by its path, in the order they run
	Rest      []CommandWord // the command it runs
	Sets      []CommandWord // NAME=value: the variables it sets for that command
	Scripts   *ScriptCall
	Compiles  *CompileCall
	Builds    *BuildCall
	Args      []CommandWord // the words what it runs is given
	Contract  *ContractCall
	Tests     bool             // the tests of the project
	TestFiles *TestCall        // which files they are of, nil where the rule does not say
	Packages  *PackageTestCall // which packages they are of, for a tool that names them so
	Run       *PackageRunCall  // the package whose program it makes and runs
	Network   *NetworkCall     // nil for a tool that takes none
	Settings  []string         // the files that may have the tool run more, or something else
	Project   *ProjectForm     // its rule's, nil for a tool that reads none, and Config the file or directory a flag names, "" for none
	Config    string
	Placed    []string     // the names of files that run first wherever the tool finds them
	Env       []string     // the variables that have the tool run or load more, or run less
	Named     string       // the one of Env that names one more file of Settings, "" for none
	Prefix    string       // what Env's name of a setting of the tool's own file starts with (Reads)
	Options   string       // the one of Env that holds flags of a tool (ReadOptions), "" for none
	Paths     *ModulePaths // the one of Env that names directories, nil for none
	Unpathed  bool         // a flag has the tool not look at all of Paths
	Dirs      []string     // the directories of a dotted name, outermost first, and Marks the file that makes each a package
	Marks     string
}

// Preload is a file a tool runs before its program: the names it may have, in the order they are tried. Form is its place
// among the rule's forms, one after another in that order.
type Preload struct {
	Word  string
	Files []string
	Form  int
}

// Reads reports that the setting name of the tool's own file is one that Env names a variable for.
func (p *Program) Reads(name string) bool {
	return p.Prefix != "" && slices.ContainsFunc(p.Env, func(v string) bool {
		return strings.EqualFold(v, p.Prefix+strings.ReplaceAll(name, "-", "_"))
	})
}

// OnlySkips reports that the setting name of the tool's own file, or its variable, has it run fewer scripts and nothing more.
func (p *Program) OnlySkips(name string) bool {
	if n := len(p.Prefix); len(name) > n && strings.EqualFold(name[:n], p.Prefix) {
		name = name[n:]
	}
	return p.Scripts != nil && slices.ContainsFunc(p.Scripts.Skips, func(f string) bool {
		return strings.EqualFold(strings.TrimLeft(f, "-"), strings.ReplaceAll(name, "_", "-"))
	})
}

// Leaves reports a call that runs nothing of the package's by its words, and writes no file of it: only what a variable or a
// setting has the tool load first may.
func (p *Program) Leaves() bool {
	return p.Scripts != nil && !p.Scripts.Install && len(p.Scripts.Runs) == 0 || p.Compiles != nil && p.Compiles.Nothing ||
		p.Builds != nil && p.Builds.Work.Nothing
}

// Starts reports a call that runs a file, a contract or tests: what that writes no rule says.
func (p *Program) Starts() bool {
	return len(p.Files) > 0 || p.Contract != nil || p.Tests || p.Run != nil
}

// TestCall is a call that runs tests: the words that name their files, and the configuration a flag names. A word that is not exact is a
// pattern the shell puts names for, or not known.
type TestCall struct {
	Form   *TestForm
	Named  []CommandWord
	Config CommandWord
	Unread []string // the flags the rule does not have: what they do, and whether the word after one is its value, is not known
}

// ContractCall is a call that runs functions of a contract. Functions are the names run in order, the last as written in
// Function: "" where a word that is not known decides it. Resumes says that none is run. Loose says that a word not known
// may be a flag that changes what is run.
type ContractCall struct {
	File, Name      string
	First, Function string
	Resumes, Loose  bool
}

// NetworkCall is the network a call names, as written ("" for none: Settings then decide it, the one that wins first), and
// whether what is run sends its transactions: known is false where a word that is not known may say it.
type NetworkCall struct {
	Name         string
	Settings     []string
	Sends, Known bool
}

// ScriptCall is a call that runs scripts of a package.
type ScriptCall struct {
	File    string // the manifest's name
	Above   bool   // it is looked for in the directories above too
	Install bool   // the call installs what the package needs: Builds are the files that have it run a build
	Builds  []string
	Runs    []ScriptRun // in order
	// Sure says that the scripts marked Around are run where the manifest states them; else Majors and the tool's version,
	// which the manifest or the file Lock tells, decide it, and where Majors is empty it is not known.
	Sure     bool
	Tool     string // the name the tool goes by there
	Lock     string
	Majors   []string
	OwnShell bool // ScriptForms' own
	// Else is the line run where the manifest states no script of the name, "" when that is an error. Installed says that
	// a program an installed package brings is run then.
	Else      string
	Installed bool
	Skips     []string // the flags that keep scripts from being run
}

// Around reports whether the version manager states ("name@version") runs the scripts marked Around; known is false for one
// of another tool, and one that is no number.
func (c *ScriptCall) Around(manager string) (runs, known bool) {
	name, version, _ := strings.Cut(manager, "@")
	major, _, _ := strings.Cut(version, ".")
	if len(c.Majors) == 0 || name != c.Tool || major == "" || strings.Trim(major, "0123456789") != "" {
		return false, false
	}
	return slices.Contains(c.Majors, major), true
}

// ScriptRun is one script a call runs. Around marks one that is run only where the manifest states it.
type ScriptRun struct {
	Name   string
	Around bool
}

// CompileCall is a call of a compiler: by the configuration named, a file or a directory, or, with File, by the nearest
// one of that name at or above the directory it runs in. Nothing says that it writes no file.
type CompileCall struct {
	Config, File string
	Within       string // the name of the configuration in a directory Config names
	Nothing      bool
}

// runs reports that the rule says what the tool runs, not what it does to files.
func (r *CommandRule) runs() bool {
	return len(r.Loads) > 0 || r.Passes || r.Scripts != nil || r.Compiles != nil || r.Contracts != nil || r.Tests || r.Builds != nil || r.PackageRun != nil
}

// ReadProgram is what the first of rules for a tool that runs something else says of the command. The tool is known by its
// name, whatever directory it is written with. ok is false when no rule fits, and when the command holds a word the rule
// does not say the meaning of: what it runs is then not known.
func ReadProgram(rules []CommandRule, words []CommandWord) (p Program, ok bool) {
	for i := range rules {
		r := &rules[i]
		if !r.runs() || len(words) < len(r.Words) || slices.ContainsFunc(words[:len(r.Words)], func(w CommandWord) bool { return !w.Exact }) {
			continue
		}
		if !r.names(path.Base(words[0].Text)) || !slices.EqualFunc(r.Words[1:], words[1:len(r.Words)], func(a string, w CommandWord) bool { return a == w.Text }) {
			continue
		}
		rest := words[len(r.Words):]
		if r.Task != "" {
			if rest, ok = r.task(rest); !ok {
				continue
			}
		}
		switch {
		case r.Builds != nil:
			p.Builds, p.Args, ok = r.Builds.build(rest)
		case r.Packages != nil:
			p.Tests = true
			p.Packages, p.Dir = r.Packages.read(rest)
			ok = true
		case r.PackageRun != nil:
			p, ok = r.packageRun(rest)
		case r.Contracts != nil, r.Tests, r.Task != "":
			p, ok = r.call(rest)
		default:
			p, ok = r.program(rest)
		}
		p.Name, p.Env, p.Settings, p.Named, p.Placed, p.Project = words[0].Text, r.Env, r.Settings, r.Named, r.Placed, r.Project
		p.Prefix, p.Options, p.Paths = r.Prefix, r.Options, r.Paths
		return p, ok
	}
	return Program{}, false
}

// ReadOptions reads the value of the variable name, flags of the first of rules that takes them from it: the files and modules
// they have the tool run first (Program.Also, Preloads). ok is false where they hold a word the rule does not say the meaning
// of. A word ends at a blank that stands in no double quotes, and only there does a backslash take the next letter as it is.
func ReadOptions(rules []CommandRule, name, value string) (p Program, ok bool) {
	i := slices.IndexFunc(rules, func(r CommandRule) bool { return r.Options == name && len(r.Loads) > 0 })
	if i < 0 {
		return p, false
	}
	var words []CommandWord
	word, in, quoted := "", false, false
	end := func() {
		if in {
			words = append(words, CommandWord{Text: word, Exact: true})
		}
		word, in = "", false
	}
	for j := 0; j < len(value); j++ {
		switch b := value[j]; {
		case b == '"':
			quoted, in = !quoted, true
		case b == ' ' && !quoted:
			end()
		case b == '\\' && quoted && j+1 < len(value):
			j++
			word += value[j : j+1]
		default:
			word, in = word+value[j:j+1], true
		}
	}
	end()
	if quoted {
		return p, false
	}
	for r := &rules[i]; len(words) > 0; {
		f, n, ok := r.next(words)
		if !ok || f.name == "" {
			return p, false
		}
		if r.also(f) {
			r.preload(&p, f)
		}
		words = words[n:]
	}
	return p, true
}

// preload records the file or module flag f names to run before the program.
func (r *CommandRule) preload(p *Program, f flagWord) {
	word := f.value.Text
	p.Also = append(p.Also, word)
	form := slices.IndexFunc(r.Preloads, func(l PreloadForm) bool { return slices.Contains(l.Flags, f.name) })
	if first, _, _ := strings.Cut(word, "/"); form < 0 || first != "" && first != "." && first != ".." || word == "" {
		return
	}
	l := Preload{Word: word, Form: form}
	for _, n := range r.Preloads[form].Names {
		l.Files = append(l.Files, strings.ReplaceAll(n, "*", word))
	}
	p.Preload(l)
}

// Preload has the tool run l before its program, after those of the same form and of the forms before it.
func (p *Program) Preload(l Preload) {
	at := len(p.Preloads)
	for at > 0 && p.Preloads[at-1].Form > l.Form {
		at--
	}
	p.Preloads = slices.Insert(slices.Clip(p.Preloads), at, l)
}

// names reports that the tool goes by name.
func (r *CommandRule) names(name string) bool {
	rest, ok := strings.CutPrefix(name, r.Words[0])
	return ok && (rest == "" || r.Numbered && strings.Trim(rest, ".0123456789") == "")
}

// flagWord is a word of a command read by its rule.
type flagWord struct {
	name  string // the flag, "" for a word that is none
	value CommandWord
}

// also reports that flag f names a file or module run before the program, or that it may: its value is not known.
func (r *CommandRule) also(f flagWord) bool {
	if slices.ContainsFunc(r.Preloads, func(l PreloadForm) bool { return slices.Contains(l.Flags, f.name) }) {
		return true
	}
	option, _, _ := strings.Cut(f.value.Text, "=")
	return slices.ContainsFunc(r.Also, func(a string) bool {
		flag, only, some := strings.Cut(a, " ")
		return flag == f.name && (!some || !f.value.Exact || only == option)
	})
}

// next reads the word at the start of words, n of them taken: a flag with its value, or a word that is no flag. ok is false
// for one whose meaning the rule does not say.
func (r *CommandRule) next(words []CommandWord) (f flagWord, n int, ok bool) {
	w := words[0]
	if !strings.HasPrefix(w.Text, "-") {
		return flagWord{value: w}, 1, w.Exact
	}
	name, value, joined := strings.Cut(w.Text, "=")
	if slices.Contains(r.Alone, name) || r.Contracts.says(name) || r.Scripts != nil && slices.Contains(r.Scripts.Skips, name) || r.Compiles != nil && slices.Contains(r.Compiles.Nothing, w.Text) {
		return flagWord{name: name}, 1, true
	}
	takes := slices.Contains(r.Values, name) || slices.Contains(r.Also, name) || r.Dir != "" && name == r.Dir ||
		slices.ContainsFunc(r.Preloads, func(l PreloadForm) bool { return slices.Contains(l.Flags, name) }) ||
		r.Compiles != nil && slices.Contains(r.Compiles.Config, name) || r.Project != nil && slices.Contains(r.Project.Flags, name) || r.Network != nil && slices.Contains(r.Network.Flags, name) ||
		r.Contracts != nil && (slices.Contains(r.Contracts.Name, name) || slices.Contains(r.Contracts.Function, name)) ||
		slices.ContainsFunc(r.Loads, func(l LoadForm) bool { return l.Flag != "" && l.Flag == name })
	switch {
	case !takes:
		return f, 0, false
	case joined:
		return flagWord{name: name, value: CommandWord{Text: value, Exact: w.Exact}}, 1, true
	case len(words) < 2:
		return f, 0, false
	}
	return flagWord{name: name, value: words[1]}, 2, true
}

// program is what the words after the rule's own say.
func (r *CommandRule) program(words []CommandWord) (p Program, ok bool) {
	var flags []string
	config := ""
	for len(words) > 0 {
		if words[0].Exact && words[0].Text == "--" {
			words = words[1:]
			break
		}
		if r.Assigns && assigns(words[0]) {
			p.Sets, words = append(p.Sets, words[0]), words[1:]
			continue
		}
		f, n, ok := r.next(words)
		if !ok {
			return p, false
		}
		if f.name == "" {
			break
		}
		words = words[n:]
		flags = append(flags, f.name)
		p.Unpathed = p.Unpathed || r.Paths != nil && slices.Contains(r.Paths.Without, f.name)
		load := slices.IndexFunc(r.Loads, func(l LoadForm) bool { return l.Flag != "" && l.Flag == f.name })
		also, dir := r.also(f), r.Dir != "" && f.name == r.Dir
		configured := r.Compiles != nil && slices.Contains(r.Compiles.Config, f.name)
		project := r.Project != nil && slices.Contains(r.Project.Flags, f.name)
		if (load >= 0 || also || dir || configured || project) && !f.value.Exact {
			return p, false
		}
		switch {
		case load >= 0:
			return r.loads(p, &r.Loads[load], f.value.Text, words), !slices.Contains(r.Loads[load].Kept, f.value.Text)
		case also:
			r.preload(&p, f)
		case dir:
			p.Dir = f.value.Text
		case configured:
			config = f.value.Text
		case project:
			p.Config = f.value.Text
		}
	}
	switch {
	case r.Compiles != nil:
		p.Compiles = &CompileCall{Config: config, Within: r.Compiles.File, Nothing: slices.ContainsFunc(flags, func(f string) bool { return slices.Contains(r.Compiles.Nothing, f) })}
		if config == "" {
			p.Compiles.File = r.Compiles.File
		}
		return p, len(words) == 0
	case r.Scripts != nil:
		return r.scripts(p, words, flags)
	}
	for r.Assigns && len(words) > 0 && assigns(words[0]) {
		p.Sets, words = append(p.Sets, words[0]), words[1:]
	}
	if len(words) == 0 || !words[0].Exact && r.Own == 0 {
		return p, false
	}
	if r.Passes {
		if len(words) <= r.Own || !words[r.Own].Exact {
			return p, false
		}
		p.Rest = words[r.Own:]
		return p, true
	}
	load := slices.IndexFunc(r.Loads, func(l LoadForm) bool { return l.Flag == "" })
	if load < 0 {
		return p, false
	}
	return r.loads(p, &r.Loads[load], words[0].Text, words[1:]), !slices.Contains(r.Loads[load].Kept, words[0].Text)
}

// says reports a flag of a contract's call that takes no value.
func (f *ContractForm) says(flag string) bool {
	return f != nil && (slices.Contains(f.Sends, flag) || slices.Contains(f.Holds, flag) || slices.Contains(f.Resumes, flag))
}

// assigns reports a word NAME=value.
func assigns(w CommandWord) bool {
	name, _, ok := strings.Cut(w.Text, "=")
	return ok && name != "" && !strings.ContainsAny(name, "-$/. ")
}

func (r *CommandRule) loads(p Program, l *LoadForm, word string, args []CommandWord) Program {
	if l.Dotted {
		word = strings.ReplaceAll(word, ".", "/")
		p.Marks = l.Marks
		for i := range len(word) {
			if word[i] == '/' {
				p.Dirs = append(p.Dirs, word[:i])
			}
		}
		p.Dirs = append(p.Dirs, word)
	}
	for _, n := range l.Names {
		p.Files = append(p.Files, strings.ReplaceAll(n, "*", word))
	}
	p.Args = args
	return p
}

// scripts is what a tool of Scripts runs: words are those from its subcommand on, flags those before it.
func (r *CommandRule) scripts(p Program, words []CommandWord, flags []string) (Program, bool) {
	s := r.Scripts
	var plain []CommandWord // the words that are no flag: the subcommand, the script's name, what it is given
	var work *ScriptWork    // the subcommand, where it is one of Works
	named := func() bool {
		return len(plain) > 0 && !slices.Contains(s.Install, plain[0].Text) && (len(plain) > 1 || !slices.Contains(s.Run, plain[0].Text))
	}
	for len(words) > 0 {
		if s.ArgsFollow && named() || words[0].Exact && words[0].Text == "--" {
			if words[0].Text == "--" {
				words = words[1:]
			}
			plain = append(plain, words...)
			break
		}
		if work != nil && words[0].Exact {
			name, _, joined := strings.Cut(words[0].Text, "=")
			if slices.Contains(work.Alone, name) {
				words = words[1:]
				continue
			}
			if slices.Contains(work.Values, name) && (joined || len(words) > 1) {
				words = words[1:]
				if !joined {
					words = words[1:]
				}
				continue
			}
		}
		f, n, ok := r.next(words)
		if !ok { // also a word a variable decides: it may be a flag of the tool's
			return p, false
		}
		words = words[n:]
		switch {
		case f.name == "":
			plain = append(plain, f.value)
			if i := slices.IndexFunc(s.Works, func(w ScriptWork) bool { return w.Name == plain[0].Text }); i >= 0 {
				work = &s.Works[i]
			}
		case r.Dir != "" && f.name == r.Dir:
			if !f.value.Exact {
				return p, false
			}
			p.Dir = f.value.Text
		default:
			flags = append(flags, f.name)
		}
	}
	sub, name := "", ""
	if len(plain) > 0 {
		if !plain[0].Exact {
			return p, false
		}
		sub = plain[0].Text
	}
	alone := slices.ContainsFunc(flags, func(f string) bool { return slices.Contains(s.Skips, f) })
	call := &ScriptCall{File: s.File, Above: s.Above, Sure: s.Around, Tool: r.Words[0], Lock: s.Lock, Majors: s.Majors, OwnShell: s.OwnShell, Skips: s.Skips}
	p.Scripts = call
	switch {
	case work != nil:
		is := work.runs(&p, call, plain[1:], alone)
		return p, is
	case slices.Contains(s.Install, sub):
		if len(plain) > 1 || alone { // the packages named are installed, and nothing of this one is run
			return p, true
		}
		call.Install, call.Builds, call.Majors = true, s.Builds, nil // what an install runs differs by more than these
		for _, n := range s.Installs {
			call.Runs = append(call.Runs, ScriptRun{Name: n, Around: true})
		}
		return p, true
	case slices.Contains(s.Run, sub):
		if len(plain) < 2 || !plain[1].Exact {
			return p, false
		}
		name, p.Args = plain[1].Text, plain[2:]
	case slices.Contains(s.Named, sub), s.Others && sub != "" && !slices.Contains(s.Own, sub):
		name, p.Args = sub, plain[1:]
	default:
		return p, false
	}
	call.Runs = []ScriptRun{{Name: name}}
	if !alone {
		call.Runs = []ScriptRun{{Name: "pre" + name, Around: true}, {Name: name}, {Name: "post" + name, Around: true}}
	}
	if name == "start" {
		call.Else = s.Start
	}
	call.Installed = s.Others
	return p, true
}

// runs puts into call the scripts w runs of the package its words name, given to p as the directory; alone says that a flag
// keeps all of them from being run. False where the words name no directory.
func (w *ScriptWork) runs(p *Program, call *ScriptCall, words []CommandWord, alone bool) bool {
	if p.Dir != "" || len(words) > 1 {
		return false
	}
	p.Dir = "."
	if len(words) == 1 {
		at := words[0]
		switch {
		case !at.Exact:
			return false
		case slices.ContainsFunc(w.Packed, func(end string) bool { return strings.HasSuffix(strings.ToLower(at.Text), end) }):
			p.Dir = ""
			return true
		case !strings.HasPrefix(at.Text, ".") && !strings.HasPrefix(at.Text, "/"):
			return false // a package's name: it is fetched
		}
		p.Dir = at.Text
	}
	if !alone {
		for _, n := range w.Runs {
			call.Runs = append(call.Runs, ScriptRun{Name: n, Around: true})
		}
	}
	return true
}

// task are the words of a command without the rule's subcommand; ok is false when the first word that is no flag is another.
func (r *CommandRule) task(words []CommandWord) (rest []CommandWord, ok bool) {
	for i := 0; i < len(words); {
		f, n, ok := r.next(words[i:])
		if !ok {
			return nil, false
		}
		if f.name == "" {
			return append(slices.Clone(words[:i]), words[i+1:]...), words[i].Text == r.Task
		}
		i += n
	}
	return nil, false
}

// call is what the words of a tool say whose flags may stand anywhere among them.
func (r *CommandRule) call(words []CommandWord) (p Program, ok bool) {
	var plain []CommandWord
	given := map[string]CommandWord{}
	var unread []string
	loose := false // a word not known, which the shell may split: some of it may be a flag
	for len(words) > 0 {
		f, n, ok := r.next(words)
		switch {
		case !ok && r.TestFiles != nil && !words[0].Exact && !strings.HasPrefix(words[0].Text, "-"):
			plain, n = append(plain, words[0]), 1
		case !ok && r.TestFiles != nil && words[0].Exact && strings.HasPrefix(words[0].Text, "--") && words[0].Text != "--":
			unread, n = append(unread, words[0].Text), 1
			if len(words) > 1 && words[1].Exact && !strings.HasPrefix(words[1].Text, "-") && !strings.Contains(words[0].Text, "=") { // its value, or a file
				plain, n = append(plain, CommandWord{Text: words[0].Text + " " + words[1].Text, One: true}), 2
			}
		case !ok && len(plain) > 0 && !words[0].Exact && !strings.HasPrefix(words[0].Text, "-"):
			loose, n = true, 1
		case !ok:
			return p, false
		case f.name == "":
			plain = append(plain, f.value)
		default:
			given[f.name] = f.value
		}
		words = words[n:]
	}
	flag := func(names []string) (w CommandWord, is bool) {
		for _, n := range names {
			if w, is = given[n]; is {
				return w, true
			}
		}
		return w, false
	}
	if r.Network != nil {
		at, _ := flag(r.Network.Flags)
		p.Network = &NetworkCall{Name: at.Text, Sends: r.Network.Sends, Known: r.Network.Sends || !loose}
		if at.Text == "" {
			p.Network.Settings = r.Network.Settings
		}
	}
	if r.Tests {
		p.Tests = true
		if r.TestFiles != nil {
			at, _ := flag([]string{r.TestFiles.ConfigFlag})
			p.TestFiles = &TestCall{Form: r.TestFiles, Named: plain, Config: at, Unread: unread}
		}
		return p, true
	}
	if len(plain) == 0 {
		return p, false
	}
	if r.Contracts == nil {
		return r.loads(p, &r.Loads[0], plain[0].Text, plain[1:]), len(plain) == 1 && !loose
	}
	c := &ContractCall{First: r.Contracts.First, Function: r.Contracts.Default, Loose: loose}
	c.File, c.Name, _ = strings.Cut(plain[0].Text, ":")
	if w, is := flag(r.Contracts.Name); is && c.Name == "" {
		if !w.Exact {
			return p, false
		}
		c.Name = w.Text
	}
	if w, is := flag(r.Contracts.Function); is {
		c.Function = ""
		if w.Exact {
			c.Function = w.Text
		}
	}
	_, sends := flag(r.Contracts.Sends)
	_, holds := flag(r.Contracts.Holds)
	_, c.Resumes = flag(r.Contracts.Resumes)
	p.Contract, p.Args = c, plain[1:]
	if n := p.Network; n != nil {
		n.Sends = c.Resumes || sends && !holds
		n.Known = !loose || c.Resumes
	}
	return p, true
}
