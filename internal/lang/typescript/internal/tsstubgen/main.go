// Command tsstubgen is a developer tool that generates the TypeScript language's embedded type artifacts: with -mode npm, lang/typescript/stubs/stubs.bin.gz, the declared types of npm
// packages; with -mode standard, lang/typescript/stdlib/std.bin.gz, the Standard types of the TypeScript lib files and
// @types/node. It reads package files as data from a local node_modules or the npm cache (gzip and tar in Go): it
// never runs node or npm, never fetches anything and never runs package code. Declarations are translated by the
// language's own declaration translator. index-build and the gate never run it; the gate checks the artifacts
// against the inputs they record (stubs.list, std.list). With -check it regenerates in memory and fails when the
// checked-in artifact differs.
package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// generatorVersion changes when the generator's output for the same inputs and translator changes.
const generatorVersion = "tsstubgen/1"

func main() {
	mode := flag.String("mode", "npm", "npm (package stubs) or standard (lib files and @types/node)")
	pkgs := flag.String("packages", "", "npm: comma-separated name@version, or name=@types/name@version for declarations from DefinitelyTyped")
	nodeModules := flag.String("node-modules", "", "comma-separated node_modules directories to read packages from")
	cache := flag.String("npm-cache", "", "the npm cache directory (cacache) to read package tarballs from")
	lib := flag.String("ts-lib", "", "standard: the typescript package's lib directory (lib.*.d.ts)")
	node := flag.String("types-node", "", "standard: the @types/node package directory")
	out := flag.String("out", "", "the artifact's directory (lang/typescript/stubs or lang/typescript/stdlib)")
	check := flag.Bool("check", false, "compare with the artifact at -out instead of writing it")
	flag.Parse()
	var err error
	switch *mode {
	case "npm":
		err = runNPM(*pkgs, *nodeModules, *cache, *out, *check)
	case "standard":
		err = runStandard(*lib, *node, *out, *check)
	default:
		err = fmt.Errorf("unknown -mode %q", *mode)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "tsstubgen:", err)
		os.Exit(1)
	}
}

// spec is one package to stub: the name consumers import, and the package and version its declarations come from.
type spec struct {
	name, from, version string
}

func parseSpecs(list string) ([]spec, error) {
	var out []spec
	for _, s := range strings.Split(list, ",") {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		name, from, typed := strings.Cut(s, "=")
		if !typed {
			from = name
		}
		at := strings.LastIndex(from, "@")
		if at <= 0 {
			return nil, fmt.Errorf("package %q has no version", s)
		}
		sp := spec{name: name, from: from[:at], version: from[at+1:]}
		if !typed {
			sp.name = sp.from
		}
		out = append(out, sp)
	}
	return out, nil
}

// openSources opens every source the flags name, node_modules directories first.
func openSources(nodeModules, cache string) ([]source, error) {
	var srcs []source
	for _, d := range strings.Split(nodeModules, ",") {
		if d = strings.TrimSpace(d); d != "" {
			srcs = append(srcs, nodeModulesDir{dir: d})
		}
	}
	if cache != "" {
		c, err := openNPMCache(cache)
		if err != nil {
			return nil, err
		}
		srcs = append(srcs, c)
	}
	if len(srcs) == 0 {
		return nil, errors.New("no source: give -node-modules or -npm-cache")
	}
	return srcs, nil
}

// read finds a package version in the first source holding it.
func read(srcs []source, name, version string) (*pkgFiles, error) {
	for _, s := range srcs {
		f, ok, err := s.find(name, version)
		if err != nil {
			return nil, err
		}
		if ok {
			return f, nil
		}
	}
	return nil, fmt.Errorf("%s@%s is in no source (nothing is fetched)", name, version)
}

// write writes or checks an artifact file and its list beside it.
func write(dir, artifact, list string, data []byte, listText string, check bool, digest func([]byte) (string, error), want string) error {
	if dir == "" {
		return errors.New("-out is required")
	}
	ap, lp := filepath.Join(dir, artifact), filepath.Join(dir, list)
	if check {
		old, err := os.ReadFile(ap)
		if err != nil {
			return fmt.Errorf("reading %s: %w", ap, err)
		}
		d, err := digest(old)
		if err != nil {
			return fmt.Errorf("decoding %s: %w", ap, err)
		}
		if d != want {
			return fmt.Errorf("%s is stale (digest %s, regenerated %s): rerun tsstubgen", ap, d, want)
		}
		oldList, err := os.ReadFile(lp)
		if err != nil {
			return fmt.Errorf("reading %s: %w", lp, err)
		}
		if !bytes.Equal(oldList, []byte(listText)) {
			return fmt.Errorf("%s is stale: rerun tsstubgen", lp)
		}
		fmt.Printf("%s is current: digest %s\n", ap, want)
		return nil
	}
	if err := os.WriteFile(ap, data, 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", ap, err)
	}
	if err := os.WriteFile(lp, []byte(listText), 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", lp, err)
	}
	fmt.Printf("wrote %s (%d bytes) and %s\n", ap, len(data), lp)
	return nil
}

var background = context.Background()

// gzipLen is the size of b compressed as the artifacts are.
func gzipLen(b []byte) (int, error) {
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return 0, err
	}
	if _, err := zw.Write(b); err != nil {
		return 0, err
	}
	if err := zw.Close(); err != nil {
		return 0, err
	}
	return buf.Len(), nil
}
