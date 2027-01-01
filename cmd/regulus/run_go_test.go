package main

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// builtGo are the Go programs in one binary for each way that they are run: one for each program would take longer to link than to run.
type builtGo struct {
	programs map[string]string   // the folder of each, by what stands in its files (filesIn)
	declared map[string][]string // of each folder, the places of the functions that can be called
	of       map[wayToRun]string // the binary
	in       map[wayToRun]string // and where the files are that it was built of
}

type wayToRun struct {
	goesOn       bool
	architecture string // "" for that of the machine
}

var (
	goPrograms sync.Once
	goBuilt    *builtGo
)

// buildGo builds the Go programs of these folders, once; it is called before they run beside each other, so that none waits for it.
func buildGo(t *testing.T, folders ...string) {
	t.Helper()
	goPrograms.Do(func() {
		b := &builtGo{programs: map[string]string{}, declared: map[string][]string{}, of: map[wayToRun]string{}, in: map[wayToRun]string{}}
		var all []map[string]string
		for _, folder := range folders {
			archives, err := filepath.Glob(filepath.Join(folder, "go*.txtar"))
			ok(t, err)
			for _, archive := range archives {
				files := heldfixture.Read(t, archive).Files
				maps.DeleteFunc(files, func(name, _ string) bool { return strings.HasSuffix(name, "_test.go") })
				b.programs[fmt.Sprint(files)] = fmt.Sprint("p", len(all))
				all = append(all, files)
			}
		}
		calls, err := os.ReadFile("testdata/calls.go.txt")
		ok(t, err)
		builds := map[wayToRun]*exec.Cmd{}
		said := map[wayToRun]*strings.Builder{}
		for _, way := range []wayToRun{{}, {goesOn: true}, {goesOn: true, architecture: "386"}} {
			to := lasts{t}.TempDir()
			ok(t, b.write(to, string(calls), all, way.goesOn))
			b.in[way], b.of[way] = to, filepath.Join(to, "calls")
			// its panics are read by the file's place: not as a GOFLAGS with -trimpath would have it
			build := exec.CommandContext(t.Context(), "go", "test", "-c", "-trimpath=false", "-vet=off", "-o", b.of[way], ".")
			build.Dir, build.Env = to, append(os.Environ(), "GOWORK=off")
			if way.architecture != "" {
				build.Env = append(build.Env, "GOARCH="+way.architecture, "CGO_ENABLED=0")
			}
			said[way] = &strings.Builder{}
			build.Stdout, build.Stderr = said[way], said[way]
			ok(t, build.Start())
			builds[way] = build
		}
		for way, build := range builds {
			if err := build.Wait(); err != nil {
				t.Fatalf("%+v: %v: %s", way, err, said[way])
			}
		}
		goBuilt = b
	})
	if goBuilt == nil {
		t.Fatal("the test that built the programs first could not")
	}
}

var (
	moduleIs  = regexp.MustCompile(`(?m)^module (\S+)$`)
	packageIs = regexp.MustCompile(`(?m)^package (\w+)`)
)

// write writes the programs as modules beside each other, and a package that calls their functions. A program keeps its own version of
// the language, and its lines. Its main package gets another name, for none can import main.
func (b *builtGo) write(to, calls string, all []map[string]string, goesOn bool) error {
	var requires, imports, sets strings.Builder
	for i, files := range all {
		name := fmt.Sprint("p", i)
		module := moduleIs.FindStringSubmatch(files["go.mod"])
		if module == nil {
			return fmt.Errorf("the program %d says no module", i)
		}
		own := "example.com/" + name
		fmt.Fprintf(&requires, "require %s v0.0.0\nreplace %s => ./%s\n", own, own, name)
		packages, functions := map[string]string{}, map[string][]string{}
		for file, text := range files {
			in := path.Dir(file)
			at := filepath.Join(to, name, filepath.FromSlash(file))
			if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
				return err
			}
			if file == "go.mod" {
				text = moduleIs.ReplaceAllString(text, "module "+own)
			}
			if !strings.HasSuffix(file, ".go") {
				if err := os.WriteFile(at, []byte(text), 0o600); err != nil {
					return err
				}
				continue
			}
			changed, of, declared := changed(text, goesOn)
			if of == "main" {
				of = name
				changed = packageIs.ReplaceAllString(changed, "package "+name)
			}
			packages[in] = of
			for line, f := range declared {
				place := fmt.Sprintf("%s:%d", file, line)
				functions[in] = append(functions[in], fmt.Sprintf("%q: %s,", name+"/"+place, f))
				if !slices.Contains(b.declared[name], place) {
					b.declared[name] = append(b.declared[name], place)
				}
			}
			changed = strings.ReplaceAll(changed, `"`+module[1]+"/", `"`+own+"/")
			if err := os.WriteFile(at, []byte(changed), 0o600); err != nil {
				return err
			}
		}
		for in, of := range packages {
			text := fmt.Sprintf("package %s\n\nvar CallsOnce func(func())\n\nfunc once(do func()) { CallsOnce(do) }\n\nvar CallsOf = map[string]any{\n%s\n}\n", of, strings.Join(functions[in], "\n"))
			if err := os.WriteFile(filepath.Join(to, name, in, "calls_of.go"), []byte(text), 0o600); err != nil {
				return err
			}
			as := name + strings.ReplaceAll(strings.Trim(in, "."), "/", "_")
			fmt.Fprintf(&imports, "import %s %q\n", as, path.Join(own, in))
			fmt.Fprintf(&sets, "\t%s.CallsOnce = once\n\tmaps.Copy(functions, %s.CallsOf)\n", as, as)
		}
	}
	return errors.Join(
		os.WriteFile(filepath.Join(to, "go.mod"), []byte("module example.com/calls\n\ngo 1.25\n\n"+requires.String()), 0o600),
		os.WriteFile(filepath.Join(to, "calls_test.go"), []byte("package calls\n\n"+calls), 0o600),
		os.WriteFile(filepath.Join(to, "functions_test.go"), []byte("package calls\n\nimport \"maps\"\n"+imports.String()+"\nvar functions = map[string]any{}\n\nfunc init() {\n"+sets.String()+"}\n"), 0o600))
}

// filesIn is what stands in the files of the folder, by their names.
func filesIn(t *testing.T, dir string) string {
	t.Helper()
	files := map[string]string{}
	ok(t, filepath.WalkDir(dir, func(at string, is fs.DirEntry, err error) error {
		if err != nil || is.IsDir() {
			return err
		}
		text, err := os.ReadFile(at)
		if err != nil {
			return err
		}
		name, err := filepath.Rel(dir, at)
		files[filepath.ToSlash(name)] = string(text)
		return err
	}))
	return fmt.Sprint(files)
}
