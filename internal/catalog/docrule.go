package catalog

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// DocRule is what a document of one data-file format is to a tool: which of its keys are
// environment variables, build arguments or object keys, with which role and in which part of a deployment. It is
// kind 2/3 knowledge of a tool, matched by exact text: a path convention (basis convention) or a declared document
// kind (basis syntax). No rule names a programming language.
type DocRule struct {
	Format string   // the format package's name ("dotenv", "yaml")
	Match  DocMatch // which files and documents it applies to
	// Example, when set, matches the files of the rule whose values are documentation (.env.example): there a set
	// key is KeyDocuments.
	Example *DocMatch
	Interp  Interp // how a value refers to other cells
	// Withheld marks a document kind whose values are not stored: one that declares its contents secret (a Kubernetes Secret),
	// or one that holds passwords beside settings (an environment file). Of such a document only the scalars the rule itself
	// reads (its kind's members and the object's name) are stored with their text; every other key says that it is set and
	// where, and its text is stored nowhere (ValueWithheld). Where the rule says how a value refers to others (Interp), the names
	// it refers to are stored too, and that it is empty.
	Withheld bool
	// Items is the member path of a list whose elements are documents of their own (a Kubernetes List): the rules
	// apply to each as to a document of the file.
	Items   []string
	Entries []DocEntry
	// Deployed, when set, reads a tool's record of contracts put on a chain. Of a document of such a rule nothing else is
	// stored: a record holds code and logs in full.
	Deployed *DeployedRule `json:",omitempty"`
	Source   string        // where the tool states it
	rule     uint32
	pkg      *Package
	digest   model.KeyHash
}

// DocMatch is which files and documents a rule applies to. A file matches when its base name matches one of
// Names, Prefixes or Suffixes (every base name when all three are empty) and, when Dirs or Under are set, it is
// below one of them, when Exts are set, its extension is one of them, its base name ends in none of Except and it is below none
// of Outside. A document matches when the file does and, when Kinds are set, the document declares one of them, when States are
// set, it states one of them.
type DocMatch struct {
	Names    []string  // base names, exactly
	Prefixes []string  // base-name prefixes
	Suffixes []string  // base-name suffixes
	Dirs     []string  // a directory the file is below, at any depth: a name, or a path of names
	Under    []string  // a directory path the file is below, from the checkout root (".github/workflows")
	Exts     []string  // extensions with the dot
	Except   []string  `json:",omitempty"` // base-name suffixes of files it does not match
	Outside  []string  `json:",omitempty"` // names of directories the file is not below, at any depth
	Kinds    []DocKind // a declared document kind
	States   []DocText `json:",omitempty"` // a word a member holds
}

// DocText is a word a document states: the member at At, from the document's root (a segment "*" is every member), is a text, or
// a list of them, with one of Words among its words.
type DocText struct {
	At    []string
	Words []string
}

// DocKind is a document kind a document declares by two of its top-level members: the member GroupField holds
// Group (a declared group and version, or a prefix ending in "/" for every version of a group) and the member
// KindField holds Kind (Kubernetes: apiVersion and kind).
type DocKind struct {
	GroupField, KindField string
	Group, Kind           string
}

// Interp is how a value of a document refers to other cells.
type Interp uint8

// Interpolation forms.
const (
	InterpNone    Interp = iota // a value is text, exactly
	InterpShell                 // $NAME and ${NAME} (and ${NAME:-default}, ${NAME-default}, ${NAME:?err}) name environment variables; $$ is a dollar; single-quoted text is literal
	InterpKube                  // $(NAME) names an environment variable of the same container; $$( is literal
	InterpActions               // ${{ env.NAME }} names an environment variable, ${{ secrets.NAME }} the object key secrets/NAME; any other ${{ expression }} is one the index does not evaluate. A plain scalar is what PlainValue gives
	InterpDocker                // $NAME and ${NAME} (and ${NAME:-default} and its like) name what the build knows by the name where the instruction stands: a build argument declared before it in the stage and not set as a variable there, else an environment variable; \$ is a dollar, \\ a backslash
	InterpUnit                  // a text the format reads as quoted is exact; any other holds something the service manager puts in when it starts the service (%i, a variable of a command)
)

// DocForm is how the node a DocEntry's path reaches holds keys.
type DocForm uint8

// Entry forms.
const (
	DocFormInvalid DocForm = iota
	FormMember             // a map: each member is a key, its scalar the value; a member written with no value (KEY alone, or KEY: with nothing after it) is a key with none (role Bare), or, with no Bare, set to the empty text
	FormElement            // a list of scalars: "KEY=VALUE" is a key with a value, "KEY" alone a key with none (role Bare)
	FormItem               // a list of maps: each item's KeyField member is the key, its ValueField member the value or a Ref form
	FormScalar             // a scalar: the value is the key (an import's object or file name, a listed name)
	FormValue              // a property of the scope (a role OfRun): the scalar there is its value; of a list or a map, each scalar below it, its key the path from the property on (command[0], readinessProbe.httpGet.path)
	FormCommand            // a command of a build step (a map of dir and words): each file one of Commands says it makes (role OfBuild); a command no rule reads states nothing
	FormBrings             // a path an instruction of a build brings (a map of source, to and from): to is the key, source the value, from the stage or image referred to (role OfBuild)
	FormMakefile           // the root of a makefile: its variables and targets (role KeyRecipe)
	FormScript             // the root of a shell script: its commands (role KeyRecipe)
	FormNames              // names the scope refers to (a role OfRun): the scalars of a list, or the members of a map, whose value is then the scalar in ValueField
	FormEvents             // names as FormNames (a role OfRun), a map's item with what limits it: once for each scalar at or below one of its members Filters, the value the member's name and the scalar (branches: main); with none, once with no value
)

// DocEntry maps the keys at one path of a document to a role and a cell.
type DocEntry struct {
	// At is the path from the document root: "*" any map member, "[]" any list element, any other text the member
	// of that name.
	At   []string
	Form DocForm
	Role model.KeyRole  // the role of a key with a value (or of every key for FormScalar)
	Bare model.KeyRole  // FormElement, and FormMember of a format that writes one: the role of a key listed with no value
	Cell model.CellKind // the cell kind the keys name; for KeyImportsAll, the kind of the object or file imported
	// KeyField and ValueField name the members of a FormItem item holding the key and the value; of a FormNames map,
	// ValueField the member of each item holding its value.
	KeyField, ValueField string
	// Default is the value the tool documents for a property (FormValue) the document does not state: it is an entry
	// (model.ValueDefault) in each scope the path opens where no entry of the rule states the role.
	Default string `json:",omitempty"`
	// DefaultKey is the key the default is of, when it is not the last segment of At: a key another rule reads.
	DefaultKey string `json:",omitempty"`
	// ScalarOnly keeps a FormValue to a scalar at the path: a tool gives a map there members of its own, which other
	// entry forms read.
	ScalarOnly bool `json:",omitempty"`
	// Expression: the value (FormValue, InterpActions) is an expression, its marks written or not: it is open, but for a
	// plain false.
	Expression bool `json:",omitempty"`
	// None: an empty map there (FormValue) states the property, that there is none of it: its value is {}.
	None bool `json:",omitempty"`
	// Filters are the members of a FormEvents item that limit the name.
	Filters []string `json:",omitempty"`
	// Commands are the rules a FormCommand command is read by.
	Commands []CommandRule `json:",omitempty"`
	// Refs are member forms of a FormItem item that hold a reference instead of a value (Kubernetes valueFrom).
	Refs []DocRef
	// Scopes are the scopes the path opens, outermost first.
	Scopes []DocScope
	// Prefix is put before an imported object's name (FormScalar KeyImportsAll: "configmap/") and before the key of
	// a named object's own keys (ObjectField).
	Prefix string
	// ObjectField is the member path, from the document root, of the name of the object whose keys these are
	// (Kubernetes metadata, name): the cell of a key is Prefix+name+"/"+key.
	ObjectField []string
}

// DocRef is a reference form: below the item, the member path At holds the referred object's name in NameField and
// its key in KeyField; the reference names cell (Cell, Prefix+name+"/"+key).
type DocRef struct {
	At                  []string
	NameField, KeyField string
	Cell                model.CellKind
	Prefix              string
}

// DocScope is a scope opened by the node at index Depth of the entry's path (DocRoot: the document itself): named by
// the map key there, or, with NameField, by the scalar at that member path of the node.
type DocScope struct {
	Depth     int
	Kind      model.ScopeKind
	NameField []string
	// Last flags the scope of the last of the nodes the path's segment reaches (model.ScopeLast: the stage a build
	// ends with).
	Last bool
	// Changes flags the scope as a change of a part another file declares (model.ScopeChanges).
	Changes bool `json:",omitempty"`
}

// DocRoot is the Depth of a scope the whole document is.
const DocRoot = -1

func (r *DocRule) validate() error {
	var errs []error
	m := r.Match
	if r.Format == "" || r.Source == "" {
		errs = append(errs, errors.New("a document-kind rule names its format and source"))
	}
	if len(m.Names)+len(m.Prefixes)+len(m.Suffixes)+len(m.Dirs)+len(m.Under)+len(m.Exts)+len(m.Kinds) == 0 {
		errs = append(errs, errors.New("a document-kind rule matches by a path convention or a declared kind"))
	}
	if x := r.Example; x != nil && (len(x.Kinds) > 0 || len(x.Names)+len(x.Prefixes)+len(x.Suffixes)+len(x.Dirs)+len(x.Under)+len(x.Exts) == 0) {
		errs = append(errs, errors.New("a rule's example files are named by a path convention"))
	}
	if r.Interp > InterpUnit {
		errs = append(errs, fmt.Errorf("undefined interpolation %d", r.Interp))
	}
	for i, e := range r.Entries {
		if err := e.validate(); err != nil {
			errs = append(errs, fmt.Errorf("entry %d: %w", i, err))
		}
	}
	if r.Deployed != nil {
		if err := r.Deployed.validate(); err != nil {
			errs = append(errs, err)
		}
	}
	if len(r.Entries) == 0 && len(r.Items) == 0 && !r.Withheld && r.Deployed == nil {
		errs = append(errs, errors.New("a document-kind rule reads keys or a deployment, lists documents or withholds the document"))
	}
	return errors.Join(errs...)
}

// Reads are the member paths, from the document root, of the scalars the rule reads to know the document: its kind's
// members and the name of the object whose keys it reads.
func (r *DocRule) Reads() [][]string {
	var out [][]string
	for _, k := range r.Match.Kinds {
		out = append(out, []string{k.GroupField}, []string{k.KindField})
	}
	for i := range r.Entries {
		if f := r.Entries[i].ObjectField; len(f) > 0 {
			out = append(out, f)
		}
	}
	return out
}

func (e *DocEntry) validate() error {
	switch {
	case e.Form == DocFormInvalid || e.Form > FormEvents:
		return fmt.Errorf("undefined form %d", e.Form)
	case e.Role.OfMake() != (e.Form == FormMakefile || e.Form == FormScript):
		return errors.New("a makefile and a script are read whole, by the form of their root")
	case e.Role.OfMake():
		if len(e.At)+len(e.Scopes)+len(e.Commands) > 0 || e.Cell != model.CellInvalid {
			return errors.New("the form of a makefile's or a script's root names nothing else")
		}
		return nil
	case e.Role.OfDeployed():
		return errors.New("what a record says of a contract is read by a rule's Deployed, by no entry form")
	case e.Role.OfRun() != (e.Form == FormValue || e.Form == FormNames || e.Form == FormEvents):
		return errors.New("a property of a run is a value or a list of names, and these forms are only that")
	case e.Role.OfRun():
		return e.validateRun()
	case e.Role.OfBuild() != (e.Form == FormCommand || e.Form == FormBrings), e.Role == model.KeyMakes != (len(e.Commands) > 0):
		return errors.New("a step of a build is a command, with the rules it is read by, or a path brought, and these forms are only that")
	case e.Role.OfBuild():
		return e.validateBuild()
	case e.Default != "" || e.ScalarOnly || e.Expression || e.None || len(e.Filters) > 0:
		return errors.New("only a property of a run has a documented default, is kept to a scalar, is an expression, says there is none or has filters")
	case e.Role == model.KeyInvalid || e.Role == model.KeyData:
		return errors.New("an entry form names the role of its keys (a data key needs no rule)")
	case e.Cell == model.CellInvalid:
		return errors.New("an entry form names the cell kind its keys name")
	case e.Form == FormElement && e.Bare == model.KeyInvalid:
		return errors.New("a list of KEY=VALUE elements names the role of a bare KEY")
	case e.Form != FormElement && e.Form != FormMember && e.Bare != model.KeyInvalid:
		return errors.New("only a list of KEY=VALUE elements and a map's members have bare keys")
	case e.Form == FormItem && e.KeyField == "":
		return errors.New("a list of items names the member holding the key")
	case e.Form != FormItem && (e.KeyField != "" || e.ValueField != "" || len(e.Refs) > 0):
		return errors.New("only a list of items names key, value and reference members")
	case (e.Role == model.KeyImportsAll) != (e.Form == FormScalar):
		return errors.New("an import of every key is a scalar naming the object or file, and a scalar is only that")
	}
	if len(e.ObjectField) > 0 && (e.Form != FormMember || e.Cell != model.CellObjectKey) {
		return errors.New("only a map's members are the keys of a named object")
	}
	for _, rf := range e.Refs {
		if len(rf.At) == 0 || rf.NameField == "" || rf.Cell == model.CellInvalid {
			return fmt.Errorf("reference form %+v names its path, name member and cell", rf)
		}
	}
	return e.validateScopes()
}

// validateRun checks the form of a property of a run.
func (e *DocEntry) validateRun() error {
	switch {
	case e.Cell != model.CellInvalid || e.Bare != model.KeyInvalid || e.KeyField != "" || len(e.Refs) > 0 || e.Prefix != "" || len(e.ObjectField) > 0:
		return errors.New("a property of a run names no cell, bare role, key member, reference, prefix or object")
	case len(e.At) == 0 || e.At[len(e.At)-1] == "*":
		return errors.New("a property of a run is at a named member or in a list")
	case e.ValueField != "" && e.Form != FormNames:
		return errors.New("only the items of a map of names hold their value in a member")
	case (e.Default != "" || e.ScalarOnly || e.Expression || e.None) && e.Form != FormValue:
		return errors.New("only a value has a documented default, is kept to a scalar, is an expression or says there is none")
	case (len(e.Filters) > 0) != (e.Form == FormEvents):
		return errors.New("events, and only they, name the members that limit them")
	}
	return e.validateScopes()
}

// validateBuild checks the form of a step of a build.
func (e *DocEntry) validateBuild() error {
	if e.Cell != model.CellInvalid || e.Bare != model.KeyInvalid || e.KeyField != "" || e.ValueField != "" || len(e.Refs) > 0 || e.Prefix != "" ||
		len(e.ObjectField) > 0 || e.Default != "" || e.ScalarOnly || e.Expression || e.None || len(e.Filters) > 0 {
		return errors.New("a step of a build names its path, scopes and command rules only")
	}
	for i := range e.Commands {
		if err := e.Commands[i].validate(); err != nil {
			return fmt.Errorf("command rule %d: %w", i, err)
		}
	}
	return e.validateScopes()
}

func (e *DocEntry) validateScopes() error {
	for _, s := range e.Scopes {
		if s.Depth < DocRoot || s.Depth == DocRoot && len(s.NameField) == 0 || s.Depth >= len(e.At) || s.Kind == model.DataScopeInvalid || s.Kind == model.DataScopeFile {
			return fmt.Errorf("scope %+v: a depth inside the path and a kind below the file", s)
		}
	}
	return nil
}

// RuleRef is the rule's reference.
func (r *DocRule) RuleRef() model.RuleRef { return model.RuleRef{Framework: r.pkg.ID, Rule: r.rule} }

// MatchesPath reports whether the rule applies to files at p (before any declared kind).
func (r *DocRule) MatchesPath(p string) bool { return r.Match.path(p) }

// IsExample reports whether p is one of the rule's example files.
func (r *DocRule) IsExample(p string) bool { return r.Example != nil && r.Example.path(p) }

func (m *DocMatch) path(p string) bool {
	base, dir := path.Base(p), path.Dir(p)
	if len(m.Names)+len(m.Prefixes)+len(m.Suffixes) > 0 && !contains(m.Names, base) &&
		!hasAny(base, m.Prefixes, strings.HasPrefix) && !hasAny(base, m.Suffixes, strings.HasSuffix) {
		return false
	}
	if len(m.Exts) > 0 && !contains(m.Exts, path.Ext(base)) {
		return false
	}
	if hasAny(base, m.Except, strings.HasSuffix) {
		return false
	}
	below := func(d string) bool { return strings.Contains("/"+dir+"/", "/"+d+"/") }
	if slices.ContainsFunc(m.Outside, below) {
		return false
	}
	if len(m.Dirs)+len(m.Under) == 0 || slices.ContainsFunc(m.Dirs, below) {
		return true
	}
	for _, u := range m.Under {
		if strings.HasPrefix(p, u+"/") {
			return true
		}
	}
	return false
}

// MatchesDoc reports whether a document is one the rule applies to (every document when the rule names no kind):
// member reads a scalar top-level member of the document.
func (r *DocRule) MatchesDoc(member func(name string) (string, bool)) bool {
	if len(r.Match.Kinds) == 0 {
		return true
	}
	for _, k := range r.Match.Kinds {
		group, okg := member(k.GroupField)
		kind, okk := member(k.KindField)
		if okg && okk && k.Kind == kind && (k.Group == group || strings.HasSuffix(k.Group, "/") && strings.HasPrefix(group, k.Group)) {
			return true
		}
	}
	return false
}

func hasAny(s string, xs []string, f func(string, string) bool) bool {
	for _, x := range xs {
		if f(s, x) {
			return true
		}
	}
	return false
}

// Docs returns the document-kind rules of the format named, in catalogue order, and their digest (a unit reading a
// file of the format keys on every rule of it: a change to any re-reads its files).
func (c *Catalog) Docs(format string) ([]*DocRule, model.KeyHash) {
	return c.docs[format], c.docKeys[format]
}

// addDocs numbers and checks a package's document-kind rules from rule number next.
func (c *Catalog) addDocs(p *Package, next uint32) error {
	var errs []error
	if p.Runner != nil {
		errs = append(errs, p.Runner.validate())
	}
	if q := p.Publishes; q != nil {
		for i := range q.Commands {
			errs = append(errs, q.Commands[i].validate())
		}
		for i := range q.Actions {
			errs = append(errs, q.Actions[i].validate())
		}
	}
	for i := range p.Actions {
		errs = append(errs, p.Actions[i].validate())
	}
	for i := range p.Docs {
		r := &p.Docs[i]
		r.rule, r.pkg = next+uint32(i), p
		if err := r.validate(); err != nil {
			errs = append(errs, fmt.Errorf("%s document-kind rule %d: %w", p.Name, i, err))
			continue
		}
		d, err := contentDigest(struct {
			Pkg model.FrameworkID
			DocRule
		}{p.ID, *r})
		if err != nil {
			return fmt.Errorf("document-kind rule %d of %s: %w", i, p.Name, err)
		}
		r.digest = d
		c.docs[r.Format] = append(c.docs[r.Format], r)
	}
	return errors.Join(errs...)
}

// docKeysOf digests each format's rules by content (never by position).
func (c *Catalog) docKeysOf() {
	c.docKeys = map[string]model.KeyHash{}
	options := fmt.Sprintf("%+v", c.CommandOptions()) // a command of a build's step is stored without what they give
	for f, rs := range c.docs {
		ds := make([]string, len(rs))
		for i, r := range rs {
			ds[i] = string(r.digest[:])
		}
		sort.Strings(ds)
		var d model.KeyHash
		for _, x := range ds {
			d = Key(string(d[:]) + x)
		}
		d = Key(string(d[:]) + options)
		c.docKeys[f] = d
		c.byKey[Key("docs:"+f)] = d
	}
}

// CommandOptions are the options a command gives a secret by, of every package, in the catalogue's order.
func (c *Catalog) CommandOptions() withheld.Options {
	var out withheld.Options
	for _, p := range c.pkgs {
		out = append(out, p.Options...)
	}
	return out
}

// CommandRules are the rules of the commands a build step runs, of every document-kind rule, in the catalogue's order.
func (c *Catalog) CommandRules() []CommandRule {
	var out []CommandRule
	for _, p := range c.pkgs {
		for i := range p.Docs {
			for j := range p.Docs[i].Entries {
				out = append(out, p.Docs[i].Entries[j].Commands...)
			}
		}
	}
	return out
}
