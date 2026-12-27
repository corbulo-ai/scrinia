// Package osv reads an osv-scanner JSON report: the one the dependency advisory lane already produces
// (backend-go/internal/analysis/dependency_advisories.go, OSVScanner.Scan, the pinned osv-scanner over the checkout's
// lockfiles; same field names). The index never queries OSV itself. Two readers use it: libfetch refuses the versions
// a malicious-package advisory lists, and index-build stores each advisory as a fact on the library code
// it names.
package osv

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"sort"
	"strings"
)

// Report is the part of an osv-scanner JSON report the index reads: per source (a lockfile), the locked packages
// with their advisory records and the groups the scanner joins them into (records that are aliases of one another).
type Report struct {
	Results []Result `json:"results"`
}

// Result is one lockfile's packages.
type Result struct {
	Source   Source    `json:"source"`
	Packages []Package `json:"packages"`
}

// Source is the file the packages were read from.
type Source struct {
	Path string `json:"path"`
}

// Package is one locked package with the advisories against its version.
type Package struct {
	Package         PackageInfo `json:"package"`
	Vulnerabilities []Record    `json:"vulnerabilities"`
	Groups          []Group     `json:"groups"`
}

// PackageInfo names a locked package: its name and version in its OSV ecosystem ("Go", "npm", "crates.io", "PyPI").
type PackageInfo struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	Ecosystem string `json:"ecosystem"`
}

// Group is records the scanner joined as one advisory: their ids, their aliases and the highest CVSS base score any
// of them gives ("" when none scores it).
type Group struct {
	IDs         []string `json:"ids"`
	Aliases     []string `json:"aliases"`
	MaxSeverity string   `json:"max_severity"`
}

// Record is one OSV advisory record.
type Record struct {
	ID               string           `json:"id"`
	Aliases          []string         `json:"aliases"`
	Affected         []Affected       `json:"affected"`
	DatabaseSpecific DatabaseSpecific `json:"database_specific"`
}

// DatabaseSpecific is a record's database_specific field the index reads: a GitHub advisory's severity.
type DatabaseSpecific struct {
	Severity string `json:"severity"`
}

// Affected is one package a record affects: its version ranges and the vulnerable symbols its ecosystem's database
// names.
type Affected struct {
	Package           PackageInfo       `json:"package"`
	Ranges            []Range           `json:"ranges"`
	EcosystemSpecific EcosystemSpecific `json:"ecosystem_specific"`
}

// Range is one affected version range.
type Range struct {
	Events []RangeEvent `json:"events"`
}

// RangeEvent is one range event; Fixed is the version fixing it.
type RangeEvent struct {
	Fixed string `json:"fixed,omitempty"`
}

// EcosystemSpecific holds a Go record's vulnerable packages and symbols.
type EcosystemSpecific struct {
	Imports []Import `json:"imports"`
}

// Import is one vulnerable Go package and its vulnerable symbols ("F", "T.M"); none: the whole package.
type Import struct {
	Path    string   `json:"path"`
	Symbols []string `json:"symbols"`
}

// Read decodes a report and checks it: every package is named with its ecosystem and version, and every group names
// records its package lists. A report that fails a check is refused, never read in part.
func Read(r io.Reader) (*Report, error) {
	var rep Report
	if err := json.NewDecoder(r).Decode(&rep); err != nil {
		return nil, fmt.Errorf("the OSV report: %w", err)
	}
	for _, res := range rep.Results {
		for _, p := range res.Packages {
			pk := p.Package
			if pk.Name == "" || pk.Version == "" || pk.Ecosystem == "" {
				return nil, fmt.Errorf("the OSV report names a package without its name, version or ecosystem: %+v", pk)
			}
			for _, g := range p.Groups {
				if len(g.IDs) == 0 {
					return nil, fmt.Errorf("the OSV report's package %s %s has an advisory group naming no record", pk.Name, pk.Version)
				}
				for _, id := range g.IDs {
					if p.record(id) == nil {
						return nil, fmt.Errorf("the OSV report's package %s %s: its advisory group names record %s, which it does not list", pk.Name, pk.Version, id)
					}
				}
			}
		}
	}
	return &rep, nil
}

// ReadFile reads the report at name (Read).
func ReadFile(name string) (*Report, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	rep, err := Read(f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return rep, nil
}

func (p *Package) record(id string) *Record {
	for i := range p.Vulnerabilities {
		if p.Vulnerabilities[i].ID == id {
			return &p.Vulnerabilities[i]
		}
	}
	return nil
}

// IsMalicious reports whether an advisory is a malicious-package record: its id or an alias is an OSV MAL- id.
func IsMalicious(id string, aliases []string) bool {
	return strings.HasPrefix(id, "MAL-") || slices.ContainsFunc(aliases, func(a string) bool { return strings.HasPrefix(a, "MAL-") })
}

// Advisory is one advisory group of a locked package version, as the report states it.
type Advisory struct {
	Package PackageInfo // the locked package: OSV ecosystem, name and version as the report spells them
	IDs     []string    // the group's record ids, sorted
	Aliases []string    // the group's aliases that are not among its ids, sorted
	// Severity is the group's highest CVSS base score ("" when no record scores it); DatabaseSeverity the first
	// GitHub advisory severity of its records ("" when none).
	Severity, DatabaseSeverity string
	Fixed                      []string // the versions the records' ranges of the locked package name as fixing it, in order
	// Imports are the vulnerable packages and symbols the records name for the locked package (Go), merged by path,
	// sorted; an import with no symbol names the whole package. None: the advisory names no package (the module).
	Imports []Import
}

// Malicious reports whether the advisory is a malicious-package record (IsMalicious of any of its records).
func (a *Advisory) Malicious() bool {
	for _, id := range a.IDs {
		if IsMalicious(id, a.Aliases) {
			return true
		}
	}
	return false
}

// Advisories are the report's advisory groups, one per (package version, group), sorted by ecosystem, name, version
// and first id. A group the report lists under several sources (two lockfiles locking one version) is one advisory;
// two listings of one group that disagree are an error.
func (r *Report) Advisories() ([]Advisory, error) {
	byKey := map[string]int{}
	var out []Advisory
	for _, res := range r.Results {
		for pi := range res.Packages {
			p := &res.Packages[pi]
			for _, g := range p.Groups {
				a := advisoryOf(p, g)
				key := strings.Join([]string{a.Package.Ecosystem, a.Package.Name, a.Package.Version, strings.Join(a.IDs, ",")}, "\x00")
				if i, ok := byKey[key]; ok {
					if !sameAdvisory(&out[i], &a) {
						return nil, fmt.Errorf("the OSV report lists advisory %s of %s %s twice, differently", a.IDs[0], a.Package.Name, a.Package.Version)
					}
					continue
				}
				byKey[key] = len(out)
				out = append(out, a)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].Package, out[j].Package
		if a.Ecosystem != b.Ecosystem {
			return a.Ecosystem < b.Ecosystem
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		if a.Version != b.Version {
			return a.Version < b.Version
		}
		return out[i].IDs[0] < out[j].IDs[0]
	})
	return out, nil
}

func advisoryOf(p *Package, g Group) Advisory {
	ids := slices.Sorted(slices.Values(g.IDs))
	a := Advisory{Package: p.Package, IDs: ids, Severity: strings.TrimSpace(g.MaxSeverity)}
	for _, al := range slices.Sorted(slices.Values(g.Aliases)) {
		if !slices.Contains(ids, al) && !slices.Contains(a.Aliases, al) {
			a.Aliases = append(a.Aliases, al)
		}
	}
	imports := map[string]map[string]bool{}
	for _, id := range ids {
		rec := p.record(id)
		for _, al := range rec.Aliases {
			if !slices.Contains(ids, al) && !slices.Contains(a.Aliases, al) {
				a.Aliases = append(a.Aliases, al)
			}
		}
		if a.DatabaseSeverity == "" {
			a.DatabaseSeverity = rec.DatabaseSpecific.Severity
		}
		for _, af := range rec.Affected {
			if af.Package.Ecosystem != p.Package.Ecosystem || af.Package.Name != p.Package.Name {
				continue
			}
			for _, rg := range af.Ranges {
				for _, ev := range rg.Events {
					if ev.Fixed != "" && !slices.Contains(a.Fixed, ev.Fixed) {
						a.Fixed = append(a.Fixed, ev.Fixed)
					}
				}
			}
			for _, im := range af.EcosystemSpecific.Imports {
				if imports[im.Path] == nil {
					imports[im.Path] = map[string]bool{}
				}
				for _, s := range im.Symbols {
					imports[im.Path][s] = true
				}
			}
		}
	}
	sort.Strings(a.Aliases)
	for _, path := range slices.Sorted(maps.Keys(imports)) {
		a.Imports = append(a.Imports, Import{Path: path, Symbols: slices.Sorted(maps.Keys(imports[path]))})
	}
	return a
}

func sameAdvisory(a, b *Advisory) bool {
	if !slices.Equal(a.Aliases, b.Aliases) || a.Severity != b.Severity || a.DatabaseSeverity != b.DatabaseSeverity ||
		!slices.Equal(a.Fixed, b.Fixed) || len(a.Imports) != len(b.Imports) {
		return false
	}
	for i := range a.Imports {
		if a.Imports[i].Path != b.Imports[i].Path || !slices.Equal(a.Imports[i].Symbols, b.Imports[i].Symbols) {
			return false
		}
	}
	return true
}

// LocalVersion reports a locked version that names a path (npm's workspace:packages/x, file:../lib): the repository's
// own package, never fetched from a registry, so no held directory holds it.
func LocalVersion(version string) bool {
	return strings.Contains(version, "/")
}
