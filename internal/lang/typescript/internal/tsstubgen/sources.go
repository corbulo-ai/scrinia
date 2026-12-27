package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// pkgFiles are one package version's files as read: paths relative to the package, and where they were read.
type pkgFiles struct {
	files  map[string][]byte
	origin string // node_modules or npm-cache
}

// source finds a package version's files. Nothing is executed and nothing is fetched: a version absent from every
// source is an error naming it.
type source interface {
	find(name, version string) (*pkgFiles, bool, error)
}

// wanted reports the files a stub reads: package.json and declaration files, never a nested node_modules.
func wanted(rel string) bool {
	if strings.HasPrefix(rel, "node_modules/") || strings.Contains(rel, "/node_modules/") {
		return false
	}
	return rel == "package.json" || strings.HasSuffix(rel, ".d.ts") || strings.HasSuffix(rel, ".d.mts") || strings.HasSuffix(rel, ".d.cts")
}

// nodeModulesDir reads an installed node_modules directory.
type nodeModulesDir struct{ dir string }

func (n nodeModulesDir) find(name, version string) (*pkgFiles, bool, error) {
	root := filepath.Join(n.dir, filepath.FromSlash(name))
	pj, err := os.ReadFile(filepath.Join(root, "package.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var meta struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(pj, &meta); err != nil {
		return nil, false, fmt.Errorf("%s/package.json: %w", root, err)
	}
	if meta.Version != version {
		return nil, false, nil
	}
	out := &pkgFiles{files: map[string][]byte{}, origin: "node_modules"}
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !wanted(rel) {
			return nil // a symlink inside a package is not followed
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out.files[rel] = b
		return nil
	})
	if err != nil {
		return nil, false, fmt.Errorf("reading %s: %w", root, err)
	}
	return out, true, nil
}

// npmCache reads tarballs from the npm cache (cacache): the index-v5 entries name each tarball's URL and the
// integrity of its content blob under content-v2.
type npmCache struct {
	dir       string
	integrity map[string]string // tarball URL → sha512 integrity (the last entry of a bucket wins, as cacache reads it)
}

const registry = "https://registry.npmjs.org/"

func openNPMCache(dir string) (*npmCache, error) {
	c := &npmCache{dir: dir, integrity: map[string]string{}}
	err := filepath.WalkDir(filepath.Join(dir, "index-v5"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		sc := bufio.NewScanner(bytes.NewReader(b))
		sc.Buffer(nil, 1<<24)
		for sc.Scan() {
			_, entry, ok := strings.Cut(sc.Text(), "\t")
			if !ok {
				continue
			}
			var e struct {
				Key       string `json:"key"`
				Integrity string `json:"integrity"`
			}
			if json.Unmarshal([]byte(entry), &e) != nil {
				continue // a torn line, as cacache skips it
			}
			url := strings.TrimPrefix(e.Key, "make-fetch-happen:request-cache:")
			if strings.HasPrefix(url, registry) && strings.HasSuffix(url, ".tgz") && e.Integrity != "" {
				c.integrity[url] = e.Integrity
			}
		}
		return sc.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("reading the npm cache index: %w", err)
	}
	return c, nil
}

func (c *npmCache) find(name, version string) (*pkgFiles, bool, error) {
	url := registry + name + "/-/" + path.Base(name) + "-" + version + ".tgz"
	integ, ok := c.integrity[url]
	if !ok {
		return nil, false, nil
	}
	alg, b64, ok := strings.Cut(strings.Fields(integ)[0], "-")
	if !ok || alg != "sha512" {
		return nil, false, fmt.Errorf("%s: integrity %q is not sha512", url, integ)
	}
	sum, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, false, fmt.Errorf("%s: integrity: %w", url, err)
	}
	h := hex.EncodeToString(sum)
	tgz, err := os.ReadFile(filepath.Join(c.dir, "content-v2", "sha512", h[:2], h[2:4], h[4:]))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if got := sha512.Sum512(tgz); !bytes.Equal(got[:], sum) {
		return nil, false, fmt.Errorf("%s: the cached tarball does not match its integrity", url)
	}
	files, err := untar(tgz)
	if err != nil {
		return nil, false, fmt.Errorf("%s: %w", url, err)
	}
	return &pkgFiles{files: files, origin: "npm-cache"}, true, nil
}

// untar reads a package tarball as data: regular files under its one top directory ("package/" by npm's packing).
func untar(tgz []byte) (map[string][]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(tgz))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(zr)
	out := map[string][]byte{}
	for {
		hd, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		if hd.Typeflag != tar.TypeReg {
			continue
		}
		_, rel, ok := strings.Cut(path.Clean(strings.TrimPrefix(hd.Name, "./")), "/")
		if !ok || strings.HasPrefix(rel, "../") || !wanted(rel) {
			continue
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			return nil, err
		}
		out[rel] = b
	}
}
