package indexer

import (
	"encoding/json"
	"fmt"
	"go/version"
	"path"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
	"golang.org/x/mod/modfile"
)

// composeInput is one repository of the ecosystem as the composition sees it: its directory name under the root,
// its tracked files (repository-relative, slash-separated) and a reader of one of them.
type composeInput struct {
	Name  string
	Files []string
	Read  func(rel string) ([]byte, error)
}

// Exclusion is a module, package or crate name that more than one place declares: none of them is in the root
// workspace, so an import of the name resolves to no declaring directory (the index records it unresolved) instead
// of to whichever was listed first. A preferred repository among the declarers resolves it instead.
type Exclusion struct {
	Ecosystem string   // "go", "npm" or "cargo"
	Name      string   // the module path or package name
	Dirs      []string // root-relative directories declaring it
}

// composition is what the ecosystem root adds to the repositories: generated workspace files at the root, files of
// the repositories left out of the index, the names left out of the workspace, and notes for the report.
type composition struct {
	Files    map[string][]byte // root-relative path → content
	Dropped  []string          // root-relative paths of tracked files not indexed (each one's reason is a note)
	Excluded []Exclusion
	Notes    []string
}

// skipDir reports whether a directory component makes a manifest below it no member of the workspace: the go
// command ignores testdata, vendor and directories starting with "." or "_" when it looks for packages, and
// node_modules holds installed copies, never a package of the repository.
func skipDir(rel string) bool {
	for _, c := range strings.Split(path.Dir(rel), "/") {
		if c == "testdata" || c == "vendor" || c == "node_modules" || (c != "." && (strings.HasPrefix(c, ".") || strings.HasPrefix(c, "_"))) {
			return true
		}
	}
	return false
}

// unreadable is a repository whose manifest is not read, and why.
type unreadable struct {
	repo string
	error
}

func (u unreadable) Unwrap() error { return u.error }

// declarer is one directory declaring a name, in one repository.
type declarer struct{ repo, dir string }

// compose builds the root workspace of the checkouts: a go.work using every Go module of every repository, a
// package.json whose workspaces list every named npm package, and a Cargo.toml whose workspace has every Rust
// package as a member and patches each crate name to its directory (a version dependency on a sibling crate then
// resolves to its source, as Cargo's [patch] makes it when the version satisfies the requirement). A name two directories declare is left out of the
// workspace (Exclusion, and a note naming it) unless exactly one of its declarers is in a preferred repository. A repository's own go.work
// is not indexed: the root go.work governs every module, and its local replace lines are carried into the root's.
func compose(cos []composeInput, project string, prefer map[string]bool) (*composition, error) {
	c := &composition{Files: map[string][]byte{}}
	goMods := map[string][]declarer{}
	npm := map[string][]declarer{}
	crates := map[string][]declarer{}
	goVersion := "1.21"
	type replace struct{ old, oldVersion, new, newVersion string }
	var replaces []replace
	for _, co := range cos {
		files := append([]string(nil), co.Files...)
		sort.Strings(files) // the notes and the replace order do not depend on the order files were listed in
		for _, rel := range files {
			base := path.Base(rel)
			if base != "go.mod" && base != "go.work" && base != "package.json" && base != "Cargo.toml" {
				continue
			}
			rootRel := path.Join(co.Name, rel)
			if skipDir(rel) {
				continue
			}
			data, err := co.Read(rel)
			if err != nil {
				return nil, unreadable{co.Name, fmt.Errorf("reading %s: %w", rootRel, err)}
			}
			dir := path.Dir(rootRel)
			switch base {
			case "go.mod":
				f, err := modfile.ParseLax(rootRel, data, nil)
				if err != nil {
					c.Notes = append(c.Notes, fmt.Sprintf("%s does not parse (%v): not in the root go.work", rootRel, err))
					continue
				}
				if f.Module == nil || f.Module.Mod.Path == "" {
					c.Notes = append(c.Notes, fmt.Sprintf("%s declares no module: not in the root go.work", rootRel))
					continue
				}
				goMods[f.Module.Mod.Path] = append(goMods[f.Module.Mod.Path], declarer{co.Name, dir})
				if f.Go != nil && newerGo(f.Go.Version, goVersion) {
					goVersion = f.Go.Version
				}
			case "go.work":
				c.Dropped = append(c.Dropped, rootRel)
				c.Notes = append(c.Notes, fmt.Sprintf("%s is not indexed: the root go.work governs every module", rootRel))
				w, err := modfile.ParseWork(rootRel, data, nil)
				if err != nil {
					c.Notes = append(c.Notes, fmt.Sprintf("%s does not parse (%v): its replace lines are not carried", rootRel, err))
					continue
				}
				for _, r := range w.Replace {
					nw := r.New.Path
					if modfile.IsDirectoryPath(nw) && !path.IsAbs(nw) {
						nw = "./" + path.Join(dir, nw)
					}
					replaces = append(replaces, replace{r.Old.Path, r.Old.Version, nw, r.New.Version})
				}
			case "package.json":
				var pj struct {
					Name *string `json:"name"`
				}
				if err := json.Unmarshal(data, &pj); err != nil {
					c.Notes = append(c.Notes, fmt.Sprintf("%s does not parse (%v): not in the root workspaces", rootRel, err))
					continue
				}
				if pj.Name == nil || *pj.Name == "" {
					continue // an unnamed package.json (a workspace root, a tool directory) declares no package
				}
				npm[*pj.Name] = append(npm[*pj.Name], declarer{co.Name, dir})
			case "Cargo.toml":
				var ct struct {
					Package *struct {
						Name string `toml:"name"`
					} `toml:"package"`
				}
				if _, err := toml.Decode(string(data), &ct); err != nil {
					c.Notes = append(c.Notes, fmt.Sprintf("%s does not parse (%v): not in the root Cargo workspace", rootRel, err))
					continue
				}
				if ct.Package == nil || ct.Package.Name == "" {
					continue // a virtual workspace manifest declares no crate
				}
				crates[ct.Package.Name] = append(crates[ct.Package.Name], declarer{co.Name, dir})
			}
		}
	}
	goDirs := c.members("go", goMods, prefer)
	npmDirs := c.members("npm", npm, prefer)
	crateDirs := c.members("cargo", crates, prefer)
	if len(goDirs) > 0 {
		var b strings.Builder
		fmt.Fprintf(&b, "// Generated by scrinia for project %s: every Go module of the ecosystem.\n\ngo %s\n\nuse (\n", project, goVersion)
		for _, d := range goDirs {
			fmt.Fprintf(&b, "\t./%s\n", d)
		}
		b.WriteString(")\n")
		sort.Slice(replaces, func(i, j int) bool { return replaces[i].old < replaces[j].old })
		seen := map[string]replace{}
		for _, r := range replaces {
			key := r.old + "@" + r.oldVersion
			if prev, ok := seen[key]; ok {
				if prev != r {
					return nil, fmt.Errorf("two repositories' go.work files replace %s differently (%s, %s): resolve it in one of them or leave one repository out", key, prev.new, r.new)
				}
				continue
			}
			seen[key] = r
			old := r.old
			if r.oldVersion != "" {
				old += " " + r.oldVersion
			}
			nw := r.new
			if r.newVersion != "" {
				nw += " " + r.newVersion
			}
			fmt.Fprintf(&b, "\nreplace %s => %s\n", old, nw)
		}
		c.Files["go.work"] = []byte(b.String())
	}
	if len(npmDirs) > 0 {
		root := struct {
			Name       string   `json:"name"`
			Private    bool     `json:"private"`
			Workspaces []string `json:"workspaces"`
		}{Name: project + "-ecosystem-root", Private: true, Workspaces: npmDirs}
		data, err := json.MarshalIndent(root, "", "  ")
		if err != nil {
			return nil, err
		}
		c.Files["package.json"] = append(data, '\n')
	}
	if len(crateDirs) > 0 {
		names := map[string]string{} // member directory → its crate name
		for n, ds := range crates {
			for _, d := range ds {
				names[d.dir] = n
			}
		}
		var b strings.Builder
		fmt.Fprintf(&b, "# Generated by scrinia for project %s: every Rust package of the ecosystem.\n\n[workspace]\nresolver = \"2\"\nmembers = [\n", project)
		for _, d := range crateDirs {
			fmt.Fprintf(&b, "  %q,\n", d)
		}
		b.WriteString("]\n\n[patch.crates-io]\n")
		for _, d := range crateDirs {
			fmt.Fprintf(&b, "%q = { path = %q }\n", names[d], d)
		}
		c.Files["Cargo.toml"] = []byte(b.String())
	}
	sort.Strings(c.Dropped)
	return c, nil
}

// members are the workspace directories of one ecosystem's declared names, sorted: a name declared once is its
// directory; a name declared by several is its preferred declarer when exactly one is in a preferred repository,
// else an exclusion.
func (c *composition) members(eco string, declared map[string][]declarer, prefer map[string]bool) []string {
	names := make([]string, 0, len(declared))
	for n := range declared {
		names = append(names, n)
	}
	sort.Strings(names)
	var dirs []string
	for _, n := range names {
		ds := declared[n]
		if len(ds) == 1 {
			dirs = append(dirs, ds[0].dir)
			continue
		}
		var preferred []declarer
		for _, d := range ds {
			if prefer[d.repo] {
				preferred = append(preferred, d)
			}
		}
		all := make([]string, len(ds))
		for i, d := range ds {
			all[i] = d.dir
		}
		sort.Strings(all)
		if len(preferred) == 1 {
			dirs = append(dirs, preferred[0].dir)
			c.Notes = append(c.Notes, fmt.Sprintf("%s %s is declared by %s: %s is used (-prefer %s)", eco, n, strings.Join(all, ", "), preferred[0].dir, preferred[0].repo))
			continue
		}
		c.Excluded = append(c.Excluded, Exclusion{Ecosystem: eco, Name: n, Dirs: all})
		c.Notes = append(c.Notes, fmt.Sprintf("%s %s is declared by %s: left out of the root workspace, so its imports stay unresolved (-prefer a repository to choose)",
			eco, n, strings.Join(all, ", ")))
	}
	sort.Strings(dirs)
	return dirs
}

// newerGo reports whether go version a is newer than b ("1.22.3" > "1.22"), by the go command's own order.
func newerGo(a, b string) bool { return version.Compare("go"+a, "go"+b) > 0 }
