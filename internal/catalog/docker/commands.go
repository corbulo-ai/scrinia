package docker

import (
	"slices"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
)

// commands are the commands of a build step whose files are known: those that make a program from its
// source, those that write or remove a path, and those that write no program. What any other command writes is not
// known: after it, the program at a path is in doubt.
var commands = append([]c.CommandRule{
	{Words: []string{"go", "build"}, Out: "-o", Dir: "-C", Wildcard: "...", PackageForm: goTests, FileExt: ".go", Major: true,
		Values: []string{"-p", "-covermode", "-coverpkg", "-asmflags", "-buildmode", "-compiler", "-gccgoflags", "-gcflags",
			"-installsuffix", "-ldflags", "-mod", "-modfile", "-overlay", "-pgo", "-pkgdir", "-tags", "-toolexec"},
		Source: "go help build (-o: a file, or with a slash at its end or several packages a directory; -C; the name of the file made)"},
	{Words: []string{"install", "-d"}, Keeps: true, Adds: true, Source: "GNU coreutils install -d: it makes directories"},
	{Words: []string{"mkdir"}, Keeps: true, Adds: true, Source: "POSIX mkdir: it makes the directories its operands name"},
	{Words: []string{"touch"}, Keeps: true, Adds: true, Source: "POSIX touch: it makes a file its operands name where there is none"},
	{Words: []string{"cp"}, Writes: true, Copies: true, Plain: []string{"-a", "--archive", "-d", "-f", "--force", "-H", "-i", "-L", "-P", "-p", "-R", "-r", "--recursive", "-v", "--verbose", "-x"}, Into: into, Edits: &c.EditForm{By: c.EditByCopy, Alone: []string{"-f", "-r", "-R", "-a", "-p", "-v", "-L", "-P", "-H", "-T"}}, Source: "POSIX cp: the last operand is the target; GNU coreutils cp -t"},
	{Words: []string{"mv"}, Writes: true, Copies: true, Plain: []string{"-f", "--force", "-i", "-v", "--verbose"}, Into: into, Edits: &c.EditForm{By: c.EditByMove, Alone: []string{"-f", "-v", "-T"}}, Source: "POSIX mv: the last operand is the target; GNU coreutils mv -t"},
	{Words: []string{"ln"}, Writes: true, Into: into, Source: "POSIX ln: the last operand is the target; GNU coreutils ln -t"},
	{Words: []string{"install"}, Writes: true, Into: into, Source: "GNU coreutils install: the last operand is the target, or -t"},
	{Words: []string{"make"}, Targets: true, Dir: "-C", File: "-f", Jobs: []string{"-j", "--jobs"}, Number: []string{"-l", "--load-average"},
		Plain: []string{"-k", "--keep-going", "-r", "--no-builtin-rules", "-s", "--silent", "--quiet", "-w",
			"--print-directory", "--no-print-directory", "--trace", "--output-sync", "-O", "--warn-undefined-variables"},
		Sources: []string{".o", ".c", ".cc", ".C", ".cpp", ".p", ".f", ".F", ".m", ".r", ".s", ".S", ".mod", ".sh"},
		Preset:  makePreset,
		Source:  "GNU make manual §9 (targets, NAME=value, the options), §10.2 (its own rules)"},
	{Words: []string{"sed"}, Keeps: true, Script: "sdp", Values: []string{"-e", "--expression"},
		Plain: []string{"-n", "--quiet", "--silent", "-E", "-r", "--regexp-extended", "-s", "--separate", "-u", "--unbuffered",
			"-z", "--null-data", "--posix", "--debug", "--sandbox"},
		Edits:  &c.EditForm{By: c.EditBySed, Alone: []string{"--separate", "--unbuffered", "--posix"}},
		Source: "POSIX sed, GNU sed manual §2.2, §3: it writes to its output; -i, the commands w, W and e, and the flags w and e of s write files"},
	{Words: []string{"jq"}, Keeps: true, Edits: &c.EditForm{By: c.EditByFilter, Values: []string{"--indent"},
		Alone: []string{"-r", "--raw-output", "-c", "--compact-output", "-C", "--color-output", "-M", "--monochrome-output", "-S", "--sort-keys",
			"-e", "--exit-status", "-j", "--join-output", "-a", "--ascii-output", "--tab", "--unbuffered"}},
		Source: "jq 1.7 manual, Invoking jq: it writes to its output, and has no option that writes a file"},
	{Words: []string{"dasel", "put"}, Edits: &c.EditForm{By: c.EditBySelector, Alone: []string{"--colour", "--escape-html", "--pretty"},
		Values: []string{"-f", "--file", "-o", "--out", "-s", "--selector", "-t", "--type", "-v", "--value", "-r", "--read", "--indent"}},
		Source: "github.com/tomwright/dasel/v2@v2.8.1 internal/command/put.go: it writes the file of --file, or of --out"},
	{Words: []string{"sort"}, Keeps: true, WritesWith: []string{"-o", "--output", "--compress-program"}, Source: "POSIX sort, GNU coreutils sort: it writes to its output, or the file of -o"},
	{Words: []string{"find"}, Keeps: true, WritesWith: []string{"-delete", "-exec", "-execdir", "-ok", "-okdir", "-fprint", "-fprint0", "-fprintf", "-fls"},
		Source: "POSIX find, GNU findutils manual §3: it prints the paths found; these actions run a command, remove or write a file"},
	{Words: []string{"git", "log"}, Keeps: true, WritesWith: []string{"--output"}, Source: "git's manual: it prints what the repository holds, or writes it to the file of --output"},
	{Words: []string{"rm"}, Each: true, Source: "POSIX rm: each operand is removed"},
	{Words: []string{"tee"}, Each: true, Source: "POSIX tee: what it is given is written to each operand"},
}, slices.Concat(keeps(), programs, chains, containers)...)

// makePreset are the variables GNU make sets before it reads a file (§10.3), as make -p prints them.
var makePreset = []string{"RM=rm -f",
	"AR", "ARFLAGS", "AS", "CC", "CHECKOUT,v", "CO", "COFLAGS", "COMPILE.C", "COMPILE.F", "COMPILE.S", "COMPILE.c",
	"COMPILE.cc", "COMPILE.cpp", "COMPILE.def", "COMPILE.f", "COMPILE.m", "COMPILE.mod", "COMPILE.p", "COMPILE.r",
	"COMPILE.s", "CPP", "CTANGLE", "CWEAVE", "CXX", "F77", "F77FLAGS", "FC", "GET", "LD", "LEX", "LEX.l", "LEX.m", "LINK.C",
	"LINK.F", "LINK.S", "LINK.c", "LINK.cc", "LINK.cpp", "LINK.f", "LINK.m", "LINK.o", "LINK.p", "LINK.r", "LINK.s", "LINT",
	"LINT.c", "M2C", "MAKEINFO", "OBJC", "OUTPUT_OPTION", "PC", "PREPROCESS.F", "PREPROCESS.S", "PREPROCESS.r", "TANGLE",
	"TEX", "TEXI2DVI", "WEAVE", "YACC", "YACC.m", "YACC.y",
}

// into are the flags of the GNU file utilities naming the directory written into.
var into = []string{"-t", "--target-directory"}

// keeps are the commands that write no program of the repository: package managers, which install their own; those that
// print, test, wait or change what is known of a file and not what it holds; and those of the Go tool that build none.
func keeps() []c.CommandRule {
	var out []c.CommandRule
	for _, k := range []struct {
		source   string
		commands [][]string
	}{
		{"the package managers' manuals: they write the files of their packages", [][]string{{"apt-get"}, {"apt"}, {"apt-cache"}, {"apk"}, {"dnf"}, {"microdnf"},
			{"yum"}, {"zypper"}, {"rpm"}, {"dpkg"}}},
		{"POSIX utilities and the shell's own (XCU 2.14, 4), which write to their output, or a file's mode, owner or times", [][]string{{"echo"}, {"printf"}, {"cat"}, {"grep"}, {"ls"},
			{"test"}, {"["}, {"true"}, {"false"}, {":"}, {"exit"}, {"set"}, {"export"}, {"unset"}, {"sleep"}, {"rmdir"}, {"chmod"}, {"chown"},
			{"chgrp"}, {"id"}, {"uname"}, {"date"}, {"du"}, {"df"}, {"wc"}, {"head"}, {"tail"}, {"cut"}, {"tr"},
			{"basename"}, {"dirname"}, {"pwd"}, {"command", "-v"}}},
		{"GNU coreutils and which: they print a path", [][]string{{"readlink"}, {"realpath"}, {"which"}}},
		{"Bash manual 3.2.5 and 4: they run nothing", [][]string{{"[["}, {"break"}, {"continue"}, {"return"}, {"shift"}, {"local"}, {"declare"}, {"read"}, {"wait"}, {"shopt"}}},
		{"GNU coreutils and shadow: checksums, and the accounts of the system", [][]string{{"sha256sum"}, {"sha512sum"}, {"md5sum"}, {"useradd"}, {"adduser"},
			{"groupadd"}, {"addgroup"}, {"usermod"}}},
		{"their manuals: a file's capabilities, the linker's cache, the certificates", [][]string{{"setcap"}, {"ldconfig"}, {"update-ca-certificates"}}},
		{"git's manual: they print what the repository holds, or write in the repository's own directory", [][]string{{"git", "describe"}, {"git", "rev-parse"},
			{"git", "status"}, {"git", "fetch"}}},
		{"go help: none of them writes a program", [][]string{{"go", "mod"}, {"go", "vet"}, {"go", "env"}, {"go", "version"}, {"go", "list"},
			{"go", "clean"}, {"go", "fmt"}, {"go", "work"}, {"go", "help"}}},
	} {
		for _, words := range k.commands {
			out = append(out, c.CommandRule{Words: words, Keeps: true, Source: k.source})
		}
	}
	return out
}
