// Package stdlib serves the Standard types of TypeScript and JavaScript: the
// declarations of the TypeScript lib files (lib.*.d.ts: the ECMAScript built-ins, the DOM, the web workers) and of
// @types/node (Node's globals and built-in modules), translated by the language's own declaration translator from
// the files of a pinned typescript and @types/node, with which lib files each lib file references. The tsstubgen
// developer tool generates it (-mode standard); it is embedded in the binary.
package stdlib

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
// (a unit's configuration), so it is in no code version, or regenerating it would make it stale.
//
//go:embed std.bin.gz
var embedded []byte

// File is one input file: its path (in the lib directory or the @types/node package), SHA-256 and size.
type File struct {
	Path string `json:"path"`
	SHA  string `json:"sha"`
	Len  int    `json:"len"`
}

// Lib is one lib file: its name as a configuration's "lib" or a /// <reference lib> names it ("es2015.core"; the
// lib.d.ts file is "lib"), its file and the libs it references.
type Lib struct {
	Name string   `json:"name"`
	File File     `json:"file"`
	Refs []string `json:"refs"`
}

// Header describes the artifact; it is the first line of the decompressed artifact, as JSON.
type Header struct {
	Generator  string          `json:"generator"`
	Translator string          `json:"translator"` // the language version that translated the declarations (hex): provenance only
	Names      string          `json:"names"`      // the names text the record is written in (typescript.RecordNames)
	Records    string          `json:"records"`
	TypeScript string          `json:"typescript"` // the typescript package version the lib files are of
	Node       string          `json:"node"`       // the @types/node version
	Libs       []Lib           `json:"libs"`
	NodeFiles  []File          `json:"node_files"`
	NodeRefs   []string        `json:"node_refs"` // the libs @types/node references
	Blobs      []artifact.Blob `json:"blobs"`     // one: the record
	Digest     string          `json:"digest"`
}

// Lines are the header's identity lines the digest covers.
func (h *Header) Lines() []string {
	out := []string{"generator " + h.Generator, "translator " + h.Translator, "names " + artifact.SHA([]byte(h.Names)),
		"records " + h.Records, "typescript " + h.TypeScript, "node " + h.Node,
		"node refs " + strings.Join(h.NodeRefs, ",")}
	for _, l := range h.Libs {
		out = append(out, ListLine(l.Name, l.File)+" refs "+strings.Join(l.Refs, ","))
	}
	for _, f := range h.NodeFiles {
		out = append(out, ListLine("@types/node", f))
	}
	return out
}

// ListLine is an input's line in std.list.
func ListLine(owner string, f File) string {
	return fmt.Sprintf("%s %s %s %d", owner, f.Path, f.SHA, f.Len)
}

// Artifact is the decoded Standard types artifact.
type Artifact struct {
	Header Header
	Record []byte // the translation (the language's record)
	libs   map[string]int
}

// Encode writes an artifact holding one record; the header's blob list and digest are set from it.
func Encode(w io.Writer, h Header, record []byte) error {
	h.Blobs = []artifact.Blob{artifact.BlobOf(record)}
	h.Digest = artifact.Digest(h.Lines(), [][]byte{record})
	return artifact.Encode(w, h, [][]byte{record})
}

// Decode reads the artifact and checks its record, digest and lib references.
func Decode(r io.Reader) (*Artifact, error) {
	a := &Artifact{libs: map[string]int{}}
	data, err := artifact.Decode(r, &a.Header, func() []artifact.Blob { return a.Header.Blobs })
	if err != nil {
		return nil, fmt.Errorf("the Standard types artifact: %w", err)
	}
	if len(data) != 1 {
		return nil, fmt.Errorf("the Standard types artifact holds %d records, not one", len(data))
	}
	if d := artifact.Digest(a.Header.Lines(), data); d != a.Header.Digest {
		return nil, fmt.Errorf("the Standard types artifact's digest %s does not match its header %s", d, a.Header.Digest)
	}
	a.Record = data[0]
	for i, l := range a.Header.Libs {
		a.libs[l.Name] = i
	}
	for _, l := range a.Header.Libs {
		for _, ref := range l.Refs {
			if _, ok := a.libs[ref]; !ok {
				return nil, fmt.Errorf("lib %s references lib %s the artifact does not hold", l.Name, ref)
			}
		}
	}
	return a, nil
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

// ContentDigest is the digest of the artifact's records and identity lines without the translator stamp
// (provenance only): what a generator's -check compares, so an artifact another translator regenerates with the
// same records is current.
func (a *Artifact) ContentDigest() string {
	h := a.Header
	h.Translator = ""
	return artifact.Digest(h.Lines(), [][]byte{a.Record})
}

// Lib returns the lib named name.
func (a *Artifact) Lib(name string) (Lib, bool) {
	i, ok := a.libs[name]
	if !ok {
		return Lib{}, false
	}
	return a.Header.Libs[i], true
}

// Closure is the libs names reach through their references, in artifact order; a name the artifact does not hold is
// returned in missing.
func (a *Artifact) Closure(names []string) (libs, missing []string) {
	seen := map[string]bool{}
	var visit func(n string)
	visit = func(n string) {
		if seen[n] {
			return
		}
		seen[n] = true
		l, ok := a.Lib(n)
		if !ok {
			missing = append(missing, n)
			return
		}
		for _, r := range l.Refs {
			visit(r)
		}
	}
	for _, n := range names {
		visit(n)
	}
	for _, l := range a.Header.Libs {
		if seen[l.Name] {
			libs = append(libs, l.Name)
		}
	}
	return libs, missing
}
