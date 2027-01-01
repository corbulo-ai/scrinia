// Package rubysystem is the catalogue of what Ruby's core and standard library do beyond the program: files, programs that are started, and
// the network; and of rubyzip, which writes the files of an archive. A rule states the effect of a call, which way it goes, and which argument
// is the path, the program, the text a shell reads, the address or the data. A method is named by its owner as lang/ruby names it, a class's own
// by the singleton class (#<Class:File>); every call passes its block as argument 0, so the first written argument is argument 1.
//
// Read at the Ruby 3.4 documentation of Kernel, IO, File, Dir, Process, FileUtils, Pathname, Tempfile, Open3, PTY, Net::HTTP and OpenURI, and at
// rubyzip 2.4.
package rubysystem

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Package is the catalogue package.
var Package = &c.Package{ID: 366, Name: "rubysystem", Entries: entries()}

const (
	pkg    = "ruby"
	source = "Ruby 3.4 documentation: Kernel, IO, File, Dir, Process, FileUtils, Pathname, Tempfile, Open3, PTY, Net::HTTP, OpenURI; rubyzip 2.4 README, lib/zip/file.rb"
)

var (
	a1, a2, a3 = c.Arg(1), c.Arg(2), c.Arg(3)
	self       = c.Recv()
	r0         = c.Res(0)
)

func is(r model.EffectRole, at c.Endpoint, when ...c.Condition) c.OperandRole {
	return c.OperandRole{Role: r, At: at, If: when}
}

func paths(at ...c.Endpoint) []c.OperandRole {
	var out []c.OperandRole
	for _, e := range at {
		out = append(out, is(model.EffectPath, e))
	}
	return out
}

func own(class string) string { return "#<Class:" + class + ">" }

// rules gathers the entries.
type rules []c.Entry

// add states label of the methods names of owner. from: what the result comes from (0: not said).
func (rs *rules) add(label model.LabelKind, access []c.Access, from model.InputSource, roles []c.OperandRole, owner string, names ...string) {
	for _, name := range names {
		e := c.Entry{Labels: []model.LabelKind{label}, Access: access, Roles: roles, Source: source}
		if from != model.InputInvalid {
			e.Summary = &c.Summary{Params: 2, Variadic: true, NResults: 1, Panics: true, Results: []c.Result{{Slot: 0, Nil: c.NilMaybe}},
				Externals: []c.External{{To: r0, Source: from}, {To: r0.Elem(), Source: from}}}
		}
		*rs = append(*rs, c.Rule(c.M(pkg, owner, name), e))
	}
}

func entries() []c.Entry {
	var rs rules
	rs.files()
	rs.trees()
	rs.pathnames()
	rs.streams()
	rs.programs()
	rs.codes()
	rs.network()
	rs.values()
	return rs
}

const file = model.LabelFile

var (
	reads  = []c.Access{c.Read(model.LabelFile)}
	writes = []c.Access{c.Write(model.LabelFile)}
	// byMode is the way the mode at argument 2 says; without one the file is read
	byMode = []c.Access{c.ByOpenMode(model.LabelFile, a2, model.AccessRead)}
)

const (
	none    = model.InputInvalid
	content = model.InputFile
)

func (rs *rules) files() {
	data := append(paths(a1), is(model.EffectData, a2))
	rs.add(file, byMode, none, paths(a1), own("File"), "open", "new")
	rs.add(file, reads, content, paths(a1), own("File"), "read", "binread", "readlines", "readlink")
	rs.add(file, reads, none, paths(a1), own("File"), "foreach", "exist?", "file?", "directory?", "size", "size?", "zero?", "empty?", "stat", "lstat", "readable?",
		"writable?", "executable?", "symlink?", "mtime", "atime", "ctime", "ftype", "owned?", "world_readable?", "world_writable?")
	rs.add(file, writes, none, data, own("File"), "write", "binwrite")
	rs.add(file, writes, none, paths(a1), own("File"), "delete", "unlink", "truncate", "mkfifo")
	rs.add(file, writes, none, paths(a1, a2), own("File"), "rename", "symlink", "link")
	rs.add(file, writes, none, append(paths(a2), is(model.EffectMode, a1)), own("File"), "chmod", "lchmod")
	rs.add(file, writes, none, paths(a3), own("File"), "chown", "lchown", "utime")

	// IO's own forms, and Kernel#open, start a program where the text begins with "|" (IO.read, "If called on IO itself")
	for _, f := range []struct {
		owner  string
		access []c.Access
		from   model.InputSource
		roles  []c.OperandRole
		names  []string
	}{{own("IO"), reads, content, paths(a1), []string{"read", "binread", "readlines"}}, {own("IO"), reads, none, paths(a1), []string{"foreach"}},
		{own("IO"), writes, none, data, []string{"write", "binwrite"}}, {"Kernel", byMode, none, paths(a1), []string{"open"}}} {
		rs.add(file, f.access, f.from, f.roles, f.owner, f.names...)
		for i := range f.names {
			e := &(*rs)[len(*rs)-1-i]
			e.Labels = []model.LabelKind{file, model.LabelProcExec}
			e.Roles = append(e.Roles[:len(e.Roles):len(e.Roles)], is(model.EffectCommandLine, a1))
		}
	}

	rs.add(file, byMode, none, paths(a1), own("CSV"), "open")
	rs.add(file, reads, content, paths(a1), own("CSV"), "read", "readlines", "table", "foreach")
	rs.add(file, reads, none, paths(a1), own("Zlib::GzipReader"), "open")
	rs.add(file, writes, none, paths(a1), own("Zlib::GzipWriter"), "open")

	rs.add(file, writes, none, paths(a2), own("Tempfile"), "new", "create", "open")
	rs.add(file, writes, none, nil, "Tempfile", "unlink", "delete", "close!")
}

func (rs *rules) trees() {
	rs.add(file, reads, content, paths(a1), own("Dir"), "entries", "children")
	rs.add(file, reads, content, append(paths(a1), is(model.EffectPattern, a1)), own("Dir"), "glob", "[]")
	rs.add(file, reads, none, paths(a1), own("Dir"), "open", "new", "foreach", "each_child", "exist?", "empty?")
	rs.add(file, writes, none, paths(a1), own("Dir"), "mkdir", "rmdir", "delete", "unlink")
	rs.add(file, writes, none, paths(a2), own("Dir"), "mktmpdir")
	rs.add(file, nil, none, paths(a1), own("Dir"), "chdir")

	const utils = "#<Class:FileUtils>"
	rs.add(file, writes, none, paths(a1, a2), utils, "cp", "copy", "cp_r", "copy_file", "copy_entry", "mv", "move", "install", "ln", "link", "ln_s", "symlink", "ln_sf",
		"ln_sr", "cp_lr", "link_entry")
	rs.add(file, writes, none, paths(a1), utils, "rm", "remove", "rm_f", "safe_unlink", "rm_r", "rm_rf", "rmtree", "remove_dir", "remove_file", "remove_entry",
		"remove_entry_secure", "mkdir", "mkdir_p", "makedirs", "mkpath", "rmdir", "touch")
	rs.add(file, writes, none, append(paths(a2), is(model.EffectMode, a1)), utils, "chmod", "chmod_R")
	rs.add(file, writes, none, paths(a3), utils, "chown", "chown_R")
	rs.add(file, nil, none, paths(a1), utils, "cd", "chdir")
	rs.add(file, reads, none, paths(a1, a2), utils, "compare_file", "identical?", "cmp", "uptodate?")

	// rubyzip: an entry is written where the caller says; without a place, under the name the archive gives it
	rs.add(file, reads, none, paths(a1), own("Zip::File"), "open", "new", "foreach")
	rs.add(file, writes, none, paths(a2), "Zip::File", "extract")
	rs.add(file, writes, none, append(paths(a2), is(model.EffectData, a2)), "Zip::File", "add")
	rs.add(file, reads, content, nil, "Zip::File", "read")
	rs.add(file, writes, none, paths(a1), "Zip::Entry", "extract")
}

// pathnames are the methods of a Pathname: the path is the object.
func (rs *rules) pathnames() {
	const of = "Pathname"
	with := func(more ...c.OperandRole) []c.OperandRole { return append(paths(self), more...) }
	rs.add(file, reads, content, with(), of, "read", "binread", "readlines", "readlink", "entries", "children")
	rs.add(file, reads, none, with(), of, "each_line", "exist?", "file?", "directory?", "size", "size?", "zero?", "empty?", "stat", "lstat", "readable?", "writable?",
		"executable?", "symlink?", "mtime", "atime", "ctime", "each_child", "each_entry", "find", "realpath")
	rs.add(file, reads, content, with(is(model.EffectPattern, a1)), of, "glob")
	rs.add(file, []c.Access{c.ByOpenMode(model.LabelFile, a1, model.AccessRead)}, none, with(), of, "open")
	rs.add(file, writes, none, with(is(model.EffectData, a1)), of, "write", "binwrite")
	rs.add(file, writes, none, with(), of, "delete", "unlink", "mkdir", "mkpath", "rmdir", "rmtree", "truncate", "utime", "chown")
	rs.add(file, writes, none, with(is(model.EffectMode, a1)), of, "chmod")
	rs.add(file, writes, none, with(paths(a1)...), of, "rename", "make_symlink", "make_link")
}

// streams are the methods of an open file. A socket is an IO too, and has rules of its own.
func (rs *rules) streams() {
	data := []c.OperandRole{is(model.EffectData, a1)}
	for _, of := range []string{"File", "Tempfile"} {
		rs.add(file, reads, content, nil, of, "read", "gets", "readline", "readlines", "readpartial", "sysread", "getc", "readchar", "getbyte", "pread")
		rs.add(file, reads, none, nil, of, "each_line", "each", "each_char", "each_byte", "each_chunk")
		rs.add(file, writes, none, data, of, "write", "print", "puts", "<<", "printf", "syswrite", "write_nonblock", "putc")
		rs.add(file, writes, none, nil, of, "truncate", "flush", "fsync", "chmod", "chown")
	}
}

// programs are the calls that start a program. One text and nothing after it is a command line: the shell reads it where it has anything a shell
// means (Process, "Execution Shell"). With arguments after it, or in an array, it is the program alone.
func (rs *rules) programs() {
	const label = model.LabelProcExec
	alone, more := *c.Arity(a2, c.FormAbsent), *c.Arity(a2, c.FormPassed)
	given := []c.OperandRole{is(model.EffectCommandLine, a1, alone), is(model.EffectCommand, a1, more), is(model.EffectCommandArg, a2, more)}
	start := func(owner string, names ...string) {
		for _, name := range names {
			*rs = append(*rs, c.Rule(c.M(pkg, owner, name), c.Entry{Labels: []model.LabelKind{label}, Roles: given, Source: source,
				Summary: &c.Summary{Params: 3, Variadic: true, NResults: 1, Panics: true, Results: []c.Result{{Slot: 0, Nil: c.NilMaybe}}}}))
		}
	}
	start("Kernel", "system", "exec", "spawn")
	start(own("Kernel"), "system", "exec", "spawn")
	start(own("Process"), "spawn", "exec")
	start(own("Open3"), "capture2", "capture2e", "capture3", "popen2", "popen2e", "popen3", "pipeline", "pipeline_r", "pipeline_w", "pipeline_rw", "pipeline_start")
	start(own("PTY"), "spawn", "getpty")
	list, text := *c.Arity(a1, c.FormList), *c.Arity(a1, c.FormNotList)
	*rs = append(*rs, c.Rule(c.M(pkg, own("IO"), "popen"), c.Entry{Labels: []model.LabelKind{label}, Source: source,
		Roles:   []c.OperandRole{is(model.EffectCommandLine, a1, text), is(model.EffectCommand, a1, list), is(model.EffectCommandArg, a1, list)},
		Summary: &c.Summary{Params: 3, Variadic: true, NResults: 1, Panics: true, Results: []c.Result{{Slot: 0, Nil: c.NilMaybe}}}}))
	rs.add(label, nil, none, []c.OperandRole{is(model.EffectCommandLine, a1)}, "Kernel", "`")
	rs.add(label, nil, none, nil, "Kernel", "fork")
	rs.add(label, nil, none, nil, own("Process"), "fork")
}

// codes are the calls that run a text as Ruby, and those that load what a name or a path names. class_eval and its like run their block where
// they are given no text. ERB runs the Ruby that is in its template. A file that require names with a fixed text is the program's own.
// Redis#eval runs its text, which is Lua, in the store (redis-rb, and the clients that follow it).
func (rs *rules) codes() {
	const label = model.LabelProcExec
	rule := func(owner, name string, at c.Endpoint, role model.EffectRole, where *c.LabelsWhere, more ...c.OperandRole) {
		*rs = append(*rs, c.Rule(c.M(pkg, owner, name), c.Entry{Labels: []model.LabelKind{label}, Where: where, Source: codeSource,
			Roles: append([]c.OperandRole{is(role, at)}, more...)}))
	}
	block, fixed := &c.LabelsWhere{At: a1, Absent: true}, &c.LabelsWhere{At: a1, Fixed: true}
	for _, at := range [][2]string{{"Kernel", "eval"}, {own("Kernel"), "eval"}, {"Binding", "eval"}, {"Redis", "eval"}} {
		rule(at[0], at[1], a1, model.EffectCode, nil)
	}
	for _, at := range [][2]string{{"Module", "class_eval"}, {"Module", "module_eval"}, {"BasicObject", "instance_eval"}} {
		rule(at[0], at[1], a1, model.EffectCode, block)
	}
	rule(own("ERB"), "new", a1, model.EffectCode, nil, is(model.EffectWaitNothing, c.Endpoint{}))
	for _, owner := range []string{"Kernel", own("Kernel")} {
		rule(owner, "require", a1, model.EffectModule, fixed)
		rule(owner, "require_relative", a1, model.EffectModule, fixed)
		rule(owner, "load", a1, model.EffectModule, fixed)
	}
	for _, name := range []string{"constantize", "safe_constantize"} {
		rule("String", name, self, model.EffectModule, &c.LabelsWhere{At: self, Fixed: true})
	}
}

const codeSource = "Ruby 3.4 documentation: Kernel#eval, #require, #load, Binding#eval, Module#class_eval, BasicObject#instance_eval; erb 4.0.4 lib/erb.rb ERB.new(str); " +
	"Active Support Inflector: constantize; redis-rb: eval(script, …)"

func (rs *rules) network() {
	const label = model.LabelNetwork
	url, host, body := is(model.EffectURL, a1), is(model.EffectHost, a1), is(model.EffectData, a2)
	const http, conn = "#<Class:Net::HTTP>", "Net::HTTP"
	rs.add(label, nil, none, []c.OperandRole{url}, http, "get", "get_response", "get_print")
	rs.add(label, nil, none, []c.OperandRole{url, body}, http, "post", "post_form", "put")
	rs.add(label, nil, none, []c.OperandRole{host}, http, "start")
	rs.add(label, nil, none, []c.OperandRole{url}, conn, "get", "get2", "head", "head2", "delete", "options", "request_get", "request_head")
	rs.add(label, nil, none, []c.OperandRole{url, body}, conn, "post", "post2", "put", "put2", "patch", "request_post")
	rs.add(label, nil, none, []c.OperandRole{is(model.EffectRequest, a1)}, conn, "request")
	rs.add(label, nil, none, nil, conn, "start")
	rs.add(label, nil, none, []c.OperandRole{url}, own("URI"), "open")
	rs.add(label, nil, none, []c.OperandRole{host}, own("TCPSocket"), "new", "open")
	rs.add(label, nil, none, []c.OperandRole{host}, own("Socket"), "tcp")
	rs.add(label, nil, none, []c.OperandRole{is(model.EffectData, a1)}, "TCPSocket", "write", "print", "puts", "<<", "send", "syswrite", "write_nonblock")
	rs.add(label, nil, none, nil, "TCPSocket", "read", "gets", "readline", "readpartial", "recv", "sysread")
}

// values are the calls that make a path or a text of others: the result comes from what they are given.
func (rs *rules) values() {
	flows := func(from ...c.Endpoint) []c.Flow {
		var out []c.Flow
		for _, f := range from {
			out = append(out, c.Flow{From: f, To: r0, How: c.HowDerived})
		}
		return out
	}
	add := func(owner string, whole bool, from []c.Flow, names ...string) {
		for _, name := range names {
			*rs = append(*rs, c.Rule(c.M(pkg, owner, name), c.Entry{Source: source, Summary: &c.Summary{Params: 3, Variadic: true, NResults: 1, Complete: whole,
				Panics: true, Results: []c.Result{{Slot: 0, Nil: c.NilNever}}, Flows: from}}))
		}
	}
	add(own("File"), true, flows(a1, a2), "join")
	add(own("File"), true, flows(a1), "basename", "dirname", "extname", "path")
	add(own("File"), false, flows(a1, a2), "expand_path", "absolute_path", "realpath", "realdirpath") // of the working directory too, or the links on the way
	add(own("Pathname"), true, flows(a1), "new")
	add("Kernel", true, flows(a1), "Pathname")
	add("Pathname", true, flows(self, a1), "join", "+", "/", "parent", "dirname", "basename", "cleanpath", "sub", "sub_ext", "relative_path_from", "to_s", "to_path", "extname")
	add("Pathname", false, flows(self, a1), "expand_path")
	add(own("Shellwords"), true, flows(a1), "escape", "shellescape", "join", "shelljoin")
}
