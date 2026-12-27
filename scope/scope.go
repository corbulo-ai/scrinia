package scope

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// Kind is what a tree of a repository is, when it is not hand-written production source.
type Kind uint8

// The kinds.
const (
	KindInvalid     Kind = iota // zero value; never stored
	KindThirdParty              // a copy of code written elsewhere: library code, not read as the repository's
	KindBuildOutput             // built from the repository's own source, which is present: not read; its source is
	KindGenerated               // the repository's own generated code: project code, classed generated
	KindTest                    // test code: indexed as test code
	KindNotCode                 // documentation, samples, fixtures, assets: not read
	KindTooling                 // the repository's own scripts and build tooling: project code the static lanes skip
)

var kindNames = [...]string{KindThirdParty: "third_party", KindBuildOutput: "build_output", KindGenerated: "generated",
	KindTest: "test", KindNotCode: "not_code", KindTooling: "tooling"}

// Kinds are the kinds, in declaration order.
func Kinds() []Kind {
	return []Kind{KindThirdParty, KindBuildOutput, KindGenerated, KindTest, KindNotCode, KindTooling}
}

func (k Kind) String() string {
	if k > KindInvalid && int(k) < len(kindNames) {
		return kindNames[k]
	}
	return fmt.Sprintf("Kind(%d)", uint8(k))
}

// MarshalText writes the kind's name.
func (k Kind) MarshalText() ([]byte, error) {
	if k == KindInvalid || int(k) >= len(kindNames) {
		return nil, fmt.Errorf("scope kind %d has no name", uint8(k))
	}
	return []byte(kindNames[k]), nil
}

// UnmarshalText reads a kind's name.
func (k *Kind) UnmarshalText(b []byte) error {
	for _, v := range Kinds() {
		if kindNames[v] == string(b) {
			*k = v
			return nil
		}
	}
	return fmt.Errorf("unknown scope kind %q", b)
}

// Origin is who stated an entry.
type Origin uint8

// The origins.
const (
	OriginInvalid   Origin = iota // zero value; never stored
	OriginDetection               // analyzer detection stated the tree and its kind
	OriginDefault                 // a default whose kind an ecosystem's tools settle
	OriginDerived                 // derived from a stored ignore pattern that carries no kind
)

var originNames = [...]string{OriginDetection: "detection", OriginDefault: "default", OriginDerived: "derived"}

func (o Origin) String() string {
	if o > OriginInvalid && int(o) < len(originNames) {
		return originNames[o]
	}
	return fmt.Sprintf("Origin(%d)", uint8(o))
}

// MarshalText writes the origin's name.
func (o Origin) MarshalText() ([]byte, error) {
	if o == OriginInvalid || int(o) >= len(originNames) {
		return nil, fmt.Errorf("scope origin %d has no name", uint8(o))
	}
	return []byte(originNames[o]), nil
}

// UnmarshalText reads an origin's name.
func (o *Origin) UnmarshalText(b []byte) error {
	for v := OriginDetection; int(v) < len(originNames); v++ {
		if originNames[v] == string(b) {
			*o = v
			return nil
		}
	}
	return fmt.Errorf("unknown scope origin %q", b)
}

// Component is one component of a repository: a root directory and the language analyzed there.
type Component struct {
	Path     string `json:"path"`
	Language string `json:"language"`
}

// Entry says what one tree is. Pattern is an ignore pattern as IgnoreMatcher reads it (a directory names a segment
// sequence anywhere in a path of the repository; a glob names files by base name). Component is the root of the
// component whose analysis stated it.
type Entry struct {
	Pattern   string `json:"pattern"`
	Kind      Kind   `json:"kind"`
	Origin    Origin `json:"origin"`
	Component string `json:"component,omitempty"`
}

// Repository is one repository's scope. Name is the directory the repository is checked out under in a project of
// several repositories, and "" for a checkout that is the repository itself.
type Repository struct {
	Name       string      `json:"name"`
	Components []Component `json:"components"`
	Excluded   []Entry     `json:"excluded"`
}

// Scope is the scope of one checkout: one repository, or every repository of a project by name.
type Scope struct {
	Repositories []Repository `json:"repositories"`
}

// Validate reports every malformed part of the scope.
func (s Scope) Validate() error {
	var errs []error
	names := map[string]bool{}
	for _, r := range s.Repositories {
		switch {
		case names[r.Name]:
			errs = append(errs, fmt.Errorf("two repositories have the name %q", r.Name))
		case r.Name == "" && len(s.Repositories) > 1:
			errs = append(errs, errors.New("a repository beside others needs a name"))
		case strings.ContainsAny(r.Name, "/\\\x00"):
			errs = append(errs, fmt.Errorf("repository name %q holds a path separator", r.Name))
		}
		names[r.Name] = true
		for _, e := range r.Excluded {
			where := fmt.Sprintf("repository %q, entry %q", r.Name, e.Pattern)
			if strings.Trim(strings.TrimSpace(e.Pattern), "/") == "" {
				errs = append(errs, fmt.Errorf("%s: an empty pattern", where))
			}
			if _, err := e.Kind.MarshalText(); err != nil {
				errs = append(errs, fmt.Errorf("%s: no kind", where))
			}
			if _, err := e.Origin.MarshalText(); err != nil {
				errs = append(errs, fmt.Errorf("%s: no origin", where))
			}
			if err := ValidateIgnorePatterns([]string{e.Pattern}); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", where, err))
			}
		}
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("invalid scope: %w", err)
	}
	return nil
}

// Canonical is the scope with its repositories by name and each repository's components and entries sorted, every
// repeated one once: two scopes that say the same have one canonical form.
func (s Scope) Canonical() Scope {
	out := Scope{Repositories: make([]Repository, 0, len(s.Repositories))}
	for _, r := range s.Repositories {
		c := Repository{Name: r.Name, Components: slices.Clone(r.Components), Excluded: slices.Clone(r.Excluded)}
		slices.SortFunc(c.Components, func(a, b Component) int {
			return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Language, b.Language))
		})
		c.Components = slices.Compact(c.Components)
		slices.SortFunc(c.Excluded, func(a, b Entry) int {
			return cmp.Or(cmp.Compare(a.Pattern, b.Pattern), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Origin, b.Origin),
				cmp.Compare(a.Component, b.Component))
		})
		c.Excluded = slices.Compact(c.Excluded)
		if c.Components == nil {
			c.Components = []Component{}
		}
		if c.Excluded == nil {
			c.Excluded = []Entry{}
		}
		out.Repositories = append(out.Repositories, c)
	}
	slices.SortFunc(out.Repositories, func(a, b Repository) int { return cmp.Compare(a.Name, b.Name) })
	return out
}

// fileVersion is the version of the scope file's format.
const fileVersion = 1

// file is the scope file: the canonical scope under its format version.
type file struct {
	Version      int          `json:"version"`
	Repositories []Repository `json:"repositories"`
}

// Write writes the scope file of the canonical scope.
func (s Scope) Write(w io.Writer) error {
	if err := s.Validate(); err != nil {
		return err
	}
	b, err := json.MarshalIndent(file{Version: fileVersion, Repositories: s.Canonical().Repositories}, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding the scope: %w", err)
	}
	_, err = w.Write(append(b, '\n'))
	return err
}

// Read reads a scope file. A field it does not know, another format version or an invalid scope is refused.
func Read(r io.Reader) (Scope, error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	var f file
	if err := dec.Decode(&f); err != nil {
		return Scope{}, fmt.Errorf("reading the scope file: %w", err)
	}
	if f.Version != fileVersion {
		return Scope{}, fmt.Errorf("reading the scope file: version %d, want %d", f.Version, fileVersion)
	}
	s := Scope{Repositories: f.Repositories}
	if err := s.Validate(); err != nil {
		return Scope{}, err
	}
	return s, nil
}

// Digest identifies the scope: the SHA-256 of its canonical form. The same checkout indexed under another scope is
// another generation.
func (s Scope) Digest() [32]byte {
	c := s.Canonical()
	h := sha256.New()
	field := func(v string) {
		h.Write([]byte(strconv.Itoa(len(v)) + ":" + v + ","))
	}
	for _, r := range c.Repositories {
		field("repository")
		field(r.Name)
		for _, co := range r.Components {
			field("component")
			field(co.Path)
			field(co.Language)
		}
		for _, e := range r.Excluded {
			field("entry")
			field(e.Pattern)
			field(e.Kind.String())
			field(e.Origin.String())
			field(e.Component)
		}
	}
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}
