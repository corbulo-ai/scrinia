// Package rbemit holds the code index's Ruby emitter (src/rbemit.rb) and the interpreter it runs in. The script only
// parses (Prism): it never requires, loads or evaluates a file it reads, and runs with no gem activated and an empty
// environment.
package rbemit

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
	"os/exec"
	"path/filepath"
	"strings"
)

//go:embed src/rbemit.rb
var script []byte

// Versions are the Rubies the emitter and the construct table (lang/ruby's node type list) are written for: their
// Prism's node types are the table's rows. Another version may parse into types no row names, and is refused.
var Versions = []string{"3.4"}

// Interpreter is the Ruby the emitter runs in, with its identity: the script, the interpreter's version and its
// Prism's.
type Interpreter struct {
	Path     string
	Identity [32]byte
}

// env is the emitter process's whole environment: none of the worker's variables (Ruby reads RUBYOPT, RUBYLIB and
// the GEM_ variables, which could load code into it), and a UTF-8 locale, its default external encoding.
func env() []string { return []string{"LANG=C.UTF-8"} }

// New is interpreter path, its version read once: it must be one of Versions.
func New(ctx context.Context, path string) (Interpreter, error) {
	if !filepath.IsAbs(path) {
		return Interpreter{}, fmt.Errorf("ruby interpreter %q: an absolute path is required", path)
	}
	cmd := exec.CommandContext(ctx, path, "--disable-gems", "-W0", "-e", `require "prism"; print RUBY_VERSION, " ", Prism::VERSION`)
	cmd.Dir = string(filepath.Separator) // not the checkout: a version manager's ruby is chosen by a file of the directory
	cmd.Env = env()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	ver, err := cmd.Output()
	if err != nil {
		return Interpreter{}, fmt.Errorf("%s: reading its version: %w: %s", path, err, strings.TrimSpace(stderr.String()))
	}
	if !Supported(string(ver)) {
		return Interpreter{}, fmt.Errorf("%s is Ruby %s; the emitter and its construct table are Ruby %s's", path, ver,
			strings.Join(Versions, ", "))
	}
	h := sha256.New()
	h.Write(script)
	h.Write([]byte{0})
	h.Write(ver)
	var id [32]byte
	copy(id[:], h.Sum(nil))
	return Interpreter{Path: path, Identity: id}, nil
}

// Supported reports whether a version line as the emitter's check prints it ("3.4.6 1.5.1": Ruby's, then Prism's) is
// of one of Versions.
func Supported(ver string) bool {
	for _, v := range Versions {
		if strings.HasPrefix(ver, v+".") {
			return true
		}
	}
	return false
}

// The cost of one emitter process. Measured on Rails' activerecord and activesupport libraries (735 files, 6.8 MB):
// the interpreter starts and loads Prism in 40 ms and resides in 17 MB; all 735 files take 1.2 s and 24 MB, as it
// holds one file's tree at a time. Memory bounds a process over n files by BaseBytes and FileBytes a file, far above
// what was measured, so a file's tree several times Rails' largest (112 KB) still fits; MinBatch is the fewest files
// whose parse (1.6 ms a file) outweighs the process's start.
const (
	BaseBytes = 64 << 20
	FileBytes = 256 << 10
	MinBatch  = 50
)

// Memory is the resident bytes of one emitter process over n files.
func Memory(n int) int64 { return BaseBytes + int64(n)*FileBytes }

// ErrFailed is the error of a run whose process failed: none of its files was written past the ones reported.
var ErrFailed = errors.New("ruby emitter failed")

// Run runs the emitter over files of the checkout materialised at root, with the construct table's node types,
// calling out with each file's document in files' order as the process writes it. Its error is the process's own
// failure (it crashed, or one of its checks failed), wrapping ErrFailed, or out's error.
func (in Interpreter) Run(ctx context.Context, root string, types, files []string, out func(path string, doc []byte) error) error {
	cmd := exec.CommandContext(ctx, in.Path, "--disable-gems", "-W0", "-e", string(script), root, strings.Join(types, ","))
	cmd.Env = env()
	cmd.Dir = string(filepath.Separator) // see New
	var stdin strings.Builder
	for _, f := range files {
		stdin.WriteString(f + "\n") // a path with a line break is read as two, and the process then fails
	}
	stdin.WriteString("\n")
	cmd.Stdin = strings.NewReader(stdin.String())
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%w: starting %s: %w", ErrFailed, in.Path, err)
	}
	r := bufio.NewReaderSize(stdout, 1<<20)
	var readErr error
	n := 0
	for readErr == nil {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 && err == nil {
			readErr = one(line[:len(line)-1], files, n, out)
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
		if _, derr := io.Copy(io.Discard, r); derr != nil { // let the process end on a full pipe
			readErr = errors.Join(readErr, fmt.Errorf("draining the output: %w", derr))
		}
	}
	werr := cmd.Wait()
	detail := strings.TrimSpace(stderr.String())
	switch {
	case readErr != nil && errors.Is(readErr, ErrFailed) && werr != nil:
		return fmt.Errorf("%w (%w): %s", readErr, werr, detail)
	case readErr != nil:
		return readErr
	case werr != nil:
		return fmt.Errorf("%w: %w: %s", ErrFailed, werr, detail)
	}
	if n != len(files) {
		return fmt.Errorf("%w: %d documents for %d files", ErrFailed, n, len(files))
	}
	return nil
}

// one checks that document n is file n's and hands it out.
func one(doc []byte, files []string, n int, out func(string, []byte) error) error {
	if n >= len(files) {
		return fmt.Errorf("%w: a document past the batch's %d files", ErrFailed, len(files))
	}
	path, err := firstPath(doc)
	if err != nil {
		return fmt.Errorf("%w: document %d: %w", ErrFailed, n, err)
	}
	if path != files[n] {
		return fmt.Errorf("%w: document %d is %q's, not %q's", ErrFailed, n, path, files[n])
	}
	return out(files[n], doc)
}

// firstPath is the path a document names: its first member, as the emitter writes it, read without decoding the
// rest.
func firstPath(doc []byte) (string, error) {
	d := json.NewDecoder(bytes.NewReader(doc))
	var toks [3]json.Token
	for i := range toks {
		t, err := d.Token()
		if err != nil {
			return "", err
		}
		toks[i] = t
	}
	p, ok := toks[2].(string)
	if toks[0] != json.Delim('{') || toks[1] != "path" || !ok {
		return "", fmt.Errorf("no path first")
	}
	return p, nil
}
