// Package stubs serves the declarations of the Solidity packages a checkout imports without holding their files (the
// Known tier): per package version, the header of each of its source units — contracts,
// bases, state variables, types, callables' signatures, file-level constants, imports — read by the language's own
// header walk from the package's published source by the solstubgen developer tool. No bodies, nothing compiled or
// run. It is embedded in the binary; index time never reads a package directory and never fetches anything.
package stubs

import (
	"bytes"
	_ "embed"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/lang/artifact"
)

//go:embed stubs.bin.gz
var embedded []byte

// File is one source unit of a package: its path below the package's root, SHA-256 and size.
type File struct {
	Path string `json:"path"`
	SHA  string `json:"sha"`
	Len  int    `json:"len"`
}

// Package is one package version the artifact holds.
type Package struct {
	// Name is the package's import name: the prefix its source unit names carry ("@openzeppelin/contracts").
	Name    string `json:"name"`
	Version string `json:"version"`
	License string `json:"license"`
	// Repo is the repository's directory name, as forge install names a library directory (lib/<Repo>); Root the
	// directory of the repository the package's files are relative to ("contracts" for @openzeppelin/contracts, ""
	// for the repository root); Src whether the repository has a src/ directory (Foundry's derived remapping
	// <Repo>/ → lib/<Repo>/src/). These are the exact layout a vendored copy is recognised by.
	Repo string `json:"repo"`
	Root string `json:"root"`
	Src  bool   `json:"src"`
	// Source is where the files were read: the repository URL, its tag and commit.
	Source      string `json:"source"`
	Tag         string `json:"tag"`
	Commit      string `json:"commit"`
	InputDigest string `json:"input_digest"`
	Files       []File `json:"files"`
	// Excluded are the path prefixes below Root whose files the artifact leaves out (tests, mocks).
	Excluded []string `json:"excluded"`
	Blob     int      `json:"blob"`
}

// Header describes an artifact; it is the first line of the decompressed artifact, as JSON.
//
// An artifact is stamped by what its records are written in and read from — the generator, the names its blobs are
// read by, the header record layout — and by each package's recorded inputs; never by the language's
// source hash, which every edit of the language changes. solstubgen -check regenerates the records from the inputs
// and catches a header walk that reads them differently.
type Header struct {
	Generator string `json:"generator"` // solstubgen's version
	// Names is the names text the header blobs are written in (solidity.RecordNames): they are read by it whatever
	// layout the reading build has, so a model or store change alone never makes the artifact stale
	Names    string          `json:"names"`
	Records  string          `json:"records"` // the layout of the language's header records (solidity.RecordLayout)
	Packages []Package       `json:"packages"`
	Blobs    []artifact.Blob `json:"blobs"`
	Digest   string          `json:"digest"`
}

// ListLine is a package's line in stubs.list.
func ListLine(p *Package) string {
	return fmt.Sprintf("%s@%s repo %s root %s src %t tag %s commit %s inputs %s files %d licence %s", p.Name, p.Version,
		p.Repo, orDash(p.Root), p.Src, p.Tag, p.Commit, p.InputDigest, len(p.Files), strings.ReplaceAll(p.License, " ", "_"))
}

// ProducerLines are the lines of stubs.list naming what produced the artifact.
func (h *Header) ProducerLines() []string {
	return []string{"generator " + h.Generator, "names " + artifact.SHA([]byte(h.Names)), "records " + h.Records}
}

// Lines are the header's identity lines the digest covers.
func (h *Header) Lines() []string {
	out := h.ProducerLines()
	for i := range h.Packages {
		p := &h.Packages[i]
		out = append(out, ListLine(p), "source "+p.Source, "excluded "+strings.Join(p.Excluded, " "))
		for _, f := range p.Files {
			out = append(out, "file "+f.Path+" "+f.SHA+" "+strconv.Itoa(f.Len))
		}
	}
	return out
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// Artifact is a decoded stub artifact.
type Artifact struct {
	Header Header
	data   [][]byte
	byName map[string][]int // package name → its versions' packages, in artifact order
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

// InputDigest is the digest of a package's recorded input files (path and SHA-256 of each, in order).
func InputDigest(files []File) string {
	lines := make([]string, len(files))
	for i, f := range files {
		lines[i] = f.Path + " " + f.SHA
	}
	return artifact.Digest(lines, nil)
}

// Decode reads an artifact and checks every blob, the digest, each package's input digest against its recorded
// files, and the index.
func Decode(r io.Reader) (*Artifact, error) {
	a := &Artifact{byName: map[string][]int{}}
	data, err := artifact.Decode(r, &a.Header, func() []artifact.Blob { return a.Header.Blobs })
	if err != nil {
		return nil, fmt.Errorf("solidity stub artifact: %w", err)
	}
	a.data = data
	if d := artifact.Digest(a.Header.Lines(), data); d != a.Header.Digest {
		return nil, fmt.Errorf("solidity stub artifact digest %s does not match its header %s", d, a.Header.Digest)
	}
	seen := map[string]bool{}
	for i, p := range a.Header.Packages {
		if p.Blob < 0 || p.Blob >= len(data) {
			return nil, fmt.Errorf("solidity stub package %s@%s names blob %d of %d", p.Name, p.Version, p.Blob, len(data))
		}
		if seen[p.Name+"@"+p.Version] {
			return nil, fmt.Errorf("solidity stub artifact holds %s@%s twice", p.Name, p.Version)
		}
		if d := InputDigest(p.Files); d != p.InputDigest {
			return nil, fmt.Errorf("solidity stub package %s@%s: input digest %s does not match its %d recorded files (%s)",
				p.Name, p.Version, p.InputDigest, len(p.Files), d)
		}
		seen[p.Name+"@"+p.Version] = true
		a.byName[p.Name] = append(a.byName[p.Name], i)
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

// Versions are the packages the artifact holds of name, one per version, in artifact order.
func (a *Artifact) Versions(name string) []*Package {
	var out []*Package
	for _, i := range a.byName[name] {
		out = append(out, &a.Header.Packages[i])
	}
	return out
}

// Data is a package's record (the language's header records of its files).
func (a *Artifact) Data(p *Package) []byte { return a.data[p.Blob] }

// SHA is the hash of a package's record.
func (a *Artifact) SHA(p *Package) string { return a.Header.Blobs[p.Blob].SHA }
