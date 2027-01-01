package python

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// The lockfiles the language reads beside uv.lock (Python). Each names the registry versions of the
// project's install; the archive hash it states is the row's integrity. poetry.lock lists each archive by file name,
// so the integrity is the one archive's the acquisition takes; Pipfile.lock and a hashed requirements.txt list hashes
// without their archives, so an entry's integrity is every hash it lists (lang.HashListSep): an archive matching any
// one is the version's.
const (
	poetryLock       = "poetry.lock"
	pipfileLock      = "Pipfile.lock"
	requirementsFile = "requirements.txt"
)

// pureWheelSuffix ends the file name of a wheel of pure Python code for any platform: the archive the acquisition
// takes when a version has one.
const pureWheelSuffix = "-none-any.whl"

// poetryArchive is one archive of a poetry.lock package.
type poetryArchive struct {
	File string `toml:"file"`
	Hash string `toml:"hash"`
}

// poetryFile is what the language reads of poetry.lock: each package's name, version, source and archives (listed
// with the package since lock version 2.0, under [metadata.files] before).
type poetryFile struct {
	Package []struct {
		Name    string          `toml:"name"`
		Version string          `toml:"version"`
		Files   []poetryArchive `toml:"files"`
		Source  struct {
			Type string `toml:"type"`
			URL  string `toml:"url"`
		} `toml:"source"`
	} `toml:"package"`
	Metadata struct {
		Files map[string][]poetryArchive `toml:"files"`
	} `toml:"metadata"`
}

// readPoetryLock are the registry packages poetry.lock selects, in file order: a package of no source or of another
// index (source type legacy, its index URL kept); one from git, a directory, a file or a URL has no registry version.
// Its integrity is the pure wheel's hash when the version has one, else its sdist's.
func readPoetryLock(raw []byte) ([]locked, error) {
	var pf poetryFile
	if _, err := toml.Decode(string(raw), &pf); err != nil {
		return nil, fmt.Errorf("%s: %w", poetryLock, err)
	}
	lines := headerLines(raw, "[[package]]")
	var out []locked
	for i, p := range pf.Package {
		if p.Source.Type != "" && p.Source.Type != "legacy" {
			continue
		}
		s := locked{name: p.Name, version: p.Version, file: poetryLock, index: strings.TrimSuffix(withheld.WithoutCredentials(p.Source.URL), "/")}
		if len(lines) == len(pf.Package) {
			s.line = lines[i]
		}
		files := p.Files
		if len(files) == 0 {
			files = pf.Metadata.Files[p.Name]
		}
		var sdist string
		for _, f := range files {
			switch {
			case strings.HasSuffix(f.File, pureWheelSuffix) && s.integrity == "":
				s.integrity = f.Hash
			case strings.HasSuffix(f.File, ".tar.gz") && sdist == "":
				sdist = f.Hash
			}
		}
		if s.integrity == "" {
			s.integrity = sdist
		}
		out = append(out, s)
	}
	return out, nil
}

// poetryRemote are the packages of a poetry.lock that no registry has, by PEP 503 name: where each comes from (lock.remote).
func poetryRemote(raw []byte) map[string]string {
	var pf poetryFile
	if _, err := toml.Decode(string(raw), &pf); err != nil {
		return nil // readPoetryLock says so
	}
	out := map[string]string{}
	for _, p := range pf.Package {
		switch from := withheld.WithoutCredentials(p.Source.URL); p.Source.Type {
		case "", "legacy":
		case "git", "url":
			out[NormalizedName(p.Name)] = from
		default: // a file or a directory
			if outside(from) {
				out[NormalizedName(p.Name)] = from
			}
		}
	}
	return out
}

// pipfileRemote is poetryRemote of a Pipfile.lock: its entries that state where they come from in place of a version.
func pipfileRemote(raw []byte) map[string]string {
	var pl map[string]map[string]json.RawMessage
	_ = json.Unmarshal(raw, &pl) // its _meta is of another form, and readPipfileLock says what does not parse
	out := map[string]string{}
	for _, section := range []string{"develop", "default"} {
		for name, entry := range pl[section] {
			var e struct{ Git, File, Path string }
			if json.Unmarshal(entry, &e) != nil {
				continue
			}
			for _, from := range []string{e.Git, e.File, e.Path} {
				if from = withheld.WithoutCredentials(from); strings.Contains(from, "://") || outside(from) {
					out[NormalizedName(name)] = from
					break
				}
			}
		}
	}
	return out
}

// requirementsRemote is poetryRemote of the requirements a project declares: those that name an address ("name @ https://…", PEP 508).
func requirementsRemote(of []declared) map[string]string {
	out := map[string]string{}
	for _, d := range of {
		if _, from, ok := strings.Cut(d.req, "@"); ok && strings.Contains(from, ":/") {
			from, _, _ = strings.Cut(strings.TrimSpace(from), " ")
			out[NormalizedName(requirementName(d.req))] = from
		}
	}
	return out
}

// headerLines are the 1-based lines of raw that are header, in file order.
func headerLines(raw []byte, header string) []uint32 {
	var lines []uint32
	for i, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == header {
			lines = append(lines, uint32(i+1))
		}
	}
	return lines
}

// pipfileEntry is one package of a Pipfile.lock section.
type pipfileEntry struct {
	Version string   `json:"version"`
	Hashes  []string `json:"hashes"`
}

// readPipfileLock are the registry packages Pipfile.lock pins, its default section's by name, then its develop
// section's: an entry with an exact version ("==v"); one without (git, a path, an editable install) has no registry
// version. Its integrity is every hash it lists.
func readPipfileLock(raw []byte) ([]locked, error) {
	var pl map[string]json.RawMessage
	if err := json.Unmarshal(raw, &pl); err != nil {
		return nil, fmt.Errorf("%s: %w", pipfileLock, err)
	}
	text := strings.Split(string(raw), "\n")
	var out []locked
	for _, section := range []string{"default", "develop"} {
		sec, ok := pl[section]
		if !ok {
			continue
		}
		var entries map[string]pipfileEntry
		if err := json.Unmarshal(sec, &entries); err != nil {
			return nil, fmt.Errorf("%s: section %s: %w", pipfileLock, section, err)
		}
		from := lineHolding(text, 0, `"`+section+`"`)
		for _, name := range sortedKeys(entries) {
			e := entries[name]
			ver, pinned := strings.CutPrefix(e.Version, "==")
			if !pinned || ver == "" {
				continue
			}
			out = append(out, locked{name: name, version: ver, integrity: strings.Join(e.Hashes, lang.HashListSep), file: pipfileLock,
				line: uint32(lineHolding(text, from, `"`+name+`"`))})
		}
	}
	return out, nil
}

// lineHolding is the 1-based line of text, after line from, that holds s; 0 when none does.
func lineHolding(text []string, from int, s string) int {
	for i := from; i < len(text); i++ {
		if strings.Contains(text[i], s) {
			return i + 1
		}
	}
	return 0
}

// readRequirements reads a requirements.txt: each requirement line is a requirement the project declares, and one
// that pins an exact version with at least one --hash is its own lock entry (pip's hash-checking mode); a line with
// no hash pins nothing. An option line (-r, -e, --index-url, …) names no requirement and is not followed. An entry's
// integrity is every hash it lists.
func readRequirements(raw []byte) (lockedRows []locked, declaredRows []declared) {
	lines := strings.Split(string(raw), "\n")
	for i := 0; i < len(lines); i++ {
		at := uint32(i + 1)
		text := stripComment(lines[i])
		for strings.HasSuffix(strings.TrimRight(text, " \t\r"), "\\") && i+1 < len(lines) { // a continued line
			i++
			text = strings.TrimSuffix(strings.TrimRight(text, " \t\r"), "\\") + " " + stripComment(lines[i])
		}
		var hashes, words []string
		for _, w := range strings.Fields(text) {
			if h, ok := strings.CutPrefix(w, "--hash="); ok {
				hashes = append(hashes, h)
				continue
			}
			words = append(words, w)
		}
		req := withheld.WithoutCredentials(strings.Join(words, " "))
		if req == "" || strings.HasPrefix(req, "-") || requirementName(req) == "" {
			continue
		}
		declaredRows = append(declaredRows, declared{req: req, groups: model.GroupProduction, file: requirementsFile, line: at})
		ver, pinned := pinnedVersion(req)
		if !pinned || len(hashes) == 0 {
			continue
		}
		lockedRows = append(lockedRows, locked{name: requirementName(req), version: ver, integrity: strings.Join(hashes, lang.HashListSep),
			file: requirementsFile, line: at})
	}
	return lockedRows, declaredRows
}

// stripComment is a requirements line without its comment (a # at the line's start or after white space).
func stripComment(line string) string {
	for i := 0; i < len(line); i++ {
		if line[i] == '#' && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t') {
			return line[:i]
		}
	}
	return line
}

// pinnedVersion is the version a PEP 508 requirement pins exactly (name==version, extras allowed, no wildcard, no
// second clause); ok false for any other specifier.
func pinnedVersion(req string) (version string, ok bool) {
	spec := strings.TrimSpace(strings.TrimPrefix(req, requirementName(req)))
	if strings.HasPrefix(spec, "[") {
		end := strings.Index(spec, "]")
		if end < 0 {
			return "", false
		}
		spec = strings.TrimSpace(spec[end+1:])
	}
	spec, _, _ = strings.Cut(spec, ";")
	spec = strings.TrimSpace(spec)
	ver, exact := strings.CutPrefix(spec, "==")
	ver = strings.TrimSpace(ver)
	if !exact || ver == "" || strings.HasPrefix(ver, "=") || strings.ContainsAny(ver, ",*<>!~ ") {
		return "", false
	}
	return ver, true
}

// mergeLocks are the entries of the project's lockfiles as one list, in the order given: an entry two locks state
// at one version is one entry (the first lock's, with the first integrity stated); a distribution they pin at two
// versions keeps both, so no version of it is selected.
func mergeLocks(lists ...[]locked) []locked {
	at := map[[2]string]int{}
	var out []locked
	for _, list := range lists {
		for _, p := range list {
			k := [2]string{NormalizedName(p.name), p.version}
			if i, dup := at[k]; dup {
				if out[i].integrity == "" {
					out[i].integrity = p.integrity
				}
				continue
			}
			at[k] = len(out)
			out = append(out, p)
		}
	}
	return out
}

// lockNames are the lockfiles in the order their entries are merged.
var lockNames = []string{uvLock, poetryLock, pipfileLock, requirementsFile}
