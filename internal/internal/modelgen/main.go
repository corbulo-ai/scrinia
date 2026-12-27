// Command modelgen generates the model package's derived files from its source: zz_enums.go (enum and bit-set
// methods), zz_ops.go (the typed op builders and views) and REFERENCE.md (every type, field, enum value, op layout and primitive with its
// meaning). Run it through `go generate` in the model directory. With -check it writes nothing and exits non-zero
// when a checked-in file differs from what it would generate.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

func main() {
	dir := flag.String("dir", ".", "model package directory")
	check := flag.Bool("check", false, "compare instead of writing; exit 1 if stale")
	flag.Parse()
	if err := run(*dir, *check); err != nil {
		fmt.Fprintln(os.Stderr, "modelgen:", err)
		os.Exit(1)
	}
}

func run(dir string, check bool) error {
	files, err := Generate(dir)
	if err != nil {
		return err
	}
	for _, name := range sortedKeys(files) {
		path := filepath.Join(dir, name)
		if check {
			old, err := os.ReadFile(path)
			if err != nil {
				return fmt.Errorf("reading %s: %w", path, err)
			}
			if !bytes.Equal(old, files[name]) {
				return fmt.Errorf("%s is stale: run go generate ./internal/model", path)
			}
			continue
		}
		if err := os.WriteFile(path, files[name], 0o644); err != nil {
			return fmt.Errorf("writing %s: %w", path, err)
		}
	}
	return nil
}

// Generate returns the generated files of the model package in dir, keyed by file name.
func Generate(dir string) (map[string][]byte, error) {
	return generate(dir, nil)
}

// generate is Generate with extra source files laid over the model directory (file name → content).
func generate(dir string, extra map[string][]byte) (map[string][]byte, error) {
	m, err := load(dir, extra)
	if err != nil {
		return nil, err
	}
	enums, err := genEnumsFile(m)
	if err != nil {
		return nil, err
	}
	ops, err := genOpsFile(m)
	if err != nil {
		return nil, err
	}
	ref, err := genReference(m)
	if err != nil {
		return nil, err
	}
	return map[string][]byte{generatedEnums: enums, generatedOps: ops, "REFERENCE.md": ref}, nil
}

func sortedKeys(m map[string][]byte) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
