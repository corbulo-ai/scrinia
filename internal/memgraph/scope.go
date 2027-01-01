package memgraph

import (
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// unreadTree is the files one scope entry withheld from the index: the rows of the manifest's file table it decided
// whose files were not read.
type unreadTree struct {
	entry uint32
	rows  []uint32
}

// fileScoped is a file row's scope decision.
type fileScoped struct {
	Scope      model.FileScope
	ScopeEntry uint32
}

// fileScope is what the run's scope says of file row r; ok is false for a generation whose file table has no scope
// columns (written before scopes were stored).
func (gr *Graph) fileScope(r uint32) (fileScoped, bool) {
	t := &gr.g.Manifest.Files
	if int(r) >= len(t.Scope) || int(r) >= len(t.ScopeEntry) {
		return fileScoped{}, false
	}
	return fileScoped{Scope: t.Scope[r], ScopeEntry: t.ScopeEntry[r]}, true
}

func init() {
	registerAttrs(
		// fileScope is what the run's scope says the file is (none when the generation records no scope decision),
		// scopeEntry the pattern of the scope entry that decided it (none when no entry names the file), size its bytes
		&heldAttr{Name: "fileScope", Carriers: kinds(KindFile), Vocab: enumVocab(model.FileScopeValues()),
			Valid: func(v uint32) bool { return model.FileScope(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if gr.Kinds[n] == KindFile {
					if e, ok := gr.fileScope(n - gr.fileBase); ok && e.Scope != model.FileScopeInvalid {
						visit(uint32(e.Scope))
					}
				}
			}},
		&heldAttr{Name: "scopeEntry", Carriers: kinds(KindFile), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if gr.Kinds[n] == KindFile {
				if e, ok := gr.fileScope(n - gr.fileBase); ok && int(e.ScopeEntry) < len(gr.scope.Entries) {
					visit(gr.scope.Entries[e.ScopeEntry].Pattern)
				}
			}
		}},
		&heldAttr{Name: "size", Carriers: kinds(KindFile), Num: func(gr *Graph, n uint32) (uint32, bool) {
			if gr.Kinds[n] != KindFile {
				return 0, false
			}
			return gr.g.Manifest.Files.Size[n-gr.fileBase], true
		}},
	)
}

// loadScope holds the generation's scope and its unread trees.
func (gr *Graph) loadScope() error {
	sc, err := gr.g.Scope()
	if err != nil {
		return fmt.Errorf("memgraph: %w", err)
	}
	gr.scope = sc
	t := &gr.g.Manifest.Files
	byEntry := map[uint32]int{}
	for r := range t.Path {
		e, ok := gr.fileScope(uint32(r))
		if !ok || !scopeSkip(t.Skip[r]) {
			continue
		}
		if int(e.ScopeEntry) >= len(sc.Entries) {
			return fmt.Errorf("memgraph: file row %d is withheld by scope entry %d of %d", r, e.ScopeEntry, len(sc.Entries))
		}
		i, seen := byEntry[e.ScopeEntry]
		if !seen {
			i = len(gr.unread)
			byEntry[e.ScopeEntry] = i
			gr.unread = append(gr.unread, unreadTree{entry: e.ScopeEntry})
		}
		gr.unread[i].rows = append(gr.unread[i].rows, uint32(r))
	}
	return nil
}

// scopeSkip reports whether a file is not indexed because the run's scope withheld it.
func scopeSkip(s model.FileSkip) bool {
	return s == model.SkipScopeThirdParty || s == model.SkipScopeBuildOutput || s == model.SkipScopeNotCode
}

// unreadBreaks are the breaks of a find narrowed to a place that holds files the run's scope withheld: per scope
// entry with such a file there, one absent break naming the entry and how many files were not read, so an answer
// over an unread tree is never a bare empty one. A find with no path predicate reads the repository as a whole, of
// which third-party code, build output and what is not code are no part: it carries none. Neither does a find whose
// place is a whole repository (in a project's checkout, the directory named after it, which is how a consumer names
// the repository it asks about): the place holds every file of the entry's repository, so it is that repository as a
// whole. Only the path predicates place a file here: its class or language would be asked of code that was never read.
func (gr *Graph) unreadBreaks(w *NodePred) []ResBreak {
	var place []*AttrPred
	for i := range w.Attrs {
		if w.Attrs[i].Attr.Name == "path" {
			place = append(place, &w.Attrs[i])
		}
	}
	names := placeNames(w)
	if len(place) == 0 && len(names) == 0 {
		return nil
	}
	t := &gr.g.Manifest.Files
	here := func(row uint32) bool {
		for _, a := range place {
			if ok, u := gr.evalAttr(a, gr.fileBase+row, nil); !ok || u != nil {
				return false
			}
		}
		return pathsMatch(names, t.Strings.At(t.Path[row]))
	}
	var out []ResBreak
	if b, ok := gr.leftOutBreak(here); ok {
		out = append(out, b)
	}
	for _, tree := range gr.unread {
		first, n := uint32(0), 0
		for _, row := range tree.rows {
			if here(row) {
				if n == 0 {
					first = gr.fileBase + row
				}
				n++
			}
		}
		if n == 0 {
			continue
		}
		e := gr.scope.Entries[tree.entry]
		if wholeRepository(t, e.Repository, here) {
			continue
		}
		out = append(out, ResBreak{At: first, Kind: "absent", Reason: model.ReasonScopeNotRead, Paths: 1, Far: first, NoneStored: true,
			Detail: fmt.Sprintf("not read: %d file%s under scope entry %s (%s)", n, plural(n), entryName(e), e.Kind)})
	}
	return out
}

// wholeRepository reports whether a place holds every file of a repository: every file of the checkout for the
// repository of a single-repository run (no name), every file under the directory named after it in a project's.
func wholeRepository(t *store.FileTable, repository string, here func(row uint32) bool) bool {
	root := ""
	if repository != "" {
		root = repository + "/"
	}
	for r := range t.Path {
		if strings.HasPrefix(t.Strings.At(t.Path[r]), root) && !here(uint32(r)) {
			return false
		}
	}
	return true
}

// entryName names a scope entry: its pattern, under its repository in a project of several.
func entryName(e store.ScopeEntry) string {
	if e.Repository != "" {
		return e.Repository + ": " + e.Pattern
	}
	return e.Pattern
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
