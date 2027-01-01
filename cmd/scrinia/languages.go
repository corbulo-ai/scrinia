package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/indexer"
	"github.com/corbulo-ai/scrinia/internal/local"
	"github.com/corbulo-ai/scrinia/internal/registry"
)

// tools are the programs the languages that are read by their own parser need. Go, TypeScript, JavaScript, Rust and Solidity need none.
type tools struct {
	python, java, ruby      string
	clang, clangxx, llvmCfg string
}

// language is one of those: its name, the endings of its files, what it needs, the flag that names it and how it is looked for.
type language struct {
	name, needs, flag string
	endings           []string
	find              func(ctx context.Context, t *tools, given, emitters string) error
}

func languages() []language {
	return []language{
		{"Python", "Python 3.10 to 3.14", "-python", []string{".py"}, func(ctx context.Context, t *tools, given, _ string) error {
			return first(candidates(given, "python3.14", "python3.13", "python3.12", "python3.11", "python3.10", "python3"), &t.python, func(p string) error {
				_, err := registry.PythonLanguages(ctx, p)
				return err
			})
		}},
		{"Java", "a JDK 21", "-java", []string{".java"}, func(ctx context.Context, t *tools, given, emitters string) error {
			names := []string{"java"}
			if jdk := os.Getenv("JAVA_HOME"); jdk != "" {
				names = append([]string{filepath.Join(jdk, "bin", "java")}, names...)
			}
			return first(candidates(given, names...), &t.java, func(p string) error { return registry.CheckJava(ctx, p, emitters) })
		}},
		{"Ruby", "Ruby 3.4", "-ruby", []string{".rb"}, func(ctx context.Context, t *tools, given, _ string) error {
			return first(candidates(given, "ruby3.4", "ruby"), &t.ruby, func(p string) error { return registry.CheckRuby(ctx, p) })
		}},
		{"C and C++", "clang 14 with its development headers (" + clangPackages + ")", "-clang", []string{".c", ".h", ".cc", ".cpp", ".cxx", ".hh", ".hpp", ".hxx"},
			func(ctx context.Context, t *tools, given, emitters string) error {
				return first(candidates(given, clangPrograms...), &t.clang, func(p string) error {
					cxx, cfg, err := besideClang(p)
					if err != nil {
						return err
					}
					if err := registry.CheckClang(ctx, p, cxx, cfg, emitters); err != nil {
						return err
					}
					t.clangxx, t.llvmCfg = cxx, cfg
					return nil
				})
			}},
	}
}

// besideClang are the C++ driver and the llvm-config of the clang at p: the programs beside it with its ending ("-14").
func besideClang(p string) (cxx, llvmConfig string, err error) {
	dir, base := filepath.Split(p)
	ending, ok := strings.CutPrefix(base, "clang")
	if !ok {
		return "", "", fmt.Errorf("%s: want a program called clang or clang-14", p)
	}
	cxx, llvmConfig = filepath.Join(dir, "clang++"+ending), filepath.Join(dir, "llvm-config"+ending)
	for _, need := range []string{cxx, llvmConfig} {
		if _, err := os.Stat(need); err != nil {
			return "", "", fmt.Errorf("%s is needed beside %s: %w", filepath.Base(need), p, err)
		}
	}
	return cxx, llvmConfig, nil
}

// candidates are the programs to try: the one given alone, else each of names that is there.
func candidates(given string, names ...string) []string {
	if given != "" {
		names = []string{given}
	}
	var out []string
	for _, n := range names {
		p, err := exec.LookPath(n)
		if err != nil {
			continue
		}
		if p, err = filepath.Abs(p); err == nil && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

var errNotFound = errors.New("not found")

// first sets out to the first program that check takes; without one it says why each was refused.
func first(programs []string, out *string, check func(string) error) error {
	if len(programs) == 0 {
		return errNotFound
	}
	var why []error
	for _, p := range programs {
		err := check(p)
		if err == nil {
			*out = p
			return nil
		}
		why = append(why, fmt.Errorf("%s cannot be used: %w", p, err))
	}
	return errors.Join(why...)
}

// toolFlags are the programs the command line names, by the flag.
type toolFlags map[string]*string

// found looks for the program of every language wanted says yes to. A program the command line names that cannot be used is an error;
// one that was looked for and not found leaves its language unread, with the reason under its name.
func found(ctx context.Context, h local.Home, given toolFlags, wanted func(language) bool) (tools, map[string]error, error) {
	var t tools
	unread := map[string]error{}
	for _, l := range languages() {
		named := ""
		if p := given[l.flag]; p != nil {
			named = *p
		}
		if named == "" && !wanted(l) {
			continue
		}
		if err := l.find(ctx, &t, named, h.Dir("cache", indexer.EmittersDir)); err != nil {
			if ctx.Err() != nil {
				return tools{}, nil, ctx.Err()
			}
			if named != "" {
				return tools{}, nil, usage("%s %s: %w", l.flag, named, err)
			}
			unread[l.name] = err
		}
	}
	return t, unread, nil
}

func runDoctor(ctx context.Context, std streams, args []string) error {
	fs := flags("doctor", std)
	if err := parse(fs, args); err != nil {
		return err
	}
	h, err := local.OpenHome()
	if err != nil {
		return err
	}
	t, unread, err := found(ctx, h, nil, func(language) bool { return true })
	if err != nil {
		return err
	}
	for _, name := range []string{"Go", "TypeScript and JavaScript", "Rust", "Solidity"} {
		fmt.Fprintf(std.out, "yes  %-26s built in\n", name)
	}
	with := map[string]string{"Python": t.python, "Java": t.java, "Ruby": t.ruby, "C and C++": t.clang}
	for _, l := range languages() {
		if err := unread[l.name]; err != nil {
			fmt.Fprintf(std.out, "no   %-26s needs %s; %s\n", l.name, l.needs, strings.ReplaceAll(err.Error(), "\n", "; "))
			continue
		}
		fmt.Fprintf(std.out, "yes  %-26s %s\n", l.name, with[l.name])
	}
	if free, err := local.FreeMemory(); err != nil {
		fmt.Fprintf(std.out, "\nmemory: not known (%v): give -memory\n", err)
	} else {
		fmt.Fprintf(std.out, "\nmemory: %s free; a run uses half of it unless -memory says otherwise\n", local.Sized(free))
	}
	fmt.Fprintf(std.out, "files:  %s\n", h)
	return nil
}
