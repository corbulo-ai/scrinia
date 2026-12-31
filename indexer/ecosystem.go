package indexer

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/discover"
	"github.com/corbulo-ai/scrinia/scope"
)

// Checkout is one repository of a project, checked out at Dir (a directory named Name directly under the root
// Compose is given) at Commit, with its tracked files (repository-relative, slash-separated). Fetching it is the
// caller's.
type Checkout struct {
	Name   string
	Dir    string
	Commit string
	Files  []string
	// Scope is the repository's scope (its components and what each excluded tree is); nil when it is given none.
	// Its entries decide the repository's own files only.
	Scope *scope.Repository
	// Submodules are the repository's submodules and their commits (SubmodulesOf), by repository-relative path.
	Submodules Submodules
}

// Composition is a project's checkouts composed into one checkout: the root.
type Composition struct {
	// Commit is the composite commit identity: a digest of every repository's name and commit, so it changes
	// exactly when one repository's commit or the set of repositories does.
	Commit string
	// Source is the files the root's run indexes: every repository's tracked files (as <name>/<path>) but the
	// dropped ones, plus the generated ones.
	Source Source
	// FileList is the file at the root listing Source's files, one per line (the indexing command's file list).
	FileList string
	// Generated are the root-relative workspace files written at the root, sorted.
	Generated []string
	// Dropped are root-relative tracked files left out of the index (each one's reason is a note).
	Dropped []string
	// Excluded are the names more than one repository declares, left out of the root workspace.
	Excluded []Exclusion
	// Refused are the repositories left out whole, each a note too.
	Refused []Refusal
	// Notes say what the composition decided and left out, and why: a dropped file, a manifest that does not parse, a
	// name several repositories declare (each Exclusion), a repository given no scope. A run given them
	// (Config.CompositionNotes) states each in its coverage.
	Notes []string
	// Scope is the root's scope: every repository's scope under its name; nil when no repository is given one.
	// ScopeFile is the file at the root holding it (the indexing command's scope file), "" when there is none.
	Scope     *scope.Scope
	ScopeFile string
	// SubmodulesFile is the file at the root holding every repository's submodules under its name (ReadSubmodules;
	// the indexing command's -submodules), "" when no repository has one.
	SubmodulesFile string
}

// Refusal is a repository a composition leaves out: one of its manifests is a link that leads out of its checkout.
type Refusal struct {
	Name string
	Why  error
}

// Compose writes the root workspace of a project's checkouts at root — a go.work using every Go module of every
// repository, a package.json whose workspaces list every named npm package, and a Cargo.toml whose workspace has
// every Rust package as a member and patches each crate name to its directory — and the file list of the root's
// run. A name several repositories declare is left out of the workspace unless exactly one declarer is in a
// repository prefer names. A root file of the same name that Compose did not write is refused: the root holds only
// the repositories. The checkouts are composed in name order, whatever order they come in.
func Compose(root, project string, checkouts []Checkout, prefer []string) (*Composition, error) {
	cos := slices.Clone(checkouts)
	sort.Slice(cos, func(i, j int) bool { return cos[i].Name < cos[j].Name })
	pref := map[string]bool{}
	for _, p := range prefer {
		pref[p] = true
	}
	in := make([]composeInput, len(cos))
	for i, co := range cos {
		if co.Dir != filepath.Join(root, co.Name) {
			return nil, fmt.Errorf("indexer: repository %s is checked out at %s, not at %s", co.Name, co.Dir, filepath.Join(root, co.Name))
		}
		dir := co.Dir
		in[i] = composeInput{Name: co.Name, Files: co.Files, Read: func(rel string) ([]byte, error) { return discover.ReadFile(dir, rel) }}
	}
	var refused []Refusal
	comp, err := compose(in, project, pref)
	for u := (unreadable{}); errors.As(err, &u) && errors.Is(err, discover.ErrOutside) && len(cos) > 1; comp, err = compose(in, project, pref) {
		// a manifest that is a link out of its checkout: what the repository is can't be told, and the others go on
		refused = append(refused, Refusal{Name: u.repo, Why: u.error})
		in = slices.DeleteFunc(in, func(c composeInput) bool { return c.Name == u.repo })
		cos = slices.DeleteFunc(cos, func(c Checkout) bool { return c.Name == u.repo })
	}
	if err != nil {
		return nil, fmt.Errorf("indexer: composing the root workspace: %w", err)
	}
	list, paths, err := writeRoot(root, cos, comp)
	if err != nil {
		return nil, fmt.Errorf("indexer: writing the root workspace: %w", err)
	}
	src, err := ListSource(paths)
	if err != nil {
		return nil, fmt.Errorf("indexer: the root's files: %w", err)
	}
	for _, co := range cos {
		src.checkouts = append(src.checkouts, co.Name)
	}
	out := &Composition{Commit: commitOf(cos), Source: src, FileList: list, Dropped: comp.Dropped, Excluded: comp.Excluded,
		Notes: comp.Notes, Refused: refused}
	for _, r := range refused {
		out.Notes = append(out.Notes, fmt.Sprintf("repository %s is left out: %v", r.Name, r.Why))
	}
	for _, co := range cos {
		if co.Scope == nil {
			out.Notes = append(out.Notes, fmt.Sprintf("repository %s is given no scope: every file is read by its language's own rules", co.Name))
		}
	}
	if out.Scope, out.ScopeFile, err = writeScope(root, cos); err != nil {
		return nil, fmt.Errorf("indexer: the root's scope: %w", err)
	}
	if out.SubmodulesFile, err = writeSubmodules(root, cos); err != nil {
		return nil, fmt.Errorf("indexer: the root's submodules: %w", err)
	}
	for n := range comp.Files {
		out.Generated = append(out.Generated, n)
	}
	sort.Strings(out.Generated)
	return out, nil
}

// writeRoot writes the generated workspace files at the root (refusing to overwrite a file that is not one of
// ours) and the file list the root's run reads: every repository's tracked files but the dropped ones, plus the
// generated files. It returns the list's path and the paths it lists.
func writeRoot(root string, cos []Checkout, comp *composition) (list string, paths []string, err error) {
	for name, data := range comp.Files {
		p := filepath.Join(root, name)
		if old, err := os.ReadFile(p); err == nil && !strings.Contains(string(old), "Generated by scrinia") && !strings.Contains(string(old), "-ecosystem-root") {
			return "", nil, fmt.Errorf("%s exists and was not written by scrinia: the root must hold only the repositories", p)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			return "", nil, err
		}
	}
	for _, name := range []string{"go.work", "package.json", "Cargo.toml"} {
		if _, gen := comp.Files[name]; !gen {
			p := filepath.Join(root, name)
			if old, err := os.ReadFile(p); err == nil && (strings.Contains(string(old), "Generated by scrinia") || strings.Contains(string(old), "-ecosystem-root")) {
				if err := os.Remove(p); err != nil { // an earlier run's file this ecosystem no longer needs
					return "", nil, err
				}
			}
		}
	}
	dropped := map[string]bool{}
	for _, d := range comp.Dropped {
		dropped[d] = true
	}
	for _, co := range cos {
		for _, rel := range co.Files {
			p := co.Name + "/" + rel
			if !dropped[p] {
				paths = append(paths, p)
			}
		}
	}
	names := make([]string, 0, len(comp.Files))
	for n := range comp.Files {
		names = append(names, n)
	}
	sort.Strings(names)
	paths = append(paths, names...)
	var b strings.Builder
	for _, p := range paths {
		b.WriteString(p + "\n")
	}
	list = filepath.Join(root, ".scrinia-files")
	if err := os.WriteFile(list, []byte(b.String()), 0o644); err != nil {
		return "", nil, err
	}
	return list, paths, nil
}

// commitOf is the composite commit identity: a digest of every repository's name and commit, in the given order.
func commitOf(cos []Checkout) string {
	var b strings.Builder
	for _, co := range cos {
		b.WriteString(co.Name + " " + co.Commit + "\n")
	}
	sum := sha256.Sum256([]byte(b.String()))
	return "eco-" + hex.EncodeToString(sum[:])[:20]
}

// scopeFileName is the root's scope file.
const scopeFileName = ".scrinia-scope.json"

// writeScope joins the repositories' scopes into the root's, each under its repository's name, and writes the root's
// scope file; with no scope given it removes an earlier run's file and returns none.
func writeScope(root string, cos []Checkout) (*scope.Scope, string, error) {
	p := filepath.Join(root, scopeFileName)
	var sc scope.Scope
	for _, co := range cos {
		if co.Scope == nil {
			continue
		}
		if co.Scope.Name != "" && co.Scope.Name != co.Name {
			return nil, "", fmt.Errorf("repository %s is given the scope of repository %s", co.Name, co.Scope.Name)
		}
		r := *co.Scope
		r.Name = co.Name
		sc.Repositories = append(sc.Repositories, r)
	}
	if len(sc.Repositories) == 0 {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return nil, "", err
		}
		return nil, "", nil
	}
	var b bytes.Buffer
	if err := sc.Write(&b); err != nil {
		return nil, "", err
	}
	if err := os.WriteFile(p, b.Bytes(), 0o644); err != nil {
		return nil, "", err
	}
	return &sc, p, nil
}
