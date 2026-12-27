package codepack

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// Checkout is where a package's text comes from: the graph's files read from FS, a graph path P at
// strings.TrimPrefix(P, Prefix). A graph path names a file "<repository>/<path>"; a checkout of one repository is
// read with that repository's prefix ("kubedock/"), a directory holding every repository under its name with none.
// The index stores no source text: this is the only text a package shows.
type Checkout struct {
	FS     fs.FS
	Prefix string
}

// file is one file as a package reads it: its lines, or why none are shown.
type file struct {
	lines    []string
	refused  string // why its text is not shown ("" when it is)
	verified bool   // its bytes match the generation's digest
}

// Display is a graph path as the checkout names it; a path of another repository stays whole.
func (c Checkout) Display(graphPath string) string {
	if rest, ok := strings.CutPrefix(graphPath, c.Prefix); ok {
		return rest
	}
	return graphPath
}

// read reads a graph path's file and checks its bytes against digest (the generation's File.digest; "" when it
// records none). A file whose bytes differ from the indexed file is refused: its lines would not be the lines the
// graph's places name.
func (c Checkout) read(graphPath, digest string) file {
	rel, ok := strings.CutPrefix(graphPath, c.Prefix)
	switch {
	case c.FS == nil:
		return file{refused: "no checkout was given"}
	case !ok:
		return file{refused: "another repository's file: not in this checkout"}
	case rel == "" || !fs.ValidPath(path.Clean(rel)) || path.Clean(rel) != rel:
		return file{refused: "no file path of the checkout"}
	case withheld.EnvironmentFile(rel):
		return file{refused: "an environment file: its values are withheld"}
	}
	b, err := fs.ReadFile(c.FS, rel)
	if err != nil {
		return file{refused: "not in the checkout"}
	}
	f := file{lines: splitLines(string(b))}
	if digest != "" {
		if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) != digest {
			return file{refused: "the checkout's file differs from the indexed file"}
		}
		f.verified = true
	}
	return f
}

// splitLines is a file's lines; the trailing newline opens no line.
func splitLines(s string) []string {
	lines := strings.Split(s, "\n")
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n-1]
	}
	for i, l := range lines {
		lines[i] = strings.TrimSuffix(l, "\r")
	}
	return lines
}

// ReadVerified reads the given lines of a file (each trimmed) from r, verifying the whole file against its digest
// (hex SHA-256, the generation's File.digest). It is the one check of checkout text against the index: a file that
// differs from the indexed one, or lacks a line asked, is an error naming it.
func ReadVerified(ctx context.Context, r io.Reader, name, digest string, lines []int) (map[int]string, error) {
	want := map[int]bool{}
	for _, l := range lines {
		want[l] = true
	}
	hash := sha256.New()
	reader := bufio.NewReader(io.TeeReader(r, hash))
	out := map[int]string{}
	for n := 1; ; n++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		text, err := reader.ReadString('\n')
		if want[n] {
			out[n] = strings.TrimSpace(text)
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", name, err)
		}
	}
	if actual := hex.EncodeToString(hash.Sum(nil)); actual != digest {
		return nil, fmt.Errorf("%s differs from the indexed file", name)
	}
	for l := range want {
		if _, ok := out[l]; !ok {
			return nil, fmt.Errorf("%s has no line %d", name, l)
		}
	}
	return out, nil
}
