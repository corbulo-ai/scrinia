// Package java is Java on the kit. javac reads each batch of the unit's files (javaemit): it binds every name, picks
// every overload and attributes every expression's type, so this package resolves nothing itself; it reads javac's
// attributed trees into checked trees.
package java

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/kit/front"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/java/javaemit"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// ID is the identity of the Java language.
const ID model.LanguageID = 8

// Package is the build unit every Java declaration of the repository is named under.
const Package = "java/program"

// Release is the language level javac reads every file at: the newest the pinned JDK reads, which reads the source
// of every earlier level but for what a later one removed.
const Release = javaemit.Major

// Language is Java on the kit: the front.Hooks the kit runs.
type Language struct {
	em   *javaemit.Emitter
	t    *table
	libs *libraries // of the run that the hooks are made for (ForRun)
	// annotations are the annotations that register what they are on (Annotation), annotationsDigest what the code version has of them
	annotations       annotationTable
	annotationsDigest string
}

// New is Java run by emitter em, registers what a framework reads of a program's classes.
func New(em *javaemit.Emitter, registers Registers) (*front.LibraryLanguage, error) {
	t, err := newTable()
	if err != nil {
		return nil, err
	}
	as, digest, err := newAnnotationTable(registers)
	if err != nil {
		return nil, err
	}
	return front.NewLibraries(&Language{em: em, t: t, annotations: as, annotationsDigest: digest})
}

// ID is Java's identity.
func (*Language) ID() model.LanguageID { return ID }

// UnsetField is zero: every field of a new object starts as the default value of its type (lang.UnsetFields).
func (*Language) UnsetField() store.UnsetField { return store.UnsetZero }

// Name is Java's name.
func (*Language) Name() string { return "Java" }

// Package is the unit's identity.
func (*Language) Package() string { return Package }

// BlockingIO is true: a Java library call returns when its work is done (lang.BlockingIO).
func (*Language) BlockingIO() bool { return true }

// Code is Java's code version (codeversion: the code its units run, codePackages).
func (l *Language) Code() ([32]byte, error) {
	v, err := codeversion.OfPackages(codePackages...)
	if err != nil {
		return v, err
	}
	return codeversion.Salted(v, l.annotationsDigest), nil
}

// Emitter is the emitter's and the JDK's identity.
func (l *Language) Emitter() []byte { return l.em.Identity[:] }

// Claims reports Java source files.
func (*Language) Claims(p string) bool { return path.Ext(p) == ".java" }

// Compiled reports every Java file: javac reads each.
func (*Language) Compiled(p string) bool { return path.Ext(p) == ".java" }

// Rows is the construct table.
func (l *Language) Rows() []translate.Row { return l.t.rows }

// FunctionRow is METHOD's row.
func (l *Language) FunctionRow() uint16 { return l.t.row("METHOD") }

// Runtime reports no package: the JVM is below the language.
func (*Language) Runtime(string) bool { return false }

// MembersByName reports that the unit's type surface (its classes as front.MethodSets publishes them) states no
// method set: javac fixes each call's member and link dispatches over the override slots Decls.Match states, so the
// surface only names each class's type (the implementer type key a dispatch candidate is stored for, which value flow
// tells allocations apart by), and a call on a value javac could not type keeps its current treatment.
func (*Language) MembersByName() bool { return true }

// Access states that every Java declaration carries the access its modifiers give it (javac's).
func (*Language) Access() model.DeclaredAccess { return model.DeclaredAccessStated }

// EntryRuns states that a class's static initialisation and a program's main run once; a test runs under its runner,
// one at a time (JUnit's and TestNG's default: their parallel modes are configured outside the source).
func (*Language) EntryRuns(role model.CallableRole) model.EntryRuns {
	switch role {
	case model.RoleInit, model.RoleMain:
		return model.RunsOnce
	case model.RoleTestEntry:
		return model.RunsInTurn
	case model.RoleInvalid, model.RoleNone, model.RoleBenchmark, model.RoleFuzz, model.RoleExample, model.RoleSynthetic:
	}
	return model.RunsUnstated
}

// Classify is the file's class by Maven's and Gradle's source sets: a file under a source set's directory named
// test, or a Gradle test suite's (integrationTest, testFixtures, ...), is a test; every other file is source.
func (*Language) Classify(p string, _ []byte) (lang.Classification, error) {
	class := model.CodeClassSource
	if testSourceSet(p) {
		class = model.CodeClassTest
	}
	return lang.Classification{Class: class, Role: lang.RoleSource}, nil
}

// testSourceSet reports a path under src/<set>/ where set is a test source set: test, testFixtures, or one whose
// name ends in Test or Tests (Gradle's jvm-test-suite names, integrationTest), or it (Maven's integration tests).
func testSourceSet(p string) bool {
	seg := strings.Split(p, "/")
	for i := 0; i+1 < len(seg)-1; i++ {
		if seg[i] != "src" {
			continue
		}
		s := seg[i+1]
		if s == "test" || s == "testFixtures" || s == "it" || strings.HasSuffix(s, "Test") || strings.HasSuffix(s, "Tests") {
			return true
		}
	}
	return false
}

// Trees reads every file's output into its checked tree (trees.go).
func (l *Language) Trees(outs []front.Output) ([]*ctree.File, error) {
	return readUnit(outs, l.annotations)
}

// BatchMemory is the emitter process's measured resident bytes over n files and context files (javaemit.Memory).
func (*Language) BatchMemory(n, others int) int64 { return javaemit.Memory(n, others) }

// Context is the most files a process of one of the unit's programs compiles beside its batch (layout.context).
func (*Language) Context(dir string, unit []string) (int, error) {
	lay, err := layoutOf(dir, unit)
	if err != nil {
		return 0, err
	}
	most := 0
	for _, c := range lay.context {
		most = max(most, len(c))
	}
	return most, nil
}

// MinBatch is the fewest files worth a process of their own (javaemit.MinBatch).
func (*Language) MinBatch() int { return javaemit.MinBatch }

// EmitBatch runs the emitter over paths, files of the checkout materialised at dir. The unit's files are split into
// programs whose classes do not clash (layoutOf); each run of paths of one program is one emitter process, with that
// program's source roots on javac's source path and the files that path cannot find by name as its context, so a
// name another batch's file declares resolves, and a file's document does not depend on its batch.
func (l *Language) EmitBatch(ctx context.Context, dir string, unit, paths []string, mem int64,
	out func(path string, b []byte, err error) error) error {
	lay, err := layoutOf(dir, unit)
	if err != nil {
		return err
	}
	classes, _ := l.classPath()
	for len(paths) > 0 {
		k := lay.program[paths[0]]
		n := 1
		for n < len(paths) && lay.program[paths[n]] == k {
			n++
		}
		in := map[string]bool{}
		for _, p := range paths[:n] {
			in[p] = true
		}
		var others []string
		for _, p := range lay.context[k] {
			if !in[p] {
				others = append(others, p)
			}
		}
		b := javaemit.Batch{Root: dir, Files: paths[:n], Context: others, SourcePath: lay.sourcePath[k], Declared: lay.declared[k], ClassPath: classes,
			Release: Release, Kinds: l.t.kinds, Memory: mem}
		err := l.em.Run(ctx, b, func(o javaemit.Output) error {
			rej, err := rejected(o.Bytes)
			switch {
			case err != nil:
				return out(o.Path, nil, err)
			case rej:
				return out(o.Path, nil, &front.Rejected{Err: fmt.Errorf("javac's parser rejected %s", o.Path)})
			}
			return out(o.Path, o.Bytes, nil)
		})
		if err != nil {
			return err
		}
		paths = paths[n:]
	}
	return nil
}

// layout is how the unit's files are compiled: the programs they form, each file's, and of each program the
// directories on its source path and where each class it shares a name with another program's is declared.
type layout struct {
	program    map[string]int
	sourcePath [][]string
	declared   []map[string]string
	// context are, per program, its files javac cannot find through the source path by a class's name (a file
	// outside its package's directory, a file declaring a top-level class not named after it): every process of the
	// program compiles them for their declarations, so a name they declare resolves in any batch
	context [][]string
}

// place is where javac finds files: a source root (the directory above the package directories of the files under
// it), or a file whose directory is not its package's, which is compiled where it is and is no root.
type place struct {
	at      string // the root, or the file's path
	root    bool
	files   []string
	hidden  []string        // its files declaring a top-level class not named after the file
	classes []string        // the top-level classes its files are named for or declare (package.Name), each once
	has     map[string]bool // classes as a set
}

// layoutOf splits the unit's files into programs. One repository may hold two copies of a class: a variant of its
// code beside the main one (guava's android/ tree), each module of an example set. javac reads one class of a name
// in a compilation, and a class has one identity in the unit, so the copies are separate programs. Places are taken
// shallowest first, then in path order, and each joins the first program holding none of its classes; a place no
// other place shares a class with is on every program's source path. A class several places declare is named with
// where its copy is (javaemit.Batch.Declared), so each copy is a declaration of its own.
func layoutOf(dir string, files []string) (*layout, error) {
	byAt := map[string]*place{}
	var places []*place
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f)))
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", f, err)
		}
		pkg := packageOf(b)
		d := path.Dir(f)
		if d == "." {
			d = ""
		}
		suffix := strings.ReplaceAll(pkg, ".", "/")
		at, root := f, true
		switch {
		case pkg == "":
			at = d
		case d == suffix:
			at = ""
		case strings.HasSuffix(d, "/"+suffix):
			at = strings.TrimSuffix(d, "/"+suffix)
		default:
			root = false
		}
		if root && at == "" {
			at = "."
		}
		key := at
		if !root {
			key = "\x00" + f
		}
		p := byAt[key]
		if p == nil {
			p = &place{at: at, root: root, has: map[string]bool{}}
			byAt[key] = p
			places = append(places, p)
		}
		p.files = append(p.files, f)
		types := topLevelTypes(b)
		if slices.ContainsFunc(types, func(t string) bool { return t+".java" != path.Base(f) }) {
			p.hidden = append(p.hidden, f)
		}
		// a place's classes are those its files are named for, as javac's source path finds them, and every
		// top-level type they declare: a copy of a class in a file not named after it (a variant tree that renamed
		// the file) is a copy all the same, named with its place
		if name := strings.TrimSuffix(path.Base(f), ".java"); name != "package-info" && name != "module-info" {
			types = append(types, name)
		}
		for _, t := range types {
			if pkg != "" {
				t = pkg + "." + t
			}
			if !p.has[t] {
				p.has[t] = true
				p.classes = append(p.classes, t)
			}
		}
	}
	sort.Slice(places, func(i, j int) bool {
		di, dj := strings.Count(places[i].at, "/"), strings.Count(places[j].at, "/")
		if di != dj {
			return di < dj
		}
		return places[i].at < places[j].at
	})
	count := map[string]int{}
	for _, p := range places {
		for _, c := range p.classes {
			count[c]++
		}
	}
	lay := &layout{program: map[string]int{}}
	var held []map[string]bool
	var shared []string
	progOf := make([]int, len(places))
	for i, p := range places {
		k := 0
		for ; k < len(held); k++ {
			if !slices.ContainsFunc(p.classes, func(c string) bool { return held[k][c] }) {
				break
			}
		}
		if k == len(held) {
			held = append(held, map[string]bool{})
			lay.sourcePath = append(lay.sourcePath, nil)
			lay.declared = append(lay.declared, map[string]string{})
			lay.context = append(lay.context, nil)
		}
		progOf[i] = k
		alone := true
		for _, c := range p.classes {
			held[k][c] = true
			if count[c] > 1 {
				alone = false
				lay.declared[k][c] = p.at
			}
		}
		for _, f := range p.files {
			lay.program[f] = k
		}
		if p.root {
			lay.context[k] = append(lay.context[k], p.hidden...)
		} else {
			lay.context[k] = append(lay.context[k], p.files...)
		}
		if p.root && alone {
			shared = append(shared, p.at)
		} else if p.root {
			lay.sourcePath[k] = append(lay.sourcePath[k], p.at)
		}
	}
	for k := range lay.sourcePath {
		lay.sourcePath[k] = append(lay.sourcePath[k], shared...)
		sort.Strings(lay.sourcePath[k])
		sort.Strings(lay.context[k])
	}
	return lay, nil
}

// packageOf is the package a Java source declares ("" for the unnamed package): the name after the package keyword
// that starts the file's first declaration, past comments and annotations (a package-info.java's).
func packageOf(b []byte) string {
	i := 0
	skip := func() {
		for i < len(b) {
			switch {
			case b[i] == ' ' || b[i] == '\t' || b[i] == '\n' || b[i] == '\r' || b[i] == '\f':
				i++
			case bytes.HasPrefix(b[i:], []byte("\xef\xbb\xbf")):
				i += 3
			case bytes.HasPrefix(b[i:], []byte("//")):
				for i < len(b) && b[i] != '\n' {
					i++
				}
			case bytes.HasPrefix(b[i:], []byte("/*")):
				end := bytes.Index(b[i+2:], []byte("*/"))
				if end < 0 {
					i = len(b)
					return
				}
				i += end + 4
			default:
				return
			}
		}
	}
	for {
		skip()
		if i < len(b) && b[i] == '@' { // an annotation, with its parenthesised elements
			i++
			for i < len(b) && (isIdent(b[i]) || b[i] == '.') {
				i++
			}
			skip()
			if i < len(b) && b[i] == '(' {
				depth := 0
				for ; i < len(b); i++ {
					if b[i] == '(' {
						depth++
					} else if b[i] == ')' {
						depth--
						if depth == 0 {
							i++
							break
						}
					}
				}
			}
			continue
		}
		break
	}
	if !bytes.HasPrefix(b[i:], []byte("package")) || i+7 >= len(b) || isIdent(b[i+7]) {
		return ""
	}
	i += 7
	var name []byte
	for {
		skip()
		if i >= len(b) || b[i] == ';' {
			break
		}
		if !isIdent(b[i]) && b[i] != '.' {
			return ""
		}
		name = append(name, b[i])
		i++
	}
	return string(name)
}

func isIdent(c byte) bool {
	// a byte of a multi-byte UTF-8 letter has its high bit set
	return c == '_' || c == '$' || c&0x80 != 0 || unicode.IsLetter(rune(c)) || unicode.IsDigit(rune(c))
}

// topLevelTypes are the names of the top-level classes, interfaces, enums, records and annotation types a Java source
// declares, read lexically: the name after such a keyword written outside every brace and parenthesis, past
// comments and literals. A class nested in another, or named in an expression (Foo.class), is none.
func topLevelTypes(b []byte) []string {
	var out []string
	braces, parens := 0, 0
	prev := byte(0) // the last character of the previous token
	for i := 0; i < len(b); {
		c := b[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f':
			i++
			continue
		case bytes.HasPrefix(b[i:], []byte("//")):
			for i < len(b) && b[i] != '\n' {
				i++
			}
			continue
		case bytes.HasPrefix(b[i:], []byte("/*")):
			end := bytes.Index(b[i+2:], []byte("*/"))
			if end < 0 {
				return out
			}
			i += end + 4
			continue
		case bytes.HasPrefix(b[i:], []byte(`"""`)):
			end := textBlockEnd(b, i+3)
			if end < 0 {
				return out
			}
			i = end
		case c == '"' || c == '\'':
			i++
			for i < len(b) && b[i] != c && b[i] != '\n' {
				if b[i] == '\\' {
					i++
				}
				i++
			}
			i++
		case isIdent(c):
			j := i
			for j < len(b) && isIdent(b[j]) {
				j++
			}
			word := string(b[i:j])
			i = j
			if braces == 0 && parens == 0 && prev != '.' &&
				(word == "class" || word == "interface" || word == "enum" || word == "record") {
				k := i
				for k < len(b) && (b[k] == ' ' || b[k] == '\t' || b[k] == '\n' || b[k] == '\r' || b[k] == '\f') {
					k++
				}
				e := k
				for e < len(b) && isIdent(b[e]) {
					e++
				}
				if e > k && (word != "record" || e < len(b) && (b[e] == '(' || b[e] == '<' || b[e] == ' ')) {
					out = append(out, string(b[k:e]))
				}
			}
			prev = b[j-1]
			continue
		default:
			switch c {
			case '{':
				braces++
			case '}':
				braces--
			case '(':
				parens++
			case ')':
				parens--
			}
			i++
		}
		prev = b[i-1]
	}
	return out
}

// textBlockEnd is the index past the closing delimiter of the text block whose content starts at i, -1 for none.
func textBlockEnd(b []byte, i int) int {
	for ; i+2 < len(b); i++ {
		if b[i] == '\\' {
			i++
			continue
		}
		if b[i] == '"' && b[i+1] == '"' && b[i+2] == '"' {
			return i + 3
		}
	}
	return -1
}
