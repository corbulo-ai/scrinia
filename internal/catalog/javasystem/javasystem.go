// Package javasystem is the catalogue of what the JDK does beyond the program: files and programs that are started. A rule states
// the effect of a call, which way it goes, and which argument is the path, the program, its arguments or the data; and, for File,
// Path and the entries of an archive, what the value they give is made of.
//
// A method is named with its erased parameter types, each overload its own (package javastd). jdk21.txt are the public methods of
// the classes described here, as javap of OpenJDK 21 prints them; a rule names a method, and its overloads' parameter types say
// which argument is what. Read at the Java SE 21 API documentation of java.nio.file, java.io, java.util.zip, java.util.jar,
// java.nio.channels, java.lang.ProcessBuilder and java.lang.Runtime.
package javasystem

import (
	_ "embed"
	"fmt"
	"slices"
	"strings"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

//go:embed jdk21.txt
var listed string

// Package is the catalogue package.
var Package = &c.Package{ID: 372, Name: "javasystem", Entries: entries()}

const source = "Java SE 21 API: java.nio.file, java.io, java.util.zip, java.util.jar, java.nio.channels, java.lang.ProcessBuilder, java.lang.Runtime"

// made is the name of a constructor.
const made = "<init>"

// overloads are the parameter types of each method of class named name.
func overloads(class, name string) [][]string {
	var out [][]string
	for _, l := range strings.Split(listed, "\n") {
		rest, ok := strings.CutPrefix(l, class+" "+name+"(")
		if !ok {
			continue
		}
		in := strings.TrimSuffix(rest, ")")
		if in == "" {
			out = append(out, nil)
			continue
		}
		out = append(out, strings.Split(in, ","))
	}
	if len(out) == 0 {
		panic(fmt.Sprintf("javasystem: the JDK has no %s.%s", class, name))
	}
	return out
}

// says gives the roles of a call with parameter types in; nil where an overload is another thing (a PrintWriter over a stream).
type says func(in []string) []c.OperandRole

const (
	text  = "java.lang.String"
	file  = "java.io.File"
	path  = "java.nio.file.Path"
	bytes = "byte[]"
)

// data are the parameter types of what is written.
var data = []string{bytes, "java.lang.Iterable", "java.lang.CharSequence", "java.io.InputStream"}

func arg(r model.EffectRole, i int) c.OperandRole { return c.OperandRole{Role: r, At: c.Arg(uint8(i))} }

// named: every Path is a path, and what is written the data (Files).
func named(in []string) []c.OperandRole {
	var out []c.OperandRole
	for i, t := range in {
		switch {
		case t == path:
			out = append(out, arg(model.EffectPath, i))
		case slices.Contains(data, t):
			out = append(out, arg(model.EffectData, i))
		}
	}
	return out
}

// opened: the first parameter is the file, where it is one or names one.
func opened(in []string) []c.OperandRole {
	if len(in) == 0 || in[0] != text && in[0] != file && in[0] != path {
		return nil
	}
	return []c.OperandRole{arg(model.EffectPath, 0)}
}

// kept is opened for a class whose text is no path (Scanner reads the text itself).
func kept(in []string) []c.OperandRole {
	if len(in) > 0 && in[0] == text {
		return nil
	}
	return opened(in)
}

// own: the receiver is the path, and a File it is given another.
func own(in []string) []c.OperandRole {
	out := []c.OperandRole{{Role: model.EffectPath, At: c.Recv()}}
	for i, t := range in {
		if t == file {
			out = append(out, arg(model.EffectPath, i))
		}
	}
	return out
}

// inFolder: a File it is given is the folder.
func inFolder(in []string) []c.OperandRole { return own(in)[1:] }

func none([]string) []c.OperandRole { return nil }

// written: the first argument is the data.
func written(in []string) []c.OperandRole {
	if len(in) == 0 {
		return nil
	}
	return []c.OperandRole{arg(model.EffectData, 0)}
}

// command: the program and its arguments in one list, or in one text that is split at its spaces (Runtime.exec: a StringTokenizer);
// no shell reads them.
func command([]string) []c.OperandRole {
	return []c.OperandRole{arg(model.EffectCommand, 0), arg(model.EffectCommandArg, 0)}
}

var (
	reads  = []c.Access{c.Read(model.LabelFile)}
	writes = []c.Access{c.Write(model.LabelFile)}
)

// rules gathers the entries.
type rules []c.Entry

// add states label of the methods names of class. always: an overload with no role has the effect too; else it is another thing and
// has none. from: what the result comes from (0: not said).
func (rs *rules) add(label model.LabelKind, access []c.Access, class string, roles says, always bool, from model.InputSource, names ...string) {
	for _, name := range names {
		for _, in := range overloads(class, name) {
			of := roles(in)
			if of == nil && !always {
				continue
			}
			e := c.Entry{Labels: []model.LabelKind{label}, Access: access, Roles: of, Source: source}
			if from != model.InputInvalid {
				e.Summary = &c.Summary{Params: uint8(len(in)), NResults: 1, Panics: true, Results: []c.Result{{Slot: 0, Nil: c.NilMaybe}},
					Externals: []c.External{{To: c.Res(0), Source: from}, {To: c.Res(0).Elem(), Source: from}}}
			}
			*rs = append(*rs, c.Rule(callee(class, name, in), e))
		}
	}
}

func callee(class, name string, in []string) c.Callee {
	at := strings.LastIndexByte(class, '.')
	return c.M("java:"+class[:at], class[at+1:], name+"("+strings.Join(in, ",")+")")
}

func entries() []c.Entry {
	var rs rules
	rs.files()
	rs.streams()
	rs.archives()
	rs.programs()
	rs.loaders()
	rs.values()
	return rs
}

const (
	label   = model.LabelFile
	nothing = model.InputInvalid
	content = model.InputFile
)

func (rs *rules) files() {
	const files, of, paths = "java.nio.file.Files", "java.io.File", "java.nio.file.Path"
	rs.add(label, reads, files, named, true, content, "readAllBytes", "readString", "readAllLines", "readSymbolicLink", "lines", "list", "walk", "find")
	rs.add(label, reads, files, named, true, nothing, "newInputStream", "newBufferedReader", "newDirectoryStream", "walkFileTree", "getFileStore", "isSameFile",
		"mismatch", "isHidden", "probeContentType", "getFileAttributeView", "readAttributes", "getAttribute", "getPosixFilePermissions", "getOwner", "isSymbolicLink",
		"isDirectory", "isRegularFile", "getLastModifiedTime", "size", "exists", "notExists", "isReadable", "isWritable", "isExecutable")
	rs.add(label, writes, files, named, true, nothing, "newOutputStream", "newBufferedWriter", "createFile", "createDirectory", "createDirectories", "createTempFile",
		"createTempDirectory", "createSymbolicLink", "createLink", "delete", "deleteIfExists", "copy", "move", "setAttribute", "setPosixFilePermissions", "setOwner",
		"setLastModifiedTime", "write", "writeString")
	rs.add(label, nil, files, named, true, nothing, "newByteChannel") // the options say which way
	rs.add(label, reads, paths, func([]string) []c.OperandRole { return own(nil) }, true, nothing, "toRealPath", "register")

	rs.add(label, reads, of, own, true, content, "list", "listFiles")
	rs.add(label, reads, of, own, true, nothing, "canRead", "canWrite", "canExecute", "exists", "isDirectory", "isFile", "isHidden", "lastModified", "length",
		"getTotalSpace", "getFreeSpace", "getUsableSpace", "getCanonicalPath", "getCanonicalFile")
	rs.add(label, writes, of, own, true, nothing, "createNewFile", "delete", "deleteOnExit", "mkdir", "mkdirs", "renameTo", "setLastModified", "setReadOnly",
		"setWritable", "setReadable", "setExecutable")
	rs.add(label, writes, of, inFolder, true, nothing, "createTempFile")
	rs.add(label, reads, of, none, true, nothing, "listRoots")
}

// streams are the classes that open a file by its name, and what is read and written through them.
func (rs *rules) streams() {
	for class, access := range map[string][]c.Access{"java.io.FileInputStream": reads, "java.io.FileReader": reads, "java.io.FileOutputStream": writes,
		"java.io.FileWriter": writes, "java.io.PrintWriter": writes, "java.io.PrintStream": writes, "java.util.Formatter": writes} {
		rs.add(label, access, class, opened, false, nothing, made)
	}
	rs.add(label, reads, "java.util.Scanner", kept, false, nothing, made)
	rs.add(label, nil, "java.io.RandomAccessFile", func(in []string) []c.OperandRole { return append(opened(in), arg(model.EffectMode, 1)) }, true, nothing, made)
	rs.add(label, reads, "java.io.FileInputStream", none, true, nothing, "read", "readAllBytes", "readNBytes", "transferTo")
	rs.add(label, writes, "java.io.FileOutputStream", written, true, nothing, "write")
	rs.add(label, writes, "java.io.FileDescriptor", none, true, nothing, "sync")
	rs.add(label, reads, "java.io.RandomAccessFile", none, true, nothing, "read", "readFully", "readLine", "readUTF", "readInt", "readLong", "readByte", "readBoolean",
		"readChar", "readDouble", "readFloat", "readShort", "readUnsignedByte", "readUnsignedShort", "length")
	rs.add(label, writes, "java.io.RandomAccessFile", written, true, nothing, "write", "writeBytes", "writeChars", "writeUTF", "writeInt", "writeLong", "writeByte",
		"writeBoolean", "writeChar", "writeDouble", "writeFloat", "writeShort", "setLength")
	for _, class := range []string{"java.nio.channels.FileChannel", "java.nio.channels.AsynchronousFileChannel"} {
		rs.add(label, nil, class, opened, true, nothing, "open")
		rs.add(label, reads, class, none, true, nothing, "read", "size")
		rs.add(label, writes, class, written, true, nothing, "write")
		rs.add(label, writes, class, none, true, nothing, "truncate", "force")
		rs.add(label, nil, class, none, true, nothing, "lock", "tryLock")
	}
	rs.add(label, reads, "java.nio.channels.FileChannel", none, true, nothing, "transferTo")
	rs.add(label, writes, "java.nio.channels.FileChannel", none, true, nothing, "transferFrom")
	rs.add(label, nil, "java.nio.channels.FileChannel", none, true, nothing, "map")
}

// archives: what an archive holds, the names of its entries too, is from outside the program.
func (rs *rules) archives() {
	for _, class := range []string{"java.util.zip.ZipFile", "java.util.jar.JarFile"} {
		rs.add(label, reads, class, opened, true, nothing, made)
		rs.add(label, reads, class, none, true, content, "getEntry", "getInputStream", "entries", "stream")
	}
	rs.add(label, reads, "java.util.jar.JarFile", none, true, content, "getJarEntry", "getManifest", "versionedStream")
	// the stream below may be of a file, of the network or of the program's own bytes: an entry has no effect of its own
	for class, names := range map[string][]string{"java.util.zip.ZipInputStream": {"getNextEntry"}, "java.util.jar.JarInputStream": {"getNextEntry", "getNextJarEntry"}} {
		for _, name := range names {
			*rs = append(*rs, c.Rule(callee(class, name, nil), c.Entry{Source: source, Summary: &c.Summary{NResults: 1, Panics: true,
				Results: []c.Result{{Slot: 0, Nil: c.NilMaybe}}, Externals: []c.External{{To: c.Res(0), Source: content}, {To: c.Res(0).Elem(), Source: content}}}}))
		}
	}
}

// programs: a ProcessBuilder is given the program and its arguments before it is started, and the rule of each says what it is given.
func (rs *rules) programs() {
	const starts, builder = model.LabelProcExec, "java.lang.ProcessBuilder"
	given := func(in []string) []c.OperandRole {
		if len(in) == 0 {
			return nil // command() gives the list back
		}
		return command(in)
	}
	rs.add(starts, nil, builder, given, false, nothing, made, "command")
	rs.add(starts, nil, builder, none, true, nothing, "start", "startPipeline")
	rs.add(starts, nil, "java.lang.Runtime", command, true, nothing, "exec")
}

// loaders find a class by its name and run its static initialiser (java.lang.Class.forName), or load it to be run (ClassLoader.loadClass). A name
// that is a fixed text is the program's own.
func (rs *rules) loaders() {
	for _, l := range []struct {
		class, name string
		in          []string
	}{{"java.lang.Class", "forName", []string{"java.lang.String"}}, {"java.lang.Class", "forName", []string{"java.lang.String", "boolean", "java.lang.ClassLoader"}},
		{"java.lang.ClassLoader", "loadClass", []string{"java.lang.String"}}} {
		*rs = append(*rs, c.Rule(callee(l.class, l.name, l.in), c.Entry{Labels: []model.LabelKind{model.LabelProcExec}, Roles: []c.OperandRole{arg(model.EffectModule, 0)},
			Where: &c.LabelsWhere{At: c.Arg(0), Fixed: true}, Source: "Java SE 21 API: java.lang.Class, java.lang.ClassLoader"}))
	}
}

// values are the calls that make a path, a name or a file of others: the value comes from what they are given.
func (rs *rules) values() {
	add := func(class string, whole bool, names ...string) {
		for _, name := range names {
			for _, in := range overloads(class, name) {
				sum := &c.Summary{Params: uint8(len(in)), Complete: whole, Panics: true}
				to := c.Recv()
				if name != made {
					sum.NResults, sum.Results, to = 1, []c.Result{{Slot: 0, Nil: c.NilMaybe}}, c.Res(0)
				}
				if name != made && name != "of" && name != "get" { // those are called on no object
					sum.Flows = append(sum.Flows, c.Flow{From: c.Recv(), To: to, How: c.HowDerived})
				}
				for i, t := range in {
					from := c.Arg(uint8(i))
					if strings.HasSuffix(t, "[]") {
						from = from.Elem()
					}
					sum.Flows = append(sum.Flows, c.Flow{From: from, To: to, How: c.HowDerived})
				}
				*rs = append(*rs, c.Rule(callee(class, name, in), c.Entry{Summary: sum, Source: source}))
			}
		}
	}
	add("java.nio.file.Paths", true, "get")
	add("java.nio.file.FileSystem", true, "getPath")
	add("java.nio.file.Path", true, "of", "getFileName", "getParent", "getName", "subpath", "normalize", "resolve", "resolveSibling", "relativize", "toFile", "toString", "toUri")
	// of the working directory too, or of the links on the way
	add("java.nio.file.Path", false, "toAbsolutePath", "toRealPath")
	add("java.io.File", true, made, "getName", "getParent", "getParentFile", "getPath", "toPath", "toString", "toURI")
	add("java.io.File", false, "getAbsolutePath", "getAbsoluteFile", "getCanonicalPath", "getCanonicalFile")
	add("java.util.zip.ZipEntry", true, "getName", "toString")
}
