// Package stubs serves the declared types of npm packages (the Known tier) from an
// artifact the tsstubgen developer tool generates from a package's own declaration files, read as data from a local
// node_modules or the npm cache: per package, the export surface of each entry a consumer imports, the declarations
// with their types and the type surface, translated by the language's own declaration translator. No source, no
// bodies, nothing executed. It is embedded in the binary; index time never reads node_modules or the npm cache and
// never fetches anything.
package stubs

import (
	"bytes"
	_ "embed"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/lang/artifact"
)

// The artifact records the translator that generated it (Header.Translator, the language's code version) as
// provenance only: its records hold no code version (a body key rests on its content), and nothing compares the
// stamp, so a front-end edit leaves it valid and regenerating it is a deliberate act. Its users key by its digest
// (a unit's resolutions), so it is in no code version, or regenerating it would make it stale.
//
//go:embed stubs.bin.gz
var embedded []byte

// File is one input file of a package: its path inside the package, SHA-256 and size.
type File struct {
	Path string `json:"path"`
	SHA  string `json:"sha"`
	Len  int    `json:"len"`
}

// Entry is one module a consumer imports from a package: its identity (npm: and the specifier, the exports key and
// never a file inside the package), the declaration file it resolves to and how that file was chosen.
type Entry struct {
	Module string `json:"module"`
	File   string `json:"file"`
	Via    string `json:"via"` // "exports <key> <conditions>", "typesVersions", "types", "typings" or "index"
}

// Gap is a count of declarations or type nodes of a package the translator could not establish, by kind and reason.
type Gap struct {
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
	N      int    `json:"n"`
}

// Package is one npm package the artifact holds.
type Package struct {
	Name        string   `json:"name"`       // the name consumers import (react, not @types/react)
	Version     string   `json:"version"`    // the version of the package the declarations come from
	TypesFrom   string   `json:"types_from"` // the DefinitelyTyped package the declarations come from ("" when the package ships them)
	License     string   `json:"license"`    // its package.json license, as written
	Source      string   `json:"source"`     // where its files were read: node_modules or npm-cache
	InputDigest string   `json:"input_digest"`
	Files       []File   `json:"files"`
	Entries     []Entry  `json:"entries"`
	Deps        []string `json:"deps"`    // packages its declarations import or reference outside itself
	Missing     []string `json:"missing"` // of Deps, those the artifact holds no stub of: what names them stays unresolved
	Globals     []string `json:"globals"` // UMD globals its entries declare (export as namespace React), "name module"
	Decls       int      `json:"decls"`
	Gaps        []Gap    `json:"gaps"`
	Blob        int      `json:"blob"`
}

// TypesPackage is the package whose version a lockfile must record for the stub to be the one installed.
func (p *Package) TypesPackage() string {
	if p.TypesFrom != "" {
		return p.TypesFrom
	}
	return p.Name
}

// Header describes an artifact; it is the first line of the decompressed artifact, as JSON.
type Header struct {
	Generator  string `json:"generator"`  // tsstubgen's version
	Translator string `json:"translator"` // the language version that translated the declarations (hex): provenance only
	// Names is the names text the records are written in (typescript.RecordNames): they are read by it whatever
	// layout the reading build has, so a model or store change alone never makes the artifact stale
	Names    string          `json:"names"`
	Records  string          `json:"records"`  // the layout of the language's own record sections (typescript.RecordLayout)
	Standard string          `json:"standard"` // the digest of the Standard types artifact the declarations' globals resolved with
	Packages []Package       `json:"packages"`
	Blobs    []artifact.Blob `json:"blobs"`
	Digest   string          `json:"digest"`
}

// Lines are the header's identity lines the digest covers: every package's inputs and entries, and the formats.
func (h *Header) Lines() []string {
	out := []string{"generator " + h.Generator, "translator " + h.Translator, "names " + artifact.SHA([]byte(h.Names)),
		"records " + h.Records, "standard " + h.Standard}
	for _, p := range h.Packages {
		out = append(out, ListLine(&p))
		for _, e := range p.Entries {
			out = append(out, "entry "+e.Module+" "+e.File+" "+e.Via)
		}
		for _, g := range p.Globals {
			out = append(out, "global "+g)
		}
	}
	return out
}

// ListLine is a package's line in stubs.list: name, version, the package the types come from, the digest of its input
// files, file and entry counts, licence.
func ListLine(p *Package) string {
	from := p.TypesFrom
	if from == "" {
		from = "-"
	}
	return fmt.Sprintf("%s@%s types %s inputs %s files %d entries %d licence %s", p.Name, p.Version, from, p.InputDigest,
		len(p.Files), len(p.Entries), strings.ReplaceAll(p.License, " ", "_"))
}

// Artifact is a decoded stub artifact.
type Artifact struct {
	Header Header
	data   [][]byte
	module map[string][2]int // entry module → (package, entry)
	name   map[string]int    // package name → package
}

// Encode writes an artifact; the header's blob list and digest are set from blobs.
func Encode(w io.Writer, h Header, blobs [][]byte) error {
	h.Blobs = nil
	for _, b := range blobs {
		h.Blobs = append(h.Blobs, artifact.BlobOf(b))
	}
	h.Digest = artifact.Digest(h.Lines(), blobs)
	return artifact.Encode(w, h, blobs)
}

// Decode reads an artifact and checks every blob, the digest and the index.
func Decode(r io.Reader) (*Artifact, error) {
	a := &Artifact{module: map[string][2]int{}, name: map[string]int{}}
	data, err := artifact.Decode(r, &a.Header, func() []artifact.Blob { return a.Header.Blobs })
	if err != nil {
		return nil, fmt.Errorf("stub artifact: %w", err)
	}
	a.data = data
	if d := artifact.Digest(a.Header.Lines(), data); d != a.Header.Digest {
		return nil, fmt.Errorf("stub artifact digest %s does not match its header %s", d, a.Header.Digest)
	}
	for pi, p := range a.Header.Packages {
		if p.Blob < 0 || p.Blob >= len(data) {
			return nil, fmt.Errorf("stub package %s names blob %d of %d", p.Name, p.Blob, len(data))
		}
		if _, dup := a.name[p.Name]; dup {
			return nil, fmt.Errorf("stub artifact holds package %s twice", p.Name)
		}
		a.name[p.Name] = pi
		for ei, e := range p.Entries {
			if _, dup := a.module[e.Module]; dup {
				return nil, fmt.Errorf("stub artifact holds module %s twice", e.Module)
			}
			a.module[e.Module] = [2]int{pi, ei}
		}
	}
	return a, nil
}

// ContentDigest is the digest of the artifact's records and identity lines without the translator stamp
// (provenance only): what a generator's -check compares, so an artifact another translator regenerates with the
// same records is current.
func (a *Artifact) ContentDigest() string {
	h := a.Header
	h.Translator = ""
	return artifact.Digest(h.Lines(), a.data)
}

var (
	loadOnce sync.Once
	loaded   *Artifact
	loadErr  error
)

// Load returns the embedded artifact, decoded once per process.
func Load() (*Artifact, error) {
	loadOnce.Do(func() { loaded, loadErr = Decode(bytes.NewReader(embedded)) })
	return loaded, loadErr
}

// Stub is one entry module the artifact serves, with its package's record.
type Stub struct {
	Package *Package
	Entry   Entry
	Data    []byte // the package's record (the language's translation)
	SHA     string // the record's hash: a resolve key's input
}

// Lookup returns the stub of an entry module ("npm:react/jsx-runtime"), if the artifact holds one.
func (a *Artifact) Lookup(module string) (Stub, bool) {
	at, ok := a.module[module]
	if !ok {
		return Stub{}, false
	}
	p := &a.Header.Packages[at[0]]
	return Stub{Package: p, Entry: p.Entries[at[1]], Data: a.data[p.Blob], SHA: a.Header.Blobs[p.Blob].SHA}, true
}

// Package returns the package named name (the name consumers import), if the artifact holds it.
func (a *Artifact) Package(name string) (*Package, []byte, bool) {
	i, ok := a.name[name]
	if !ok {
		return nil, nil, false
	}
	p := &a.Header.Packages[i]
	return p, a.data[p.Blob], true
}
