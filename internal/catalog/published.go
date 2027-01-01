package catalog

import (
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Published names. A rule names a library callee by the identity its consumers import it under: the package's
// published module and the name the module exports (and a member of that export). A language whose library units
// declare under another identity — the path of the file declaring it — states, per run, which published identity
// each of those declarations stands for (lang.Publisher); the catalogue then answers a lookup of the declaration by
// the rules of the published name, so a rule binds on a library read from its source as it binds on its stub.

// Published is one declaration of a run's library code and the identity it is published under: the declaration of
// owner path Path ("Type", "ns.Type") in module Pkg is the export Name of module Module, and its members are
// published under Base (Base "" when the declaration's members are the module's own: an export assignment's).
type Published struct {
	Pkg, Path          string
	Module, Base, Name string
}

// publishedKey names a declaration: its module and owner path.
type publishedKey struct{ pkg, path string }

// WithPublished returns the catalogue answering by published names: c with the published identities ps of one
// run's library declarations, in the language's order: of two entries of one declaration the first holds.
func (c *Catalog) WithPublished(ps []Published) *Catalog {
	if len(ps) == 0 {
		return c
	}
	out := *c
	out.published = make(map[publishedKey]Published, len(ps))
	for _, p := range ps {
		k := publishedKey{p.Pkg, p.Path}
		if _, dup := out.published[k]; !dup {
			out.published[k] = p
		}
	}
	out.publishedList = append([]Published(nil), ps...)
	texts := map[string][]string{} // package → what it publishes
	for k, p := range out.published {
		texts[k.pkg] = append(texts[k.pkg], strings.Join([]string{k.path, p.Module, p.Base, p.Name}, "\x00"))
	}
	out.publishedKeys = make(map[model.KeyHash]model.KeyHash, len(texts))
	for pkg, ts := range texts {
		sort.Strings(ts)
		out.publishedKeys[PublishedKey(pkg)] = Key(strings.Join(ts, "\x01"))
	}
	return &out
}

// PublishedKey is the lookup key of the names the run publishes package pkg's declarations under: a unit that looks a rule
// of one of them up records it beside the declaration's own key, hit or miss, so a name that is published, changed or no
// longer published redoes the lookup.
func PublishedKey(pkg string) model.KeyHash { return Key("published:" + pkg) }

// PublishedNames are the published identities the catalogue answers by (WithPublished), in order.
func (c *Catalog) PublishedNames() []Published { return c.publishedList }

// Named is the identity the rules of callee are keyed by: callee itself when a rule names it (a summary of the run
// names the declaration it was read from), else its published name (Canonical).
func (c *Catalog) Named(callee Callee) Callee {
	if imp := callee.Imported(); imp != callee && len(c.byCall[callee]) == 0 && len(c.sets[callee]) == 0 && c.statedBeyondSummaries(imp) {
		// a package identity carrying its directory (model.PackageID): a catalogue rule names the import path. A
		// run's summary of a version is that version's alone (the identity of another version's slice is told
		// apart by its directory, and the call is a site of its own version's summary).
		callee = imp
	}
	if len(c.published) == 0 || len(c.byCall[callee]) > 0 || len(c.sets[callee]) > 0 {
		return callee
	}
	pub := c.Canonical(callee)
	if own, ok := c.ownName(callee, pub); ok {
		return own
	}
	return pub
}

// ownName is pub, a member of a class published as its module's default export, by the name the class has itself, where the rules name
// it so alone: import Redis from "ioredis" and import { Redis } from "ioredis" are one class, and which of its two names it is
// published under depends on the imports of the run.
func (c *Catalog) ownName(callee, pub Callee) (Callee, bool) {
	static := ""
	recv, at := pub.Recv, callee.Recv
	if r, ok := strings.CutPrefix(recv, "typeof "); ok {
		static, recv, at = "typeof ", r, strings.TrimPrefix(at, "typeof ")
	}
	if recv != "default" || at == "" || at == "default" || len(c.byCall[pub]) > 0 || len(c.sets[pub]) > 0 {
		return Callee{}, false
	}
	own := Callee{Pkg: pub.Pkg, Recv: static + at, Name: pub.Name}
	return own, len(c.byCall[own]) > 0 || len(c.sets[own]) > 0
}

// statedBeyondSummaries reports whether a rule of callee comes from a package other than the run's summaries.
func (c *Catalog) statedBeyondSummaries(callee Callee) bool {
	for _, e := range c.byCall[callee] {
		if e.pkg == nil || e.pkg.Kind != PackageSummary {
			return true
		}
	}
	return false
}

// Canonical is callee under the identity a library's rules name it by: the published identity of the declaration it names, or
// of the nearest declaration it is a member of (a method of an exported class, a member of an exported namespace);
// callee itself when the run publishes no name for it.
func (c *Catalog) Canonical(callee Callee) Callee {
	if len(c.published) == 0 {
		return callee
	}
	if class, ok := strings.CutPrefix(callee.Recv, "typeof "); ok {
		// a static member of a class ("typeof Worker".create, as TypeScript names the class's own side): the class's
		// published identity, its static side
		pub := c.Canonical(Callee{Pkg: callee.Pkg, Recv: class, Name: callee.Name})
		if pub.Pkg == callee.Pkg || pub.Recv == "" {
			return callee
		}
		pub.Recv = "typeof " + pub.Recv
		return pub
	}
	path := callee.Name
	if callee.Recv != "" {
		path = callee.Recv + "." + callee.Name
	}
	for p := path; p != ""; {
		if to, ok := c.published[publishedKey{callee.Pkg, p}]; ok {
			if p == path {
				return Callee{Pkg: to.Module, Name: to.Name}
			}
			rest := strings.TrimPrefix(callee.Recv, p) // "" or ".a.b"
			return Callee{Pkg: to.Module, Recv: strings.TrimPrefix(to.Base+rest, "."), Name: callee.Name}
		}
		i := strings.LastIndex(p, ".")
		if i < 0 {
			break
		}
		p = p[:i]
	}
	return callee
}
