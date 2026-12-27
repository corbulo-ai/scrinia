package solidity

import (
	"fmt"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// Published names of library declarations (lang.Publisher). A file of the checkout that is a copy of a package's source unit
// is named by that unit where it is the only copy (vendoredIdentities). Where it is not, or where only a remapping says that
// it is one, its declarations keep the path of the file, so that two copies stay two declarations, and the name the package
// publishes them under stands beside it: a rule names the package's contract, and holds of every copy that declares the
// function it names, by the types of its parameters.

// PublishedNames are the published identities of the contracts of such files, sorted by declaration.
func (s *steps) PublishedNames([]run.Result) ([]lang.PublishedName, error) {
	p := s.plan
	if p == nil {
		return nil, fmt.Errorf("published names: the resolve step was not planned")
	}
	units := map[int]string{}
	for f, id := range p.copyOf {
		units[f] = id
	}
	p.remappedCopies(units)
	var out []lang.PublishedName
	for f, id := range units {
		if p.pkg(f) == id {
			continue
		}
		for _, c := range p.headers[f].Contracts {
			out = append(out, lang.PublishedName{Pkg: p.pkg(f), Path: c.Name, Module: id, Base: c.Name, Name: c.Name})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Pkg < out[j].Pkg || out[i].Pkg == out[j].Pkg && out[i].Path < out[j].Path
	})
	return out, nil
}

// remappedCopies adds to units the files a project's remappings give a package's name: a file below the target of a remapping
// is imported by the remapping's prefix and its path below the target (forge-std/=deps/fstd/ makes deps/fstd/Test.sol
// forge-std/Test.sol), which names a unit of a stubbed package as an import path does (packageCandidates). Projects and their
// remappings are read in order, and the first name of a file holds.
//
// The files below a target are a range of the sources in path order. The name does not depend on the project, so projects
// that share a target and a prefix (a monorepo's one library directory) have its files read once.
func (p *plan) remappedCopies(units map[int]string) {
	sources := p.sources()
	read := map[[2]string]bool{}
	for _, pr := range p.projects {
		for _, r := range pr.remappings {
			p.copyReads++
			target, ok := inCheckoutDir(joinPath(pr.root, r.target))
			if !ok || read[[2]string{target, r.prefix}] {
				continue
			}
			read[[2]string{target, r.prefix}] = true
			first := sort.Search(len(sources), func(i int) bool { return p.files[sources[i]].Path >= target })
			for _, f := range sources[first:] {
				rel, below := strings.CutPrefix(p.files[f].Path, target)
				if !below {
					break
				}
				p.copyReads++
				if _, named := units[f]; named || !p.declares(f) {
					continue
				}
				if id, ok := p.unitNamed(nil, r.prefix+rel, true); ok {
					units[f] = id
				}
			}
		}
	}
}

// inCheckoutDir is a remapping's target below the checkout's root, . and .. collapsed and its closing slash kept; ok false
// for one that leaves the checkout or is its root.
func inCheckoutDir(target string) (string, bool) {
	c := inCheckout(target)
	if c == "" || c == "." {
		return "", false
	}
	if strings.HasSuffix(target, "/") {
		c += "/"
	}
	return c, true
}

// declares reports whether file f is a source file whose declarations are held and are code (no compiled contract's ABI).
func (p *plan) declares(f int) bool {
	return p.files[f].Role == lang.RoleSource && p.headers[f] != nil && p.headers[f].ABI == nil
}

// unitNamed is the source unit name of the package's unit path name names, one that some stubbed version holds.
func (p *plan) unitNamed(pr *project, name string, direct bool) (string, bool) {
	for _, c := range p.packageCandidates(pr, name, direct) {
		if p.heldByAnyVersion(c.pkg, c.rel) {
			return c.pkg + "/" + c.rel, true
		}
	}
	return "", false
}
