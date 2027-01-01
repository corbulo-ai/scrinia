// Package javaemit holds the code index's Java emitter (src/JavaEmit.java) and runs it in the JDK it is compiled
// for. The emitter drives javac through parse, enter, attribution and flow over a batch of files and writes their
// attributed trees: it never generates code, runs an annotation processor or plugin, or loads a class of the files
// it reads.
package javaemit

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

//go:embed src/JavaEmit.java
var source []byte

// Major is the JDK release the emitter and the construct table (lang/java's kind list, JDK 21's com.sun.source.tree
// kinds) are written for: the emitter reads javac's own trees (com.sun.tools.javac.tree), whose classes and fields
// another release changes.
const Major = "21"

// exports opens the javac packages the emitter reads to it: javac's attributed trees and symbols are internal to
// the jdk.compiler module.
var exports = func() []string {
	var out []string
	for _, p := range []string{"api", "code", "tree", "util", "main", "comp"} {
		out = append(out, "--add-exports", "jdk.compiler/com.sun.tools.javac."+p+"=ALL-UNNAMED")
	}
	return out
}()

// vmToStderr sends what the JVM itself says to stderr, stdout being the documents' alone. HotSpot writes to stdout
// unless told otherwise: its warnings, after which it runs on (a shared archive it cannot map, a thread it cannot
// start), and why it could not start, which is no log line and has a flag of its own.
var vmToStderr = []string{"-Xlog:disable", "-Xlog:all=warning:stderr", "-XX:+DisplayVMOutputToStderr"}

// The memory of one emitter process over n files, measured with the batch's files on javac's command line and
// the JDK's serial collector: a 1-file batch resides in 99 MB, gson (87 files) in 149 MB, guava (608 files) in 275 MB.
// BaseBytes and FileBytes bound each of them (128 MB + 0.4 MB a file); NonHeapBytes is what the JVM holds outside
// its heap (the compiler's classes, its code cache, the threads' stacks), so a batch's heap is its cost less it.
const (
	BaseBytes    = 128 << 20
	FileBytes    = 400 << 10
	NonHeapBytes = 96 << 20
	// ContextBytes is what a file compiled for its declarations alone holds (Batch.Context): guava's 610 files, one
	// written and 609 as its context, reside in 242 MB, 148 MB above the one file alone.
	ContextBytes = 256 << 10
)

// MinBatch is the fewest files worth a process of their own. A batch pays a fixed cost before its own files: the
// JVM's start (0.4 s for one file) and attributing every class its files reach through the source path, which a
// second batch of the same repository attributes again. On gson a 40-file batch took 1.4-2.0 s against 3.8 s for
// all 271 files in one process, and indexing it at width 4 took 9.6 s against 5.3 s at width 1; a file of its own
// costs about 10-17 ms (guava: 5.2 s over 300 files). Below about 400 files that fixed cost is over a fifth of a
// batch, so smaller repositories run as one process.
const MinBatch = 400

// Memory is the resident bytes of one emitter process over n files and context files.
func Memory(n, others int) int64 {
	return BaseBytes + int64(n)*FileBytes + int64(others)*ContextBytes
}

// Emitter is the Java emitter for one JDK. Its identity (the emitter source and the JDK's version) is known without
// compiling it; the emitter is compiled on first use (Dir), once, into the directory it was identified for, where a
// later run of the same identity finds it.
type Emitter struct {
	Identity [32]byte

	java, javac string
	dir         string

	mu    sync.Mutex
	built bool
	err   error
}

var versionLine = regexp.MustCompile(`version "(\d+)[.\-"]`)

// Identify is the emitter of the JDK whose java launcher is java, kept in dir. The launcher must run and be JDK
// Major's, with its javac beside it. Nothing is compiled.
func Identify(ctx context.Context, java, dir string) (*Emitter, error) {
	if java == "" {
		return nil, errors.New("java: a path is required")
	}
	if !filepath.IsAbs(java) {
		return nil, fmt.Errorf("java %q: an absolute path is required", java)
	}
	resolved, err := filepath.EvalSymlinks(java)
	if err != nil {
		return nil, fmt.Errorf("java %s: %w", java, err)
	}
	javac := filepath.Join(filepath.Dir(resolved), "javac")
	if _, err := os.Stat(javac); err != nil {
		return nil, fmt.Errorf("java %s: no javac beside it (a JDK, not a runtime, is required): %w", java, err)
	}
	ver, err := version(ctx, java)
	if err != nil {
		return nil, err
	}
	m := versionLine.FindStringSubmatch(ver)
	if len(m) < 2 || m[1] != Major {
		return nil, fmt.Errorf("%s is not JDK %s (%s): the emitter and its construct table are JDK %s's", java, Major,
			strings.TrimSpace(strings.SplitN(ver, "\n", 2)[0]), Major)
	}
	id := sha256.Sum256(append(append([]byte(nil), source...), ver...))
	return &Emitter{Identity: id, java: java, javac: javac, dir: dir}, nil
}

// version is what the launcher's -version says of the JDK, which it writes to stderr. What names the environment or the
// machine's state is left out: the lines a JVM prints for options it picked up, its warnings (on stdout; told when it
// fails), and the "sharing" it reports of itself only when it could map its shared archive.
func version(ctx context.Context, java string) (string, error) {
	cmd := exec.CommandContext(ctx, java, "-version")
	cmd.Dir = string(filepath.Separator) // not the checkout: a version manager's java is chosen by a file of the directory
	var said, out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &said, &out
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s -version: %w: %s%s", java, err, said.String(), out.String())
	}
	var keep []string
	for _, l := range strings.Split(out.String(), "\n") {
		if !strings.HasPrefix(l, "Picked up ") {
			keep = append(keep, l)
		}
	}
	return strings.ReplaceAll(strings.Join(keep, "\n"), ", sharing)", ")"), nil
}

// Dir is the directory holding the compiled emitter, compiling it on the first call: an existing one of the same
// identity is reused. Calls made while it compiles wait for that one compile; its outcome stands for every later
// call, except a compile the caller's context stopped, which decides nothing.
func (e *Emitter) Dir(ctx context.Context) (string, error) {
	out := filepath.Join(e.dir, fmt.Sprintf("javaemit-%x", e.Identity[:8]))
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.built {
		return out, e.err
	}
	err := e.compile(ctx, out)
	if err != nil && ctx.Err() != nil {
		return "", err
	}
	e.built, e.err = true, err
	return out, err
}

// compile compiles the emitter into out unless it is there, in a directory of this compile's own renamed into
// place, so two runs sharing the cache never read a half-written emitter.
func (e *Emitter) compile(ctx context.Context, out string) (rerr error) {
	if _, err := os.Stat(filepath.Join(out, "JavaEmit.class")); err == nil {
		return nil
	}
	if err := os.MkdirAll(e.dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(e.dir, filepath.Base(out)+".*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if rerr != nil {
			rerr = errors.Join(rerr, os.RemoveAll(tmp))
		}
	}()
	src := filepath.Join(tmp, "JavaEmit.java")
	if err := os.WriteFile(src, source, 0o644); err != nil {
		return err
	}
	// the emitter's own source alone: no annotation processor, no other source compiled. javac takes an empty class path
	// for the working directory, and starts the plugins it finds there: it runs in tmp, which holds this source only
	args := append(append([]string{"-J-Xmx256m", "-proc:none", "-implicit:none", "-classpath", "", "-sourcepath", "",
		"-nowarn", "-encoding", "UTF-8"}, exports...), "-d", tmp, src)
	cmd := exec.CommandContext(ctx, e.javac, args...)
	cmd.Dir = tmp
	cmd.Env = jvmEnv()
	var said bytes.Buffer
	cmd.Stdout, cmd.Stderr = &said, &said // javac's errors, and what its JVM says (on stdout)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("compiling the java emitter: %w: %s", err, said.String())
	}
	if err := os.Rename(tmp, out); err != nil {
		if _, serr := os.Stat(filepath.Join(out, "JavaEmit.class")); serr == nil {
			return os.RemoveAll(tmp) // another run put the same emitter in place first
		}
		return err
	}
	return nil
}

// jvmEnv is a run's JVM's whole environment: none of the process's variables (a JVM reads options from
// JAVA_TOOL_OPTIONS, _JAVA_OPTIONS, JDK_JAVA_OPTIONS and CLASSPATH; it takes only the options the index gives it),
// and a UTF-8 locale, from which it decodes the file names it is given.
func jvmEnv() []string { return []string{"LANG=C.UTF-8"} }

// Batch is one emitter run: files of the checkout materialised at Root, the program's other files (Context: compiled
// with them for their declarations, not written), the source path's directories (relative to Root) where javac finds
// the unit's other files, the language level, the construct table's kinds, and the bytes of memory the process may
// hold. Declared names, of each top-level class another program of the unit also declares,
// where this program's copy is (its source root, or its file): the emitter names the class and every class nested in
// it with that place after an @ (a.B@guava/src, a.B$C@guava/src), so the two copies are two declarations.
type Batch struct {
	Root       string
	Files      []string
	Context    []string
	SourcePath []string
	Declared   map[string]string
	// ClassPath are the files with the class files of libraries (lang.MavenClasses), absolute paths
	ClassPath []string
	Release   string
	Kinds     []string
	Memory    int64
}

// Output is one file's emitter document.
type Output struct {
	Path  string
	Bytes []byte
}

// stdin is what the emitter reads, each text ended by a zero byte, since a file's name may hold a line break, and each section by an empty
// one: the batch's files, the context's files, the source path's directories, the class path; then each declared class with its place, tab-separated, in
// name order.
func stdin(b Batch) string {
	var s strings.Builder
	for _, sec := range [][]string{b.Files, b.Context, b.SourcePath, b.ClassPath} {
		for _, f := range sec {
			s.WriteString(f + "\x00")
		}
		s.WriteString("\x00")
	}
	names := make([]string, 0, len(b.Declared))
	for c := range b.Declared {
		names = append(names, c)
	}
	sort.Strings(names)
	for _, c := range names {
		s.WriteString(c + "\t" + b.Declared[c] + "\x00")
	}
	return s.String()
}

// ErrFailed is the error of a run whose process failed: none of its files was written past the ones reported.
var ErrFailed = errors.New("java emitter failed")

// Run runs the emitter over b, calling out with each file's document in b.Files' order as the process writes it.
// A file javac rejected is a document with its errors (the reader decides); Run's error is the process's own
// failure (it crashed, ran out of its memory, or one of its checks failed), wrapping ErrFailed, or out's error.
func (e *Emitter) Run(ctx context.Context, b Batch, out func(Output) error) (rerr error) {
	dir, err := e.Dir(ctx)
	if err != nil {
		return err
	}
	heap := b.Memory - NonHeapBytes
	if heap < 32<<20 {
		return fmt.Errorf("java emitter: %d bytes leave its heap no room (it holds %d outside it)", b.Memory, NonHeapBytes)
	}
	args := []string{"-Xmx" + strconv.FormatInt(heap>>20, 10) + "m", "-Xss4m", "-XX:+UseSerialGC", "-Xshare:auto",
		// C1 only: the optimizing compiler's threads tripled the CPU a batch takes (gson 12 s to 4.3 s user,
		// guava's 608 files 19.6 s to 8.5 s) for at most 13% of its wall time, and batches run beside other units.
		"-XX:TieredStopAtLevel=1"}
	args = append(append(append(args, vmToStderr...), exports...), "-cp", dir, "JavaEmit", b.Root, b.Release, strings.Join(b.Kinds, ","))
	cmd := exec.CommandContext(ctx, e.java, args...)
	cmd.Dir = dir // not the directory scrinia was started in, which may be the checkout
	cmd.Env = jvmEnv()
	cmd.Stdin = strings.NewReader(stdin(b))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%w: starting %s: %w", ErrFailed, e.java, err)
	}
	r := bufio.NewReaderSize(stdout, 1<<20)
	var readErr error
	n := 0
	for readErr == nil {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 && err == nil {
			readErr = e.one(line[:len(line)-1], b, n, out)
			n++
			continue
		}
		if err != io.EOF {
			readErr = err
		}
		if len(line) > 0 && err == io.EOF {
			readErr = fmt.Errorf("%w: an output cut short after %d files", ErrFailed, n)
		}
		break
	}
	if readErr != nil {
		// let the process end on a full pipe
		if _, derr := io.Copy(io.Discard, r); derr != nil {
			readErr = errors.Join(readErr, fmt.Errorf("draining the output: %w", derr))
		}
	}
	werr := cmd.Wait()
	detail := strings.TrimSpace(stderr.String())
	switch {
	// what the process said as it ended
	case readErr != nil && errors.Is(readErr, ErrFailed) && werr != nil:
		return fmt.Errorf("%w (%w): %s", readErr, werr, detail)
	case readErr != nil && errors.Is(readErr, ErrFailed) && detail != "":
		return fmt.Errorf("%w: %s", readErr, detail)
	case readErr != nil:
		return readErr
	case werr != nil:
		return fmt.Errorf("%w: %w: %s", ErrFailed, werr, detail)
	}
	if n != len(b.Files) {
		return fmt.Errorf("%w: %d documents for %d files", ErrFailed, n, len(b.Files))
	}
	return nil
}

// one checks that document n is file n's and hands it out. A line that is none is shown, its first 200 characters.
func (e *Emitter) one(doc []byte, b Batch, n int, out func(Output) error) error {
	if n >= len(b.Files) {
		return fmt.Errorf("%w: a document past the batch's %d files: %.200q", ErrFailed, len(b.Files), doc)
	}
	var head struct {
		Path string `json:"path"`
	}
	// the path is the document's first key: decoding only it reads no further than it
	dec := json.NewDecoder(bytes.NewReader(doc))
	if err := pathOf(dec, &head.Path); err != nil {
		return fmt.Errorf("%w: document %d: %w: %.200q", ErrFailed, n, err, doc)
	}
	if head.Path != b.Files[n] {
		return fmt.Errorf("%w: document %d is %q, not %q", ErrFailed, n, head.Path, b.Files[n])
	}
	return out(Output{Path: head.Path, Bytes: doc})
}

// pathOf reads the value of a document's first key, which must be "path".
func pathOf(dec *json.Decoder, path *string) error {
	t, err := dec.Token()
	if err != nil {
		return err
	}
	if d, ok := t.(json.Delim); !ok || d != '{' {
		return errors.New("not an object")
	}
	k, err := dec.Token()
	if err != nil {
		return err
	}
	if k != "path" {
		return fmt.Errorf("first key %v, not path", k)
	}
	return dec.Decode(path)
}
