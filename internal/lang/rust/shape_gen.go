package rust

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// Shapes (R11, R22): the declarations of library crates the index has no source of — the toolchain's standard
// library and third-party crates — generated offline by this front end's own walk (header, plan, crate table, export
// surface, declaration walk; bodies never translated), for one target, kept as each crate's export surface and
// signatures (env). The developer tool rsstubgen runs it; index time only reads the embedded result.

// ShapeFile is one input file of a shape generation: its path relative to the input root and its SHA-256.
type ShapeFile struct {
	Path string `json:"path"`
	SHA  string `json:"sha"`
}

// dirSource reads the files of a directory tree, with the toolchain's unstable const-trait syntax the vendored
// grammar does not parse (`const impl`, `impl const`, `~const`, `[const]`, `const trait`) blanked to the stable
// form it stands beside: same length, so every offset is the file's. The declarations it carries are the same
// (constness is not a shape).
type dirSource string

func (d dirSource) Read(p string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(string(d), filepath.FromSlash(p)))
	if err != nil {
		return nil, err
	}
	for _, r := range unstableSyntax {
		b = r.re.ReplaceAllFunc(b, func(m []byte) []byte {
			out := bytes.Repeat([]byte(" "), len(m))
			copy(out[r.keep:], m[r.keep:r.keep+r.n])
			return out
		})
	}
	return blankDeclMacros(b), nil
}

// readOnce is a dirSource that reads (and blanks) each file once per generation: the parse, the module-tree walk
// and the declaration walk read a file several times.
type readOnce struct {
	dir  dirSource
	mu   sync.Mutex
	text map[string][]byte
	decl map[string][]string
}

// Read is dirSource.Read of p, a copy of the text read first.
func (r *readOnce) Read(p string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	b, ok := r.text[p]
	if !ok {
		var err error
		if b, err = r.dir.Read(p); err != nil {
			return nil, err
		}
		r.text[p] = b
	}
	return append([]byte(nil), b...), nil
}

// declMacros is dirSource.declMacros of p, read once.
func (r *readOnce) declMacros(p string) ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, ok := r.decl[p]
	if !ok {
		var err error
		if d, err = r.dir.declMacros(p); err != nil {
			return nil, err
		}
		r.decl[p] = d
	}
	return d, nil
}

// declMacro is the head of a `macro name { … }` / `macro name(…) { … }` item (decl_macro, macros 2.0, unstable).
var declMacro = regexp.MustCompile(`(?m)^[ \t]*(?:pub(?:\([^)]*\))?[ \t]+)?macro[ \t]+[A-Za-z_][A-Za-z0-9_]*[ \t]*[({]`)

// blankDeclMacros blanks every decl_macro item (keeping newlines): the vendored grammar does not parse one; the
// expansion walk reads their rules from the original text (declMacros).
func blankDeclMacros(b []byte) []byte {
	for _, sp := range declMacroSpans(b) {
		for j := sp[0]; j < sp[1]; j++ {
			if b[j] != '\n' {
				b[j] = ' '
			}
		}
	}
	return b
}

// declMacros are the decl_macro items (`macro name …`) of file p, as written.
func (d dirSource) declMacros(p string) ([]string, error) {
	b, err := os.ReadFile(filepath.Join(string(d), filepath.FromSlash(p)))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, sp := range declMacroSpans(b) {
		out = append(out, string(b[sp[0]:sp[1]]))
	}
	return out, nil
}

// declMacroSpans are the spans of the decl_macro items of a text (their head to the closing brace).
func declMacroSpans(b []byte) [][2]int {
	var out [][2]int
	for _, loc := range declMacro.FindAllIndex(b, -1) {
		i, depth, started := loc[1]-1, 0, false
		for ; i < len(b); i++ {
			switch b[i] {
			case '{', '(', '[':
				depth++
			case '}', ')', ']':
				depth--
			}
			if b[i] == '{' {
				started = true
			}
			if started && depth == 0 {
				break
			}
		}
		out = append(out, [2]int{loc[0], min(i+1, len(b))})
	}
	return out
}

// unstableSyntax are the const-trait forms dirSource blanks: the match, and which bytes of it are kept (offset
// keep, length n; every other byte becomes a space).
var unstableSyntax = []struct {
	re      *regexp.Regexp
	keep, n int
}{
	{regexp.MustCompile(`\bconst impl\b`), len("const "), len("impl")},
	{regexp.MustCompile(`\bimpl const\b`), 0, len("impl")},
	{regexp.MustCompile(`~const\b`), 0, 0},
	{regexp.MustCompile(`\[const\] `), 0, 0},
	{regexp.MustCompile(`\bconst trait\b`), len("const "), len("trait")},
}

// shapeCrate is one generated crate: its identity, version, surface and signatures, and the inputs it read.
type shapeCrate struct {
	name, version string
	surface       *surface
	env           *env
	files         []ShapeFile
	unexpanded    map[string]int64 // invocations its generation left unexpanded, by reason
}

// generateShapes runs the front end's walk over the crates under root (paths: their manifests and sources,
// slash-separated, relative to root) for the target whose cfg atoms hold, and returns every library crate's
// surface and env in dependency order. A crate's identity is its package name (a dependency's surfaces key it).
// deps are crates already generated (a dependency the input does not hold), by name.
func (l *Language) generateShapes(ctx context.Context, root string, paths []string, atoms []string,
	deps map[string]*surface) ([]*shapeCrate, error) {
	return l.walkShapes(ctx, root, paths, atoms, deps, nil)
}

// walkShapes is generateShapes, handing each member file's fragment (the declaration walk's output: its declaration
// rows, with their positions) to capture when it is not nil.
func (l *Language) walkShapes(ctx context.Context, root string, paths []string, atoms []string,
	deps map[string]*surface, capture func(sc *shapeCrate, file string, fragment []byte)) ([]*shapeCrate, error) {
	src := &readOnce{dir: dirSource(root), text: map[string][]byte{}, decl: map[string][]string{}}
	files := make([]lang.File, 0, len(paths))
	parsed := make([]run.Result, 0, len(paths))
	sums := map[string]string{}
	sort.Strings(paths)
	// read records a file's content hash (of its text as read, blanked): a manifest's at once, a source file's when
	// a module tree reaches it
	read := func(i int) error {
		b, err := src.Read(files[i].Path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		sums[files[i].Path], files[i].Content = fmt.Sprintf("%x", sum), model.Hash(sum)
		return nil
	}
	for _, p := range paths {
		st, err := os.Stat(filepath.Join(root, filepath.FromSlash(p)))
		if err != nil {
			return nil, err
		}
		// every input is a library's source or manifest (the generator is given no tests, benches or examples)
		f := lang.File{Path: p, Size: st.Size(), Class: model.CodeClassSource, Role: lang.RoleSource}
		if manifestNames[path.Base(p)] {
			f.Class, f.Role = model.CodeClassConfig, lang.RoleManifest
		}
		files = append(files, f)
		parsed = append(parsed, run.Result{State: run.StateDone})
	}
	// a source file is read and parsed when the library's module tree reaches it for the target: the others
	// (another platform's modules, tests, benches, examples) are never read; a manifest has an empty header
	lazy := func(i int) ([]byte, error) {
		if err := read(i); err != nil {
			return nil, err
		}
		out, err := l.parseFile(ctx, files[i], src)
		if err != nil {
			return nil, fmt.Errorf("parsing %s: %w", files[i].Path, err)
		}
		return out, nil
	}
	for i, f := range files {
		if f.Role != lang.RoleSource {
			if err := read(i); err != nil {
				return nil, err
			}
			out, err := l.parseFile(ctx, f, src)
			if err != nil {
				return nil, fmt.Errorf("parsing %s: %w", f.Path, err)
			}
			parsed[i].Output = out
		}
	}
	tg := &cfgTarget{atoms: map[string]bool{}}
	for _, a := range atoms {
		tg.atoms[a] = true
	}
	// the generator runs outside any index run, with no claim of its own: the smallest supported claim, at the
	// process's CPUs (a crate whose walk estimate exceeds that budget walks alone, never fails)
	lim, err := capacity.Effective(capacity.MinClaimBytes(), runtime.GOMAXPROCS(0))
	if err != nil {
		return nil, err
	}
	p, err := newTargetPlan(ctx, l, files, parsed, src, tg, lazy, lim)
	if err != nil {
		return nil, err
	}
	if err := p.lazy.failure(); err != nil {
		return nil, err // a file the module tree reaches does not parse: the generation fails, as it always has
	}
	for _, u := range p.units {
		if u.target.kind == kindLib {
			u.id = u.pkg.name // a library crate's identity in the shapes is its package name (std, core, serde)
		}
	}
	surfaces := map[string]*surface{}
	for k, s := range deps {
		surfaces[k] = s
	}
	var out []*shapeCrate
	for _, m := range p.manifests {
		if m.err != "" {
			return nil, fmt.Errorf("manifest %s: %s", m.path, m.err)
		}
	}
	for _, pk := range p.pkgs {
		if pk.err != "" {
			return nil, fmt.Errorf("package %s: %s", pk.m.path, pk.err)
		}
	}
	for i, u := range p.units {
		if u.target.kind != kindLib {
			continue
		}
		if u.err != "" {
			return nil, fmt.Errorf("crate %s: %s", u.name, u.err)
		}
		root, ok := p.byPath[u.target.root]
		if !ok {
			return nil, fmt.Errorf("crate %s: root %s is not among the inputs", u.name, u.target.root)
		}
		ux, err := p.expandUnit(ctx, u, root, surfaces)
		if err != nil {
			return nil, fmt.Errorf("crate %s: %w", u.name, err)
		}
		// the one walk of the library's tree (with its dependencies' macros) gives its members, each its own
		u.members, u.fails = ux.members, ux.fails
		for k := range u.members {
			u.members[k].owned = true
			p.owner[u.members[k].file] = i
		}
		t := p.table(i, surfaces, ux)
		s, outside := t.exportSurface()
		s.rules = ux.env.exported
		vis := &visibility{items: outside, mods: map[string]bool{}}
		for c := range s.containers {
			vis.mods[c] = true
		}
		e := newEnv()
		e.crate = u.id
		sc := &shapeCrate{name: u.id, version: u.pkg.version, surface: s, env: e, unexpanded: ux.env.fails}
		for _, m := range u.members {
			f := p.files[m.file]
			sc.files = append(sc.files, ShapeFile{Path: f.Path, SHA: sums[f.Path]})
			if !p.target.holds(m.cond) {
				continue
			}
			content, err := src.Read(f.Path)
			if err != nil {
				return nil, err
			}
			fe := ux.files[m.file]
			if fe == nil {
				return nil, fmt.Errorf("crate %s: member %s was not walked", u.id, f.Path)
			}
			frag, _, err := p.fileFragment(ctx, u, m, content, t, vis, e, fe)
			if err != nil {
				return nil, fmt.Errorf("crate %s, %s: %w", u.id, f.Path, err)
			}
			if capture != nil {
				capture(sc, f.Path, frag)
			}
		}
		e.index() // the method lookup reads the env's by-name and by-trait indexes, as a shape loaded from a record has them
		sc.files = append(sc.files, ShapeFile{Path: u.pkg.m.path, SHA: sums[u.pkg.m.path]})
		surfaces[u.id] = s
		out = append(out, sc)
	}
	if err := p.lazy.failure(); err != nil {
		return nil, err
	}
	return out, nil
}
