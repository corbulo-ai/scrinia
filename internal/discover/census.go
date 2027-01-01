package discover

import (
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Skip is why a file of the census is not indexed (model.FileSkip: the generation's file table keeps it).
type Skip = model.FileSkip

// Skip reasons.
const (
	SkipNone          = model.SkipIndexed
	SkipNoLanguage    = model.SkipNoLanguage
	SkipIgnoredByTool = model.SkipIgnoredByTool
	SkipSymlink       = model.SkipSymlink
	SkipNotRegular    = model.SkipNotRegular
	SkipVCSMetadata   = model.SkipVCSMetadata
	SkipMissing       = model.SkipMissing
	SkipUnreadable    = model.SkipUnreadable
	SkipNotContent    = model.SkipNotLanguageContent
)

// scopeSkips are the skips the run's scope gives: the file is listed, classed and hashed, and withheld from its
// language.
var scopeSkips = []Skip{model.SkipScopeThirdParty, model.SkipScopeBuildOutput, model.SkipScopeNotCode}

// libraryOnlySkips are the skips that withhold a file from its language and give it to it as library code, beside
// the scope's: the classifier's minified or bundled code.
var libraryOnlySkips = []Skip{model.SkipMinified}

var skipNames = map[Skip]string{SkipNone: "indexed", SkipNoLanguage: "no-language", SkipIgnoredByTool: "ignored-by-build-tool",
	SkipSymlink: "symlink", SkipNotRegular: "not-regular", SkipVCSMetadata: "vcs-metadata", SkipMissing: "missing", SkipUnreadable: "unreadable",
	SkipNotContent: "not-language-content", model.SkipScopeThirdParty: "scope-third-party",
	model.SkipScopeBuildOutput: "scope-build-output", model.SkipScopeNotCode: "scope-not-code",
	model.SkipMinified: "minified"}

// SkipLabel is a skip reason's name in reports.
func SkipLabel(s Skip) string {
	if n, ok := skipNames[s]; ok {
		return n
	}
	return fmt.Sprintf("Skip(%d)", s)
}

// Row is one file of the census.
type Row struct {
	Path    string           // slash-separated, relative to the checkout
	Size    int64            // bytes
	Content Hash             // SHA-256 of the bytes (zero when not read)
	Lang    model.LanguageID // claiming language (0: none)
	Class   model.CodeClass  // class by the language's rules
	Hints   model.PathHints  // path conventions observed (basis Convention)
	Role    lang.Role        // what the file is to its language
	Skip    Skip             // why it is not indexed
	Message string           // the error text of an unreadable file; where a symbolic link leads (linkLeads)
	// Scope is what the run's scope says the file is (Invalid when the run was given none) and ScopeEntry the entry
	// of Census.Scope that decided it (NoIndex: none).
	Scope      model.FileScope
	ScopeEntry uint32
}

// Hash is a content hash written as hexadecimal in the census record.
type Hash model.Hash

// MarshalText writes the hash in hexadecimal.
func (h Hash) MarshalText() ([]byte, error) { return []byte(hex.EncodeToString(h[:])), nil }

// UnmarshalText reads a hexadecimal hash.
func (h *Hash) UnmarshalText(b []byte) error {
	n, err := hex.Decode(h[:], b)
	if err != nil || n != len(h) {
		return fmt.Errorf("content hash %q is not %d hexadecimal bytes", b, len(h))
	}
	return nil
}

// Census is every entry of the checkout, in path order (interim run-cache record format, replaced in slice 3:
// S1-5).
type Census struct {
	Rows  []Row
	Scope store.Scope // the scope the checkout was read under; a zero digest when the run was given none
}

// censusRecord is the census in the store layout (one section of a fragment blob).
type censusRecord struct {
	Rows    censusRows
	Scope   store.ScopeTable
	Strings model.Strings
}

type censusRows struct {
	Path    []model.StrIx
	Size    []int64
	Content []Hash
	Lang    []model.LanguageID
	Class   []model.CodeClass
	Hints   []model.PathHints
	Role    []lang.Role
	Skip    []Skip
	Message []model.StrIx
	Scope   []model.FileScope
	Entry   []uint32
}

// Encode returns the census record: a store blob of one section.
func (c *Census) Encode() ([]byte, error) {
	r := &censusRecord{}
	in := model.NewInterner(&r.Strings)
	for _, row := range c.Rows {
		x := &r.Rows
		x.Path, x.Size, x.Content = append(x.Path, in.Intern(row.Path)), append(x.Size, row.Size), append(x.Content, row.Content)
		x.Lang, x.Class, x.Hints = append(x.Lang, row.Lang), append(x.Class, row.Class), append(x.Hints, row.Hints)
		x.Role, x.Skip, x.Message = append(x.Role, row.Role), append(x.Skip, row.Skip), append(x.Message, in.Intern(row.Message))
		x.Scope, x.Entry = append(x.Scope, row.Scope), append(x.Entry, row.ScopeEntry)
	}
	r.Scope.Digest = c.Scope.Digest
	for _, e := range c.Scope.Entries {
		t := &r.Scope
		t.Repository, t.Pattern, t.Component = append(t.Repository, in.Intern(e.Repository)), append(t.Pattern, in.Intern(e.Pattern)), append(t.Component, in.Intern(e.Component))
		t.Kind, t.Origin, t.Refused = append(t.Kind, e.Kind), append(t.Origin, e.Origin), append(t.Refused, e.Refused)
	}
	b := store.NewBuilder(store.KindFragment, store.NewStamps(0))
	if err := b.Add(store.SecCensus, 0, 0, r); err != nil {
		return nil, fmt.Errorf("encoding census: %w", err)
	}
	return b.Bytes()
}

// Decode reads a census record.
func Decode(b []byte) (*Census, error) {
	blob, err := store.Parse(b)
	if err != nil {
		return nil, fmt.Errorf("decoding census: %w", err)
	}
	i, ok := blob.First(store.SecCensus)
	if !ok {
		return nil, fmt.Errorf("decoding census: %w: no census section", store.ErrCorrupt)
	}
	var r censusRecord
	if err := blob.View(i, store.SecCensus, &r); err != nil {
		return nil, fmt.Errorf("decoding census: %w", err)
	}
	x := &r.Rows
	n := len(x.Path)
	if len(x.Size) != n || len(x.Content) != n || len(x.Lang) != n || len(x.Class) != n || len(x.Hints) != n ||
		len(x.Role) != n || len(x.Skip) != n || len(x.Message) != n || len(x.Scope) != n || len(x.Entry) != n {
		return nil, fmt.Errorf("decoding census: %w: columns differ", store.ErrCorrupt)
	}
	c := &Census{Rows: make([]Row, n), Scope: store.Scope{Digest: r.Scope.Digest}}
	st := &r.Scope
	if m := len(st.Pattern); len(st.Repository) != m || len(st.Component) != m || len(st.Kind) != m || len(st.Origin) != m || len(st.Refused) != m {
		return nil, fmt.Errorf("decoding census: %w: scope columns differ", store.ErrCorrupt)
	}
	for i := range st.Pattern {
		if int(st.Repository[i]) >= r.Strings.Len() || int(st.Pattern[i]) >= r.Strings.Len() || int(st.Component[i]) >= r.Strings.Len() {
			return nil, fmt.Errorf("decoding census: %w: a missing string", store.ErrCorrupt)
		}
		c.Scope.Entries = append(c.Scope.Entries, store.ScopeEntry{Repository: r.Strings.At(st.Repository[i]), Pattern: r.Strings.At(st.Pattern[i]),
			Component: r.Strings.At(st.Component[i]), Kind: st.Kind[i], Origin: st.Origin[i], Refused: st.Refused[i]})
	}
	for i := 0; i < n; i++ {
		if int(x.Path[i]) >= r.Strings.Len() || int(x.Message[i]) >= r.Strings.Len() {
			return nil, fmt.Errorf("decoding census: %w: a missing string", store.ErrCorrupt)
		}
		c.Rows[i] = Row{Path: r.Strings.At(x.Path[i]), Size: x.Size[i], Content: x.Content[i], Lang: x.Lang[i],
			Class: x.Class[i], Hints: x.Hints[i], Role: x.Role[i], Skip: x.Skip[i], Message: r.Strings.At(x.Message[i]),
			Scope: x.Scope[i], ScopeEntry: x.Entry[i]}
	}
	return c, nil
}

// Indexed is the number of files the census indexes.
func (c *Census) Indexed() int {
	n := 0
	for _, r := range c.Rows {
		if r.Skip == SkipNone {
			n++
		}
	}
	return n
}

// CertifiedEmpty reports whether the census establishes that the checkout has no indexable files: it lists
// entries, every one is skipped for a reason that is a property of the entry (no language, ignored by its build
// tool, a link, not a regular file, version-control metadata, or withheld by the scope or the classifier as
// library, build output or no code), and none is missing or unreadable. A checkout whose only code is withheld
// (notes beside vendored third-party sources) is a repository with nothing to index: its generation is empty,
// not a failed run. An empty listing is never certified: it cannot be told from a checkout that was not there.
func (c *Census) CertifiedEmpty() bool {
	if len(c.Rows) == 0 {
		return false
	}
	for _, r := range c.Rows {
		switch r.Skip {
		case SkipNone, SkipMissing, SkipUnreadable:
			return false
		case SkipNoLanguage, SkipIgnoredByTool, SkipSymlink, SkipNotRegular, SkipVCSMetadata, SkipNotContent,
			model.SkipScopeThirdParty, model.SkipScopeBuildOutput, model.SkipScopeNotCode, model.SkipMinified:
		}
	}
	return true
}

// Files returns the indexed files of one language, in path order.
func (c *Census) Files(id model.LanguageID) []lang.File {
	var out []lang.File
	for _, r := range c.Rows {
		if r.Lang == id && r.Skip == SkipNone {
			out = append(out, lang.File{Path: r.Path, Size: r.Size, Content: model.Hash(r.Content), Class: r.Class, Role: r.Role})
		}
	}
	return out
}

// Along returns the files of other languages and formats that one reads beside its own (lang.ReadsAlong), as manifests, in path order.
func (c *Census) Along(l lang.Claimer) []lang.File {
	along, ok := l.(lang.ReadsAlong)
	if !ok {
		return nil
	}
	var out []lang.File
	for _, r := range c.Rows {
		if r.Lang != l.ID() && r.Skip == SkipNone && along.ReadsAlong(r.Path) {
			out = append(out, lang.File{Path: r.Path, Size: r.Size, Content: model.Hash(r.Content), Class: model.CodeClassConfig, Role: lang.RoleManifest})
		}
	}
	return out
}

// ThirdParty returns the files of one language withheld from the repository's source as third-party code, in path
// order: those the run's scope names third-party and those its classifier finds minified or bundled. Library code,
// read only where the repository's code uses it.
func (c *Census) ThirdParty(id model.LanguageID) []lang.File {
	var out []lang.File
	for _, r := range c.Rows {
		if r.Lang == id && (r.Skip == model.SkipScopeThirdParty || r.Skip == model.SkipMinified) {
			out = append(out, lang.File{Path: r.Path, Size: r.Size, Content: model.Hash(r.Content), Class: r.Class, Role: r.Role})
		}
	}
	return out
}

// ToolVendored returns the files of one language its own tool rule ignores and classes vendored (a dependency tree the
// language's tools install inside the checkout and resolve into, never compile as the project's code), in path
// order: library code for a language that reads it where the repository's code uses it (lang.ToolVendored).
func (c *Census) ToolVendored(id model.LanguageID) []lang.File {
	var out []lang.File
	for _, r := range c.Rows {
		if r.Lang == id && r.Skip == SkipIgnoredByTool && r.Class == model.CodeClassVendored {
			out = append(out, lang.File{Path: r.Path, Size: r.Size, Content: model.Hash(r.Content), Class: r.Class, Role: r.Role})
		}
	}
	return out
}

// Coverage counts the census for the run report: files by class and by skip reason, and hints.
func (c *Census) Coverage() []Count {
	classes := map[model.CodeClass]int64{}
	skips := map[Skip]int64{}
	hints := map[model.PathHints]int64{}
	var indexed int64
	for _, r := range c.Rows {
		if r.Skip != SkipNone {
			skips[r.Skip]++
			continue
		}
		indexed++
		classes[r.Class]++
		for b := model.PathHints(1); b != 0 && b <= r.Hints; b <<= 1 {
			if r.Hints&b != 0 {
				hints[b]++
			}
		}
	}
	out := []Count{{Label: "entries", N: int64(len(c.Rows))}, {Label: "files indexed", N: indexed}}
	for _, k := range model.CodeClassValues() {
		if classes[k] > 0 {
			out = append(out, Count{Label: "files indexed, class " + k.String(), N: classes[k]})
		}
	}
	for s := SkipNoLanguage; s <= SkipNotContent; s++ {
		if skips[s] > 0 {
			out = append(out, Count{Label: "entries skipped: " + SkipLabel(s), N: skips[s]})
		}
	}
	var inside, outside int64
	for _, r := range c.Rows {
		switch {
		case r.Skip != SkipSymlink:
		case strings.HasSuffix(r.Message, linkInside):
			inside++
		case strings.HasSuffix(r.Message, linkOutside):
			outside++
		}
	}
	if inside > 0 {
		out = append(out, Count{Label: "entries skipped: symlink, target inside the checkout (read at its own path)", N: inside})
	}
	if outside > 0 {
		out = append(out, Count{Label: "entries skipped: symlink, target outside the checkout (not read)", N: outside})
	}
	for _, s := range append(append([]Skip(nil), scopeSkips...), libraryOnlySkips...) {
		if skips[s] > 0 {
			out = append(out, Count{Label: "entries skipped: " + SkipLabel(s), N: skips[s]})
		}
	}
	for b := model.PathHints(1); b != 0 && b <= model.HintDocs; b <<= 1 {
		if hints[b] > 0 {
			out = append(out, Count{Label: "indexed files with hint " + b.String() + " (convention)", N: hints[b]})
		}
	}
	return append(out, c.scopeCoverage()...)
}

// Count is one coverage count.
type Count struct {
	Label string // what is counted
	N     int64  // how many
}
