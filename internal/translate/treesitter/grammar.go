package treesitter

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"

	sitter "github.com/corbulo-ai/scrinia/internal/third_party/go-tree-sitter"
)

// Spec is what a language package supplies to build a Grammar.
type Spec struct {
	Name    string              // the grammar's name in reports and errors
	Version string              // the grammar's source version (its module version, or the fork it is)
	Binding sitter.LanguageFunc // the binding's language constructor, passed as a function value
	// Sources are the content fingerprints of the grammar's generated sources (parser.c, scanner.c) as the binding
	// exports them; they enter Fingerprint, so a grammar change changes the language's version (TR4).
	Sources []string
}

// Grammar is one tree-sitter grammar bound to the runtime: its identity, its finite node-kind and field tables, and
// its fingerprint. It is immutable and safe for concurrent use.
type Grammar struct {
	name, version string
	lang          *sitter.Language
	abi           uint32
	fingerprint   [32]byte
	kinds         []KindInfo       // canonical kinds in id order
	byID          map[Kind]int     // index into kinds
	byName        map[kindKey]Kind // (name, class family) -> kind
	fields        []string         // field names by id; fields[0] is ""
	fieldByName   map[string]Field // field name -> id
}

// NewGrammar binds the language of spec to the runtime. It fails if the runtime does not support the grammar's ABI
// version, and on an incomplete spec.
func NewGrammar(spec Spec) (*Grammar, error) {
	switch {
	case spec.Name == "":
		return nil, errors.New("tree-sitter grammar spec has no name")
	case spec.Binding == nil:
		return nil, fmt.Errorf("tree-sitter grammar %s has no binding", spec.Name)
	case spec.Version == "":
		return nil, fmt.Errorf("tree-sitter grammar %s has no version", spec.Name)
	case len(spec.Sources) == 0:
		return nil, fmt.Errorf("tree-sitter grammar %s has no source fingerprints", spec.Name)
	}
	lang := sitter.NewLanguage(spec.Binding())
	if lang.Inner == nil {
		return nil, fmt.Errorf("tree-sitter grammar %s: the binding returned no language", spec.Name)
	}
	probe := sitter.NewParser()
	err := probe.SetLanguage(lang)
	probe.Close()
	if err != nil {
		return nil, fmt.Errorf("binding tree-sitter grammar %s %s (ABI %d) to the runtime: %w",
			spec.Name, spec.Version, lang.AbiVersion(), err)
	}
	g := &Grammar{name: spec.Name, version: spec.Version, lang: lang, abi: lang.AbiVersion()}
	if err := g.loadKinds(); err != nil {
		return nil, fmt.Errorf("tree-sitter grammar %s: %w", spec.Name, err)
	}
	g.fingerprint = fingerprint(spec, g.abi)
	return g, nil
}

// fingerprint hashes everything that decides the trees a grammar produces: its identity and ABI, its sources'
// fingerprints and the runtime's own.
func fingerprint(spec Spec, abi uint32) [32]byte {
	h := sha256.New()
	field := func(s string) {
		var n [8]byte
		binary.LittleEndian.PutUint64(n[:], uint64(len(s)))
		h.Write(n[:])
		h.Write([]byte(s))
	}
	field(spec.Name)
	field(spec.Version)
	field(fmt.Sprint(abi))
	for _, s := range spec.Sources {
		field(s)
	}
	field(sitter.RuntimeFingerprint())
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

// Name is the grammar's name from its spec.
func (g *Grammar) Name() string { return g.name }

// Version is the grammar's source version from its spec.
func (g *Grammar) Version() string { return g.version }

// ABI is the tree-sitter ABI version the grammar was generated for.
func (g *Grammar) ABI() uint32 { return g.abi }

// Fingerprint identifies the grammar's sources, ABI and the runtime; a language mixes it into its version (TR4).
func (g *Grammar) Fingerprint() [32]byte { return g.fingerprint }
