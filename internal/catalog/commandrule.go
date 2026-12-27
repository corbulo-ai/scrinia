package catalog

import (
	"errors"
	"slices"
	"strings"
)

// CommandRule is what a command of a tool does to the files where it runs: the file it makes and the
// source it makes it from, or only that it writes a path. It is knowledge of a tool, matched by the words of the
// command; it names no programming language.
type CommandRule struct {
	Words []string // the words the command starts with: the program, then its subcommand
	// Values are the flags that take the next word as their value (written -o x or -o=x, with one dash or two). A
	// word starting with a dash that is none of them stands alone.
	Values []string
	// Out is the flag naming the file made, or, with several sources or a slash at its end, the directory of the files
	// made, each named after its source; without it a file is made in the directory the command runs in.
	Out string
	// Dir is the flag naming the directory the command runs in, "" when it has none.
	Dir string
	// Wildcard is what a source holds that names several (Go's ...): the files made are then not known by name.
	Wildcard string
	// PackageForm is how the packages such a source names are found, nil where no form says it: each program among them is then made in the
	// directory of the output, named as PackageTestForm.Program says.
	PackageForm *PackageTestForm
	// FileExt is the extension of a source named by its files: they are one source, the file made named after the first.
	FileExt string
	// Major marks a tool that does not name the file made after a source's last element when that is a major version
	// (v2): the name is then not known.
	Major bool
	// Writes marks a tool that writes the path of its last word, from sources the rule does not say.
	Writes bool
	// Copies marks a tool that Writes which, given one source and no flag but those of Plain, puts it at the path, or in the
	// directory there.
	Copies bool
	// Into are the flags naming the directory written into, in place of the last word (a tool that Writes).
	Into []string
	// Each marks a tool that changes or removes each path its words name.
	Each bool
	// Keeps marks a command that writes no program: what the paths of the image hold is what it was.
	Keeps bool
	// WritesWith are the flags with which a command that Keeps writes a file after all (sort -o): with one of them, or
	// with a word that may be one, what it writes is not known.
	WritesWith []string
	// Script are the commands, a letter each, that write nothing of a tool whose words hold a script of the form of POSIX
	// sed, given after a flag of Values or as the first operand. With a script that holds another, or a flag that is not
	// Plain, what the command writes is not known.
	Script string
	// Adds marks a command that Keeps and makes each path its words name where there is none (Added).
	Adds bool
	// Targets marks a tool that runs the targets its words name, of a file that states what each runs: File is the flag
	// naming the file. A word NAME=value sets a variable for the call. Plain are the flags that change nothing a call
	// writes (of a Script's tool too), Number those of them a number may follow; Jobs are the flags that run targets beside
	// each other, a number after them or not: the call has the first of them among its words. With any other flag the call
	// is not read.
	Targets             bool
	File                string
	Plain, Number, Jobs []string
	Sources             []string // the endings of the files the tool's own rules make a target without a recipe from
	// A tool that runs something else (ReadProgram) runs a file its words name (Loads), the command the words
	// after its own are (Passes), scripts of a package (Scripts), a compiler over a package's files (Compiles), or builds the
	// programs of modules (Builds). Of these, Values and Dir are the flags exactly as written, and a flag none of the rule's fields names is one it does not read.
	Loads    []LoadForm
	Passes   bool
	Scripts  *ScriptForms
	Compiles *CompileForm
	Builds   *BuildForm
	// Contracts is a tool that runs functions of a contract; Tests marks one that runs the project's tests. Task is the
	// subcommand the rule is of, where flags may stand before it; "" for a rule whose Words say all.
	Contracts *ContractForm
	Tests     bool
	TestFiles *TestForm        // which files those tests are, nil where the rule does not say
	Packages  *PackageTestForm // which packages they are of, for a tool that names them so
	// PackageRun is a tool that makes the program of one package and runs it: how packages are named; Nothing are its flags that keep it from running.
	PackageRun *PackageTestForm
	Nothing    []string
	Task       string
	Network    *NetworkForm
	Chain      *ChainForm     // the chain the tool opens or talks to; a rule of nothing else says only that (ReadChain)
	Container  *ContainerForm // the images and containers the tool builds and starts (ReadContainer)
	Edits      *EditForm      // the settings of a file the tool changes (ReadEdit), beside what else the rule says
	Env        []string       // the variables of the environment that have the tool run or load more, or less, in any case of letters
	Settings   []string       // the files, in the directory it runs in or above it, or at a path of their own, that may have the tool run more, or something else
	Project    *ProjectForm   // the configuration file it reads before the program, and which of them
	Placed     []string       // the names of files that run first wherever the tool finds them
	Alone      []string       // the flags that change nothing of what is run, with or without a value joined to them (--inspect=9229)
	Also       []string       // the flags naming a file or module run before the one of Loads; "-X name" is the flag -X of the value name=…
	Preloads   []PreloadForm  // the flags of the same naming a file by its path, in the order their files run
	Options    string         // the one of Env that holds flags, those of the first rule of Loads that names it
	Paths      *ModulePaths   // the one of Env that names the directories modules are looked for in
	Named      string         // the one of Env that names one more file of Settings, "" for none
	Prefix     string         // what Env's name of a setting of a file of Settings starts with, its dashes underscores
	Own        int            // how many words stand before the command of Passes that are the tool's own (the user of gosu)
	Assigns    bool           // words NAME=value before the command of Passes set variables for it
	Numbered   bool           // the tool's name may end in a version (python3.11)
	Preset     []string       // the variables the tool sets before it reads the file of Targets: NAME=value, or NAME for a value not read
	Source     string         // where the tool states it
}

// TestForm is how a tool that runs a project's tests finds their files: those its words name, else every file below a directory its
// configuration states (Setting, the name of a row of model.ManagerSettings) that has one of Endings, or one of Typed when the
// configuration's own name ends in one of TypedBy. Config are the names of the configuration, looked for in the directory it
// runs in and above it, and ConfigFlag the flag that names it. Package is the row that says the major version, Version the one
// these rules are of.
type TestForm struct {
	Config           []string
	ConfigFlag       string
	Setting          string
	Endings, Typed   []string
	TypedBy          []string
	Package, Version string
}

// Command is what a command is read as by its rule: each file made (To) with its source (From; "" when it is not
// known). A To ending in a slash is a directory some file of which is made. Both are as written, in the directory Dir
// names below the one the command runs in ("" for that one).
type Command struct {
	Dir   string
	Files []CommandFile
	Runs  *CommandRun // the call of a rule's Targets, nil for any other
}

// CommandRun is a call of a tool that runs targets: the file named ("" for the one the tool looks for), and the targets
// and NAME=value words in order. Exact is false where a word is not exactly known.
type CommandRun struct {
	File  string
	Args  []string
	Exact bool
}

// CommandFile is one file a command makes. Copy says that To is From itself, or, where To is a directory, that it is put in it.
type CommandFile struct {
	To, From string
	Copy     bool
}

// CommandPackages says of a file of a command (its row of Files), a directory, that the command makes a file in it for each program among
// the packages Word names, of the form Form. Unsaid says that a variable gives the command words that may name others.
type CommandPackages struct {
	File   int
	Word   string
	Form   *PackageTestForm
	Unsaid bool
}

// CommandWord is a word of a command, and whether it is exactly what the program gets. One says of a word that is not that it is one
// word all the same; else a shell may make any number of them of it.
type CommandWord struct {
	Text  string
	Exact bool
	One   bool

	Made     int    // not 0: it is the name mktemp printed, and the same number is the same name
	Withheld bool   // it holds what is not stored: a key, or what may be one
	Stored   string // its text all the same, withheld.Mark or one of the marks that begin with it for each such part
}

// Path is the word as a path, a dollar put before one that is not exactly known.
func (w CommandWord) Path() string {
	if !w.Exact && !strings.Contains(w.Text, "$") {
		return "$" + w.Text
	}
	return w.Text
}

// ReadCommand is what the first of rules that fits the command's words says it does; ok is false when none fits: what
// the command writes is then not known.
func ReadCommand(rules []CommandRule, words []CommandWord) (c Command, ok bool) {
	r := fitting(rules, words)
	if r == nil || r.Keeps && r.writes(words[len(r.Words):]) {
		return Command{}, false
	}
	return r.read(words[len(r.Words):], nil), true
}

// ReadPackages are the directories a command makes the programs of packages in.
func ReadPackages(rules []CommandRule, words []CommandWord) (out []CommandPackages) {
	if r := fitting(rules, words); r != nil && r.PackageForm != nil {
		r.read(words[len(r.Words):], &out)
	}
	return out
}

// Added are the paths the command makes where there is none; what a path holds that is there stays.
func Added(rules []CommandRule, words []CommandWord) []CommandWord {
	r := fitting(rules, words)
	if r == nil || !r.Adds {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(words[len(r.Words):]), func(w CommandWord) bool { return strings.HasPrefix(w.Text, "-") })
}

// fitting is the first of rules that fits the command's words, nil when none does.
func fitting(rules []CommandRule, words []CommandWord) *CommandRule {
	for i := range rules {
		r := &rules[i]
		if r.runs() || r.Chain != nil || r.Container != nil || r.Edits != nil && r.Edits.By == EditBySelector {
			continue // what it runs is not known here, so neither is what that writes; of one of a chain ReadChain says it, of one of containers ReadContainer
		}
		if len(words) >= len(r.Words) && !slices.ContainsFunc(words[:len(r.Words)], func(w CommandWord) bool { return !w.Exact }) &&
			slices.EqualFunc(r.Words, words[:len(r.Words)], func(a string, w CommandWord) bool { return a == w.Text }) {
			return r
		}
	}
	return nil
}

func (r *CommandRule) validate() error {
	if len(r.Words) == 0 || r.Source == "" {
		return errors.New("a command rule names the command's first words and its source")
	}
	says := 0
	for _, is := range []bool{r.Out != "", r.Writes, r.Each, r.Keeps, r.Targets, len(r.Loads) > 0, r.Passes, r.Scripts != nil, r.Compiles != nil, r.Contracts != nil, r.Tests, r.Builds != nil, r.PackageRun != nil, r.Chain != nil && !r.runs(), r.Container != nil, r.Edits != nil && r.Edits.By == EditBySelector} {
		if is {
			says++
		}
	}
	if says != 1 {
		return errors.New("a command rule says one thing: the flag of the file made, that the last word or each word is written, that nothing is, that targets are run, the chain it opens or talks to, the containers it starts, or what it runs")
	}
	if r.Adds && !r.Keeps {
		return errors.New("only a command that keeps what the paths hold makes those that are not there")
	}
	if (len(r.WritesWith) > 0 || r.Script != "") && !r.Keeps || len(r.WritesWith) > 0 && r.Script != "" {
		return errors.New("only a command that keeps what the paths hold writes with a flag, or by its script")
	}
	if slices.ContainsFunc(r.WritesWith, func(flag string) bool { return len(flag) < 2 || flag[0] != '-' }) {
		return errors.New("a flag a command writes with starts with a dash")
	}
	if len(r.Into) > 0 && !r.Writes {
		return errors.New("only a command that writes its last word has a flag in place of it")
	}
	if f := r.Chain; f != nil && (f.Serves && (f.Host == "" || f.Port == "") || !f.Serves && !r.runs() && r.Network == nil || f.Serves && (f.Reads || f.Within || f.Else != "")) {
		return errors.New("a tool opens a chain at a host and a port, or talks to one its network names")
	}
	if !r.runs() && r.Chain == nil && (len(r.Alone) > 0 || len(r.Also) > 0 || len(r.Preloads) > 0 || r.Assigns || r.Numbered) {
		return errors.New("only a tool that runs something else has flags that change nothing, files run before, variables or a version")
	}
	if len(r.Nothing) > 0 && r.PackageRun == nil {
		return errors.New("only a tool that runs the program of a package has flags that keep it from running")
	}
	if r.Options != "" && !slices.Contains(r.Env, r.Options) || r.Paths != nil && !slices.Contains(r.Env, r.Paths.Env) {
		return errors.New("a variable that holds flags or directories is one of the rule's variables")
	}
	if slices.ContainsFunc(r.Loads, func(l LoadForm) bool { return len(l.Names) == 0 }) || r.Compiles != nil && r.Compiles.File == "" {
		return errors.New("a file run, and a configuration compiled by, has a name to look for")
	}
	return nil
}
