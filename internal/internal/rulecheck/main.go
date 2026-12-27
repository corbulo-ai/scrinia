// Command rulecheck validates a file of library behaviour rules (one JSON record per library function, the format
// of internal/catalog/record) against the library's source and, optionally, an oracle table, so a rule file
// written by anyone can be checked mechanically before it is trusted. -cells names another module's rule file whose
// cell lines (declared cells, catalog.Cell) the rules may name. It prints one line per finding and exits 0
// only when there is none. It reads only local files and never downloads a module.
//
//	go run ./internal/internal/rulecheck [-lang go|rust|solidity] -rules rules.jsonl [-rules more.jsonl ...] [-oracles oracles.txt] -src <module dir> -module <path>@<version> [-std $(go env GOROOT)/src]
//
// -src is a local directory holding the library's source at -module's version (a module cache directory, or
// $(go env GOROOT)/src with -module std@<the release in GOROOT/VERSION> for the standard library). Every rule must
// name that module and state a version range that holds that version. -rules may be given once per rule file of the module: the files are also
// checked together (one callee stated by two files for a common version). -std names the standard library's source
// root: a module's standard-library imports are read there (a callback naming context.Context#Value is confirmed);
// without it they are not read and what depends on them cannot be confirmed. -deps names a module cache root: a
// source may then cite a module the library's own go.mod requires, at exactly the required version (module@version),
// read under that root; any other module's citation is refused.
//
// -lang rust: -src is rust-src's library/ with -module std@<the release of the embedded std shapes>, or a crate's
// source (a cargo registry directory <crate>-<version>) with -module <crate>@<version>, a version the embedded
// crate stubs hold. -lang solidity: -src is a package's root (its package.json names -module), e.g.
// openzeppelin-contracts/contracts with -module @openzeppelin/contracts@5.7.0. Both read the library through their
// front end (lang/rust, lang/solidity); -std and -deps are Go's only.
//
//	go run ./internal/internal/rulecheck skeleton [-lang rust|solidity] -src <module dir> -module <path>@<version> -out <dir>
//
// writes the skeleton of a module's rules (skeleton.go): one incomplete rule per exported function and method, and
// a note of what each declaration says, for whoever fills in the behaviour.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
)

// fileList is a flag given once per file.
type fileList []string

func (f *fileList) String() string { return strings.Join(*f, ",") }

func (f *fileList) Set(v string) error {
	if v == "" {
		return errors.New("an empty file name")
	}
	*f = append(*f, v)
	return nil
}

func main() { os.Exit(realMain(os.Args[1:], os.Stdout, os.Stderr)) }

func realMain(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "skeleton" {
		return skeletonMain(args[1:], stdout, stderr)
	}
	var o options
	fs := flag.NewFlagSet("rulecheck", flag.ContinueOnError)
	fs.SetOutput(stderr)
	rules := fileList{}
	fs.Var(&rules, "rules", "a rules file: one JSON record per line (required; repeat for each file of the module)")
	fs.StringVar(&o.lang, "lang", "go", "the library's language: go, rust or solidity (its declarations are read through that front end)")
	fs.StringVar(&o.oracles, "oracles", "", "an oracle table to judge the rules against (optional)")
	fs.StringVar(&o.src, "src", "", "a local directory holding the library's source (required)")
	deps := fileList{}
	fs.Var(&deps, "deps", "a module cache root (Go: a source may cite a module the library's go.mod requires, at that version) or a cargo registry source root (Rust: a crate the library's Cargo.lock pins, at that version) (optional; repeat per root)")
	cellFiles := fileList{}
	fs.Var(&cellFiles, "cells", "a rules file of another module whose cell lines the rules may name (its rules are not checked) (optional; repeat per file)")
	fs.StringVar(&o.std, "std", "", "$(go env GOROOT)/src: a module's standard-library imports are read there, so its rules can name a standard-library interface (optional)")
	module := fs.String("module", "", "the library's module path and the version of the source under -src, path@version; std@<release> for the standard library (required)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	o.rules = rules
	o.deps = deps
	o.cellFiles = cellFiles
	if len(o.rules) == 0 || o.src == "" || *module == "" {
		return fail(stderr, "rulecheck: -rules, -src and -module are required\n")
	}
	var ok bool
	if o.module, o.version, ok = cutLast(*module, "@"); !ok || o.module == "" || !c.ValidVersion(o.version) {
		return fail(stderr, fmt.Sprintf("rulecheck: -module %q is not <module path>@<version>\n", *module))
	}
	rep, err := run(o)
	if err != nil {
		return fail(stderr, "rulecheck: "+err.Error()+"\n")
	}
	text := make([]string, 0, len(rep.findings)+2)
	for _, f := range rep.findings {
		text = append(text, f.String())
	}
	text = append(text, fmt.Sprintf("%d rules, %d findings", rep.rules, len(rep.findings)),
		fmt.Sprintf("rules complete: %d, incomplete: %d", rep.complete, rep.notFully))
	if _, err := io.WriteString(stdout, strings.Join(text, "\n")+"\n"); err != nil {
		return fail(stderr, "rulecheck: writing the report: "+err.Error()+"\n")
	}
	if len(rep.findings) > 0 {
		return 1
	}
	return 0
}

// fail writes a message to stderr and returns the usage-or-input-error exit code.
func fail(stderr io.Writer, msg string) int {
	if _, err := io.WriteString(stderr, msg); err != nil {
		return 3
	}
	return 2
}

// skeletonMain is the command line of the skeleton mode:
//
//	rulecheck skeleton -src <module dir> -module <path>@<version> -out <dir>
func skeletonMain(args []string, stdout, stderr io.Writer) int {
	var o skeletonOptions
	flags := flag.NewFlagSet("rulecheck skeleton", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&o.lang, "lang", "go", "the library's language: go, rust or solidity")
	flags.StringVar(&o.src, "src", "", "the module's source: a module cache directory, or $(go env GOROOT)/src for std (required)")
	module := flags.String("module", "", "the module path and the version of the source under -src, path@version (required)")
	flags.StringVar(&o.out, "out", "", "the directory rules.jsonl and notes.jsonl are written into; existing files are not overwritten (required)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if o.src == "" || *module == "" || o.out == "" || flags.NArg() != 0 {
		return fail(stderr, "rulecheck skeleton: -src, -module and -out are required, and nothing else\n")
	}
	var ok bool
	if o.module, o.version, ok = cutLast(*module, "@"); !ok || o.module == "" || !c.ValidVersion(o.version) {
		return fail(stderr, fmt.Sprintf("rulecheck skeleton: -module %q is not <module path>@<version>\n", *module))
	}
	rep, err := skeleton(o)
	if err != nil {
		return fail(stderr, "rulecheck skeleton: "+err.Error()+"\n")
	}
	text := make([]string, 0, len(rep.skipped)+1)
	for _, s := range rep.skipped {
		text = append(text, "not read: "+s)
	}
	text = append(text, fmt.Sprintf("%d packages, %d rules", rep.packages, rep.rules))
	if _, err := io.WriteString(stdout, strings.Join(text, "\n")+"\n"); err != nil {
		return fail(stderr, "rulecheck skeleton: writing the report: "+err.Error()+"\n")
	}
	return 0
}
