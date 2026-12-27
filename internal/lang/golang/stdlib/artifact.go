// Package stdlib serves the standard library's declarations from an artifact generated at build time from the
// pinned Go version (A10, S1-11): types-only export data per platform, deduplicated, embedded in the binary. No
// toolchain runs and no standard-library source is read at index time.
package stdlib

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
)

//go:embed std.bin.gz
var embedded []byte

// Header describes an artifact. It is the first line of the decompressed artifact, as JSON.
type Header struct {
	Go        string                    `json:"go"`         // Go version the artifact was generated with
	XTools    string                    `json:"xtools"`     // golang.org/x/tools version that encoded it
	Platforms []string                  `json:"platforms"`  // GOOS/GOARCH pairs it holds
	KnownOS   []string                  `json:"known_os"`   // every GOOS the toolchain knows
	KnownArch []string                  `json:"known_arch"` // every GOARCH the toolchain knows
	Blobs     []Blob                    `json:"blobs"`      // deduplicated export data, in file order
	Index     map[string]map[string]int `json:"index"`      // platform → import path → blob
	Digest    string                    `json:"digest"`     // Digest of the blobs and the index
}

// Blob locates one export-data blob.
type Blob struct {
	SHA string `json:"sha"` // SHA-256 of the bytes
	Len int    `json:"len"` // length
}

// Artifact is a decoded standard-library artifact.
type Artifact struct {
	Header Header
	data   [][]byte
}

// Digest hashes the blobs and the index in a canonical order; it is the artifact's identity in unit keys.
func Digest(blobs [][]byte, index map[string]map[string]int, knownOS, knownArch []string) string {
	h := sha256.New()
	// the known platform names decide which file names are constraints: they are part of the identity
	h.Write([]byte("os " + strings.Join(knownOS, " ") + "\narch " + strings.Join(knownArch, " ") + "\n"))
	for _, b := range blobs {
		n := fmt.Sprintf("%d\n", len(b))
		h.Write([]byte(n))
		h.Write(b)
	}
	platforms := make([]string, 0, len(index))
	for p := range index {
		platforms = append(platforms, p)
	}
	sort.Strings(platforms)
	for _, p := range platforms {
		paths := make([]string, 0, len(index[p]))
		for path := range index[p] {
			paths = append(paths, path)
		}
		sort.Strings(paths)
		for _, path := range paths {
			line := fmt.Sprintf("%s %s %d\n", p, path, index[p][path])
			h.Write([]byte(line))
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Encode writes an artifact: gzip of the header line followed by the blobs.
func Encode(w io.Writer, h Header, blobs [][]byte) error {
	zw, err := gzip.NewWriterLevel(w, gzip.BestCompression)
	if err != nil {
		return fmt.Errorf("opening gzip: %w", err)
	}
	head, err := json.Marshal(h)
	if err != nil {
		return fmt.Errorf("encoding header: %w", err)
	}
	if _, err := zw.Write(append(head, '\n')); err != nil {
		return fmt.Errorf("writing header: %w", err)
	}
	for _, b := range blobs {
		if _, err := zw.Write(b); err != nil {
			return fmt.Errorf("writing blob: %w", err)
		}
	}
	if err := zw.Close(); err != nil {
		return fmt.Errorf("closing gzip: %w", err)
	}
	return nil
}

// Decode reads an artifact and checks every blob and the digest.
func Decode(r io.Reader) (*Artifact, error) {
	zr, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("opening artifact: %w", err)
	}
	br := bufio.NewReader(zr)
	head, err := br.ReadBytes('\n')
	if err != nil {
		return nil, fmt.Errorf("reading artifact header: %w", err)
	}
	a := &Artifact{}
	if err := json.Unmarshal(head, &a.Header); err != nil {
		return nil, fmt.Errorf("decoding artifact header: %w", err)
	}
	for i, b := range a.Header.Blobs {
		buf := make([]byte, b.Len)
		if _, err := io.ReadFull(br, buf); err != nil {
			return nil, fmt.Errorf("reading blob %d: %w", i, err)
		}
		if sum := sha256.Sum256(buf); hex.EncodeToString(sum[:]) != b.SHA {
			return nil, fmt.Errorf("blob %d does not match its hash", i)
		}
		a.data = append(a.data, buf)
	}
	if _, err := br.ReadByte(); !errors.Is(err, io.EOF) {
		return nil, errors.Join(errors.New("artifact has trailing bytes"), err)
	}
	if d := Digest(a.data, a.Header.Index, a.Header.KnownOS, a.Header.KnownArch); d != a.Header.Digest {
		return nil, fmt.Errorf("artifact digest %s does not match its header %s", d, a.Header.Digest)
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

// Lookup returns the export data of a standard-library package on a platform.
func (a *Artifact) Lookup(platform, path string) ([]byte, bool) {
	i, ok := a.Header.Index[platform][path]
	if !ok {
		return nil, false
	}
	return a.data[i], true
}

// Has reports whether the artifact holds a platform.
func (a *Artifact) Has(platform string) bool {
	_, ok := a.Header.Index[platform]
	return ok
}

// IsStd reports whether path is a standard-library package on any platform of the artifact.
func (a *Artifact) IsStd(path string) bool {
	if path == "unsafe" {
		return true
	}
	for _, idx := range a.Header.Index {
		if _, ok := idx[path]; ok {
			return true
		}
	}
	return false
}
