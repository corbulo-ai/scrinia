package python

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// Library code of the checkout: the files the run's scope names third-party, and the files of a site-packages
// directory (Python's installers write that tree and the interpreter resolves imports into it: it is never the
// project's own source).

// sitePackagesRoot is the site-packages directory p is under (the nearest above it) and p's path below it; ok false
// when p is under none.
func sitePackagesRoot(p string) (root, rel string, ok bool) {
	i := strings.LastIndex("/"+p, "/"+sitePackages+"/")
	if i < 0 {
		return "", "", false
	}
	end := i + len(sitePackages)
	return p[:end], p[end+1:], true
}

// distInfoFile reports a file of a distribution's dist-info directory the language reads: METADATA (its name and
// version) or RECORD (its files), the directory directly below site-packages (rel is the path below it).
func distInfoFile(rel string) bool {
	dir, base := path.Split(rel)
	dir = strings.TrimSuffix(dir, "/")
	return strings.HasSuffix(dir, ".dist-info") && !strings.Contains(dir, "/") && (base == "METADATA" || base == "RECORD")
}

// ToolVendored reports a file of a site-packages directory the language reads as library code (front.Libraries):
// its source files and stubs, and its distributions' METADATA and RECORD.
func (*Language) ToolVendored(p string) bool {
	_, rel, ok := sitePackagesRoot(p)
	if !ok {
		return false
	}
	switch strings.ToLower(path.Ext(p)) {
	case ".py", ".pyi":
		return true
	}
	return distInfoFile(rel)
}

// checkoutLibraries identifies the checkout's library files: a file a site-packages distribution's RECORD lists is
// that distribution's (METADATA's name and version); any other is of the library its directory is (the directory's
// files and those below it identify it).
func (x *registry) checkoutLibraries() error {
	paths := make([]string, 0, len(x.checkout))
	for p := range x.checkout {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	roots := map[string]bool{}
	info := map[string]bool{} // the dist-info files: no module
	for _, p := range paths {
		sp, rel, ok := sitePackagesRoot(p)
		if !ok {
			roots[""] = true
			continue
		}
		roots[sp] = true
		if !distInfoFile(rel) {
			continue
		}
		info[p] = true
		if path.Base(rel) != "METADATA" {
			continue
		}
		meta, err := x.run.Source.Read(p)
		if err != nil {
			return fmt.Errorf("reading %s: %w", p, err)
		}
		name, version := metadataIdentity(meta)
		record := path.Join(dirOf(p), "RECORD")
		if _, ok := x.checkout[record]; !ok || name == "" || version == "" {
			continue // a dist-info naming no distribution, or listing no files, identifies no file's library
		}
		b, err := x.run.Source.Read(record)
		if err != nil {
			return fmt.Errorf("reading %s: %w", record, err)
		}
		var files []string
		for _, line := range strings.Split(string(b), "\n") {
			file, _, _ := strings.Cut(line, ",")
			file = path.Join(sp, strings.TrimSpace(file))
			if _, ok := x.checkout[file]; ok && !info[file] && below(file, sp) != file && !distInfoFile(below(file, sp)) {
				files = append(files, file)
			}
		}
		digest := x.digest(sp, files)
		lb := &library{root: sp, lib: lang.Library{Ecosystem: ecosystem, Module: NormalizedName(name), Version: version, Hash: checkoutHash + digest}}
		for _, f := range files {
			if x.fileLib[f] == nil { // a file two distributions list is the first's (in path order of their dist-info)
				x.fileLib[f] = lb
			}
		}
	}
	x.croots = sortedKeys(roots)
	byDir := map[string]*library{}
	for _, p := range paths {
		if _, rel, ok := sitePackagesRoot(p); ok && distInfoFile(rel) || x.fileLib[p] != nil {
			continue
		}
		d := dirOf(p)
		lb := byDir[d]
		if lb == nil {
			var under []string
			for _, q := range paths {
				if below(q, d) == q && d != "" || info[q] {
					continue
				}
				if lib := x.fileLib[q]; lib == nil || lib.lib.Ecosystem == checkoutEcosystem {
					under = append(under, q)
				}
			}
			digest := x.digest(d, under)
			name := d
			if name == "" {
				name = "."
			}
			lb = &library{root: d, lib: lang.Library{Ecosystem: checkoutEcosystem, Module: name, Version: digest, Hash: checkoutHash + digest}}
			byDir[d] = lb
		}
		x.fileLib[p] = lb
	}
	return nil
}

// metadataIdentity is the Name and Version a dist-info METADATA states in its headers (the lines before the first
// empty one).
func metadataIdentity(meta []byte) (name, version string) {
	for _, line := range strings.Split(string(meta), "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			break
		}
		if v, ok := strings.CutPrefix(line, "Name:"); ok && name == "" {
			name = strings.TrimSpace(v)
		}
		if v, ok := strings.CutPrefix(line, "Version:"); ok && version == "" {
			version = strings.TrimSpace(v)
		}
	}
	return name, version
}

// digest identifies checkout library files: each one's path below directory d and content digest, in path order.
func (x *registry) digest(d string, files []string) string {
	sorted := append([]string(nil), files...)
	sort.Strings(sorted)
	h := sha256.New()
	for _, p := range sorted {
		f := x.checkout[p]
		h.Write([]byte(below(p, d) + "\x00"))
		h.Write(f.Content[:])
	}
	return hex.EncodeToString(h.Sum(nil))
}
