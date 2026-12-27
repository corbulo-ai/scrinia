// Command stdgen generates the standard-library artifact of lang/golang (A10, S1-11) with the pinned toolchain at
// our build time: for every platform it lists the standard library with its compiler export data, re-encodes each
// package as types-only export data (no positions, no bodies), deduplicates identical blobs across platforms and
// writes std.bin.gz. With -check it regenerates in memory and fails when the checked-in artifact differs.
package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang/golang/stdlib"
	"golang.org/x/tools/go/gcexportdata"
)

// platforms are the first-class ports plus the two WebAssembly targets.
var platforms = []string{
	"darwin/amd64", "darwin/arm64", "js/wasm", "linux/386", "linux/amd64", "linux/arm", "linux/arm64",
	"wasip1/wasm", "windows/386", "windows/amd64",
}

func main() {
	out := flag.String("out", "", "artifact path (lang/golang/stdlib/std.bin.gz)")
	check := flag.Bool("check", false, "compare with the artifact at -out instead of writing it")
	goBin := flag.String("go", "go", "the pinned go command")
	flag.Parse()
	if err := run(*out, *check, *goBin); err != nil {
		fmt.Fprintln(os.Stderr, "stdgen:", err)
		os.Exit(1)
	}
}

func run(out string, check bool, goBin string) error {
	if out == "" {
		return fmt.Errorf("-out is required")
	}
	version, err := goOutput(goBin, nil, "env", "GOVERSION")
	if err != nil {
		return err
	}
	if v := strings.TrimSpace(version); v != runtime.Version() {
		return fmt.Errorf("the go command is %s but stdgen was built with %s: use the pinned toolchain for both", v, runtime.Version())
	}
	h := stdlib.Header{Go: runtime.Version(), XTools: xtoolsVersion(), Platforms: platforms, Index: map[string]map[string]int{}}
	if h.KnownOS, h.KnownArch, err = known(goBin); err != nil {
		return err
	}
	var blobs [][]byte
	seen := map[string]int{}
	for _, p := range platforms {
		pkgs, err := platform(goBin, p)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		h.Index[p] = map[string]int{}
		for _, path := range sortedKeys(pkgs) {
			sum := sha256.Sum256(pkgs[path])
			key := hex.EncodeToString(sum[:])
			i, ok := seen[key]
			if !ok {
				i = len(blobs)
				seen[key] = i
				blobs = append(blobs, pkgs[path])
				h.Blobs = append(h.Blobs, stdlib.Blob{SHA: key, Len: len(pkgs[path])})
			}
			h.Index[p][path] = i
		}
	}
	h.Digest = stdlib.Digest(blobs, h.Index, h.KnownOS, h.KnownArch)
	var buf bytes.Buffer
	if err := stdlib.Encode(&buf, h, blobs); err != nil {
		return err
	}
	if check {
		old, err := os.ReadFile(out)
		if err != nil {
			return fmt.Errorf("reading %s: %w", out, err)
		}
		oldA, err := stdlib.Decode(bytes.NewReader(old))
		if err != nil {
			return fmt.Errorf("decoding %s: %w", out, err)
		}
		if oldA.Header.Digest != h.Digest || oldA.Header.Go != h.Go || oldA.Header.XTools != h.XTools {
			return fmt.Errorf("%s is stale (digest %s, regenerated %s): rerun stdgen", out, oldA.Header.Digest, h.Digest)
		}
		fmt.Printf("%s is current: %s, %d platforms, %d blobs, digest %s\n", out, h.Go, len(platforms), len(blobs), h.Digest)
		return nil
	}
	if err := os.WriteFile(out, buf.Bytes(), 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", out, err)
	}
	raw := 0
	for _, b := range blobs {
		raw += len(b)
	}
	fmt.Printf("wrote %s: %s, %d platforms, %d blobs, %d bytes raw, %d bytes gzip, digest %s\n", out, h.Go,
		len(platforms), len(blobs), raw, buf.Len(), h.Digest)
	return nil
}

func xtoolsVersion() string {
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, d := range bi.Deps {
			if d.Path == "golang.org/x/tools" {
				return d.Version
			}
		}
	}
	return "unknown"
}

func goOutput(goBin string, env []string, args ...string) (string, error) {
	cmd := exec.Command(goBin, args...)
	cmd.Env = append(os.Environ(), env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	b, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("go %s: %w: %s", strings.Join(args, " "), err, stderr.String())
	}
	return string(b), nil
}

// known returns every GOOS and GOARCH the toolchain knows: the ports `go tool dist list` builds, and every name
// go/build matches in file names (internal/syslist: past, present and future targets such as zos, hurd, sparc64).
func known(goBin string) (goos, goarch []string, err error) {
	list, err := goOutput(goBin, nil, "tool", "dist", "list")
	if err != nil {
		return nil, nil, err
	}
	osSet, archSet := map[string]bool{}, map[string]bool{}
	for _, l := range strings.Fields(list) {
		o, a, ok := strings.Cut(l, "/")
		if !ok {
			return nil, nil, fmt.Errorf("unexpected dist list entry %q", l)
		}
		osSet[o], archSet[a] = true, true
	}
	root, err := goOutput(goBin, nil, "env", "GOROOT")
	if err != nil {
		return nil, nil, err
	}
	for name, set := range map[string]map[string]bool{"KnownOS": osSet, "KnownArch": archSet} {
		names, err := syslistKeys(filepath.Join(strings.TrimSpace(root), "src", "internal", "syslist", "syslist.go"), name)
		if err != nil {
			return nil, nil, err
		}
		for _, n := range names {
			set[n] = true
		}
	}
	return sortedSet(osSet), sortedSet(archSet), nil
}

// platform returns the re-encoded export data of every standard-library package on p.
func platform(goBin, p string) (map[string][]byte, error) {
	goos, goarch, _ := strings.Cut(p, "/")
	env := []string{"GOOS=" + goos, "GOARCH=" + goarch, "CGO_ENABLED=0", "GOFLAGS=-mod=mod"}
	list, err := goOutput(goBin, env, "list", "-export", "-f", "{{.ImportPath}} {{.Export}}", "std")
	if err != nil {
		return nil, err
	}
	exports := map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(list))
	for sc.Scan() {
		if parts := strings.Fields(sc.Text()); len(parts) == 2 {
			exports[parts[0]] = parts[1]
		}
	}
	fset := token.NewFileSet()
	imports := map[string]*types.Package{}
	read := func(path string) (*types.Package, error) {
		if pkg, ok := imports[path]; ok && pkg.Complete() {
			return pkg, nil
		}
		data, err := os.ReadFile(exports[path])
		if err != nil {
			return nil, err
		}
		r, err := gcexportdata.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		return gcexportdata.Read(r, fset, imports, path)
	}
	out := map[string][]byte{}
	for _, path := range sortedKeys(exports) {
		pkg, err := read(path)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", path, err)
		}
		var buf bytes.Buffer
		if err := gcexportdata.Write(&buf, token.NewFileSet(), pkg); err != nil {
			return nil, fmt.Errorf("writing %s: %w", path, err)
		}
		out[path] = buf.Bytes()
	}
	return out, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sortedSet(m map[string]bool) []string { return sortedKeys(m) }

// syslistKeys returns the keys of the map literal assigned to the package variable name in go/build's syslist
// source.
func syslistKeys(file, name string) ([]string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
	if err != nil {
		return nil, fmt.Errorf("parsing %s: %w", file, err)
	}
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, sp := range g.Specs {
			vs, ok := sp.(*ast.ValueSpec)
			if !ok || len(vs.Names) != 1 || vs.Names[0].Name != name || len(vs.Values) != 1 {
				continue
			}
			lit, ok := vs.Values[0].(*ast.CompositeLit)
			if !ok {
				return nil, fmt.Errorf("%s: %s is not a map literal", file, name)
			}
			var out []string
			for _, el := range lit.Elts {
				kv, ok := el.(*ast.KeyValueExpr)
				if !ok {
					return nil, fmt.Errorf("%s: %s has an element that is not key: value", file, name)
				}
				bl, isLit := kv.Key.(*ast.BasicLit)
				if !isLit {
					return nil, fmt.Errorf("%s: %s has a key that is not a string literal", file, name)
				}
				k, err := strconv.Unquote(bl.Value)
				if err != nil {
					return nil, fmt.Errorf("%s: %s: %w", file, name, err)
				}
				out = append(out, k)
			}
			return out, nil
		}
	}
	return nil, fmt.Errorf("%s declares no %s", file, name)
}
