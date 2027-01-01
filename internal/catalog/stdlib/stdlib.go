// Package stdlib says of which code outside a program no rule is needed to know what a call into it reaches: what a language brings along,
// its own functions and its standard library (Declares, and Reaches for the parts of it that store, send, write files or start programs),
// and libraries that were read for it (Plain).
package stdlib

import (
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Python are the top-level names of the standard library (CPython 3.10's sys.stdlib_module_names, without its
// private modules, and tomllib of 3.11): what an import of one names wherever no package of the repository has it.
var Python = func() map[string]bool {
	out := map[string]bool{}
	for _, n := range strings.Fields(`
__future__ _thread abc aifc antigravity argparse array ast asynchat asyncio asyncore atexit audioop base64
bdb binascii binhex bisect builtins bz2 cProfile calendar cgi cgitb chunk cmath cmd code codecs codeop
collections colorsys compileall concurrent configparser contextlib contextvars copy copyreg crypt csv ctypes
curses dataclasses datetime dbm decimal difflib dis distutils doctest email encodings ensurepip enum errno
faulthandler fcntl filecmp fileinput fnmatch fractions ftplib functools gc genericpath getopt getpass
gettext glob graphlib grp gzip hashlib heapq hmac html http idlelib imaplib imghdr imp importlib inspect io
ipaddress itertools json keyword lib2to3 linecache locale logging lzma mailbox mailcap marshal math
mimetypes mmap modulefinder msilib msvcrt multiprocessing netrc nis nntplib nt ntpath nturl2path numbers
opcode operator optparse os ossaudiodev pathlib pdb pickle pickletools pipes pkgutil platform plistlib
poplib posix posixpath pprint profile pstats pty pwd py_compile pyclbr pydoc pydoc_data pyexpat queue quopri
random re readline reprlib resource rlcompleter runpy sched secrets select selectors shelve shlex shutil
signal site smtpd smtplib sndhdr socket socketserver spwd sqlite3 sre_compile sre_constants sre_parse ssl
stat statistics string stringprep struct subprocess sunau symtable sys sysconfig syslog tabnanny tarfile
telnetlib tempfile termios textwrap this threading time timeit tkinter token tokenize tomllib trace
traceback tracemalloc tty turtle turtledemo types typing unicodedata unittest urllib uu uuid venv warnings
wave weakref webbrowser winreg winsound wsgiref xdrlib xml xmlrpc zipapp zipfile zipimport zlib zoneinfo`) {
		out[n] = true
	}
	return out
}()

// rubyCore are the classes and modules that Ruby has before a file is required (internal/lang/ruby/core.txt), and rubyLibrary those of the
// libraries that come with it (3.4's lib and ext, and its bundled gems but the test runners). A gem's are named in the same way, so what is
// not listed is a gem's.
var (
	rubyCore = set(`
ArgumentError Array BasicObject Binding Class ClosedQueueError Comparable Complex ConditionVariable Data Dir EOFError Encoding EncodingError
Enumerable Enumerator Errno Exception FalseClass Fiber FiberError File FileTest Float FloatDomainError FrozenError GC Hash IO IOError
IndexError Integer Interrupt Kernel KeyError LoadError LocalJumpError Marshal MatchData Math Method Module Mutex NameError NilClass
NoMatchingPatternError NoMatchingPatternKeyError NoMemoryError NoMethodError NotImplementedError Numeric Object ObjectSpace Proc Process
Queue Ractor Random Range RangeError Rational Refinement Regexp RegexpError RubyVM RuntimeError ScriptError SecurityError Set Signal
SignalException SizedQueue StandardError StopIteration String Struct Symbol SyntaxError SystemCallError SystemExit SystemStackError Thread
ThreadError ThreadGroup Time TracePoint TrueClass TypeError UnboundMethod UncaughtThrowError UnicodeNormalize Warning ZeroDivisionError
ARGF ARGV ENV`)
	rubyLibrary = set(`
Addrinfo Base64 BasicSocket Benchmark BigDecimal BigMath Bundler CGI CSV Coverage DBM DRb Date DateTime Delegator DidYouMean Digest ERB Etc
Fcntl Fiddle FileUtils Find Forwardable GDBM Gem Getoptlong GetoptLong IPAddr IPSocket IRB JSON Logger MakeMakefile Matrix Monitor
MonitorMixin Net NKF Nkf ObjectSpace Observable Open3 OpenSSL OpenStruct OptionParser PP PStore PTY Pathname PrettyPrint Prime Prism Psych
RDoc Racc Readline Reline Resolv Rinda Ripper RubyLex SDBM SecureRandom Shellwords SimpleDelegator SingleForwardable Singleton Socket
SocketError StringIO StringScanner Syslog TCPServer TCPSocket TSort Tempfile Timeout UDPSocket UNIXServer UNIXSocket URI UnicodeNormalize
Vector WIN32OLE WeakRef YAML Zlib`)
)

func set(names string) map[string]bool {
	out := map[string]bool{}
	for _, n := range strings.Fields(names) {
		out[n] = true
	}
	return out
}

// part is a part of a standard library that does more than compute, by how the names of its functions begin.
type part struct {
	name    string
	reaches []model.LabelKind
}

var (
	stored   = []model.LabelKind{model.LabelStore}
	sends    = []model.LabelKind{model.LabelNetwork}
	files    = []model.LabelKind{model.LabelFile}
	starts   = []model.LabelKind{model.LabelProcExec}
	anything = []model.LabelKind{model.LabelNetwork, model.LabelFile, model.LabelProcExec}
)

// parts are the parts of standard libraries that store, send, work on files or start programs. A function of them that a rule describes is
// known by the rule. Of Go and JavaScript the rules state it function by function: they have none here. C's functions are cLibrary. Of Rust
// there are its files, and its writer and reader, which may be of a file or of a connection.
var parts = []part{
	{"py:sqlite3.", stored}, {"py:dbm.", stored}, {"py:shelve.", stored},
	{"py:smtplib.", sends}, {"py:urllib.request.", sends}, {"py:urllib.robotparser.", sends}, {"py:http.client.", sends}, {"py:http.server.", sends},
	{"py:ftplib.", sends}, {"py:poplib.", sends}, {"py:imaplib.", sends}, {"py:nntplib.", sends}, {"py:telnetlib.", sends}, {"py:smtpd.", sends},
	{"py:socket.", sends}, {"py:socketserver.", sends}, {"py:ssl.", sends}, {"py:asyncore.", sends}, {"py:asynchat.", sends}, {"py:xmlrpc.", sends},
	{"py:wsgiref.", sends}, {"py:webbrowser.", starts}, {"py:logging.handlers.", []model.LabelKind{model.LabelNetwork, model.LabelFile}},
	{"py:asyncio.open_connection", sends}, {"py:asyncio.start_server", sends}, {"py:asyncio.open_unix_connection", sends},
	{"py:asyncio.start_unix_server", sends}, {"py:asyncio.create_subprocess_", starts}, {"py:subprocess.", starts}, {"py:pty.", starts},
	{"py:asyncio.AbstractEventLoop.create_task", nil}, {"py:asyncio.BaseEventLoop.create_task", nil}, {"py:asyncio.AbstractEventLoop.create_future", nil},
	{"py:asyncio.BaseEventLoop.create_future", nil}, {"py:asyncio.AbstractEventLoop.create_", sends}, {"py:asyncio.BaseEventLoop.create_", sends}, {"py:asyncio.AbstractEventLoop.sock_", sends},
	{"py:asyncio.BaseEventLoop.sock_", sends}, {"py:asyncio.AbstractEventLoop.subprocess_", starts}, {"py:asyncio.BaseEventLoop.subprocess_", starts},
	{"py:asyncio.StreamReader.", sends}, {"py:asyncio.StreamWriter.", sends}, {"py:logging.config.listen", sends}, {"py:xml.sax.", []model.LabelKind{model.LabelNetwork, model.LabelFile}},
	{"py:venv.", starts}, {"py:ensurepip.", starts}, {"py:ctypes.", []model.LabelKind{model.LabelStore, model.LabelNetwork, model.LabelFile, model.LabelProcExec}},
	{"py:multiprocessing.", []model.LabelKind{model.LabelNetwork, model.LabelProcExec}}, {"py:concurrent.futures.ProcessPoolExecutor", starts},
	{"py:os.system", starts}, {"py:os.popen", starts}, {"py:os.exec", starts}, {"py:os.spawn", starts}, {"py:os.posix_spawn", starts}, {"py:os.startfile", starts},
	{"py:os.path.", nil}, {"py:os.getpid", nil}, {"py:os.getenv", nil}, {"py:os.environ", nil}, {"py:os.", files},
	{"py:builtins.open", files}, {"py:io.open", files}, {"py:codecs.open", files}, {"py:shutil.", files}, {"py:pathlib.", files}, {"py:tempfile.", files},
	{"py:glob.", files}, {"py:fileinput.", files}, {"py:linecache.", files}, {"py:zipfile.", files}, {"py:tarfile.", files}, {"py:gzip.", files},
	{"py:bz2.", files}, {"py:lzma.", files}, {"py:mmap.", files}, {"py:mailbox.", files}, {"py:filecmp.", files},

	{"java:java.sql.", stored}, {"java:java.util.prefs.", stored},
	{"java:java.net.URI.", nil}, {"java:java.net.URLEncoder.", nil}, {"java:java.net.URLDecoder.", nil}, {"java:java.net.", sends}, {"java:java.rmi.", sends},
	{"java:java.nio.file.Path.", nil}, {"java:java.nio.file.Paths.", nil}, {"java:java.nio.file.attribute.", nil}, {"java:java.nio.file.PathMatcher.", nil},
	{"java:java.nio.file.FileSystem.", nil}, {"java:java.nio.file.FileSystems.getDefault", nil}, {"java:java.nio.file.DirectoryStream.", nil},
	{"java:java.nio.channels.FileLock.", nil}, {"java:java.util.zip.Checksum.", nil}, {"java:java.io.FileDescriptor.", nil},
	{"java:java.util.zip.ZipEntry.", nil}, {"java:java.util.jar.JarEntry.", nil}, {"java:java.util.jar.Attributes", nil}, {"java:java.util.zip.CRC32", nil},
	{"java:java.io.IOException.", nil}, {"java:java.io.UncheckedIOException.", nil}, {"java:java.io.FileNotFoundException.", nil}, {"java:java.io.EOFException.", nil},
	{"java:java.nio.file.NoSuchFileException.", nil}, {"java:java.nio.file.FileAlreadyExistsException.", nil}, {"java:java.nio.file.InvalidPathException.", nil},
	{"java:java.nio.channels.", []model.LabelKind{model.LabelNetwork, model.LabelFile}},
	{"java:java.io.String", nil}, {"java:java.io.ByteArray", nil}, {"java:java.io.CharArray", nil}, {"java:java.io.", []model.LabelKind{model.LabelNetwork, model.LabelFile}},
	{"java:java.nio.file.", files}, {"java:java.util.zip.", files}, {"java:java.util.jar.", files},
	{"java:java.lang.Runtime.exec", starts}, {"java:java.lang.ProcessBuilder.", starts},

	{"std.fs::Metadata.", nil}, {"std.fs::FileType.", nil}, {"std.fs::Permissions.", nil}, {"std.fs::OpenOptions.", nil}, {"std.fs::FileTimes.", nil},
	{"std.fs::File.options", nil}, {"std.fs::File.try_clone", nil},
	{"std.fs::DirEntry.path", nil}, {"std.fs::DirEntry.file_name", nil}, {"std.fs::DirBuilder.new", nil}, {"std.fs::DirBuilder.recursive", nil}, {"std.fs::", files},
	{"std.os::unix::fs::PermissionsExt", nil}, {"std.os::unix::fs::MetadataExt", nil}, {"std.os::unix::fs::OpenOptionsExt", nil},
	{"std.os::unix::fs::FileTypeExt", nil}, {"std.os::unix::fs::DirBuilderExt", nil}, {"std.os::unix::fs::", files},

	{"core.io::write::", []model.LabelKind{model.LabelNetwork, model.LabelFile}}, {"core.io::read::", []model.LabelKind{model.LabelNetwork, model.LabelFile}},

	// a file stream's constructor opens the file it is given, as its rule says, and none without one
	{"c++.std::basic_ofstream.basic_ofstream", nil}, {"c++.std::basic_ifstream.basic_ifstream", nil}, {"c++.std::basic_fstream.basic_fstream", nil},
	{"c++.std::filesystem::path.", nil}, {"c++.std::filesystem::directory_entry.path", nil}, {"c++.std::filesystem::operator", nil},
	{"c++.std::basic_ofstream", files}, {"c++.std::basic_ifstream", files}, {"c++.std::basic_fstream", files}, {"c++.std::basic_filebuf", files},
	{"c++.std::filesystem::", files},

	{"ruby.PStore", stored}, {"ruby.DBM", stored}, {"ruby.SDBM", stored}, {"ruby.GDBM", stored}, {"ruby.YAML::Store", stored}, {"ruby.YAML::DBM", stored},
	{"ruby.Net::", sends}, {"ruby.TCP", sends}, {"ruby.UDPSocket", sends}, {"ruby.UNIXS", sends}, {"ruby.Socket", sends}, {"ruby.BasicSocket", sends},
	{"ruby.IPSocket", sends}, {"ruby.OpenSSL::SSL", sends}, {"ruby.DRb", sends}, {"ruby.Rinda", sends}, {"ruby.Resolv", sends}, {"ruby.URI.open", sends},
	{"ruby.File", files}, {"ruby.Dir", files}, {"ruby.Pathname", files}, {"ruby.Tempfile", files}, {"ruby.Find", files}, {"ruby.CSV", files}, {"ruby.Zlib", files},
	{"ruby.Logger", files}, {"ruby.IO", anything}, {"ruby.Kernel.open", anything}, {"ruby.Kernel.system", starts}, {"ruby.Kernel.exec", starts},
	{"ruby.Kernel.spawn", starts}, {"ruby.Kernel.fork", starts}, {"ruby.Kernel.`", starts}, {"ruby.Process.spawn", starts}, {"ruby.Process.exec", starts},
	{"ruby.Process.fork", starts}, {"ruby.Open3", starts}, {"ruby.PTY", starts},
}

// plain are packages of libraries whose source was read, at the version given, for one thing: that nothing in them keeps data or reaches
// something that does. They import no package for files, sockets or databases but where a comment says what for. What they call is what they
// are handed, and that is the caller's. A name ends in "/" where all packages below it are meant.
var plain = []struct{ name, version string }{
	{"github.com/pkg/errors.", "v0.9.1"},
	{"google.golang.org/protobuf/", "v1.36.12"}, // os for the program's own checksum (internal/detrand) and for environment variables
	{"cel.dev/cel-go/", "v0.33.4"},              // net/netip to read addresses from text
	{"golang.org/x/text/", "v0.44.0"},           // files and the network only in the programs that generate its tables, os.Stdout in message
}

// Plain reports whether key is a function of a library that keeps no data and reaches nothing that does.
func Plain(key string) bool {
	for _, p := range plain {
		if strings.HasPrefix(key, p.name) {
			return true
		}
	}
	return false
}

// Declares reports whether the callee key, as the graph names it, is one that language or its standard library declares. The packages of Go
// and of JavaScript have rules of their own that say so (catalog.Standard): of them only Go's error is known here. The names of C have no
// package: its library's functions are known one by one (cLibrary).
func Declares(language, key string) bool {
	if module, ok := strings.CutPrefix(key, "py:"); ok {
		top, _, _ := strings.Cut(module, ".")
		return Python[top]
	}
	if language == "Ruby" {
		name, ok := rubyConstant(key)
		first, _, _ := strings.Cut(name, "::")
		first, _, _ = strings.Cut(first, ".")
		return ok && (rubyCore[first] || rubyLibrary[first])
	}
	if language == "C/C++" {
		if _, ok := inC(key); ok {
			return true
		}
	}
	begins := []string{"java:java.", "java:jdk.", "c++.std::"}
	switch language {
	case "Go":
		begins = append(begins, "error.")
	case "Rust":
		begins = append(begins, "core.", "alloc.", "std.", "proc_macro.")
	}
	for _, s := range begins {
		if strings.HasPrefix(key, s) {
			return true
		}
	}
	return false
}

// rubyConstant is the name of a Ruby method with its class as the source writes it: Net::HTTP.get for a class's own method, which the graph
// names ruby.#<Class:Net::HTTP>.get.
func rubyConstant(key string) (string, bool) {
	name, ok := strings.CutPrefix(key, "ruby.")
	if class, own := strings.CutPrefix(name, "#<Class:"); own {
		name = strings.Replace(class, ">", "", 1)
	}
	return name, ok
}

// computes are functions of the parts that only compute, or work on what the program has already: a path put together, a descriptor closed, a
// setting of a connection. Each by its whole name, in Ruby as rubyConstant writes it.
var computes = func() map[string]bool {
	out := map[string]bool{}
	for class, names := range map[string]string{
		"py:pathlib.":           `Path PurePath PosixPath PurePosixPath PureWindowsPath WindowsPath`,
		"py:pathlib.Path.":      `cwd home resolve absolute joinpath with_suffix with_name with_stem with_segments relative_to is_absolute is_relative_to as_posix as_uri match full_match expanduser`,
		"py:pathlib.PosixPath.": `cwd home resolve absolute joinpath with_suffix with_name with_stem with_segments relative_to is_absolute is_relative_to as_posix as_uri match full_match expanduser`,
		"py:pathlib.PurePath.":  `cwd home resolve absolute joinpath with_suffix with_name with_stem with_segments relative_to is_absolute is_relative_to as_posix as_uri match full_match expanduser`,
		"py:gzip.":              `compress decompress`, "py:bz2.": `compress decompress`, "py:lzma.": `compress decompress`, "py:shutil.": `ignore_patterns get_terminal_size`,
		"py:os.": `fspath fsencode fsdecode strerror cpu_count getuid geteuid getgid getegid getppid getpgid getsid getlogin getgroups urandom umask uname times
			nice close dup dup2 pipe isatty getloadavg sched_getaffinity sched_yield putenv unsetenv get_terminal_size wait waitpid WIFEXITED WEXITSTATUS WIFSIGNALED
			WTERMSIG getcwd kill killpg get_blocking set_blocking get_inheritable set_inheritable abort _exit setsid setuid setgid`,
		"py:tempfile.": `gettempdir gettempprefix SpooledTemporaryFile`, "py:subprocess.": `list2cmdline CompletedProcess CalledProcessError TimeoutExpired SubprocessError`, "py:glob.": `escape has_magic`,
		"py:socket.":        `socket gethostname inet_aton inet_ntoa inet_pton inet_ntop htons htonl ntohs ntohl setdefaulttimeout getdefaulttimeout if_nameindex`,
		"py:socket.socket.": `settimeout gettimeout setblocking setsockopt getsockopt close detach fileno getsockname getpeername shutdown __enter__ __exit__`,
		"py:ssl.":           `SSLContext create_default_context`, "py:urllib.request.": `Request build_opener install_opener pathname2url url2pathname ProxyHandler`,
		"py:zipfile.": `ZipInfo is_zipfile`, "py:zipfile.ZipFile.": `close getinfo __enter__ __exit__`, "py:tarfile.": `TarInfo`,
		"py:tarfile.TarFile.": `close __enter__ __exit__`, "py:subprocess.Popen.": `poll wait communicate __enter__ __exit__`,
		"py:asyncio.StreamReader.": `at_eof`, "py:asyncio.StreamWriter.": `close is_closing get_extra_info wait_closed`,
		"py:http.client.HTTPConnection.": `close set_debuglevel`, "py:http.client.HTTPSConnection.": `close set_debuglevel`,
		"java:java.io.File.":             `compareTo equals hashCode isAbsolute toURL`,
		"java:java.io.FileInputStream.":  `available close getChannel getFD skip`,
		"java:java.io.FileOutputStream.": `close getChannel getFD`,
		"java:java.io.RandomAccessFile.": `close getChannel getFD getFilePointer seek skipBytes`,
		"java:java.util.zip.ZipFile.":    `close getComment getName size`, "java:java.util.zip.ZipInputStream.": `<init> close closeEntry available`,
		"java:java.util.jar.JarFile.": `close getName size baseVersion runtimeVersion getVersion isMultiRelease`, "java:java.util.jar.JarInputStream.": `<init> close closeEntry`,
		"java:java.nio.channels.FileChannel.":             `close isOpen position`,
		"java:java.nio.channels.AsynchronousFileChannel.": `close isOpen`,
		"java:java.lang.ProcessBuilder.":                  `command directory environment inheritIO redirectError redirectErrorStream redirectInput redirectOutput`,
		"ruby.File.": `join basename dirname extname expand_path absolute_path absolute_path? split fnmatch fnmatch? path umask close close_read close_write closed?
			rewind seek pos tell pos= eof eof? binmode fileno flock sync sync= to_path lineno set_encoding external_encoding tty? isatty new`,
		"ruby.Tempfile.": `path close closed? length size rewind seek pos eof? binmode fileno flock sync= to_path`,
		"ruby.Pathname.": `new join + / parent dirname basename cleanpath sub sub_ext relative_path_from relative? absolute? root? to_s to_path extname expand_path
			ascend descend each_filename split == <=> hash inspect fnmatch fnmatch?`,
		"ruby.Dir.": `pwd getwd tmpdir home`, "ruby.Net::HTTP.": `new use_ssl= use_ssl? verify_mode= read_timeout= open_timeout= write_timeout= ssl_timeout=
			keep_alive_timeout= ca_file= cert= key= max_retries= set_debug_output finish started? address port proxy? min_version= max_version= ssl_version= version_1_2`,
		"ruby.Zlib.": `crc32 adler32`, "ruby.CSV.": `parse parse_line generate generate_line new headers rewind shift each`, "ruby.FileUtils.": `pwd getwd`,
		"ruby.Socket.": `gethostname pack_sockaddr_in sockaddr_in unpack_sockaddr_in setsockopt new`, "ruby.IO.": `pipe select isatty`,
		"ruby.File::": `SEPARATOR`, "ruby.OpenSSL::SSL::SSLContext.": `new`, "ruby.Process.": `wait wait2 waitpid waitpid2 detach`,
	} {
		for _, n := range strings.Fields(names) {
			out[class+n] = true
		}
	}
	return out
}()

// requests are Ruby's classes of a request and of an answer, which send nothing by themselves (Net::HTTP::Get.new, Net::HTTPSuccess).
var requests = []string{"ruby.Net::HTTP::", "ruby.Net::HTTPResponse", "ruby.Net::HTTPOK", "ruby.Net::HTTPSuccess", "ruby.Net::HTTPRedirection", "ruby.Net::OpenTimeout",
	"ruby.Net::ReadTimeout"}

// Reaches is what a function of a language's standard library (Declares) may do beyond the program, of storing, sending, working on files
// and starting programs: nothing for one that computes.
func Reaches(key string) []model.LabelKind {
	if name, ok := rubyConstant(key); ok {
		key = "ruby." + name
	}
	if reaches, ok := inC(key); ok {
		return reaches
	}
	name, _, _ := strings.Cut(key, "(")
	if computes[name] || slices.ContainsFunc(requests, func(r string) bool { return strings.HasPrefix(key, r) }) {
		return nil
	}
	for _, p := range parts { // the first that fits: one that computes stands before the part it is in
		if strings.HasPrefix(key, p.name) {
			return p.reaches
		}
	}
	return nil
}

// anyObjects are, by language, the methods that library code calls on objects of which it knows nothing else: to compare them, to order them, to
// keep them in a table, to write them, to go through them, to end them.
var anyObjects = map[string][]string{
	"Java":                  {"equals", "hashCode", "toString", "compareTo", "close", "iterator", "finalize"},
	"Go":                    {"String", "Error", "Format", "GoString", "MarshalJSON", "UnmarshalJSON", "MarshalText", "UnmarshalText", "Scan", "Value", "Close", "Read", "Write", "Len", "Less", "Swap"},
	"Python":                {"__eq__", "__ne__", "__hash__", "__str__", "__repr__", "__format__", "__bytes__", "__lt__", "__le__", "__gt__", "__ge__", "__bool__", "__len__", "__iter__", "__next__", "__contains__", "__getitem__", "__call__", "__enter__", "__exit__", "__del__"},
	"Ruby":                  {"==", "eql?", "equal?", "===", "hash", "<=>", "to_s", "to_str", "inspect", "to_a", "to_ary", "to_h", "to_json", "as_json", "each", "call", "to_proc", "coerce"},
	"TypeScript/JavaScript": {"toString", "valueOf", "toJSON", "then", "next"},
	"Rust":                  {"eq", "ne", "hash", "cmp", "partial_cmp", "fmt", "drop", "deref", "clone", "next", "into_iter", "poll", "from", "as_ref", "borrow"},
	"C/C++":                 {"operator==", "operator<", "operator()", "operator<<", "begin", "end"},
}

// OnAnyObject reports whether library code of language calls method name on objects it knows nothing else of.
func OnAnyObject(language, name string) bool { return slices.Contains(anyObjects[language], name) }
