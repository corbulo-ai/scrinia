// Command solstubgen is a developer tool that generates the Solidity language's package stub artifact
// (lang/solidity/stubs: stubs.bin.gz and stubs.list): for each package version of the
// table below, the header of each of its source units, read by the language's own header walk from a local clone of
// the package's repository at its release tag. It reads the clones as data: it never runs solc, forge or npm, never
// builds anything and never fetches. index-build and the gate never run it; the gate checks the artifact against
// stubs.list in-process (stubs.TestArtifactMatchesItsList). With -check it regenerates in memory and fails when the
// checked-in artifact or list differs byte for byte.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang/artifact"
	"github.com/corbulo-ai/scrinia/internal/lang/solidity"
	"github.com/corbulo-ai/scrinia/internal/lang/solidity/stubs"
)

// generatorVersion changes when the generator's output for the same inputs and header walk changes.
const generatorVersion = "solstubgen/1"

// pkg is one package version to stub: its clone's directory name under -repos, the layout recorded for vendored
// copies, which files below the root it takes, and where the clone came from.
type pkg struct {
	name, clone, repo, root string
	include, exclude        []string // path prefixes below root
	url, tag                string
}

// packages are the stubbed package versions: the libraries Solidity programs import
// most, at the release lines in use. Tests and mocks are excluded by path; the Uniswap and Chainlink packages are
// stubbed to their contracts' declarations (Chainlink: its shared interfaces, AggregatorV3Interface among them).
var packages = []pkg{
	{"@openzeppelin/contracts", "oz-4.9.6", "openzeppelin-contracts", "contracts", nil, []string{"mocks/"}, "https://github.com/OpenZeppelin/openzeppelin-contracts", "v4.9.6"},
	{"@openzeppelin/contracts", "oz-5.7.0", "openzeppelin-contracts", "contracts", nil, []string{"mocks/"}, "https://github.com/OpenZeppelin/openzeppelin-contracts", "v5.7.0"},
	{"@openzeppelin/contracts-upgradeable", "ozu-4.9.6", "openzeppelin-contracts-upgradeable", "contracts", nil, []string{"mocks/"}, "https://github.com/OpenZeppelin/openzeppelin-contracts-upgradeable", "v4.9.6"},
	{"@openzeppelin/contracts-upgradeable", "ozu-5.7.0", "openzeppelin-contracts-upgradeable", "contracts", nil, []string{"mocks/"}, "https://github.com/OpenZeppelin/openzeppelin-contracts-upgradeable", "v5.7.0"},
	{"@rari-capital/solmate", "solmate-v6", "solmate", "", []string{"src/"}, []string{"src/test/"}, "https://github.com/transmissions11/solmate", "v6"},
	{"solady", "solady-0.1.26", "solady", "", []string{"src/"}, nil, "https://github.com/Vectorized/solady", "v0.1.26"},
	{"forge-std", "forge-std-1.17.0", "forge-std", "", []string{"src/"}, nil, "https://github.com/foundry-rs/forge-std", "v1.17.0"},
	// ds-test publishes no tags: its package.json states 1.0.0 at the commit Foundry projects pin as lib/ds-test
	// (e282159, solmate's), which the list records
	{"ds-test", "ds-test-1.0.0", "ds-test", "", []string{"src/test.sol"}, nil, "https://github.com/dapphub/ds-test", "v1.0.0"},
	{"@uniswap/v2-core", "v2-core-1.0.1", "v2-core", "", []string{"contracts/"}, []string{"contracts/test/"}, "https://github.com/Uniswap/v2-core", "v1.0.1"},
	{"@uniswap/v2-periphery", "v2-periphery-1.0.0-beta.0", "v2-periphery", "", []string{"contracts/"}, []string{"contracts/test/", "contracts/examples/"}, "https://github.com/Uniswap/v2-periphery", "v1.0.0-beta.0"},
	{"@uniswap/v3-core", "v3-core-1.0.0", "v3-core", "", []string{"contracts/"}, []string{"contracts/test/"}, "https://github.com/Uniswap/v3-core", "v1.0.0"},
	{"@uniswap/v3-periphery", "v3-periphery-1.3.0", "v3-periphery", "", []string{"contracts/"}, []string{"contracts/test/", "contracts/examples/"}, "https://github.com/Uniswap/v3-periphery", "v1.3.0"},
	{"@chainlink/contracts", "chainlink-1.5.0", "chainlink-evm", "contracts", []string{"src/v0.8/shared/interfaces/"}, nil, "https://github.com/smartcontractkit/chainlink-evm", "contracts-v1.5.0"},
}

func main() {
	repos := flag.String("repos", "", "the directory holding the packages' clones (one directory per package version, named as the table names them)")
	out := flag.String("out", "", "the artifact's directory (lang/solidity/stubs)")
	check := flag.Bool("check", false, "compare with the artifact at -out instead of writing it")
	sources := flag.Bool("sources", false, "print each package's clone directory, repository URL and the commit the artifact at -out records, one line per package, and stop: what a regeneration clones")
	flag.Parse()
	if *sources {
		if err := printSources(os.Stdout, *out); err != nil {
			fmt.Fprintln(os.Stderr, "solstubgen:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(*repos, *out, *check); err != nil {
		fmt.Fprintln(os.Stderr, "solstubgen:", err)
		os.Exit(1)
	}
}

func run(repos, out string, check bool) error {
	if repos == "" || out == "" {
		return errors.New("-repos and -out are required")
	}
	l, err := solidity.New()
	if err != nil {
		return err
	}
	names, err := solidity.RecordNames()
	if err != nil {
		return err
	}
	h := stubs.Header{Generator: generatorVersion, Names: string(names), Records: solidity.RecordLayout()}
	var blobs [][]byte
	for _, p := range packages {
		sp, blob, err := read(l, filepath.Join(repos, p.clone), p)
		if err != nil {
			return fmt.Errorf("%s (%s): %w", p.name, p.clone, err)
		}
		sp.Blob = len(blobs)
		h.Packages = append(h.Packages, sp)
		blobs = append(blobs, blob)
	}
	var buf bytes.Buffer
	if err := stubs.Encode(&buf, h, blobs); err != nil {
		return err
	}
	a, err := stubs.Decode(bytes.NewReader(buf.Bytes()))
	if err != nil {
		return fmt.Errorf("decoding the regenerated artifact: %w", err)
	}
	list := listText(&a.Header)
	ap, lp := filepath.Join(out, "stubs.bin.gz"), filepath.Join(out, "stubs.list")
	if check {
		// The artifact is stamped by its record layout and inputs, never the language's source hash: a header walk
		// that reads the same inputs differently regenerates other bytes, and that is what -check catches.
		for _, c := range []struct {
			path string
			want []byte
		}{{ap, buf.Bytes()}, {lp, []byte(list)}} {
			old, err := os.ReadFile(c.path)
			if err != nil {
				return err
			}
			if !bytes.Equal(old, c.want) {
				return fmt.Errorf("%s is stale: rerun solstubgen", c.path)
			}
		}
		fmt.Printf("%s is current (%d packages)\n", ap, len(a.Header.Packages))
		return nil
	}
	if err := os.WriteFile(ap, buf.Bytes(), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(lp, []byte(list), 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %s (%d bytes, %d packages) and %s\n", ap, buf.Len(), len(a.Header.Packages), lp)
	return nil
}

// printSources writes, for each package of the table, its clone's directory name, its repository's URL and the commit
// the checked-in artifact at out records for it: the inputs a regeneration reads, fetched by the caller (solstubgen
// never fetches). A table row the artifact does not record fails: a package added to the table is first stubbed from a
// clone of its tag.
func printSources(w io.Writer, out string) error {
	if out == "" {
		return errors.New("-out is required")
	}
	ap := filepath.Join(out, "stubs.bin.gz")
	raw, err := os.ReadFile(ap)
	if err != nil {
		return err
	}
	a, err := stubs.Decode(bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("decoding %s: %w", ap, err)
	}
	for _, p := range packages {
		commit := ""
		for _, sp := range a.Header.Packages {
			if sp.Name == p.name && sp.Repo == p.repo && sp.Tag == p.tag {
				commit = sp.Commit
				break
			}
		}
		if commit == "" {
			return fmt.Errorf("%s (%s, tag %s): the artifact records no commit of it", p.name, p.clone, p.tag)
		}
		if _, err := fmt.Fprintf(w, "%s %s %s\n", p.clone, p.url, commit); err != nil {
			return err
		}
	}
	return nil
}

// listText is stubs.list: the producer lines, then one line per package.
func listText(h *stubs.Header) string {
	var b strings.Builder
	b.WriteString("# producer, then package@version repo root src tag commit inputs files licence (generated by solstubgen; the gate checks stubs.bin.gz against it)\n")
	for _, l := range h.ProducerLines() {
		b.WriteString(l + "\n")
	}
	for i := range h.Packages {
		b.WriteString(stubs.ListLine(&h.Packages[i]) + "\n")
	}
	return b.String()
}

// read reads one package version's source units from its clone and their stub record.
func read(l *solidity.Language, dir string, p pkg) (stubs.Package, []byte, error) {
	sp := stubs.Package{Name: p.name, Repo: p.repo, Root: p.root, Source: p.url, Tag: p.tag, Excluded: p.exclude}
	man, err := manifest(dir, p.root)
	if err != nil {
		return sp, nil, err
	}
	if man.Name != p.name {
		return sp, nil, fmt.Errorf("package.json names %q, the table %q", man.Name, p.name)
	}
	sp.Version, sp.License = man.Version, man.License
	if wantTag := "v" + man.Version; p.tag != wantTag && p.tag != "contracts-v"+man.Version && !strings.HasPrefix(wantTag, p.tag+".") {
		return sp, nil, fmt.Errorf("package.json version %s does not match the tag %s", man.Version, p.tag)
	}
	head, err := os.ReadFile(filepath.Join(dir, ".git", "HEAD"))
	if err != nil {
		return sp, nil, fmt.Errorf("reading the clone's commit: %w", err)
	}
	sp.Commit = strings.TrimSpace(string(head))
	if len(sp.Commit) != 40 {
		return sp, nil, fmt.Errorf("the clone's HEAD %q is not a detached commit", sp.Commit)
	}
	if st, err := os.Stat(filepath.Join(dir, "src")); err == nil && st.IsDir() {
		sp.Src = true
	}
	base := filepath.Join(dir, filepath.FromSlash(p.root))
	var inputs []solidity.StubInput
	err = filepath.WalkDir(base, func(fp string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(base, fp)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == "node_modules" || rel == "lib" || rel == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if path.Ext(rel) != ".sol" || !takes(rel, p) {
			return nil
		}
		b, err := os.ReadFile(fp)
		if err != nil {
			return err
		}
		inputs = append(inputs, solidity.StubInput{Path: rel, Content: b})
		return nil
	})
	if err != nil {
		return sp, nil, err
	}
	if len(inputs) == 0 {
		return sp, nil, errors.New("no source units")
	}
	sort.Slice(inputs, func(i, j int) bool { return inputs[i].Path < inputs[j].Path })
	for _, in := range inputs {
		sp.Files = append(sp.Files, stubs.File{Path: in.Path, SHA: artifact.SHA(in.Content), Len: len(in.Content)})
	}
	sp.InputDigest = stubs.InputDigest(sp.Files)
	blob, err := l.StubRecord(context.Background(), inputs)
	if err != nil {
		return sp, nil, err
	}
	return sp, blob, nil
}

func takes(rel string, p pkg) bool {
	for _, x := range p.exclude {
		if strings.HasPrefix(rel, x) {
			return false
		}
	}
	if len(p.include) == 0 {
		return true
	}
	for _, x := range p.include {
		if strings.HasPrefix(rel, x) {
			return true
		}
	}
	return false
}

type packageJSON struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	License string `json:"license"`
}

// manifest is the package.json of the package's root (OpenZeppelin's contracts/package.json is the published
// package's), else of the repository.
func manifest(dir, root string) (packageJSON, error) {
	var m packageJSON
	for _, d := range []string{filepath.Join(dir, filepath.FromSlash(root)), dir} {
		b, err := os.ReadFile(filepath.Join(d, "package.json"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return m, err
		}
		if err := json.Unmarshal(b, &m); err != nil {
			return m, fmt.Errorf("%s/package.json: %w", d, err)
		}
		if m.Name == "" || m.Version == "" {
			return m, fmt.Errorf("%s/package.json has no name or version", d)
		}
		return m, nil
	}
	return m, fmt.Errorf("no package.json in %s or its root %q", dir, root)
}
