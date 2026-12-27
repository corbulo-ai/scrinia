package main

import (
	"bufio"
	"bytes"
	"fmt"
	"go/ast"
	"os"
	"path/filepath"
	"strings"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/catalog/record"
)

// options are the command line: version is the version of the module's source under src.
type options struct {
	rules                         []string
	oracles, src, module, version string
	lang                          string // the library's language: go, rust or solidity
	std                           string // GOROOT/src: a module's standard-library imports are read there ("" reads none)
	// deps are module cache roots: a source may cite a module the library's go.mod requires, at exactly that version,
	// read there (none: only the library's own module is cited)
	deps []string
	// cellFiles are rule files of other modules whose cell lines a rule here may name (a tokio rule naming the cell of
	// std's Result its result is); their rules are not checked
	cellFiles []string
	cells     []string // the cell names cellFiles declare (run)
}

// report is every finding and the counts the summary prints.
type report struct {
	findings           []finding
	rules              int
	complete, notFully int
}

func (r *report) add(rule, check string, whats ...string) {
	for _, w := range whats {
		r.findings = append(r.findings, finding{rule, check, w})
	}
}

func ruleName(r record.Record) string {
	if r.Tag != nil {
		return "tag " + r.Tag.Key
	}
	if r.Cell != nil {
		return "cell " + r.Cell.Name
	}
	return r.Pkg + "#" + r.Recv + "." + r.Name
}

// line is one record of a rules file.
type line struct {
	file string
	n    int
	rec  record.Record
}

func (l line) at() string { return fmt.Sprintf("%s line %d", l.file, l.n) }

// readRules decodes a rules file, one record per non-blank line; a line that does not decode is a finding.
func readRules(path string, rep *report) ([]line, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading rules: %w", err)
	}
	name := filepath.Base(path)
	var out []line
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 1<<20), 1<<26)
	for n := 1; sc.Scan(); n++ {
		if len(bytes.TrimSpace(sc.Bytes())) == 0 {
			continue
		}
		rec, err := record.Line(sc.Bytes())
		if err != nil {
			rep.add(line{name, n, rec}.at(), "format", err.Error())
			continue
		}
		out = append(out, line{name, n, rec})
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("reading rules: %w", err)
	}
	return out, nil
}

// run checks every rule of the files against the source and, when given, the oracle table.
func run(o options) (*report, error) {
	rep := &report{}
	var lines []line
	for _, path := range o.rules {
		ls, err := readRules(path, rep)
		if err != nil {
			return nil, err
		}
		lines = append(lines, ls...)
	}
	for _, path := range o.cellFiles {
		f, err := os.Open(path)
		if err != nil {
			return nil, fmt.Errorf("reading cells: %w", err)
		}
		recs, err := record.Decode(f)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return nil, fmt.Errorf("reading cells of %s: %w", path, err)
		}
		for _, r := range recs {
			if r.Cell != nil {
				o.cells = append(o.cells, r.Cell.Name)
			}
		}
	}
	return rep, runLines(o, lines, rep)
}

// runLines checks each rule by itself, then the rules together (duplicates, assembly of every file), then the oracle
// table. A rule is assembled with the catalogue only when no other check found anything in it, so a failure is
// reported once, by the check that names it most exactly.
func runLines(o options, lines []line, rep *report) error {
	lib, err := o.library()
	if err != nil {
		return err
	}
	sig := libSignatures{lib}
	repeats := checkDuplicates(lines, rep)
	cells := map[string]bool{} // the cells the files' cell lines (and -cells files) declare: a rule's field may name one
	for _, n := range o.cells {
		cells[n] = true
	}
	for _, l := range lines {
		if l.rec.Cell != nil {
			cells[l.rec.Cell.Name] = true
		}
	}
	var (
		entries []c.Entry
		files   [][]c.Entry
		names   []string
		fileIx  = map[string]int{}
	)
	for k, l := range lines {
		r, name := l.rec, ruleName(l.rec)
		rep.rules++
		if r.Summary != nil && r.Summary.Complete {
			rep.complete++
		} else {
			rep.notFully++
		}
		before := len(rep.findings)
		if r.Tag != nil {
			rep.add(name, "tag", checkTag(r)...)
			rep.add(name, "version", checkVersion(r, o.module, o.version)...)
			rep.add(name, "sources", checkSources(r, lib)...)
			continue
		}
		if r.Cell != nil {
			rep.add(name, "cell", checkCell(r, lib)...)
			rep.add(name, "version", checkVersion(r, o.module, o.version)...)
			rep.add(name, "sources", checkSources(r, lib)...)
			continue
		}
		rep.add(name, "format", checkFormat(r)...)
		rep.add(name, "version", checkVersion(r, o.module, o.version)...)
		d := lib.declaration(r, name, rep)
		if d != nil {
			rep.add(name, "signature", checkSignature(r, d)...)
		}
		rep.add(name, "endpoints", checkEndpoints(r)...)
		if d != nil {
			rep.add(name, "invokes", checkInvokes(r, d, lib)...)
			rep.add(name, "fields", checkFields(r, d, cells)...)
			rep.add(name, "types", checkTypes(r, d)...)
			if g, ok := d.(*declared); ok { // the body checks read a Go body
				bd := newBody(g, g.pkg.src.fset)
				rep.add(name, "nil", checkNil(r, bd)...)
				rep.add(name, "contents", checkContents(r, bd)...)
				rep.add(name, "reslice", checkReslice(r, bd)...)
			}
		}
		rep.add(name, "additions", checkAdditions(r, d)...)
		rep.add(name, "completeness", checkComplete(r, d)...)
		rep.add(name, "conditions", checkConditions(r)...)
		rep.add(name, "sources", checkSources(r, lib)...)
		e, err := record.Convert(r)
		if err != nil {
			continue // reported by the format check
		}
		entries = append(entries, e)
		if len(rep.findings) > before || repeats[k] {
			continue
		}
		if bad := assembleOne(e, sig); len(bad) > 0 {
			rep.add(name, "assembly", bad...)
			continue
		}
		i, ok := fileIx[l.file]
		if !ok {
			i = len(files)
			fileIx[l.file] = i
			files, names = append(files, nil), append(names, l.file)
		}
		files[i] = append(files[i], e)
	}
	whole, err := assembleFiles(files, names, sig)
	if err != nil {
		return err
	}
	rep.add("rules together", "assembly", whole...)
	if o.oracles == "" {
		return nil
	}
	data, err := os.ReadFile(o.oracles)
	if err != nil {
		return fmt.Errorf("reading oracles: %w", err)
	}
	rows, err := parseOracles(string(data))
	if err != nil {
		return err
	}
	checkOracles(rows, entries, rep)
	return nil
}

// declaration finds the rule's function in the source and checks its identity (the callee identity the resolver
// produces: the declaring package and type) and that it can be called from outside its package; a missing one is a
// finding and nil.
func declaration(src *sources, r record.Record, name string, rep *report) *declared {
	p, err := src.pkg(r.Pkg)
	if err != nil {
		if typ, owner := typeInPkg(src, r.Pkg); typ != "" {
			rep.add(name, "identity", fmt.Sprintf("package %s names type %s of package %s: the type is the receiver", r.Pkg, typ, owner))
			return nil
		}
		rep.add(name, "declaration", err.Error())
		return nil
	}
	d, ok := p.find(r.Recv, r.Name)
	if !ok {
		if _, isVar := p.vars[r.Recv]; isVar && r.Recv != "" {
			rep.add(name, "identity", fmt.Sprintf("receiver %s is a variable of package %s, not a type: the receiver is the variable's type", r.Recv, r.Pkg))
			return nil
		}
		if td, isType := p.types[r.Recv]; isType && r.Recv != "" {
			if from := (tref{p, td.file, ast.NewIdent(r.Recv)}).promotedFrom(r.Name); from != "" {
				rep.add(name, "identity", fmt.Sprintf("method %s of %s is promoted from embedded %s: the declaring type is the receiver", r.Name, r.Recv, from))
				return nil
			}
		}
		rep.add(name, "declaration", fmt.Sprintf("no function or method %s%s in package %s", recvPrefix(r.Recv), r.Name, r.Pkg))
		return nil
	}
	if !ast.IsExported(r.Name) {
		rep.add(name, "declaration", "not exported")
	}
	if r.Recv != "" && !p.reachable(r.Recv) {
		rep.add(name, "declaration", fmt.Sprintf("method of unexported type %s, which nothing exported from %s reaches", r.Recv, r.Pkg))
	}
	return d
}

// typeInPkg reports, for a package path whose last element is "<package>.<Type>", the type when that package of the
// source declares it.
func typeInPkg(src *sources, pkg string) (typ, owner string) {
	slash := strings.LastIndex(pkg, "/")
	dot := strings.LastIndex(pkg, ".")
	if dot <= slash {
		return "", ""
	}
	owner, typ = pkg[:dot], pkg[dot+1:]
	p, err := src.pkg(owner)
	if err != nil {
		return "", ""
	}
	if _, ok := p.types[typ]; !ok {
		return "", ""
	}
	return typ, owner
}

func recvPrefix(recv string) string {
	if recv == "" {
		return ""
	}
	return recv + "."
}
