package libc

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const (
	posix  = "POSIX.1-2017 (IEEE Std 1003.1-2017), System Interfaces"
	linux  = "Linux man-pages 6.9, section 2 and 3"
	isoIO  = "ISO C11 7.21 (stdio.h)"
	isoStr = "ISO C11 7.24 (string.h), 7.22.1 (numeric conversion)"
)

const file = model.LabelFile

// files are the functions that open, read, change or name files by a path or a descriptor. read, write, readv, writev, sendfile and splice
// are not here: a descriptor may as well be a socket (descriptors).
func files() []c.Entry {
	path := func(at ...uint8) says { return operand(model.EffectPath, at...) }
	join := func(all ...[]c.Entry) (out []c.Entry) {
		for _, es := range all {
			out = append(out, es...)
		}
		return out
	}
	return join(
		// open(path, flags, mode), openat(directory, path, flags, mode): the mode is given where a file may be made
		of("open open64", 3, posix, opens(1), path(0), operand(model.EffectMode, 2), more, status),
		of("openat openat64", 4, posix, opens(2), path(1), operand(model.EffectMode, 3), more, status),
		of("creat creat64", 2, posix, write(file), path(0), operand(model.EffectMode, 1), status),
		of("fopen fopen64", 2, isoIO, opens(1), path(0), made),
		of("freopen freopen64", 3, isoIO, opens(1), path(0), func(e *c.Entry) {
			a := c.Arg(2)
			e.Summary.NResults, e.Summary.Complete = 1, true
			e.Summary.Results = []c.Result{{Slot: 0, Alias: &a, Nil: c.NilMaybe}}
		}),
		of("tmpfile", 0, isoIO, write(file), made),
		// the template is written over with the name chosen
		of("mkstemp mkostemp mkstemps mkostemps", 1, posix, write(file), path(0), fills(0), more, status),
		of("mkdtemp", 1, posix, write(file), path(0), fills(0), gives(0)),

		of("stat stat64 lstat lstat64", 2, posix, read(file), path(0), fills(1), status),
		of("fstatat fstatat64", 4, posix, read(file), path(1), fills(2), status),
		of("fstat fstat64", 2, posix, read(file), fills(1), status),
		of("statx", 5, linux, read(file), path(1), fills(4), status),
		of("statfs statfs64 statvfs statvfs64", 2, posix, read(file), path(0), fills(1), status),
		of("fstatfs fstatfs64 fstatvfs fstatvfs64", 2, posix, read(file), fills(1), status),
		of("access eaccess euidaccess", 2, posix, read(file), path(0), status),
		of("faccessat", 4, posix, read(file), path(1), status),
		of("pathconf", 2, posix, read(file), path(0), status),
		of("getxattr lgetxattr", 4, linux, read(file), path(0), brings(model.InputFile, 2), status),

		of("unlink rmdir remove", 1, posix, write(file), path(0), status),
		of("unlinkat", 3, posix, write(file), path(1), status),
		of("rename link symlink", 2, posix, write(file), path(0, 1), status),
		of("renameat", 4, posix, write(file), path(1, 3), status),
		of("renameat2 linkat", 5, posix, write(file), path(1, 3), status),
		of("symlinkat", 3, posix, write(file), path(0, 2), status),
		of("mkdir mkfifo", 2, posix, write(file), path(0), operand(model.EffectMode, 1), status),
		of("mkdirat mkfifoat", 3, posix, write(file), path(1), operand(model.EffectMode, 2), status),
		of("mknod", 3, posix, write(file), path(0), operand(model.EffectMode, 1), status),
		of("chmod lchmod", 2, posix, write(file), path(0), operand(model.EffectMode, 1), status),
		of("fchmodat", 4, posix, write(file), path(1), operand(model.EffectMode, 2), status),
		of("fchmod", 2, posix, write(file), operand(model.EffectMode, 1), status),
		of("chown lchown", 3, posix, write(file), path(0), status),
		of("fchownat", 5, posix, write(file), path(1), status),
		of("fchown", 3, posix, write(file), status),
		of("truncate truncate64", 2, posix, write(file), path(0), status),
		of("ftruncate ftruncate64", 2, posix, write(file), status),
		of("utime utimes", 2, posix, write(file), path(0), status),
		of("utimensat", 4, posix, write(file), path(1), status),
		of("futimens futimes", 2, posix, write(file), status),
		of("fallocate fallocate64", 4, linux, write(file), status),
		of("posix_fallocate posix_fallocate64", 3, posix, write(file), status),
		of("fsync fdatasync syncfs", 1, posix, write(file), status),
		of("sync_file_range", 4, linux, write(file), status),
		of("copy_file_range", 6, linux, write(file), status),
		of("sync", 0, posix, write(file), nothing),
		of("flock", 2, linux, has(file), status),
		of("lockf", 3, posix, has(file), status),
		of("chdir chroot", 1, posix, has(file), path(0), status),
		of("fchdir", 1, posix, has(file), status),

		of("readlink", 3, posix, read(file), path(0), brings(model.InputFile, 1), status),
		of("readlinkat", 4, posix, read(file), path(1), brings(model.InputFile, 2), status),
		// the path with its links followed, written where the second argument points, or into memory that is made for it
		of("realpath", 2, posix, read(file), path(0), goes(c.Res(0), 0), goes(under(1), 0), answers(model.InputFile), brings(model.InputFile, 1), partial),

		of("opendir", 1, posix, read(file), path(0), made),
		of("fdopendir", 1, posix, read(file), made),
		// the names of a directory's files are what the file system holds
		of("readdir readdir64", 1, posix, read(file), answers(model.InputFile), partial),
		of("scandir scandir64", 4, posix, read(file), path(0), partial),
		of("glob glob64", 4, posix, read(file), operand(model.EffectPattern, 0), fills(3), partial),
		// a function given is called for each file below the path, with the file's path and what stat says of it
		of("ftw ftw64", 3, posix, read(file), path(0), eachFile(2)),
		of("nftw nftw64", 4, posix, read(file), path(0), eachFile(3)),

		// only of what can be gone to and fro in: a file, or a device like one
		of("pread pread64", 4, posix, read(file), brings(model.InputFile, 1), answers(model.InputFile)),
		of("preadv preadv2", 4, linux, read(file), answers(model.InputFile), partial),
		of("pwrite pwrite64", 4, posix, write(file), operand(model.EffectData, 1), status),
		of("pwritev pwritev2", 4, linux, write(file), operand(model.EffectData, 1), status),
	)
}

// eachFile is a walk of params parameters, whose second is the function called.
func eachFile(params int) says {
	return func(e *c.Entry) {
		e.Summary.NResults = 1
		of := []c.Passed{{Kind: c.PassExternal, Source: model.InputFile}, c.Made(), c.Made()}
		if params == 3 {
			of = append(of, c.Made())
		}
		e.Summary.Callbacks = []c.Callback{{Function: c.Arg(1), When: c.WhenEach, Params: of}}
	}
}

// standardStreams are, as the common C libraries name them, the streams a program is started with.
var standardStreams = []string{pkg + ".stdin", pkg + ".stdout", pkg + ".stderr", pkg + ".__stdinp", pkg + ".__stdoutp", pkg + ".__stderrp"}

// streams are the functions that read and write a FILE. It stands for a file, but where the call names one of the standard streams: what is
// written to those is output, and what is read from them standard input. The library reads and writes both alike, so what is read may come
// from either.
func streams() []c.Entry {
	named := func(at uint8, then ...model.LabelKind) says {
		return func(e *c.Entry) {
			e.Where = &c.LabelsWhere{At: c.Arg(at), Variables: standardStreams, Labels: then}
		}
	}
	in := func(at uint8) says {
		return func(e *c.Entry) { read(file)(e); named(at)(e) }
	}
	out := func(at uint8) says {
		return func(e *c.Entry) { write(file)(e); named(at, model.LabelLog)(e) }
	}
	from := func(at ...uint8) says {
		return func(e *c.Entry) { brings(model.InputFile, at...)(e); brings(model.InputStdin, at...)(e) }
	}
	gets := func(e *c.Entry) { answers(model.InputFile)(e); answers(model.InputStdin)(e) }
	data := func(at uint8) says { return operand(model.EffectData, at) }
	var all []c.Entry
	for _, es := range [][]c.Entry{
		of("fread fread_unlocked", 4, isoIO, in(3), from(0), gets),
		of("fgets", 3, isoIO, in(2), from(0), gives(0)),
		of("fgetc getc getc_unlocked fgetc_unlocked", 1, isoIO, in(0), gets),
		of("fscanf", 3, isoIO, in(0), from(2), more, status),
		of("getline", 3, posix, in(2), gets, partial), // the line is behind the pointer its first argument points at
		of("getdelim", 4, posix, in(3), gets, partial),
		of("fwrite fwrite_unlocked", 4, isoIO, out(3), data(0), status),
		of("fputs fputs_unlocked", 2, isoIO, out(1), data(0), status),
		of("fputc putc putc_unlocked fputc_unlocked", 2, isoIO, out(1), data(0), status),
		of("fprintf", 3, isoIO, out(0), operand(model.EffectFormat, 1), more, status),
		of("vfprintf", 3, isoIO, out(0), operand(model.EffectFormat, 1), status),
		of("fflush fflush_unlocked", 1, isoIO, out(0), status),
		// closing one writes what is still held of it, where it was open to be written
		of("fclose", 1, isoIO, has(file), named(0, model.LabelLog), status),
		// the standard streams by their own functions
		of("printf", 2, isoIO, has(model.LabelLog), operand(model.EffectFormat, 0), more, status),
		of("vprintf", 2, isoIO, has(model.LabelLog), operand(model.EffectFormat, 0), status),
		of("puts putchar putchar_unlocked", 1, isoIO, has(model.LabelLog), data(0), status),
		of("perror", 1, isoIO, has(model.LabelLog), data(0), nothing),
		of("syslog", 3, posix, has(model.LabelLog), operand(model.EffectFormat, 1), more, nothing),
		of("vsyslog", 3, posix, has(model.LabelLog), operand(model.EffectFormat, 1), nothing),
		of("getchar getchar_unlocked", 0, isoIO, answers(model.InputStdin)),
		of("gets", 1, isoIO, brings(model.InputStdin, 0), gives(0)),
		of("scanf", 2, isoIO, brings(model.InputStdin, 1), more, status),
		of("getpass", 1, linux, answers(model.InputStdin)),
	} {
		all = append(all, es...)
	}
	return all
}
