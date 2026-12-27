// Package datadoc applies the catalogue's document-kind rules to a data file's key trees: the
// keys a rule matches become data entries with roles, cells and scopes, every other scalar a data key (KeyData),
// and the file's fragment is built. It names no format, tool or language: the formats read syntax (lang.Format),
// the rules are the catalogue's.
package datadoc

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// Code is this package's code version (codeversion: the code it runs, codePackages): every data file's fragment depends
// on it (an input of each data unit's key).
func Code() ([32]byte, error) { return codeversion.OfPackages(codePackages...) }

// Build is the fragment of data file f (format id, its bytes content) from the documents its format read, with the
// rules of that format applied, and the schema steps of a format that reads them (schema; nil for none). Every text is as the
// file has it, but for a document whose values are not stored (catalog.DocRule.Withheld) and a command of a build's step that is kept
// for what it does beside making files (makes), which is without those that options say it is given: what is a secret among the
// others, whoever shows them says (gql), and whoever copies them (link).
func Build(f lang.File, id model.LanguageID, content []byte, df *lang.DataFile, rules []*catalog.DocRule, options withheld.Options, schema lang.SchemaReader) (*model.FileFragment, error) {
	flags := model.ScopeFlags(0)
	if slices.ContainsFunc(rules, func(r *catalog.DocRule) bool { return r.MatchesPath(f.Path) && r.IsExample(f.Path) }) {
		flags = model.ScopeExample
	}
	b := newBuilder(f, id, content, flags)
	b.commands = options
	if err := b.Apply(df.Docs, rules); err != nil {
		return nil, err
	}
	for _, s := range df.Skipped {
		b.fb.AddOpaque(model.OpaqueSpec{Kind: model.OpaqueSyntaxGap, Reason: model.ReasonParseRecovery, Construct: model.ConstructID{Lang: id},
			Open: model.LayerValue, Site: s, Sym: model.NoSym})
	}
	if schema != nil {
		if err := schema.Schema(f, content, b.fb); err != nil {
			return nil, err
		}
	}
	return b.fb.Finish()
}

// Builder is one data file's fragment in the making.
type Builder struct {
	fb   *model.FileBuilder
	lits map[string]model.LitIx
	path string
	// commands are the options a command gives a secret by; none for a file that holds no command of a build (AddRecord)
	commands withheld.Options
	// beside is the text of a file of this one's directory; nil for a file read alone.
	beside func(name string) (string, bool)
}

// AddRecord adds to fragment fb, which the language that owns file f is writing, what the records' rules read of the
// file's documents (lang.Records). Nothing for a file that states none. A record the rules cannot read does not take what
// else the language reads of the file with it: it is an entry that says so (model.KeyDeployedUnread).
func AddRecord(fb *model.FileBuilder, f lang.File, size uint32, df *lang.DataFile, rules []*catalog.DocRule, beside func(name string) (string, bool)) error {
	var records []*catalog.DocRule
	for _, r := range rules {
		if r.Deployed == nil || !r.MatchesPath(f.Path) {
			continue
		}
		for _, d := range df.Docs {
			if at, ok := scalarAt(d.Root, r.Deployed.Address); ok && isAddress(at.Text) {
				records = append(records, r)
				break
			}
		}
	}
	if len(records) == 0 {
		return nil
	}
	begin := func(fb *model.FileBuilder) *Builder {
		b := &Builder{fb: fb, lits: map[string]model.LitIx{}, path: f.Path, beside: beside}
		fb.AddScope(model.DataScopeFile, model.NoIndex, "", 0, model.Site{End: size})
		return b
	}
	// tried on a fragment of its own first: a record that fails halfway leaves nothing of it
	unread := begin(model.NewFileBuilder(model.FileHeader{Size: size}, nil)).Apply(df.Docs, records)
	b := begin(fb)
	if unread == nil {
		return b.Apply(df.Docs, records)
	}
	at := model.Site{End: size}
	b.Entry(entry{Scope: b.Scope(model.DataScopeChain, 0, "", 0, at), Path: "record", Key: "record", Role: model.KeyDeployedUnread,
		Value: model.ValueLiteral, Lit: b.Lit(unread.Error()), Site: at, Rule: records[0].RuleRef()})
	return nil
}

// newBuilder starts the fragment of file f with its content; flags are the properties of the file's own scope.
func newBuilder(f lang.File, id model.LanguageID, content []byte, flags model.ScopeFlags) *Builder {
	starts := []uint32{0}
	nonBlank, blank := uint32(0), true
	for i, c := range content {
		switch c {
		case '\n':
			if !blank {
				nonBlank++
			}
			blank = true
			if i+1 < len(content) {
				starts = append(starts, uint32(i+1))
			}
		case ' ', '\t', '\r':
		default:
			blank = false
		}
	}
	if !blank {
		nonBlank++
	}
	// a data document declares nothing code names by an access rule, and no variable
	fb := model.NewFileBuilder(model.FileHeader{Lang: id, Access: model.DeclaredAccessNone, Values: model.DeclaredValuesStated, Signatures: model.DeclaredSignaturesStated, Expansions: model.DeclaredExpansionsStated, Class: f.Class, Size: uint32(len(content)), NonBlank: nonBlank,
		Content: f.Content, Cond: model.NoCond}, starts)
	fb.SetPath(f.Path, "")
	b := &Builder{fb: fb, lits: map[string]model.LitIx{}, path: f.Path}
	b.fb.AddScope(model.DataScopeFile, model.NoIndex, "", flags, model.Site{End: uint32(len(content))})
	return b
}

// Lit interns a string literal.
func (b *Builder) Lit(s string) model.LitIx {
	if l, ok := b.lits[s]; ok {
		return l
	}
	l := b.fb.AddLit(model.LitString, 0, b.fb.String(s))
	b.lits[s] = l
	return l
}

// Scope adds a scope.
func (b *Builder) Scope(kind model.ScopeKind, parent uint32, name string, flags model.ScopeFlags, site model.Site) uint32 {
	return b.fb.AddScope(kind, parent, name, flags, site)
}

// entry is one entry before it is added (model.DataEntrySpec with its strings).
type entry struct {
	Scope     uint32
	Path, Key string
	Role      model.KeyRole
	Cell      model.CellKind
	Value     model.DataValue
	Lit       model.LitIx
	Refs      []ref
	Site      model.Site
	Rule      model.RuleRef
	interp    catalog.Interp // how its value was read
	stated    uint32         // the byte its instruction starts at (a build file: applier.settle)
}

// ref is one reference before it is added.
type ref struct {
	Cell  model.CellKind
	Name  string
	Scope uint32
}

// Entry adds an entry.
func (b *Builder) Entry(e entry) {
	refs := make([]model.DataRefSpec, len(e.Refs))
	for i, r := range e.Refs {
		refs[i] = model.DataRefSpec{Cell: r.Cell, Name: b.fb.String(r.Name), Scope: r.Scope}
	}
	key := model.NoStr
	if e.Key != "" {
		key = b.fb.String(e.Key)
	}
	b.fb.AddDataEntry(model.DataEntrySpec{Scope: e.Scope, Path: b.fb.String(e.Path), Key: key, Role: e.Role, Cell: e.Cell,
		Value: e.Value, Lit: e.Lit, Refs: refs, Site: e.Site, Rule: e.Rule})
}
