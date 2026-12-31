package cfamily

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/front"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/cfamily/clangemit"
)

// The build configuration (front.Configured). A compilation database (compile_commands.json, at the root or in
// build/) gives each translation unit it lists its include directories, macro definitions, language standard and
// forced includes. Every unit is also given the directories the tree states: the root, every directory named
// include or inc, and the relative directories the repository's CMakeLists.txt (include_directories,
// target_include_directories) and Makefiles (-I) name. A unit the database does not give a standard takes the one
// the nearest CMakeLists.txt above it sets (CMAKE_C_STANDARD, CMAKE_CXX_STANDARD), else its dialect's default.
// Nothing is run: cmake and make would run project code.

// databases are the paths a compilation database is read from.
var databases = []string{"compile_commands.json", "build/compile_commands.json"}

// Config names the compilation databases and the build files of every directory holding a file of the unit (and of
// its ancestors).
func (l *Language) Config(files []lang.File) []string {
	seen := map[string]bool{}
	var out []string
	for _, f := range files {
		for d := path.Dir(f.Path); ; d = path.Dir(d) {
			for _, b := range []string{"CMakeLists.txt", "Makefile"} {
				if p := path.Join(d, b); !seen[p] {
					seen[p] = true
					out = append(out, p)
				}
			}
			if d == "." {
				break
			}
		}
	}
	sort.Strings(out)
	return append(append([]string(nil), databases...), out...)
}

// compiler is the unit's compiler: per translation unit the flags its database entry gives, and the include
// directories the tree states for every unit (checkout-relative).
type compiler struct {
	l        *Language
	units    map[string][]flag // checkout path → its database flags
	includes []string
	cmake    map[string]map[string]string // directory → the language standards its CMakeLists.txt sets
}

// flag is one compiler flag: its option, and its value (a path is checkout-relative when Path is set).
type flag struct {
	Opt, Value string
	Path       bool
}

// Build reads the unit's configuration.
func (l *Language) Build(files []lang.File, config map[string][]byte) (front.Compiler, error) {
	c := &compiler{l: l, units: map[string][]flag{}, cmake: map[string]map[string]string{}}
	dirs := map[string]bool{".": true}
	for _, f := range files {
		for d := path.Dir(f.Path); d != "."; d = path.Dir(d) {
			if b := path.Base(d); b == "include" || b == "inc" {
				dirs[d] = true
			}
		}
	}
	for p, b := range config {
		var named []string
		switch path.Base(p) {
		case "CMakeLists.txt":
			named = cmakeIncludes(b)
			if vars := cmakeStandards(b); len(vars) > 0 {
				c.cmake[path.Dir(p)] = vars
			}
		case "Makefile":
			for _, m := range makeInclude.FindAllSubmatch(b, -1) {
				named = append(named, string(m[1]))
			}
		}
		for _, d := range named {
			if d := path.Clean(path.Join(path.Dir(p), d)); !path.IsAbs(d) && d != ".." && !strings.HasPrefix(d, "../") {
				dirs[d] = true
			}
		}
	}
	compiled := map[string]bool{}
	for _, f := range files {
		if l.Compiled(f.Path) {
			compiled[f.Path] = true
		}
	}
	for _, db := range databases {
		if b, ok := config[db]; ok {
			if err := c.readDatabase(db, b, compiled); err != nil {
				return nil, err
			}
		}
	}
	for d := range dirs {
		c.includes = append(c.includes, d)
	}
	sort.Strings(c.includes)
	return c, nil
}

var (
	makeInclude   = regexp.MustCompile(`-I\s*([A-Za-z0-9_./+-]+)`)
	cmakeCommand  = regexp.MustCompile(`(?is)\b(target_include_directories|include_directories)\s*\(([^)]*)\)`)
	cmakeStandard = regexp.MustCompile(`(?i)\bset\s*\(\s*(CMAKE_C_STANDARD|CMAKE_CXX_STANDARD)\s+"?(\d+)"?\s*[)\s]`)
)

// cmakeStandards are the language standards a CMakeLists.txt sets to a literal number (set(CMAKE_CXX_STANDARD 20)),
// by variable; the last set of a variable stands, as cmake reads it. A value holding a variable is not read.
func cmakeStandards(b []byte) map[string]string {
	out := map[string]string{}
	for _, m := range cmakeStandard.FindAllSubmatch(b, -1) {
		out[strings.ToUpper(string(m[1]))] = string(m[2])
	}
	return out
}

// standard is the -std flag the build files state for file p of dialect d: the nearest CMakeLists.txt above p that
// sets the dialect's standard to one the pinned clang reads ("" when none does).
func (c *compiler) standard(d Dialect, p string) string {
	for dir := path.Dir(p); ; dir = path.Dir(dir) {
		if f := d.Standard(c.cmake[dir]); f != "" {
			return f
		}
		if dir == "." {
			return ""
		}
	}
}

// cmakeIncludes are the directories include_directories and target_include_directories name: not the target, the
// keywords, or a value holding a variable or a generator expression.
func cmakeIncludes(b []byte) []string {
	var out []string
	for _, m := range cmakeCommand.FindAllSubmatch(b, -1) {
		words := strings.Fields(string(m[2]))
		if strings.EqualFold(string(m[1]), "target_include_directories") && len(words) > 0 {
			words = words[1:]
		}
		for _, w := range words {
			w = strings.Trim(w, `"`)
			switch w {
			case "PUBLIC", "PRIVATE", "INTERFACE", "SYSTEM", "BEFORE", "AFTER":
				continue
			}
			if !strings.ContainsAny(w, "$<>") {
				out = append(out, w)
			}
		}
	}
	return out
}

// entry is one compilation database entry.
type entry struct {
	Directory string   `json:"directory"`
	File      string   `json:"file"`
	Arguments []string `json:"arguments"`
	Command   string   `json:"command"`
	Output    string   `json:"output"`
}

// readDatabase maps each entry to a compiled file of the unit by path suffix (the database was written where the
// project was built, under another root) and keeps the flags that select what the compiler reads.
func (c *compiler) readDatabase(name string, b []byte, compiled map[string]bool) error {
	var es []entry
	if err := json.Unmarshal(b, &es); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	for _, e := range es {
		file := e.File
		if !path.IsAbs(file) {
			file = path.Join(e.Directory, file)
		}
		file = path.Clean(filepath.ToSlash(file))
		rel := ""
		for p := range compiled {
			if (file == p || strings.HasSuffix(file, "/"+p)) && len(p) > len(rel) {
				rel = p
			}
		}
		if rel == "" {
			continue // a file of another checkout, or one the unit does not compile
		}
		root := strings.TrimSuffix(strings.TrimSuffix(file, rel), "/")
		args := e.Arguments
		if len(args) == 0 {
			args = strings.Fields(e.Command)
		}
		c.units[rel] = keepFlags(args, e.Directory, root)
	}
	return nil
}

// keepFlags keeps the flags that select what a unit reads (-I, -isystem, -iquote, -D, -U, -std, -include): a path
// under root becomes checkout-relative; a path outside the checkout is dropped (its headers are not here), and so is a
// macro with no name, which defines nothing (macroName).
func keepFlags(args []string, dir, root string) []flag {
	var out []flag
	for i := 0; i < len(args); i++ {
		a := args[i]
		for _, opt := range []string{"-isystem", "-iquote", "-include", "-I", "-D", "-U"} {
			if !strings.HasPrefix(a, opt) {
				continue
			}
			v := strings.TrimPrefix(a, opt)
			if v == "" && i+1 < len(args) {
				i++
				v = args[i]
			}
			if opt == "-D" || opt == "-U" {
				if macroName.MatchString(v) {
					out = append(out, flag{Opt: opt, Value: v})
				}
				break
			}
			p := v
			if !path.IsAbs(p) {
				p = path.Join(dir, p)
			}
			if p = path.Clean(p); p == root || strings.HasPrefix(p, root+"/") {
				out = append(out, flag{Opt: opt, Value: strings.TrimPrefix(strings.TrimPrefix(p, root), "/"), Path: true})
			}
			break
		}
		if strings.HasPrefix(a, "-std=") {
			out = append(out, flag{Opt: a})
		}
	}
	return out
}

// macroName is the start of what -D and -U take: a letter, "_", "$" or a character past ASCII. Nothing else names a
// macro, and it must not reach clang: the driver hands the text on as an argument of its own, which the compiler proper
// reads as a file of more arguments when it begins with "@", and with none -D takes the next argument.
var macroName = regexp.MustCompile(`^[A-Za-z_$\x{80}-\x{10FFFF}]`)

// Emit runs file p's dialect driver with the emitter on the checkout materialised at dir: the dialect's flags, the
// unit's database flags (a database -std replaces the dialect's), and the tree's include directories. A unit
// clang reports errors on is kept when the emitter wrote its whole tree (clang recovered: the invalid declarations
// are marked, and an include it did not find is read as an empty file and recorded); otherwise it fails.
func (c *compiler) Emit(ctx context.Context, dir, p string) (_ []byte, rerr error) {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	d, ok := c.l.dialectOf(p)
	if !ok || !d.d.Compiled(p) {
		return nil, fmt.Errorf("%s is compiled by no dialect", p)
	}
	own := c.units[p]
	// no error limit: clang's default stops a unit at 20 errors with a fatal "too many errors emitted", which fails
	// the whole file; without it clang recovers from each error and only the declarations holding one are open.
	// No crash diagnostics: they are files left in the system's temporary directory
	args := []string{"-fsyntax-only", "-ferror-limit=0", "-fno-crash-diagnostics"}
	for _, f := range d.d.Flags() {
		if strings.HasPrefix(f, "-std=") {
			if hasStd(own) {
				continue
			}
			if std := c.standard(d.d, p); std != "" {
				f = std
			}
		}
		args = append(args, f)
	}
	for _, f := range own {
		switch {
		case f.Path && f.Opt == "-include":
			// not to the driver, which would have clang load a precompiled header (relative(f.Value).pch) in its place: a
			// file that clang's reader trusts
			args = append(args, "-Xclang", f.Opt, "-Xclang", relative(f.Value))
		case f.Path:
			args = append(args, f.Opt, relative(f.Value))
		case f.Value != "":
			args = append(args, f.Opt+f.Value)
		default:
			args = append(args, f.Opt)
		}
	}
	for _, inc := range c.includes {
		args = append(args, "-I", relative(inc))
	}
	// a directory of this run's own, outside the checkout, in which the emitter makes an empty file for each include
	// it cannot find (okemit.cpp, Recorder): the unit is then read with what resolves, never failed on the include
	stub, err := os.MkdirTemp("", "scrinia-absent-")
	if err != nil {
		return nil, err
	}
	defer func() { rerr = errors.Join(rerr, os.RemoveAll(stub)) }()
	if stub, err = filepath.EvalSymlinks(stub); err != nil {
		return nil, err
	}
	// the emitter is built here, by the first file compiled: a run with no such file never builds it
	plugin, err := c.l.plugin.Path(ctx)
	if err != nil {
		return nil, err
	}
	cwd := root
	if strings.HasPrefix(path.Base(p), "@") {
		var more []string
		if cwd, more, err = apart(root, filepath.Join(stub, "apart"), p); err != nil {
			return nil, err
		}
		args = append(args, more...)
	}
	args = append(args, "-fplugin="+plugin, "-Xclang", "-plugin", "-Xclang", "okemit", "-Xclang", "-plugin-arg-okemit",
		"-Xclang", "root="+root, "-Xclang", "-plugin-arg-okemit", "-Xclang", "stub="+stub, relative(p))
	cmd, err := clangemit.Command(ctx, d.d.Driver(c.l.tc), args...)
	if err != nil {
		return nil, err
	}
	cmd.Dir = cwd
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		// the output's head alone: its declarations are decoded once, by the unit's reader (decodeUnit)
		fatal, derr := head(stdout.Bytes())
		if derr == nil && !fatal && ctx.Err() == nil {
			return stdout.Bytes(), nil // clang recovered from the errors and the emitter wrote the whole tree
		}
		err = fmt.Errorf("%s: %w: %s", d.d.Driver(c.l.tc), err, strings.TrimSpace(stderr.String()))
		if derr == nil && fatal {
			// the emitter wrote its tree and marked it: clang stopped on a fatal error of the file
			return nil, &front.Rejected{Err: err}
		}
		return nil, err // no tree: the compiler process died or refused to run the emitter
	}
	return stdout.Bytes(), nil
}

// apart is how file p, whose base name begins with "@", is compiled: the directory the driver runs in (at, made here)
// and the arguments that name the checkout at root. The driver tells the compiler proper the base name in an argument of
// its own, where "@a.c" is the file a.c of the directory it runs in, read as more arguments. So it runs where there is no
// a.c: a directory holding an empty file at p, which the driver looks for and does not read. The compiler proper is told
// to read every relative path from root, and names a file by the whole path then, which __FILE__ must not say.
func apart(root, at, p string) (dir string, args []string, err error) {
	standIn := filepath.Join(at, filepath.FromSlash(p))
	if err := os.MkdirAll(filepath.Dir(standIn), 0o755); err != nil {
		return "", nil, err
	}
	if err := os.WriteFile(standIn, nil, 0o644); err != nil {
		return "", nil, err
	}
	return at, []string{"-Xclang", "-working-directory", "-Xclang", root, "-fmacro-prefix-map=" + root + "/="}, nil
}

// relative is checkout path d as clang is given it: relative to the checkout's root, where the driver runs.
// Every path clang reads the unit by is given this way (the compiled file, the include directories, the directory
// the emitter answers a missing include with), so the name of the directory the unit was copied to reaches nothing
// clang writes: __FILE__ and __BASE_FILE__ read as a build run at the checkout's root gives them (src/a.c,
// include/h.h, ./h.h for a header of the root itself), on every run, and a diagnostic names its file the same way.
// A path that begins with "-" or "@" begins with "./" instead: clang would take the one for an option and the other for
// a file of more arguments, and an option can load a plugin (-fplugin), which is code of the checkout.
func relative(d string) string {
	if d == "" {
		return "."
	}
	if d[0] == '-' || d[0] == '@' {
		d = "./" + d
	}
	return filepath.FromSlash(d)
}

func hasStd(fs []flag) bool {
	for _, f := range fs {
		if strings.HasPrefix(f.Opt, "-std=") {
			return true
		}
	}
	return false
}
