// Package hunted is the catalogue package of hunted rules: library rules written as data from a
// library's source and passed by the rule checker (internal/rulecheck), embedded under rules/ and named, each file
// with its hash, module, version range and the checker that passed it, in rules/hunted.list. A hunted rule is
// below every hand and ported rule (catalog.New: per kind of fact); its records are decoded as they state them
// (catalog/record), with no repair. Hunted rules state no events (kind 5, hand-written) and no wiring (kind 2).
package hunted

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"unicode"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/catalog/record"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// ID is the hunted package's framework id: rows a hunted rule produces carry it in their rule reference.
const ID model.FrameworkID = 102

// listName is the list of every hunted rule file, inside the embedded tree.
const listName = "hunted.list"

//go:embed rules
var embedded embed.FS

// Load reads the embedded hunted rule files into the catalogue package. langs names the language of each rule
// directory (rules/<language>/…, hunted.list's paths): each entry states it (catalog.Entry.Language); a directory
// langs does not name is refused.
func Load(langs map[string]model.LanguageID) (*catalog.Package, error) {
	sub, err := fs.Sub(embedded, "rules")
	if err != nil {
		return nil, fmt.Errorf("hunted rules: %w", err)
	}
	return load(sub, langs)
}

// listed is one line of hunted.list.
type listed struct {
	path, sha, module string
	versions          catalog.Versions
	validator         string
}

// parseList reads hunted.list; a malformed line, a duplicate path or a file name that does not spell the line's
// module and range is an error.
func parseList(data []byte) ([]listed, error) {
	var out []listed
	seen := map[string]bool{}
	for n, l := range strings.Split(string(data), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		f := strings.Fields(l)
		if len(f) != 5 {
			return nil, fmt.Errorf("%s line %d: %d fields, not 5 (path sha256 module min..max validator)", listName, n+1, len(f))
		}
		lo, hi, ok := strings.Cut(f[3], "..")
		if !ok || !catalog.ValidVersion(lo) || !catalog.ValidVersion(hi) {
			return nil, fmt.Errorf("%s line %d: range %q is not <min>..<max>", listName, n+1, f[3])
		}
		if !strings.HasPrefix(f[4], "rulecheck@") || len(f[4]) == len("rulecheck@") {
			return nil, fmt.Errorf("%s line %d: validator %q is not rulecheck@<commit>", listName, n+1, f[4])
		}
		e := listed{path: f[0], sha: f[1], module: f[2], versions: catalog.Versions{Min: lo, Max: hi}, validator: f[4]}
		lang, _, _ := strings.Cut(e.path, "/")
		if want := lang + "/" + escape(e.module) + "/" + lo + "_" + hi + ".jsonl"; e.path != want {
			return nil, fmt.Errorf("%s line %d: path %s is not %s (language/module/min_max.jsonl)", listName, n+1, e.path, want)
		}
		if seen[e.path] {
			return nil, fmt.Errorf("%s line %d: %s listed twice", listName, n+1, e.path)
		}
		seen[e.path] = true
		out = append(out, e)
	}
	return out, nil
}

// escape spells a module path as the module cache does: each upper-case letter as '!' and its lower case.
func escape(module string) string {
	var b strings.Builder
	for _, r := range module {
		if unicode.IsUpper(r) {
			b.WriteByte('!')
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	return b.String()
}

// load reads the rule files fsys holds as hunted.list names them: every .jsonl file is listed and every listed file
// is present with its hash; every record names the line's module and range and states no event.
func load(fsys fs.FS, langs map[string]model.LanguageID) (*catalog.Package, error) {
	data, err := fs.ReadFile(fsys, listName)
	if err != nil {
		return nil, fmt.Errorf("hunted rules: reading %s: %w", listName, err)
	}
	lines, err := parseList(data)
	if err != nil {
		return nil, fmt.Errorf("hunted rules: %w", err)
	}
	inList := map[string]bool{}
	for _, l := range lines {
		inList[l.path] = true
	}
	var errs []error
	if err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && p != listName && !inList[p] {
			errs = append(errs, fmt.Errorf("%s is not listed in %s", p, listName))
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("hunted rules: %w", err)
	}
	p := &catalog.Package{ID: ID, Name: "hunted", Kind: catalog.PackageHunted}
	for _, l := range lines {
		es, cells, err := loadFile(fsys, l)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", l.path, err))
			continue
		}
		if langs != nil {
			dir, _, _ := strings.Cut(l.path, "/")
			id, ok := langs[dir]
			if !ok {
				errs = append(errs, fmt.Errorf("%s: rule directory %s names no language", l.path, dir))
				continue
			}
			for i := range es {
				es[i].Language = id
			}
		}
		p.Entries = append(p.Entries, es...)
		p.Cells = append(p.Cells, cells...)
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("hunted rules: %w", errors.Join(errs...))
	}
	return p, nil
}

// loadFile decodes and converts one listed file: its rules, and the cells its cell lines declare (catalog.Cell; a
// cell line names the file's module and range as a rule does).
func loadFile(fsys fs.FS, l listed) ([]catalog.Entry, []catalog.Cell, error) {
	b, err := fs.ReadFile(fsys, l.path)
	if err != nil {
		return nil, nil, fmt.Errorf("listed but not readable: %w", err)
	}
	sum := sha256.Sum256(b)
	if got := hex.EncodeToString(sum[:]); got != l.sha {
		return nil, nil, fmt.Errorf("sha256 %s, listed %s", got, l.sha)
	}
	recs, err := record.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, nil, err
	}
	var out []catalog.Entry
	var cells []catalog.Cell
	var errs []error
	for _, r := range recs {
		if r.Cell != nil {
			cl, err := record.ConvertCell(r)
			switch {
			case err != nil:
				errs = append(errs, fmt.Errorf("cell %s: %w", r.Cell.Name, err))
			case r.Module != l.module || r.Versions == nil || (catalog.Versions{Min: r.Versions.Min, Max: r.Versions.Max}) != l.versions:
				errs = append(errs, fmt.Errorf("cell %s: module %q, the file is %s %s", cl.Name, r.Module, l.module, l.versions))
			default:
				cells = append(cells, cl)
			}
			continue
		}
		e, err := record.Convert(r)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s.%s#%s: %w", r.Pkg, r.Recv, r.Name, err))
			continue
		}
		switch {
		case e.Module != l.module || e.Versions != l.versions:
			errs = append(errs, fmt.Errorf("%s: module %q range %s, the file is %s %s", e.Callee, e.Module, e.Versions, l.module, l.versions))
		case len(e.Events) > 0:
			errs = append(errs, fmt.Errorf("%s: states events, which are never hunted (kind 5)", e.Callee))
		default:
			out = append(out, e)
		}
	}
	return out, cells, errors.Join(errs...)
}
