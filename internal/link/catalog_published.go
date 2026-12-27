package link

import (
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// publishedNames records, as a lookup of the unit, the names the run publishes the declarations of pkg under, where pkg is
// one of the run's units: a rule of one of them is found by that name.
func (l *linker) publishedNames(pkg string) {
	if l.lk.repo[pkg] && !l.namesRead[pkg] {
		if l.namesRead == nil {
			l.namesRead = map[string]bool{}
		}
		l.namesRead[pkg] = true
		key := catalog.PublishedKey(pkg)
		l.lookups[key] = l.cat.Digest(key)
	}
}

// publish records the name the run publishes the declaration c that r names under, when it is another than c's own: the
// links blob states it beside the row (model.LinkPublished), so that every reader finds a call of c by that name.
func (l *linker) publish(r model.FullRef, c catalog.Callee) {
	if l.cat == nil || c.Name == "" || !l.lk.repo[c.Pkg] {
		return
	}
	l.publishedNames(c.Pkg)
	k := [2]any{r.Unit, r.Key}
	if _, ok := l.published[k]; ok {
		return
	}
	if pub := l.cat.Canonical(c); pub != c {
		if l.published == nil {
			l.published = map[[2]any]string{}
		}
		l.published[k] = pub.Key()
	}
}

// publishedMember is the member or variable s under the identity the member rules name it by: a declaration of
// one of the run's units which the run publishes under another identity (catalog.Published: a library slice's,
// read from source) is read by that name; any other is s, and one of the run's units is then the repository's,
// which no member rule names.
func (l *linker) publishedMember(s sym) sym {
	if !l.lk.repo[s.pkg] {
		return s
	}
	l.publishedNames(s.pkg)
	pub := l.cat.Canonical(catalog.Callee{Pkg: s.pkg, Recv: s.recv, Name: s.name})
	s.pkg, s.recv, s.name = pub.Pkg, pub.Recv, pub.Name
	return s
}
