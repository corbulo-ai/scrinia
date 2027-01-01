// Package ruby is Ruby on the kit. Prism, the interpreter's own parser, reads each file (rbemit); this package
// resolves what Ruby fixes in source (the program's classes and modules, however many files open them, their
// ancestors, constants by Ruby's lookup, a method's locals and blocks) and hands the kit checked trees. Ruby states
// no types: a call is exact only where the source makes its callee certain (self's methods and a receiver of a class
// the source fixes, through the ancestors; a class named directly); every other call is open by its method's name,
// never guessed.
package ruby

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/kit/front"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/ruby/rbemit"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// ID is the identity of the Ruby language.
const ID model.LanguageID = 9

// Package is the build unit every Ruby declaration of the repository is named under: constants are global, and a
// program's files load each other's classes without naming them (Rails' autoloading), so the checkout is one program.
const Package = "ruby/program"

// Lib is the library package every declaration outside the repository is named under: Ruby's core, its standard
// library and the gems, by the constant path Ruby gives them (Array, ActiveRecord::Base).
const Lib = "ruby"

// Language is Ruby on the kit: the front.Hooks the kit runs.
type Language struct {
	rb   rbemit.Interpreter
	t    *table
	core *core
}

// New is Ruby run by interpreter rb.
func New(rb rbemit.Interpreter) (*front.Language, error) {
	l, err := Hooks(rb)
	if err != nil {
		return nil, err
	}
	return front.New(l)
}

// Hooks is what the kit runs of Ruby (New), for a test that changes a part of it.
func Hooks(rb rbemit.Interpreter) (*Language, error) {
	t, err := newTable()
	if err != nil {
		return nil, err
	}
	c, err := readCore()
	if err != nil {
		return nil, err
	}
	return &Language{rb: rb, t: t, core: c}, nil
}

// ID is Ruby's identity.
func (*Language) ID() model.LanguageID { return ID }

// UnsetField is zero: an instance variable nothing set reads as nil (lang.UnsetFields).
func (*Language) UnsetField() store.UnsetField { return store.UnsetZero }

// Name is Ruby's name.
func (*Language) Name() string { return "Ruby" }

// Package is the unit's identity.
func (*Language) Package() string { return Package }

// BlockingIO is true: a Ruby library call returns when its work is done (lang.BlockingIO).
func (*Language) BlockingIO() bool { return true }

// Code is Ruby's code version: the code its units run (codePackages), with the core list and the node type list it
// reads mixed in.
func (*Language) Code() ([32]byte, error) {
	v, err := codeversion.OfPackages(codePackages...)
	if err != nil {
		return v, err
	}
	h := sha256.Sum256([]byte(coreList + "\x00" + typeList))
	return codeversion.Salted(v, string(h[:])), nil
}

// Emitter is the emitter's and the interpreter's identity.
func (l *Language) Emitter() []byte { return l.rb.Identity[:] }

// rubyNames are the files of Ruby code named by their whole name.
var rubyNames = map[string]bool{"Rakefile": true, "Gemfile": true}

// Claims reports Ruby source files: .rb, Rake's .rake files and Rakefile, a gem's .gemspec, Rack's config.ru, Bundler's
// Gemfile.
func (*Language) Claims(p string) bool {
	switch path.Ext(p) {
	case ".rb", ".rake", ".gemspec", ".ru":
		return true
	}
	return rubyNames[path.Base(p)]
}

// Compiled reports every claimed file: Prism reads each.
func (l *Language) Compiled(p string) bool { return l.Claims(p) }

// Rows is the construct table.
func (l *Language) Rows() []translate.Row { return l.t.rows }

// FunctionRow is DefNode's row.
func (l *Language) FunctionRow() uint16 { return l.t.row("DefNode") }

// Runtime reports no package: the interpreter is below the language.
func (*Language) Runtime(string) bool { return false }

// MembersByName reports that a call on a receiver of no class the source fixes names the method only (x.close: any
// method of the name may run): the unit's method sets (front.MethodSets) type no such receiver.
func (*Language) MembersByName() bool { return true }

// Access states that every method carries the visibility private, protected and public give it, and every other
// declaration is public (Ruby has no other access).
func (*Language) Access() model.DeclaredAccess { return model.DeclaredAccessStated }

// EntryRuns states that a file's top level runs once, when it is loaded, and so does a main block; a test runs under
// its runner, one at a time (Minitest's and RSpec's default; their parallel modes are configured outside the source).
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

// Classify is the file's class: a test by the runners' rules (RSpec's *_spec.rb, Minitest's and Rails' *_test.rb
// and test_*.rb, and every file under a spec/ or test/ directory: their helpers and factories), every other file
// source.
func (*Language) Classify(p string, content []byte) (lang.Classification, error) {
	class := model.CodeClassSource
	if isTestFile(p) && !loadedCode(p, content) {
		class = model.CodeClassTest
	}
	return lang.Classification{Class: class, Role: lang.RoleSource}, nil
}

// loadedCode reports a file that only its name or a folder's makes a test, under app/ or lib/, where the code lies that a
// program loads, with nothing in it that a runner runs: lib/api/hooks/trigger_test.rb, the endpoint that sends a hook on
// trial, and app/services/integrations/test/group_service.rb, the service behind it. A spec/ or test/ that app/ or lib/ lies
// in is the project's or a gem's folder of tests, and everything in it is one.
func loadedCode(p string, content []byte) bool {
	dirs := strings.Split(path.Dir(p), "/")
	loaded := slices.IndexFunc(dirs, func(d string) bool { return d == "app" || d == "lib" })
	tests := slices.IndexFunc(dirs, func(d string) bool { return d == "spec" || d == "test" })
	return content != nil && loaded >= 0 && (tests < 0 || loaded < tests) && !runnable.Match(content)
}

// runnable is what every test file of RSpec, Minitest and test-unit holds: a group or an example, a test case's class or a
// test's method, or the runner it loads.
var runnable = regexp.MustCompile(`(?m)\b(RSpec|Minitest|Test::Unit)\b|class\s+[A-Za-z:]+\s*<\s*[A-Za-z:]*TestCase\b|^\s*(describe|context|feature|it|specify|test)\b[ (]+["':A-Z]|^\s*def test_|require(_relative)?[ (]+["'].*(spec|test)_helper`)

func isTestFile(p string) bool {
	base := path.Base(p)
	if strings.HasSuffix(base, "_spec.rb") || strings.HasSuffix(base, "_test.rb") || strings.HasPrefix(base, "test_") && path.Ext(base) == ".rb" {
		return true
	}
	for _, seg := range strings.Split(path.Dir(p), "/") {
		if seg == "spec" || seg == "test" {
			return true
		}
	}
	return false
}

// Decode reads one file's document (front.Decoder).
func (*Language) Decode(b []byte) any { return decodeTree(b) }

// Trees reads every file's document and translates the program (program.go).
func (l *Language) Trees(outs []front.Output) ([]*ctree.File, error) {
	return l.TreesFailed(outs, nil, nil)
}

// TreesFailed is Trees knowing the files the emitter failed on: their classes are the repository's, unread, so a
// constant that only they could define is open, never a library's.
func (l *Language) TreesFailed(outs []front.Output, failed []string, _ map[string][]byte) ([]*ctree.File, error) {
	return l.readProgram(outs, failed)
}

// BatchMemory is the emitter process's resident bytes over n files (rbemit.Memory); it reads no context files.
func (*Language) BatchMemory(n, _ int) int64 { return rbemit.Memory(n) }

// Context is none: Prism reads each file alone.
func (*Language) Context(string, []string) (int, error) { return 0, nil }

// MinBatch is the fewest files worth an interpreter of their own (rbemit.MinBatch).
func (*Language) MinBatch() int { return rbemit.MinBatch }

// EmitBatch runs the emitter over paths, files of the checkout materialised at dir, in one interpreter process. A
// file Prism rejected is a *front.Rejected with Prism's messages; a file the emitter could not read or failed on is
// its own failure.
func (l *Language) EmitBatch(ctx context.Context, dir string, _, paths []string, _ int64,
	out func(path string, b []byte, err error) error) error {
	return l.rb.Run(ctx, dir, l.t.types, paths, func(p string, b []byte) error {
		if err := docFailure(b); err != nil {
			return out(p, nil, err)
		}
		return out(p, b, nil)
	})
}

// docFailure is why a document holds no tree: Prism's errors (a *front.Rejected), a node type the table lacks, a file
// the emitter could not read or failed on; nil for a tree.
func docFailure(b []byte) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	var key string
	for i := 0; i < 4; i++ { // {, "path", its value, the next member's name
		t, err := dec.Token()
		if err != nil {
			return fmt.Errorf("reading the emitter's document: %w", err)
		}
		if i == 3 {
			key, _ = t.(string)
		}
	}
	switch key {
	case "tree":
		return nil
	case "errors":
		var errs []rejection
		if err := dec.Decode(&errs); err != nil {
			return fmt.Errorf("reading Prism's errors: %w", err)
		}
		var msg []string
		for _, e := range errs {
			msg = append(msg, fmt.Sprintf("at byte %d: %s", e.At, e.Message))
		}
		return &front.Rejected{Err: fmt.Errorf("the parser (Prism) rejected the file: %s", strings.Join(msg, "; "))}
	case "unknown", "unread", "crash":
		var s string
		if err := dec.Decode(&s); err != nil {
			return fmt.Errorf("reading the emitter's %s: %w", key, err)
		}
		switch key {
		case "unknown":
			return fmt.Errorf("a node of type %s, which no row of the construct table names", s)
		case "unread":
			return fmt.Errorf("the emitter could not read the file: %s", s)
		}
		return fmt.Errorf("the emitter failed on the file: %s", s)
	}
	return errors.New("the emitter's document holds no tree and no failure")
}
