package node

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// fsOp is one filesystem operation in its three forms: name+"Sync" (returns or throws), name (an error-first
// callback last, inventory S20) and node:fs/promises' name (a promise, S21). params counts the arguments before the
// callback; reads says the operation's result comes from the filesystem (a value no input reaches); maybe says the
// sync form may return undefined (mkdirSync unless recursive creates a directory, statSync and lstatSync with
// throwIfNoEntry false). The content a write sends to the file has no endpoint (the file is the resource).
type fsOp struct {
	name   string
	params uint8
	reads  bool
	maybe  bool
}

var fsOps = []fsOp{
	{"readFile", 2, true, false}, {"writeFile", 3, false, false}, {"appendFile", 3, false, false}, {"readdir", 2, true, false},
	{"stat", 2, true, true}, {"lstat", 2, true, true}, {"mkdir", 2, true, true}, {"rm", 2, false, false},
	{"rmdir", 2, false, false}, {"unlink", 1, false, false}, {"rename", 2, false, false}, {"copyFile", 3, false, false},
	{"cp", 3, false, false}, {"access", 2, false, false}, {"open", 3, true, false}, {"readlink", 2, true, false},
	{"symlink", 3, false, false}, {"link", 2, false, false}, {"chmod", 2, false, false}, {"chown", 3, false, false},
	{"utimes", 3, false, false}, {"realpath", 2, true, false}, {"mkdtemp", 2, true, false}, {"truncate", 2, false, false},
	{"opendir", 2, true, false}, {"lchmod", 2, false, false}, {"fchmod", 2, false, false},
}

// fsModes are the operations whose argument at the index is the permission mode the operation sets (@types/node
// 25.3.3 fs.d.ts:1008-1075 chmod, fchmod, lchmod `mode: Mode`; fs/promises.d.ts:864-872 chmod, lchmod). open's
// mode (argument 2) is stated for its sync and promise forms only (fsOpenModes): in the callback form argument 2
// may be the callback (fs.d.ts:2479-2499, three overloads). mkdir's argument 1 is the mode or an options object,
// so it is no mode operand.
var fsModes = map[string]c.Endpoint{"chmod": s.A1, "lchmod": s.A1, "fchmod": s.A1}

// fsAccess is which way each operation moves data (node fs.md): readFile, readdir, stat, lstat, access, readlink,
// realpath, opendir and exists read the filesystem; writeFile, appendFile, mkdir, mkdtemp, rm, rmdir, unlink,
// rename, copyFile, cp, symlink, link, chmod, lchmod, fchmod, chown, utimes and truncate change it; open opens with
// the flags it is given (argument 1, "File system flags": 'r' when they are not given).
var fsAccess = map[string]c.Access{
	"readFile": c.Read(model.LabelFile), "readdir": c.Read(model.LabelFile), "stat": c.Read(model.LabelFile),
	"lstat": c.Read(model.LabelFile), "access": c.Read(model.LabelFile), "readlink": c.Read(model.LabelFile),
	"realpath": c.Read(model.LabelFile), "opendir": c.Read(model.LabelFile),
	"writeFile": c.Write(model.LabelFile), "appendFile": c.Write(model.LabelFile), "mkdir": c.Write(model.LabelFile),
	"mkdtemp": c.Write(model.LabelFile), "rm": c.Write(model.LabelFile), "rmdir": c.Write(model.LabelFile),
	"unlink": c.Write(model.LabelFile), "rename": c.Write(model.LabelFile), "copyFile": c.Write(model.LabelFile),
	"cp": c.Write(model.LabelFile), "symlink": c.Write(model.LabelFile), "link": c.Write(model.LabelFile),
	"chmod": c.Write(model.LabelFile), "lchmod": c.Write(model.LabelFile), "fchmod": c.Write(model.LabelFile),
	"chown": c.Write(model.LabelFile), "utimes": c.Write(model.LabelFile), "truncate": c.Write(model.LabelFile),
	"open": c.ByOpenMode(model.LabelFile, s.A1, model.AccessRead),
}

// accessOf is the entry e with the direction of operation name.
func accessOf(e c.Entry, name string) c.Entry {
	if a, ok := fsAccess[name]; ok {
		e.Access = []c.Access{a}
	}
	return e
}

// fsDescriptor are the operations whose argument 0 is a file descriptor, not a path (fs.d.ts:1032-1047 fchmod).
// node:fs/promises has no such form: it is FileHandle's method.
var fsDescriptor = map[string]bool{"fchmod": true}

// fsContent are the operations whose result is what the file system holds: a file's content, a link's target (as
// os.ReadFile and os.Readlink in Go).
var fsContent = map[string]bool{"readFile": true, "readlink": true}

// fsEntries states every operation for node:fs (sync and callback forms) and node:fs/promises (promise form): a
// filesystem effect on the path in argument 0.
func fsEntries() []c.Entry {
	fs, promises := mod("node:fs"), mod("node:fs/promises")
	var out []c.Entry
	for _, op := range fsOps {
		op := op
		roles := func(sh *s.S) *s.S {
			if !fsDescriptor[op.name] {
				sh.Role(model.EffectPath, s.A0)
			}
			if m, ok := fsModes[op.name]; ok {
				sh.Role(model.EffectMode, m)
			}
			return sh
		}
		sync := roles(s.Sig(op.params).Label(model.LabelFile)).Throws()
		if op.name == "open" {
			sync.Role(model.EffectMode, s.A2) // openSync(path, flags, mode?) (fs.d.ts:2517)
		}
		cb := []c.Passed{}
		promise := roles(s.AsyncMade(op.params).Label(model.LabelFile))
		if op.name == "open" {
			promise.Role(model.EffectMode, s.A2) // open(path, flags?, mode?) (fs/promises.d.ts:579)
		}
		if fsContent[op.name] {
			sync.External(s.R0, model.InputFile)
			promise.External(s.R0.Elem(), model.InputFile)
		}
		switch {
		case !op.reads:
			sync.Void()
		case op.maybe:
			sync.Maybe()
			cb = append(cb, c.Made())
		default:
			cb = append(cb, c.Made())
			if fsContent[op.name] {
				cb[len(cb)-1] = c.Passed{Kind: c.PassExternal, Source: model.InputFile}
			}
		}
		out = append(out, accessOf(ruleAt(fs.fn(op.name+"Sync"), sync), op.name),
			accessOf(ruleAt(fs.fn(op.name), roles(s.ErrorFirst(op.params+1, c.LastFuncIndex, cb...).Label(model.LabelFile))), op.name))
		if !fsDescriptor[op.name] {
			out = append(out, accessOf(ruleAt(promises.fn(op.name), promise), op.name))
		}
	}
	read, write := []c.Access{c.Read(model.LabelFile)}, []c.Access{c.Write(model.LabelFile)}
	with := func(e c.Entry, a []c.Access) c.Entry {
		e.Access = a
		return e
	}
	out = append(out,
		with(c.Rule(fs.fn("existsSync"), s.Test(1).Label(model.LabelFile).Role(model.EffectPath, s.A0).Entry()), read),
		// exists(path, cb) is not error-first: cb(exists)
		with(c.Rule(fs.fn("exists"), s.Sig(2).Void().Calls(c.Callback{Function: s.A1, When: c.WhenLater, Params: []c.Passed{c.Made()}}).
			Label(model.LabelFile).Role(model.EffectPath, s.A0).Entry()), read),
		// a read stream reads the file; a write stream writes it, whatever its flags option ('w' by default; every
		// flag a write stream takes opens for writing)
		with(c.Rule(fs.fn("createReadStream"), s.Sig(2).Fresh().Label(model.LabelFile).Role(model.EffectPath, s.A0).Entry()), read),
		with(c.Rule(fs.fn("createWriteStream"), s.Sig(2).Fresh().Label(model.LabelFile).Role(model.EffectPath, s.A0).Entry()), write),
		with(c.Rule(fs.fn("watch"), s.Sig(3).Fresh().Calls(c.Callback{Function: c.LastFunc(), When: c.WhenRepeated, Params: []c.Passed{c.Made(), c.Made()}}).
			Label(model.LabelFile).Role(model.EffectPath, s.A0).Entry()), read),
		c.Rule(fs.fn("closeSync"), s.Sig(1).Void().Label(model.LabelFile).Throws().Entry()),
		c.Rule(fs.fn("close"), s.ErrorFirst(2, c.LastFuncIndex).Label(model.LabelFile).Entry()),
		with(c.Rule(fs.fn("writeSync"), s.Sig(5).Label(model.LabelFile).Throws().Entry()), write),
		with(c.Rule(fs.fn("readSync"), s.Sig(5).Clears(s.A1.Elem()).Label(model.LabelFile).Throws().Entry()), read),
		with(c.Rule(promises.cls("FileHandle", "readFile"), s.AsyncMade(1).External(s.R0.Elem(), model.InputFile).Label(model.LabelFile).Entry()), read),
		with(c.Rule(promises.cls("FileHandle", "writeFile"), s.AsyncMade(2).Label(model.LabelFile).Entry()), write),
		c.Rule(promises.cls("FileHandle", "close"), s.AsyncMade(0).Label(model.LabelFile).Entry()),
		// filehandle.chmod(mode) (fs/promises.d.ts:134)
		with(c.Rule(promises.cls("FileHandle", "chmod"), s.AsyncMade(1).Label(model.LabelFile).Role(model.EffectMode, s.A0).Entry()), write),
	)
	return out
}

// ruleAt is a rule for callee from a contract built in a loop (its source is the loop's line: one rule definition).
//
//go:noinline
func ruleAt(callee c.Callee, sh *s.S) c.Entry {
	e := sh.Entry()
	e.Callee, e.Source = callee, c.Here()
	return e
}

// pathEntries: node:path computes paths from its arguments (inventory S07); resolve reads the working directory
// when the arguments are relative.
func pathEntries() []c.Entry {
	rows := []s.Row{
		s.R("join", func() *s.S { return s.Pure(1, s.A0).Variadic() }),
		s.R("resolve", func() *s.S { return s.Pure(1, s.A0).Variadic().Label(model.LabelEnvRead) }),
		s.R("normalize", func() *s.S { return s.Pure(1, s.A0) }),
		s.R("relative", func() *s.S { return s.Pure(2, s.A0, s.A1).Label(model.LabelEnvRead) }),
		s.R("dirname", func() *s.S { return s.Pure(1, s.A0) }),
		s.R("basename", func() *s.S { return s.Pure(2, s.A0) }),
		s.R("extname", func() *s.S { return s.Pure(1, s.A0) }),
		s.R("format", func() *s.S { return s.Pure(1, s.A0.Elem()) }),
		s.R("parse", func() *s.S { return s.Sig(1).Fresh().DeriveInto(s.R0.Elem(), s.A0) }),
		s.R("toNamespacedPath", func() *s.S { return s.Pure(1, s.A0) }),
		s.R("matchesGlob", func() *s.S { return s.Test(2) }),
		s.R("isAbsolute", func() *s.S { return s.Test(1) }),
	}
	var out []c.Entry
	for _, m := range []mod{"node:path", "node:path/posix", "node:path/win32"} {
		out = append(out, m.rows(rows)...)
	}
	return out
}
