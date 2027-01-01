// Package os is the catalogue of os: environment reads (configuration keys) and the filesystem and process effects
// of its calls; and of the runtime's setting read from the machine (GOMAXPROCS).
package os

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "os"

// Package is the os catalogue package.
var Package = &c.Package{ID: 2, Name: "os", Entries: entries(), Members: members()}

// members: os.Args holds the program's command-line arguments (go1.25.7 src/os/proc.go:15-16 "Args hold the
// command-line arguments, starting with the program name", set at start, proc.go:18-24 runtime_args):
// a value read from it comes from outside the program.
func members() []c.MemberRule {
	return []c.MemberRule{c.MemberOf(c.Member{Pkg: pkg, Name: "Args"}, c.MemberRule{Input: model.InputArgs})}
}

func entries() []c.Entry {
	a0 := c.Arg(0)
	r0 := c.Res(0)
	env := func(name string) c.Entry { // the bound value is the result
		return c.Rule(c.Fn(pkg, name), c.Entry{Labels: []model.LabelKind{model.LabelEnvRead},
			Wiring: []c.Wiring{{Kind: c.WireConfigEnv, Path: &a0, Handler: &r0}}})
	}
	label := func(callee c.Callee, k model.LabelKind) c.Entry {
		return c.Rule(callee, c.Entry{Labels: []model.LabelKind{k}})
	}
	out := []c.Entry{env("Getenv"), env("LookupEnv"),
		label(c.Fn(pkg, "Environ"), model.LabelEnvRead), label(c.Fn(pkg, "ExpandEnv"), model.LabelEnvRead),
		label(c.Fn(pkg, "Setenv"), model.LabelEnvRead), label(c.Fn(pkg, "Hostname"), model.LabelEnvRead),
		label(c.Fn(pkg, "StartProcess"), model.LabelProcExec)}
	for _, f := range []string{"Open", "OpenFile", "Create", "ReadFile", "WriteFile", "Remove", "RemoveAll", "Mkdir",
		"MkdirAll", "MkdirTemp", "CreateTemp", "Rename", "ReadDir", "Stat", "Lstat", "Chmod", "Chdir", "Symlink", "Truncate",
		"Link", "Chown", "Lchown", "Chtimes", "CopyFS", "OpenRoot"} {
		e := label(c.Fn(pkg, f), model.LabelFile)
		e.Access = fileAccess[f]
		out = append(out, e)
	}
	for _, m := range []string{"Read", "Write", "WriteString", "ReadAt", "WriteAt", "Close", "Sync", "Seek", "ReadDir", "Readdirnames", "Truncate", "Chmod",
		"Readdir", "ReadFrom", "WriteTo", "Chown", "Chdir"} {
		e := label(c.M(pkg, "File", m), model.LabelFile)
		e.Access = fileMethodAccess[m]
		out = append(out, e)
	}
	// a file or a folder named below the folder a Root was opened at (root.go)
	for m, access := range rootAccess {
		e := label(c.M(pkg, "Root", m), model.LabelFile)
		e.Access = access
		out = append(out, e)
	}
	// io/ioutil's are os's under their old names (ioutil.go, tempfile.go); WalkDir and Glob read folders (path/filepath: path.go WalkDir, match.go Glob)
	for _, f := range []struct {
		callee c.Callee
		access c.Access
	}{{c.Fn("io/ioutil", "ReadFile"), c.Read(model.LabelFile)}, {c.Fn("io/ioutil", "ReadDir"), c.Read(model.LabelFile)}, {c.Fn("io/ioutil", "TempDir"), c.Write(model.LabelFile)},
		{c.Fn("path/filepath", "WalkDir"), c.Read(model.LabelFile)}, {c.Fn("path/filepath", "Glob"), c.Read(model.LabelFile)}} {
		e := label(f.callee, model.LabelFile)
		e.Access = []c.Access{f.access}
		out = append(out, e)
	}
	// callees whose File label is a ported rule's: the direction of their effect
	for _, a := range []struct {
		callee c.Callee
		access c.Access
	}{
		{c.M(pkg, "File", "Stat"), c.Read(model.LabelFile)},        // file_posix.go Stat: the file's metadata
		{c.Fn(pkg, "Readlink"), c.Read(model.LabelFile)},           // file.go Readlink: the link's destination
		{c.Fn(pkg, "Getwd"), c.Read(model.LabelFile)},              // getwd.go: the working directory's path
		{c.Fn(pkg, "Executable"), c.Read(model.LabelFile)},         // executable.go: the running program's path
		{c.Fn(pkg, "Hostname"), c.Read(model.LabelFile)},           // sys_linux.go Hostname reads /proc/sys/kernel/hostname
		{c.Fn("io/ioutil", "WriteFile"), c.Write(model.LabelFile)}, // ioutil.go: os.WriteFile
		{c.Fn("io/ioutil", "TempFile"), c.Write(model.LabelFile)},  // tempfile.go: os.CreateTemp
	} {
		out = append(out, c.Rule(a.callee, c.Entry{Access: []c.Access{a.access}}))
	}
	// file.go:63: the path the file was opened with (NewFile's name)
	out = append(out, c.Rule(c.M(pkg, "File", "Name"), c.Entry{Summary: &c.Summary{NResults: 1, Complete: true,
		Flows: []c.Flow{{From: c.Recv(), To: r0, How: c.HowDerived}}}}))
	// src/net/http/request.go:1473-1478 PathValue: the part of the request's path that the route's pattern names so, "" where it names none
	out = append(out, c.Rule(c.M("net/http", "Request", "PathValue"), c.Entry{Summary: &c.Summary{Params: 1, NResults: 1, Complete: true,
		Results: []c.Result{{Slot: 0, Nil: c.NilUnknown}}, Externals: []c.External{{To: r0, Source: model.InputPath}}}}))
	// src/runtime/debug.go:70-94: the setting before the call. At start it is the number of processors or the variable
	// GOMAXPROCS (src/runtime/proc.go schedinit); after an earlier call it is what that call set, which no row states,
	// so the summary is not the whole boundary.
	return append(out, c.Rule(c.Fn("runtime", "GOMAXPROCS"), c.Entry{Summary: &c.Summary{Params: 1, NResults: 1,
		Externals: []c.External{{To: r0, Source: model.InputHost}, {To: r0, Source: model.InputEnv}}}}))
}

// fileAccess is which way each file function moves data (go1.25.7 src/os): Open opens for reading (file.go:389
// "the associated file descriptor has mode O_RDONLY"), ReadFile, ReadDir, Stat and Lstat read; Create, WriteFile,
// Remove, RemoveAll, Mkdir, MkdirAll, MkdirTemp, CreateTemp, Rename, Chmod, Symlink and Truncate change the
// filesystem; OpenFile opens with the flag it is given (argument 1, file.go:410). Chdir changes the process's
// working directory, no file: none stated.
var fileAccess = map[string][]c.Access{
	"Open": {c.Read(model.LabelFile)}, "ReadFile": {c.Read(model.LabelFile)}, "ReadDir": {c.Read(model.LabelFile)},
	"Stat": {c.Read(model.LabelFile)}, "Lstat": {c.Read(model.LabelFile)},
	"Create": {c.Write(model.LabelFile)}, "WriteFile": {c.Write(model.LabelFile)}, "Remove": {c.Write(model.LabelFile)},
	"RemoveAll": {c.Write(model.LabelFile)}, "Mkdir": {c.Write(model.LabelFile)}, "MkdirAll": {c.Write(model.LabelFile)},
	"MkdirTemp": {c.Write(model.LabelFile)}, "CreateTemp": {c.Write(model.LabelFile)}, "Rename": {c.Write(model.LabelFile)},
	"Chmod": {c.Write(model.LabelFile)}, "Symlink": {c.Write(model.LabelFile)}, "Truncate": {c.Write(model.LabelFile)},
	"OpenFile": {c.ByOpenMode(model.LabelFile, c.Arg(1), model.AccessInvalid)},
	// file_unix.go Link, file_posix.go Chown, Lchown and Chtimes, dir.go CopyFS; root.go OpenRoot opens a folder
	"Link": {c.Write(model.LabelFile)}, "Chown": {c.Write(model.LabelFile)}, "Lchown": {c.Write(model.LabelFile)}, "Chtimes": {c.Write(model.LabelFile)},
	"CopyFS": {c.Write(model.LabelFile)}, "OpenRoot": {c.Read(model.LabelFile)},
}

// rootAccess is which way each method of an *os.Root moves data (go1.25.7 src/os/root.go).
var rootAccess = map[string][]c.Access{
	"Open": {c.Read(model.LabelFile)}, "ReadFile": {c.Read(model.LabelFile)}, "Stat": {c.Read(model.LabelFile)}, "Lstat": {c.Read(model.LabelFile)},
	"Readlink": {c.Read(model.LabelFile)}, "OpenRoot": {c.Read(model.LabelFile)}, "Create": {c.Write(model.LabelFile)}, "WriteFile": {c.Write(model.LabelFile)},
	"Mkdir": {c.Write(model.LabelFile)}, "MkdirAll": {c.Write(model.LabelFile)}, "Remove": {c.Write(model.LabelFile)}, "RemoveAll": {c.Write(model.LabelFile)},
	"Rename": {c.Write(model.LabelFile)}, "Link": {c.Write(model.LabelFile)}, "Symlink": {c.Write(model.LabelFile)}, "Chmod": {c.Write(model.LabelFile)},
	"Chown": {c.Write(model.LabelFile)}, "Lchown": {c.Write(model.LabelFile)}, "Chtimes": {c.Write(model.LabelFile)},
	"OpenFile": {c.ByOpenMode(model.LabelFile, c.Arg(1), model.AccessInvalid)},
}

// fileMethodAccess is which way each *os.File method moves data: the reads read the file, the writes, Truncate,
// Chmod and Sync (which commits written data to storage) write it. Close and Seek move no data: none stated.
var fileMethodAccess = map[string][]c.Access{
	"Read": {c.Read(model.LabelFile)}, "ReadAt": {c.Read(model.LabelFile)}, "ReadDir": {c.Read(model.LabelFile)},
	"Readdirnames": {c.Read(model.LabelFile)},
	"Write":        {c.Write(model.LabelFile)}, "WriteString": {c.Write(model.LabelFile)}, "WriteAt": {c.Write(model.LabelFile)},
	"Truncate": {c.Write(model.LabelFile)}, "Chmod": {c.Write(model.LabelFile)}, "Sync": {c.Write(model.LabelFile)},
	"Readdir": {c.Read(model.LabelFile)}, "WriteTo": {c.Read(model.LabelFile)}, "ReadFrom": {c.Write(model.LabelFile)}, "Chown": {c.Write(model.LabelFile)},
}
