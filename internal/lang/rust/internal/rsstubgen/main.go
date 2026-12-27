// Command rsstubgen is a developer tool that generates the Rust language's embedded shape artifacts in lang/rust/shapes: with -mode std, std.bin.gz and std.list, the declarations of
// the pinned toolchain's standard library (core, alloc, std) read from its rust-src component; with -mode crates,
// stubs.bin.gz and stubs.list, the declarations of third-party crate versions read from a local cargo registry
// cache. Both are produced by the Rust front end's own declaration walk (no bodies; cfg evaluated for
// x86_64-unknown-linux-gnu). It runs rustc only to read its version and sysroot; it never builds or runs crate code.
// index-build and the gate never run it (the gate checks the artifacts against their lists in-process). With -check
// it regenerates in memory and fails when the checked-in artifact differs. The crates mode without -locks and
// -names (with or without -check) takes the crate versions from the checked-in artifact, so an artifact a change
// invalidated is regenerated for the same versions. The crates mode reads $CARGO_HOME's registry sources.
package main

import (
	"crypto/sha256"
	"sort"

	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/corbulo-ai/scrinia/internal/lang/rust"
	"github.com/corbulo-ai/scrinia/internal/lang/rust/shapes"
)

func main() {
	mode := flag.String("mode", "std", "std (the toolchain's standard library) or crates (registry crate versions)")
	out := flag.String("out", "", "the artifacts' directory (lang/rust/shapes)")
	check := flag.Bool("check", false, "compare with the artifact at -out instead of writing it")
	rustc := flag.String("rustc", "rustc", "the pinned rustc (its version and sysroot)")
	locks := flag.String("locks", "", "crates: comma-separated Cargo.lock files whose locked versions of -names are stubbed")
	names := flag.String("names", "", "crates: comma-separated crate names to stub")
	fetch := flag.Bool("fetch", false, "crates: populate $CARGO_HOME's registry cache with `cargo fetch` (sources only, no build) for missing versions")
	without := flag.String("without", "", "crates: comma-separated name@version of locked versions to leave without a stub (withdrawn from crates.io)")
	flag.Parse()
	t0 := time.Now()
	var err error
	switch *mode {
	case "std":
		err = runStd(*out, *rustc, *check)
	case "crates":
		err = runCrates(*out, *rustc, *locks, *names, *without, *fetch, *check)
	default:
		err = fmt.Errorf("unknown -mode %q", *mode)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "rsstubgen:", err)
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "rsstubgen: %s done in %s\n", *mode, time.Since(t0).Round(time.Millisecond))
}

// toolchain is the pinned rustc's version line and its library source directory.
func toolchain(rustc string) (version, library string, err error) {
	v, err := exec.Command(rustc, "-V").Output()
	if err != nil {
		return "", "", fmt.Errorf("rustc -V: %w", err)
	}
	root, err := exec.Command(rustc, "--print", "sysroot").Output()
	if err != nil {
		return "", "", fmt.Errorf("rustc --print sysroot: %w", err)
	}
	library = filepath.Join(strings.TrimSpace(string(root)), "lib", "rustlib", "src", "rust", "library")
	if _, err := os.Stat(library); err != nil {
		return "", "", fmt.Errorf("the toolchain has no rust-src (rustup component add rust-src): %w", err)
	}
	return strings.TrimSpace(string(v)), library, nil
}

func runStd(out, rustc string, check bool) error {
	if out == "" {
		return fmt.Errorf("-out is required")
	}
	version, library, err := toolchain(rustc)
	if err != nil {
		return err
	}
	l, err := rust.New()
	if err != nil {
		return err
	}
	h, blobs, err := l.StdShapes(context.Background(), library, version)
	if err != nil {
		return err
	}
	return write(out, "std", h, blobs, check)
}

// write encodes the artifact and its list, or compares them with the checked-in ones.
func write(out, name string, h shapes.Header, blobs [][]byte, check bool) error {
	var buf bytes.Buffer
	if err := shapes.Encode(&buf, h, blobs); err != nil {
		return err
	}
	list := shapes.ListText(&h, name)
	total := 0
	for _, b := range blobs {
		total += len(b)
	}
	bin, lst := filepath.Join(out, name+".bin.gz"), filepath.Join(out, name+".list")
	if check {
		have, err := os.ReadFile(bin)
		if err != nil {
			return err
		}
		haveList, err := os.ReadFile(lst)
		if err != nil {
			return err
		}
		// the records, identity and list, not the translator stamp: it is provenance only (shapes.ContentDigest)
		old, err := shapes.Decode(bytes.NewReader(have))
		if err != nil {
			return fmt.Errorf("%s: %w", bin, err)
		}
		regen, err := shapes.Decode(bytes.NewReader(buf.Bytes()))
		if err != nil {
			return err
		}
		if old.ContentDigest() != regen.ContentDigest() || withoutStamp(string(haveList)) != withoutStamp(list) {
			return fmt.Errorf("%s differs from its regeneration: run rsstubgen without -check", bin)
		}
		fmt.Fprintf(os.Stderr, "rsstubgen: %s is current (%d crates, %d record bytes, %d compressed)\n", bin, len(h.Crates),
			total, buf.Len())
		return nil
	}
	if err := os.WriteFile(bin, buf.Bytes(), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(lst, []byte(list), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "rsstubgen: wrote %s (%d crates, %d record bytes, %d compressed)\n", bin, len(h.Crates), total, buf.Len())
	return nil
}

// withoutStamp is a list file without its translator line (provenance only).
func withoutStamp(list string) string {
	var out []string
	for _, l := range strings.SplitAfter(list, "\n") {
		if !strings.HasPrefix(l, "translator ") {
			out = append(out, l)
		}
	}
	return strings.Join(out, "")
}

// runCrates stubs every version of the named crates that the given lockfiles lock (from crates.io), reading their
// sources from $CARGO_HOME/registry/src (populated with -fetch when missing: a scratch package depending on the
// exact version, `cargo fetch` — download only). A version whose sources are not there fails the run (absentCrates).
func runCrates(out, rustc, locks, names, without string, fetch, check bool) error {
	if out == "" || (locks == "") != (names == "") {
		return fmt.Errorf("-out is required, and -locks with -names, or neither (the checked-in artifact's versions)")
	}
	home := os.Getenv("CARGO_HOME")
	if home == "" {
		return fmt.Errorf("set CARGO_HOME to the registry cache to read (and populate)")
	}
	version, _, err := toolchain(rustc)
	if err != nil {
		return err
	}
	recorded, unstubbed, err := artifactSpecs(filepath.Join(out, "stubs.bin.gz"))
	if err != nil && (locks == "" || !errors.Is(err, os.ErrNotExist)) {
		return err
	}
	specs := recorded
	if locks != "" {
		want := map[string]bool{}
		for _, n := range strings.Split(names, ",") {
			if n = strings.TrimSpace(n); n != "" {
				want[n] = true
			}
		}
		if specs, err = lockedSpecs(strings.Split(locks, ","), want); err != nil {
			return err
		}
	}
	if fetch {
		registry := ""
		if ms, err := filepath.Glob(filepath.Join(home, "registry", "src", "index.crates.io-*")); err != nil {
			return err
		} else if len(ms) == 1 {
			registry = ms[0] // none before the first fetch
		}
		for _, s := range specs {
			if registry != "" {
				if _, err := os.Stat(filepath.Join(registry, s.Name+"-"+s.Version)); err == nil {
					continue
				}
			}
			yanked, err := cargoFetch(home, s)
			if err != nil {
				return err
			}
			if yanked {
				fmt.Fprintf(os.Stderr, "rsstubgen: %s@%s is yanked: crates.io does not serve it\n", s.Name, s.Version)
			}
		}
	}
	registry, err := registryDir(home)
	if err != nil {
		return err
	}
	kept, absent, err := absentCrates(specs, append(unstubbed, strings.Split(without, ",")...), func(s rust.CrateSpec) bool {
		_, err := os.Stat(filepath.Join(registry, s.Name+"-"+s.Version))
		return err == nil
	})
	if err != nil {
		return err
	}
	for _, s := range kept {
		if err := verifyChecksum(registry, s); err != nil {
			return err
		}
	}
	l, err := rust.New()
	if err != nil {
		return err
	}
	h, blobs, err := l.CrateShapes(context.Background(), registry, version, kept)
	if err != nil {
		return err
	}
	h.Unstubbed = absent
	return write(out, "stubs", h, blobs, check)
}

// absentCrates splits specs into the versions whose sources are held and the ids of those that stay without a stub: the
// accepted ones (the artifact's list names them already, or the run does with -without). Any other version not held
// fails: a repository that locks it would lose the crate's types.
func absentCrates(specs []rust.CrateSpec, accepted []string, held func(rust.CrateSpec) bool) (kept []rust.CrateSpec, absent []string, err error) {
	var lost []string
	for _, s := range specs {
		id := s.Name + "@" + s.Version
		switch {
		case held(s):
			kept = append(kept, s)
		case slices.Contains(accepted, id):
			absent = append(absent, id)
		default:
			lost = append(lost, id)
		}
	}
	if len(lost) > 0 {
		return nil, nil, fmt.Errorf("no sources of %s in the registry cache: withdrawn from crates.io or not fetched; put them there, or name them with -without", strings.Join(lost, ", "))
	}
	return kept, absent, nil
}

// lockedSpecs are the crates.io versions of the wanted crates the lockfiles lock, with their checksums, in order.
func lockedSpecs(locks []string, want map[string]bool) ([]rust.CrateSpec, error) {
	seen := map[string]rust.CrateSpec{}
	for _, p := range locks {
		raw, err := os.ReadFile(strings.TrimSpace(p))
		if err != nil {
			return nil, err
		}
		var lf struct {
			Package []struct {
				Name, Version, Source, Checksum string
			} `toml:"package"`
		}
		if _, err := toml.Decode(string(raw), &lf); err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		for _, pk := range lf.Package {
			if want[pk.Name] && strings.HasPrefix(pk.Source, "registry+https://github.com/rust-lang/crates.io-index") ||
				want[pk.Name] && strings.HasPrefix(pk.Source, "sparse+https://index.crates.io") {
				seen[pk.Name+"@"+pk.Version] = rust.CrateSpec{Name: pk.Name, Version: pk.Version, Checksum: pk.Checksum}
			}
		}
	}
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var out []rust.CrateSpec
	for _, id := range ids {
		out = append(out, seen[id])
	}
	return out, nil
}

// artifactSpecs are the crate versions a checked-in stubs artifact records (stubbed and unstubbed), in order, and the
// ids of the unstubbed.
func artifactSpecs(path string) (specs []rust.CrateSpec, unstubbed []string, err error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	a, err := shapes.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	seen := map[string]rust.CrateSpec{}
	for _, c := range a.Header.Crates {
		seen[c.Name+"@"+c.Version] = rust.CrateSpec{Name: c.Name, Version: c.Version, Checksum: c.Checksum}
	}
	for _, u := range a.Header.Unstubbed {
		name, version, _ := strings.Cut(u, "@")
		seen[u] = rust.CrateSpec{Name: name, Version: version}
	}
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]rust.CrateSpec, 0, len(ids))
	for _, id := range ids {
		out = append(out, seen[id])
	}
	return out, a.Header.Unstubbed, nil
}

// verifyChecksum compares the SHA-256 of the downloaded .crate file (registry/cache, beside registry/src) with the
// checksum the lockfile records: the sources stubbed are the ones the lockfiles name.
func verifyChecksum(registry string, s rust.CrateSpec) error {
	if s.Checksum == "" {
		return fmt.Errorf("%s@%s: no checksum recorded", s.Name, s.Version)
	}
	file := filepath.Join(filepath.Dir(filepath.Dir(registry)), "cache", filepath.Base(registry), s.Name+"-"+s.Version+".crate")
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(b)); got != s.Checksum {
		return fmt.Errorf("%s: checksum %s, the lockfile records %s", file, got, s.Checksum)
	}
	return nil
}

// registryDir is the crates.io source directory of a cargo home.
func registryDir(home string) (string, error) {
	ms, err := filepath.Glob(filepath.Join(home, "registry", "src", "index.crates.io-*"))
	if err != nil {
		return "", err
	}
	if len(ms) != 1 {
		return "", fmt.Errorf("%s holds %d crates.io source directories, want one", home, len(ms))
	}
	return ms[0], nil
}

// cargoFetch downloads one crate version's sources into the cargo home: a scratch package depending on exactly it,
// `cargo fetch` (no build, no build script, no crate code runs).
func cargoFetch(home string, s rust.CrateSpec) (yanked bool, err error) {
	dir, err := os.MkdirTemp("", "rsstubgen-fetch-")
	if err != nil {
		return false, err
	}
	defer func() {
		if rerr := os.RemoveAll(dir); rerr != nil && err == nil {
			err = rerr
		}
	}()
	man := fmt.Sprintf("[package]\nname = \"rsstubgen-scratch\"\nversion = \"0.0.0\"\nedition = \"2021\"\n[lib]\npath = \"lib.rs\"\n[dependencies]\n%q = \"=%s\"\n", s.Name, s.Version)
	if err := os.WriteFile(filepath.Join(dir, "Cargo.toml"), []byte(man), 0o644); err != nil {
		return false, err
	}
	if err := os.WriteFile(filepath.Join(dir, "lib.rs"), nil, 0o644); err != nil {
		return false, err
	}
	cmd := exec.Command("cargo", "fetch")
	cmd.Dir, cmd.Env = dir, append(os.Environ(), "CARGO_HOME="+home)
	if b, err := cmd.CombinedOutput(); err != nil {
		if strings.Contains(string(b), "is yanked") {
			return true, nil
		}
		return false, fmt.Errorf("cargo fetch %s@%s: %w: %s", s.Name, s.Version, err, b)
	}
	return false, nil
}
