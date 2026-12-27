package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/catalog/record"
)

// sourceForm is the evidence form every source has.
const sourceForm = `"<module>@<version> <file>:<line>[-<line>]: <claim>"`

// checkSources checks each source has the evidence form, names the module at the version the rule was read from
// (versions.min, when the rule states a range), and cites lines that exist in a file under the source root. One
// spelling names the module: its path; for the standard library, whose releases are one module of many packages,
// the package whose directory holds the cited file (example "encoding/json@go1.25.7
// src/encoding/json/decode.go:…").
func checkSources(r record.Record, lib library) []string {
	var bad []string
	for _, s := range r.Sources {
		cite, ok := parseSource(s)
		if !ok {
			bad = append(bad, fmt.Sprintf("source %q is not %s", s, sourceForm))
			continue
		}
		root, what := lib.cite(cite, r)
		for _, w := range what {
			bad = append(bad, fmt.Sprintf("source %q: %s", s, w))
		}
		if root == "" {
			continue
		}
		lines, err := fileLines(root, cite.file)
		switch {
		case err != nil:
			bad = append(bad, fmt.Sprintf("source %q: %v", s, err))
		case cite.last > lines:
			bad = append(bad, fmt.Sprintf("source %q: line %d is beyond the %d lines of %s", s, cite.last, lines, cite.file))
		}
	}
	return bad
}

// citedModule says what is wrong with the module a citation names; "" when nothing is.
func citedModule(cite citation, module string) string {
	if module != c.StandardModule {
		if cite.of != module {
			return fmt.Sprintf("%s is not module %s: a source names the module path", cite.of, module)
		}
		return ""
	}
	dir, _, _ := cutLast(strings.TrimPrefix(cite.file, "src/"), "/")
	if cite.of != dir {
		return fmt.Sprintf("%s is not the standard-library package of %s, %s: a source of the standard library names the package of the file it cites", cite.of, cite.file, dir)
	}
	return ""
}

// citation is one parsed source.
type citation struct {
	of, version, file string
	first, last       int
}

// parseSource parses the evidence form; ok is false when any part is missing or a line range is not first ≤ last.
func parseSource(s string) (citation, bool) {
	var cite citation
	head, rest, ok := strings.Cut(s, " ")
	if !ok {
		return cite, false
	}
	if cite.of, cite.version, ok = cutLast(head, "@"); !ok || cite.of == "" || cite.version == "" {
		return cite, false
	}
	loc, claim, ok := strings.Cut(rest, ": ")
	if !ok || strings.TrimSpace(claim) == "" {
		return cite, false
	}
	file, span, ok := cutLast(loc, ":")
	if !ok || file == "" {
		return cite, false
	}
	cite.file = file
	a, b, isRange := strings.Cut(span, "-")
	var err error
	if cite.first, err = strconv.Atoi(a); err != nil || cite.first < 1 {
		return cite, false
	}
	cite.last = cite.first
	if isRange {
		if cite.last, err = strconv.Atoi(b); err != nil || cite.last < cite.first {
			return cite, false
		}
	}
	return cite, true
}

func cutLast(s, sep string) (before, after string, ok bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+len(sep):], true
}

// fileLines is the line count of a file under root. A leading "src/" is also tried stripped: the standard library's
// files are cited relative to GOROOT, and its source root is GOROOT/src.
func fileLines(root, file string) (int, error) {
	for _, f := range []string{file, strings.TrimPrefix(file, "src/")} {
		if !filepath.IsLocal(f) {
			return 0, fmt.Errorf("%s is not a path under -src", file)
		}
		b, err := os.ReadFile(filepath.Join(root, f))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return 0, err
		}
		return bytes.Count(b, []byte("\n")) + 1, nil
	}
	return 0, fmt.Errorf("%s does not exist under -src", file)
}

// checkOracles judges every oracle row against the rule of its target, exactly as the table is judged anywhere else.
func checkOracles(rows []oracleRow, entries []c.Entry, rep *report) {
	by := map[c.Callee]*c.Summary{}
	for _, e := range entries {
		if _, dup := by[e.Callee]; !dup && e.Summary != nil {
			by[e.Callee] = e.Summary
		}
	}
	has := map[c.Callee]bool{}
	for _, e := range entries {
		has[e.Callee] = true
	}
	find := func(k c.Callee) *c.Summary { return by[k] }
	var judged []oracleRow
	for _, r := range rows {
		plain, method, _ := targetCallee(r.target)
		if !has[plain] && !has[method] {
			rep.add(r.target, "oracles", "no rule for this oracle target")
			continue
		}
		judged = append(judged, r)
	}
	_, fails := judge(judged, find, false)
	for _, f := range fails {
		rep.add(f.target, "oracles", f.what)
	}
}
