// Package pysystem is the catalogue of what Python's standard library does beyond the program: files, programs that are
// started, and the network. A rule states the effect of a call, which way it goes, and which argument is the path, the
// program, the text a shell reads, the address or the data. Module m is named py:m (lang/python's pyPkg), and a method by
// the class the source fixes: what open gives is an io.IOBase, whatever class the mode makes it.
//
// Read at the Python 3.12 Library Reference (the parameters by their names) and at Lib/subprocess.py, Lib/shutil.py and
// Lib/pathlib.py of the same version.
package pysystem

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Package is the catalogue package.
var Package = &c.Package{ID: 365, Name: "pysystem", Entries: entries()}

const doc = "Python 3.12 Library Reference: "

var (
	self = c.Recv()
	r0   = c.Res(0)
)

// keywordOnly is a position no call passes an argument at: the parameter is given by its name alone.
const keywordOnly = 100

func is(r model.EffectRole, at c.Endpoint, when ...c.Condition) c.OperandRole {
	return c.OperandRole{Role: r, At: at, If: when}
}

func path(at c.Endpoint) c.OperandRole { return is(model.EffectPath, at) }
func data(at c.Endpoint) c.OperandRole { return is(model.EffectData, at) }

// first is the first argument, by the name of its parameter.
func first(name string) c.Endpoint  { return c.Named(0, name) }
func second(name string) c.Endpoint { return c.Named(1, name) }
func third(name string) c.Endpoint  { return c.Named(2, name) }

// call is one function (class "") or method.
type call struct {
	mod, class, name string
	access           []c.Access
	roles            []c.OperandRole
	// params is how many parameters it has, where a role depends on one of them (0: not said)
	params uint8
	// from is what the result comes from: a file's content, a directory's names (0: not said)
	from model.InputSource
}

func (k call) entry(label model.LabelKind, source string) c.Entry {
	callee := c.Fn("py:"+k.mod, k.name)
	if k.class != "" {
		callee = c.M("py:"+k.mod, k.class, k.name)
	}
	e := c.Entry{Labels: []model.LabelKind{label}, Access: k.access, Roles: k.roles, Source: doc + source}
	if k.from != model.InputInvalid {
		e.Summary = &c.Summary{NResults: 1, Params: 8, Variadic: true, Panics: true, Results: []c.Result{{Slot: 0, Nil: c.NilMaybe}},
			Externals: []c.External{{To: r0, Source: k.from}, {To: r0.Elem(), Source: k.from}}}
	}
	if k.params > 0 {
		e.Summary = &c.Summary{NResults: 1, Params: k.params, Variadic: true, Panics: true, Results: []c.Result{{Slot: 0, Nil: c.NilNever}}}
	}
	return c.Rule(callee, e)
}

// waits is how long a call waits for the program (Lib/subprocess.py, 3.12: timeout=None): until it ends, or for a number of seconds, after
// which it is killed (run, call and what calls them) or the call raises with it running (Popen's methods). None, the default, is no limit.
func waits(timeout ...c.Endpoint) []c.OperandRole {
	out := []c.OperandRole{{Role: model.EffectWaitUnlimited}}
	for _, at := range timeout {
		for _, r := range []model.EffectRole{model.EffectWait, model.EffectWaitSeconds, model.EffectWaitNoneUnlimited} {
			out = append(out, is(r, at))
		}
	}
	return out
}

func entries() []c.Entry {
	out := []c.Entry{
		c.Rule(c.M("py:subprocess", "Popen", "wait"), c.Entry{Roles: waits(first("timeout"))}),
		c.Rule(c.M("py:subprocess", "Popen", "communicate"), c.Entry{Roles: append(waits(second("timeout")), data(first("input")))}),
	}
	for _, g := range []struct {
		label  model.LabelKind
		source string
		calls  []call
	}{
		{model.LabelFile, "Built-in Functions (open), io, os (Files and Directories), os.path", osFiles()},
		{model.LabelFile, "pathlib, Concrete paths", paths()},
		{model.LabelFile, "io, I/O Base Classes; Text I/O; Binary I/O", streams()},
		{model.LabelFile, "shutil, tempfile, glob, gzip, bz2, lzma, codecs", helpers()},
		{model.LabelFile, "zipfile, tarfile", archives()},
		{model.LabelProcExec, "subprocess, os (Process Management), asyncio (Subprocesses), pty", programs()},
		{model.LabelProcExec, "Built-in Functions (eval, exec, compile)", codes()},
		{model.LabelNetwork, "urllib.request, http.client, socket, smtplib, ftplib; Requests 2.32", network()},
	} {
		for _, k := range g.calls {
			out = append(out, k.entry(g.label, g.source))
		}
	}
	return append(out, pathValues()...)
}

func reads() []c.Access  { return []c.Access{c.Read(model.LabelFile)} }
func writes() []c.Access { return []c.Access{c.Write(model.LabelFile)} }

// byMode is the way the mode at an argument says; without one the file is read.
func byMode(at c.Endpoint) []c.Access {
	return []c.Access{c.ByOpenMode(model.LabelFile, at, model.AccessRead)}
}

func osFiles() []call {
	out := []call{
		{mod: "builtins", name: "open", access: byMode(second("mode")), roles: []c.OperandRole{path(first("file"))}},
		{mod: "io", name: "open", access: byMode(second("mode")), roles: []c.OperandRole{path(first("file"))}, from: model.InputFile},
		{mod: "os", name: "open", access: []c.Access{c.ByOpenMode(model.LabelFile, second("flags"), model.AccessInvalid)}, roles: []c.OperandRole{path(first("path"))}},
		{mod: "os", name: "fdopen", access: byMode(second("mode"))},
		{mod: "os", name: "fstat", access: reads()},
		{mod: "os", name: "read", access: reads(), from: model.InputFile},
		{mod: "os", name: "write", access: writes(), roles: []c.OperandRole{data(second("data"))}},
		{mod: "os", name: "chmod", access: writes(), roles: []c.OperandRole{path(first("path")), is(model.EffectMode, second("mode"))}},
		{mod: "os", name: "readlink", access: reads(), roles: []c.OperandRole{path(first("path"))}, from: model.InputFile},
		{mod: "os", name: "listdir", access: reads(), roles: []c.OperandRole{path(first("path"))}, from: model.InputFile},
		{mod: "os", name: "walk", access: reads(), roles: []c.OperandRole{path(first("top"))}},
		{mod: "os", name: "fwalk", access: reads(), roles: []c.OperandRole{path(first("top"))}},
		{mod: "os", name: "removedirs", access: writes(), roles: []c.OperandRole{path(first("name"))}},
		{mod: "os", name: "makedirs", access: writes(), roles: []c.OperandRole{path(first("name"))}},
	}
	for _, f := range []string{"stat", "lstat", "access", "scandir", "statvfs", "getxattr", "listxattr"} {
		out = append(out, call{mod: "os", name: f, access: reads(), roles: []c.OperandRole{path(first("path"))}})
	}
	for _, f := range []string{"mkdir", "remove", "unlink", "rmdir", "chown", "lchown", "truncate", "utime", "mkfifo", "mknod", "setxattr", "removexattr"} {
		out = append(out, call{mod: "os", name: f, access: writes(), roles: []c.OperandRole{path(first("path"))}})
	}
	for _, f := range []string{"rename", "replace", "link", "symlink"} {
		out = append(out, call{mod: "os", name: f, access: writes(), roles: []c.OperandRole{path(first("src")), path(second("dst"))}})
	}
	out = append(out, call{mod: "os", name: "renames", access: writes(), roles: []c.OperandRole{path(first("old")), path(second("new"))}},
		call{mod: "os", name: "chdir", roles: []c.OperandRole{path(first("path"))}})
	for _, mod := range []string{"os.path", "posixpath"} {
		for f, parameter := range map[string]string{"exists": "path", "lexists": "path", "isfile": "path", "isdir": "s", "islink": "path",
			"ismount": "path", "getsize": "filename", "getmtime": "filename", "getatime": "filename", "getctime": "filename"} {
			out = append(out, call{mod: mod, name: f, access: reads(), roles: []c.OperandRole{path(first(parameter))}})
		}
	}
	return out
}

// pathClasses are the classes of pathlib whose objects reach the file system.
var pathClasses = []string{"Path", "PosixPath"}

// paths are the methods of a pathlib.Path: the path is the object.
func paths() []call {
	var out []call
	for _, class := range pathClasses {
		at := func(name string, access []c.Access, from model.InputSource, more ...c.OperandRole) {
			out = append(out, call{mod: "pathlib", class: class, name: name, access: access, from: from, roles: append([]c.OperandRole{path(self)}, more...)})
		}
		at("open", byMode(first("mode")), model.InputInvalid)
		at("read_text", reads(), model.InputFile)
		at("read_bytes", reads(), model.InputFile)
		at("readlink", reads(), model.InputFile)
		at("write_text", writes(), model.InputInvalid, data(first("data")))
		at("write_bytes", writes(), model.InputInvalid, data(first("data")))
		at("chmod", writes(), model.InputInvalid, is(model.EffectMode, first("mode")))
		for _, name := range []string{"exists", "is_file", "is_dir", "is_symlink", "is_mount", "stat", "lstat", "iterdir", "samefile", "owner", "group"} {
			at(name, reads(), model.InputInvalid)
		}
		for _, name := range []string{"glob", "rglob"} {
			at(name, reads(), model.InputInvalid, is(model.EffectPattern, first("pattern")))
		}
		for _, name := range []string{"mkdir", "rmdir", "unlink", "touch"} {
			at(name, writes(), model.InputInvalid)
		}
		for _, name := range []string{"rename", "replace", "symlink_to", "hardlink_to"} {
			at(name, writes(), model.InputInvalid, path(first("target")))
		}
	}
	return out
}

// pathValues are the methods that make a path of another: it comes from the object and from every argument.
func pathValues() []c.Entry {
	var out []c.Entry
	for _, class := range append([]string{"PurePath"}, pathClasses...) {
		for _, m := range []struct {
			name string
			host bool // it also reads the working or home directory, or the links on the way
		}{{"joinpath", false}, {"with_suffix", false}, {"with_name", false}, {"with_stem", false}, {"relative_to", false}, {"as_posix", false}, {"__str__", false},
			{"__fspath__", false}, {"resolve", true}, {"absolute", true}, {"expanduser", true}} {
			out = append(out, c.Rule(c.M("py:pathlib", class, m.name), c.Entry{Source: doc + "pathlib, Pure paths",
				Summary: &c.Summary{Params: 1, Variadic: true, NResults: 1, Complete: !m.host, Panics: true, Results: []c.Result{{Slot: 0, Nil: c.NilNever}},
					Flows: []c.Flow{{From: self, To: r0, How: c.HowDerived}, {From: c.Arg(0), To: r0, How: c.HowDerived}}}}))
		}
	}
	return out
}

// streams are the methods of an open file.
func streams() []call {
	const mod, class = "io", "IOBase"
	var out []call
	for _, name := range []string{"read", "readline", "readlines", "read1", "readall"} {
		out = append(out, call{mod: mod, class: class, name: name, access: reads(), from: model.InputFile})
	}
	for name, parameter := range map[string]string{"write": "b", "writelines": "lines"} {
		out = append(out, call{mod: mod, class: class, name: name, access: writes(), roles: []c.OperandRole{data(first(parameter))}})
	}
	return append(out, call{mod: mod, class: class, name: "truncate", access: writes()}, call{mod: mod, class: class, name: "flush", access: writes()})
}

func helpers() []call {
	out := []call{
		{mod: "shutil", name: "rmtree", access: writes(), roles: []c.OperandRole{path(first("path"))}},
		{mod: "shutil", name: "chown", access: writes(), roles: []c.OperandRole{path(first("path"))}},
		{mod: "shutil", name: "disk_usage", access: reads(), roles: []c.OperandRole{path(first("path"))}},
		{mod: "shutil", name: "which", access: reads(), roles: []c.OperandRole{path(first("cmd"))}},
		{mod: "shutil", name: "make_archive", access: writes(), roles: []c.OperandRole{path(first("base_name")), path(third("root_dir"))}},
		{mod: "shutil", name: "unpack_archive", access: writes(), roles: []c.OperandRole{path(first("filename")), path(second("extract_dir"))}},
		{mod: "glob", name: "glob", access: reads(), roles: []c.OperandRole{path(first("pathname")), is(model.EffectPattern, first("pathname"))}, from: model.InputFile},
		{mod: "glob", name: "iglob", access: reads(), roles: []c.OperandRole{path(first("pathname")), is(model.EffectPattern, first("pathname"))}, from: model.InputFile},
		{mod: "codecs", name: "open", access: byMode(second("mode")), roles: []c.OperandRole{path(first("filename"))}},
	}
	for _, f := range []string{"copy", "copy2", "copyfile", "copymode", "copystat", "copytree", "move"} {
		out = append(out, call{mod: "shutil", name: f, access: writes(), roles: []c.OperandRole{path(first("src")), path(second("dst"))}})
	}
	for mod, class := range map[string]string{"gzip": "GzipFile", "bz2": "BZ2File", "lzma": "LZMAFile"} {
		out = append(out, call{mod: mod, name: class, access: byMode(second("mode")), roles: []c.OperandRole{path(first("filename"))}})
		out = append(out, call{mod: mod, name: "open", access: byMode(second("mode")), roles: []c.OperandRole{path(first("filename"))}})
	}
	for f, dir := range map[string]c.Endpoint{"mkstemp": third("dir"), "mkdtemp": third("dir"), "mktemp": third("dir"), "TemporaryDirectory": third("dir"),
		"NamedTemporaryFile": c.Named(6, "dir"), "TemporaryFile": c.Named(6, "dir")} {
		out = append(out, call{mod: "tempfile", name: f, access: writes(), roles: []c.OperandRole{path(dir)}})
	}
	return out
}

func archives() []call {
	return []call{
		{mod: "zipfile", name: "ZipFile", access: byMode(second("mode")), roles: []c.OperandRole{path(first("file"))}},
		{mod: "zipfile", class: "ZipFile", name: "extract", access: writes(), roles: []c.OperandRole{path(second("path"))}},
		{mod: "zipfile", class: "ZipFile", name: "extractall", access: writes(), roles: []c.OperandRole{path(first("path"))}},
		{mod: "zipfile", class: "ZipFile", name: "read", access: reads(), from: model.InputFile},
		{mod: "zipfile", class: "ZipFile", name: "namelist", access: reads(), from: model.InputFile},
		{mod: "zipfile", class: "ZipFile", name: "infolist", access: reads(), from: model.InputFile},
		{mod: "zipfile", class: "ZipFile", name: "open", access: byMode(second("mode"))},
		{mod: "zipfile", class: "ZipFile", name: "write", access: writes(), roles: []c.OperandRole{path(first("filename"))}},
		{mod: "zipfile", class: "ZipFile", name: "writestr", access: writes(), roles: []c.OperandRole{data(second("data"))}},
		{mod: "tarfile", name: "open", access: byMode(second("mode")), roles: []c.OperandRole{path(first("name"))}},
		{mod: "tarfile", name: "TarFile", access: byMode(second("mode")), roles: []c.OperandRole{path(first("name"))}},
		{mod: "tarfile", class: "TarFile", name: "extract", access: writes(), roles: []c.OperandRole{path(second("path"))}},
		{mod: "tarfile", class: "TarFile", name: "extractall", access: writes(), roles: []c.OperandRole{path(first("path"))}},
		{mod: "tarfile", class: "TarFile", name: "extractfile", access: reads(), from: model.InputFile},
		{mod: "tarfile", class: "TarFile", name: "getmembers", access: reads(), from: model.InputFile},
		{mod: "tarfile", class: "TarFile", name: "getnames", access: reads(), from: model.InputFile},
		{mod: "tarfile", class: "TarFile", name: "add", access: writes(), roles: []c.OperandRole{path(first("name"))}},
	}
}

// programs are the calls that start a program. args of subprocess is the program with its arguments, a list, or with
// shell=True a text the shell reads (subprocess.py, _execute_child: args = [unix_shell, "-c"] + args).
func programs() []call {
	command, line, args := model.EffectCommand, model.EffectCommandLine, model.EffectCommandArg
	out := []call{
		{mod: "os", name: "system", roles: []c.OperandRole{is(line, first("command"))}},
		{mod: "os", name: "popen", roles: []c.OperandRole{is(line, first("cmd"))}},
		{mod: "os", name: "startfile", roles: []c.OperandRole{is(command, first("filepath"))}},
		{mod: "subprocess", name: "getoutput", roles: append(waits(), is(line, first("cmd")))},
		{mod: "subprocess", name: "getstatusoutput", roles: append(waits(), is(line, first("cmd")))},
		{mod: "asyncio", name: "create_subprocess_exec", roles: []c.OperandRole{is(command, first("program")), is(args, c.Arg(1))}},
		{mod: "asyncio", name: "create_subprocess_shell", roles: []c.OperandRole{is(line, first("cmd"))}},
		{mod: "asyncio.subprocess", name: "create_subprocess_exec", roles: []c.OperandRole{is(command, first("program")), is(args, c.Arg(1))}},
		{mod: "asyncio.subprocess", name: "create_subprocess_shell", roles: []c.OperandRole{is(line, first("cmd"))}},
		{mod: "pty", name: "spawn", roles: []c.OperandRole{is(command, first("argv")), is(args, first("argv"))}},
	}
	for _, loop := range []string{"AbstractEventLoop", "BaseEventLoop"} {
		out = append(out, call{mod: "asyncio", class: loop, name: "subprocess_exec", roles: []c.OperandRole{is(command, c.Arg(1)), is(args, c.Arg(2))}},
			call{mod: "asyncio", class: loop, name: "subprocess_shell", roles: []c.OperandRole{is(line, second("cmd"))}})
	}
	shell := c.Named(8, "shell") // Popen(args, bufsize, executable, stdin, stdout, stderr, preexec_fn, close_fds, shell, …)
	with, without := *c.Arity(shell, c.FormTrue), *c.Arity(shell, c.FormNotTrue)
	for _, f := range []string{"run", "call", "check_call", "check_output", "Popen"} {
		roles := []c.OperandRole{is(line, first("args"), with), is(command, first("args"), without), is(args, first("args"), without)}
		if f != "Popen" { // it comes back at once: what waits for the program are its methods
			roles = append(roles, waits(c.Named(keywordOnly, "timeout"))...)
		}
		out = append(out, call{mod: "subprocess", name: f, params: 9, roles: roles})
	}
	for _, f := range []string{"execl", "execle", "execlp", "execlpe", "execv", "execve", "execvp", "execvpe", "posix_spawn", "posix_spawnp"} {
		out = append(out, call{mod: "os", name: f, roles: []c.OperandRole{is(command, c.Arg(0)), is(args, c.Arg(1))}})
	}
	for _, f := range []string{"spawnl", "spawnle", "spawnlp", "spawnlpe", "spawnv", "spawnve", "spawnvp", "spawnvpe"} {
		out = append(out, call{mod: "os", name: f, roles: []c.OperandRole{is(command, c.Arg(1)), is(args, c.Arg(2))}})
	}
	return out
}

// codes are the builtins that make a program of a text and run it, or make it to be run (Built-in Functions: eval(source, …), exec(source,
// …), compile(source, filename, mode, …): filename is only a name for messages).
func codes() []call {
	code := model.EffectCode
	return []call{
		{mod: "builtins", name: "eval", roles: []c.OperandRole{is(code, first("source"))}},
		{mod: "builtins", name: "exec", roles: []c.OperandRole{is(code, first("source"))}},
		{mod: "builtins", name: "compile", roles: []c.OperandRole{is(code, first("source"))}},
	}
}

func network() []call {
	url, host := model.EffectURL, model.EffectHost
	out := []call{
		{mod: "urllib.request", name: "urlopen", roles: []c.OperandRole{is(url, first("url")), data(second("data"))}},
		{mod: "urllib.request", name: "urlretrieve", roles: []c.OperandRole{is(url, first("url")), path(second("filename"))}},
		{mod: "socket", name: "create_connection", roles: []c.OperandRole{is(host, first("address"))}},
		{mod: "socket", class: "socket", name: "connect", roles: []c.OperandRole{is(host, first("address"))}},
		{mod: "socket", class: "socket", name: "connect_ex", roles: []c.OperandRole{is(host, first("address"))}},
		{mod: "socket", class: "socket", name: "send", roles: []c.OperandRole{data(first("bytes"))}},
		{mod: "socket", class: "socket", name: "sendall", roles: []c.OperandRole{data(first("bytes"))}},
		{mod: "socket", class: "socket", name: "sendto", roles: []c.OperandRole{data(first("bytes"))}},
		{mod: "socket", class: "socket", name: "recv"},
		{mod: "socket", class: "socket", name: "recvfrom"},
		{mod: "smtplib", name: "SMTP", roles: []c.OperandRole{is(host, first("host"))}},
		{mod: "smtplib", name: "SMTP_SSL", roles: []c.OperandRole{is(host, first("host"))}},
		{mod: "ftplib", name: "FTP", roles: []c.OperandRole{is(host, first("host"))}},
		{mod: "requests", name: "request", roles: []c.OperandRole{is(model.EffectMethod, first("method")), is(url, second("url")), data(c.Named(keywordOnly, "data")), data(c.Named(keywordOnly, "json"))}},
	}
	for _, class := range []string{"SMTP", "SMTP_SSL"} {
		out = append(out, call{mod: "smtplib", class: class, name: "sendmail", roles: []c.OperandRole{data(third("msg"))}},
			call{mod: "smtplib", class: class, name: "send_message", roles: []c.OperandRole{data(first("msg"))}})
	}
	for _, class := range []string{"HTTPConnection", "HTTPSConnection"} {
		out = append(out, call{mod: "http.client", class: class, name: "request", roles: []c.OperandRole{is(model.EffectMethod, first("method")), is(url, second("url")), data(third("body"))}})
	}
	for name, m := range map[string]model.RequestMethod{"get": model.MethodGet, "options": model.MethodOptions, "head": model.MethodHead, "post": model.MethodPost,
		"put": model.MethodPut, "patch": model.MethodPatch, "delete": model.MethodDelete} {
		roles := []c.OperandRole{is(url, first("url")), {Role: model.EffectMethod, Method: m}}
		if name == "post" || name == "put" || name == "patch" {
			roles = append(roles, data(second("data")))
		}
		out = append(out, call{mod: "requests", class: "Session", name: name, roles: roles})
	}
	return append(out, call{mod: "requests", class: "Session", name: "request", roles: []c.OperandRole{is(model.EffectMethod, first("method")), is(url, second("url")),
		data(c.Named(3, "data"))}})
}
