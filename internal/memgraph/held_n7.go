package memgraph

import (
	"encoding/hex"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The held attributes of position, containment and the stored metrics (each a column the load already holds, read
// as stored; no program fact is computed):
//   - on a file node: path (a prefix, the scope's form), language (the name of the file row's language or format,
//     from the generation's language table; none when nothing claims the file), fileClass (held_n5.go), lines and
//     nonBlank, skip (why it is not indexed, or Indexed), digest (the hex SHA-256 of its content, as the file table
//     stores it) and package (the import path of the unit publishing it; none for a file no unit publishes);
//   - on a unit node: package (its import path) and language (the unit row's);
//   - on a module node: moduleName, ecosystem, version (none when no version is stated) and moduleKind;
//   - on a repository callable: stableKey (the hex KeyHash of its declaration's StableKey, the call layer's key: its
//     identity across generations);
//   - on a repository callable with a body: line (its first source line), lines (DerivedHead.Lines) and endLine
//     (line + DerivedHead.Lines − 1),
//     cyclomatic and nesting (DerivedHead), params and fanOut (FunctionMetrics), file (its file's path, exact) and
//     path (a prefix), language (its file row's), package (its unit's import path; any repository callable),
//     outside (CallableOutside: code outside the repository can name it), testReached (a test's calls reach it: the
//     call layer's Reached test bit, no test edge meaning not reached) and untestedConfident (no test reaches it and
//     its caller set is closed);
//   - on a value: file and path (its callable's file), line (decoded from its op's site and its file's line starts
//     when the predicate is tested, by the question's run: no line table is held), paramPos (an OpParam's position;
//     a receiver has none).
//
// A metric whose stored row is absent (the callable's derived facts, the unit's aggregate portion) is not known: a
// predicate on it is undecided there, an absent break, never a zero.
const reachedAttr = "reached"

// yesNo names a two-valued held attribute's values.
var yesNo = func() map[string]uint32 { return map[string]uint32{"yes": 1, "no": 2} }

func yesNoValid(v uint32) bool { return v == 1 || v == 2 }

func yesNoOf(b bool) uint32 {
	if b {
		return 1
	}
	return 2
}

func init() {
	fn := func(gr *Graph, n uint32) bool { return gr.Kinds[n] == KindCallable && gr.Fn(n) }
	head := func(gr *Graph, n uint32) (model.DerivedHead, bool) {
		if !fn(gr, n) || gr.fns[n].d.Head.Status != model.DeriveComplete {
			return model.DerivedHead{}, false
		}
		return gr.fns[n].d.Head, true
	}
	headUnknown := func(gr *Graph, n uint32) model.Reason {
		if fn(gr, n) && gr.fns[n].d.Head.Status != model.DeriveComplete {
			return absentOr(gr.fns[n].d.Head.Reason)
		}
		return model.ReasonInvalid
	}
	metric := func(col func(*model.FunctionMetrics) []uint32) func(gr *Graph, n uint32) (uint32, bool) {
		return func(gr *Graph, n uint32) (uint32, bool) {
			p, i, ok := gr.aggRow(n)
			if !ok || int(i) >= len(col(&p.Metrics)) {
				return 0, false
			}
			return col(&p.Metrics)[i], true
		}
	}
	registerAttrs(
		// a node of a callable's range holds its callable's path (owner_attrs.go)
		&heldAttr{Name: "path", Carriers: kinds(KindFile, KindCallable, KindDecl), FromOwner: ownedK, Prefix: true, Key: func(gr *Graph, n uint32) (string, bool) {
			if p, ok := gr.pathOf(n); ok && gr.Kinds[n] != KindValue {
				return p, true
			}
			return "", false
		}},
		&heldAttr{Name: "file", Carriers: kinds(KindCallable, KindValue), Has: hasFile, Key: func(gr *Graph, n uint32) (string, bool) {
			if p, ok := gr.pathOf(n); ok && gr.Kinds[n] != KindFile && gr.Kinds[n] != KindDecl { // a file node's own path, and a declaration's, is its path attribute
				return p, true
			}
			return "", false
		}},
		&heldAttr{Name: "language", Carriers: kinds(KindFile, KindUnit, KindCallable, KindValue, KindBlock, KindPred), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if l, ok := gr.languageOf(n); ok {
				if name, ok := gr.langNames[l]; ok { // a file no language or format claims has none
					visit(name)
				}
			}
		}},
		&heldAttr{Name: "lines", Carriers: kinds(KindFile, KindCallable), Has: countedOrFn(fn), Unknown: headUnknown,
			Num: func(gr *Graph, n uint32) (uint32, bool) {
				switch gr.Kinds[n] {
				case KindFile:
					return gr.g.Manifest.Files.Lines[n-gr.fileBase], unitCounted(gr, n)
				case KindCallable:
					h, ok := head(gr, n)
					return h.Lines, ok
				}
				return 0, false
			}},
		&heldAttr{Name: "digest", Carriers: kinds(KindFile), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if gr.Kinds[n] == KindFile {
				// a file that was not read has no digest: the manifest's row holds the zero digest for it
				if c := gr.g.Manifest.Files.Content[n-gr.fileBase]; c != (model.Hash{}) {
					visit(hex.EncodeToString(c[:]))
				}
			}
		}},
		&heldAttr{Name: "nonBlank", Carriers: kinds(KindFile), Has: unitCounted, Num: func(gr *Graph, n uint32) (uint32, bool) {
			if !unitCounted(gr, n) {
				return 0, false
			}
			return gr.g.Manifest.Files.NonBlank[n-gr.fileBase], true
		}},
		&heldAttr{Name: "skip", Carriers: kinds(KindFile), Vocab: enumVocab(model.FileSkipValues()),
			Valid: func(v uint32) bool { return model.FileSkip(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if gr.Kinds[n] == KindFile {
					visit(uint32(gr.g.Manifest.Files.Skip[n-gr.fileBase]))
				}
			}},
		&heldAttr{Name: "package", Carriers: kinds(KindUnit, KindCallable, KindFile), Keys: func(gr *Graph, n uint32, visit func(string)) {
			switch gr.Kinds[n] {
			case KindUnit:
				visit(gr.unitPaths[n-gr.unitBase])
			case KindCallable:
				if u := gr.cl.Nodes.Unit[n]; u != model.NoIndex {
					visit(gr.unitPaths[u])
				}
			case KindFile:
				if u := gr.g.Manifest.Files.Unit[n-gr.fileBase]; u != model.NoIndex { // a file no unit publishes has none
					visit(gr.unitPaths[u])
				}
			}
		}},
		&heldAttr{Name: "stableKey", Carriers: kinds(KindCallable), Has: repoCallable, Keys: func(gr *Graph, n uint32, visit func(string)) {
			if repoCallable(gr, n) {
				visit(hex.EncodeToString(gr.cl.Nodes.Key[n][:]))
			}
		}},
		&heldAttr{Name: "moduleName", Carriers: kinds(KindModule), Keys: moduleString(func(m *model.Modules) []model.StrIx { return m.Name })},
		&heldAttr{Name: "ecosystem", Carriers: kinds(KindModule), Keys: moduleString(func(m *model.Modules) []model.StrIx { return m.Ecosystem })},
		&heldAttr{Name: "version", Carriers: kinds(KindModule), Keys: moduleString(func(m *model.Modules) []model.StrIx { return m.Version })},
		&heldAttr{Name: "moduleKind", Carriers: kinds(KindModule), Vocab: enumVocab(model.ModuleKindValues()),
			Valid: func(v uint32) bool { return model.ModuleKind(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if gr.Kinds[n] == KindModule {
					visit(uint32(gr.g.Manifest.Modules.Kind[n-gr.moduleBase]))
				}
			}},
		// languageVersion and toolchain: what a repository module's manifest declares (Modules.LangVersion, Toolchain:
		// Go's go and toolchain directives, as written), on the module, on each unit of it and on each repository
		// callable of such a unit. Not known where the language package did not record them (no ModuleLangRecorded:
		// another language, a generation written before) or the unit names no module: a predicate breaks there,
		// never reads "no version". A module that states none has no value.
		&heldAttr{Name: "languageVersion", Carriers: kinds(KindModule, KindUnit, KindCallable), Has: hasModuleOf,
			Keys: moduleLang(func(m *model.Modules) []model.StrIx { return m.LangVersion }), Unknown: moduleLangUnknown},
		&heldAttr{Name: "toolchain", Carriers: kinds(KindModule, KindUnit, KindCallable), Has: hasModuleOf,
			Keys: moduleLang(func(m *model.Modules) []model.StrIx { return m.Toolchain }), Unknown: moduleLangUnknown},
		// languageRecorded: whether the two above are known on the node (yes), or say nothing (no)
		&heldAttr{Name: "languageRecorded", Carriers: kinds(KindModule, KindUnit, KindCallable), Vocab: yesNo, Valid: yesNoValid,
			Has: hasModuleOf, Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if hasModuleOf(gr, n) {
					visit(yesNoOf(moduleLangUnknown(gr, n) == model.ReasonInvalid))
				}
			}},
		&heldAttr{Name: "line", Carriers: kinds(KindCallable, KindValue), RunCarriers: kinds(KindValue), Has: hasLine,
			Num: func(gr *Graph, n uint32) (uint32, bool) {
				if !fn(gr, n) {
					return 0, false
				}
				return gr.fns[n].line, true
			},
			RunHolds: func(r *run, n uint32, p NumPred) bool { return r.valueLineHolds(n, p) }},
		&heldAttr{Name: "endLine", Carriers: kinds(KindCallable), Has: fn, Unknown: headUnknown, Num: func(gr *Graph, n uint32) (uint32, bool) {
			h, ok := head(gr, n)
			if !ok {
				return 0, false
			}
			return gr.fns[n].line + h.Lines - 1, true // Lines ≥ 1 on every complete head (structureColumns)
		}},
		&heldAttr{Name: "cyclomatic", Carriers: kinds(KindCallable), Has: fn, Unknown: headUnknown, Num: func(gr *Graph, n uint32) (uint32, bool) {
			h, ok := head(gr, n)
			return h.Cyclomatic, ok
		}},
		&heldAttr{Name: "nesting", Carriers: kinds(KindCallable), Has: fn, Unknown: headUnknown, Num: func(gr *Graph, n uint32) (uint32, bool) {
			h, ok := head(gr, n)
			return h.Nesting, ok
		}},
		&heldAttr{Name: "params", Carriers: kinds(KindCallable), Has: fn, Unknown: aggregateUnknown,
			Num: metric(func(m *model.FunctionMetrics) []uint32 { return m.Params })},
		&heldAttr{Name: "fanOut", Carriers: kinds(KindCallable), Has: fn, Unknown: aggregateUnknown,
			Num: metric(func(m *model.FunctionMetrics) []uint32 { return m.FanOut })},
		&heldAttr{Name: "outside", Carriers: kinds(KindCallable), Vocab: yesNo, Valid: yesNoValid, Has: repoCallable,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if repoCallable(gr, n) {
					visit(yesNoOf(gr.cl.Nodes.Flags[n]&model.CallableOutside != 0))
				}
			}},
		&heldAttr{Name: "testReached", Carriers: kinds(KindCallable), Vocab: yesNo, Valid: yesNoValid, Has: ran, Unknown: reachFailed,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if ran(gr, n) {
					visit(yesNoOf(gr.testReached(n)))
				}
			}},
		&heldAttr{Name: "untestedConfident", Carriers: kinds(KindCallable), Vocab: yesNo, Valid: yesNoValid, Has: ran, Unknown: reachFailed,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if ran(gr, n) {
					visit(yesNoOf(gr.testClosed(n)))
				}
			}},
		&heldAttr{Name: "reachedClosed", Carriers: kinds(KindCallable), Vocab: yesNo, Valid: yesNoValid, Has: ran, Unknown: reachFailed,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if ran(gr, n) {
					visit(yesNoOf(gr.reachClosed(n)))
				}
			}},
		// escapes: whether a trajectory of a value of the callable breaks (ReachRecord.Escapes: such a value could
		// arrive at a call that resolves no callee). Not known where the generation holds no reach
		// record: a question selecting by it breaks there (absent) and never reads "no value escapes".
		&heldAttr{Name: "escapes", Carriers: kinds(KindCallable), Vocab: yesNo, Valid: yesNoValid, Has: ran,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if ran(gr, n) {
					visit(yesNoOf(gr.reach.Escapes[n] != 0))
				}
			},
			Unknown: func(gr *Graph, n uint32) model.Reason {
				if gr.Kinds[n] == KindCallable && gr.Fn(n) && gr.reach == nil {
					return recordAbsent(gr.reachAbsent)
				}
				return model.ReasonInvalid
			}},
		&heldAttr{Name: "paramPos", Carriers: kinds(KindValue), Num: func(gr *Graph, n uint32) (uint32, bool) {
			if gr.Kinds[n] != KindValue || gr.Op[n] != model.OpParam {
				return 0, false
			}
			o := &gr.fns[gr.Owner[n]].b.Ops
			i := gr.Local(n)
			if model.ParamKind(o.Sub[i]) == model.ParamReceiver {
				return 0, false
			}
			return uint32(o.B[i]), true
		}},
	)
}

// absentOr is an absent row's stored reason; a row absent with none states the indexer's failure.
func absentOr(r model.Reason) model.Reason {
	if r == model.ReasonInvalid {
		return model.ReasonInternalFailure
	}
	return r
}

// recordAbsent is why a publication record the generation does not hold is not known: the run's failure reason it
// stores when the run failed at publication (r), else NotBuilt: the generation holds no record of it (written
// before the record, or never published), which is no failure of the indexer.
func recordAbsent(r model.Reason) model.Reason {
	if r == model.ReasonInvalid {
		return model.ReasonNotBuilt
	}
	return r
}

// aggregateUnknown is why a repository callable's FunctionMetrics row is not known: its unit's aggregate portion is
// absent.
func aggregateUnknown(gr *Graph, n uint32) model.Reason {
	if gr.Kinds[n] != KindCallable || !gr.Fn(n) {
		return model.ReasonInvalid
	}
	u := gr.cl.Nodes.Unit[n]
	if int(u) < len(gr.aggs) && gr.aggs[u] != nil {
		return model.ReasonInvalid
	}
	return absentOr(at(gr.g.Manifest.Units.AggregateAbsent, int(u)))
}

// unitCounted reports whether n is a file whose lines were counted: one a unit publishes. The manifest's row of a file
// no unit publishes (one no language claims, a module file) holds 0 lines and 0 non-blank lines for want of a
// count, which is no count of 0: the file shows neither attribute.
func unitCounted(gr *Graph, n uint32) bool {
	return gr.Kinds[n] == KindFile && gr.g.Manifest.Files.Unit[n-gr.fileBase] != model.NoIndex
}

// countedOrFn: a file whose lines were counted, and a callable fn holds.
func countedOrFn(fn func(gr *Graph, n uint32) bool) func(gr *Graph, n uint32) bool {
	return func(gr *Graph, n uint32) bool { return unitCounted(gr, n) || fn(gr, n) }
}

func repoCallable(gr *Graph, n uint32) bool {
	return gr.Kinds[n] == KindCallable && gr.cl.Nodes.Unit[n] != model.NoIndex
}

// hasFile: a callable with a body and every value has a file.
func hasFile(gr *Graph, n uint32) bool {
	return gr.Kinds[n] == KindValue || gr.Kinds[n] == KindCallable && gr.Fn(n)
}

// hasLine: a callable with a body and a value at an op have a line (a merge has none).
func hasLine(gr *Graph, n uint32) bool {
	switch gr.Kinds[n] {
	case KindCallable:
		return gr.Fn(n)
	case KindValue:
		return gr.Local(n) < uint32(len(gr.fns[gr.Owner[n]].b.Ops.Kind))
	}
	return false
}

// testReached reports whether a test's calls reach callable c (the reach run's test bit).
func (gr *Graph) testReached(c uint32) bool {
	return gr.reach != nil && int(c) < len(gr.reach.Reached) && gr.reach.Reached[c]&model.CallableTest != 0
}

// ran reports whether node n is a repository callable with a body the generation's reach run decided (a generation
// published before its reach run holds none: what reaches it is not known).
func ran(gr *Graph, n uint32) bool {
	return gr.Kinds[n] == KindCallable && gr.Fn(n) && gr.reach != nil && int(n) < len(gr.reach.Reached)
}

func moduleString(col func(*model.Modules) []model.StrIx) func(gr *Graph, n uint32, visit func(string)) {
	return func(gr *Graph, n uint32, visit func(string)) {
		if gr.Kinds[n] != KindModule {
			return
		}
		m := &gr.g.Manifest
		if s := col(&m.Modules)[n-gr.moduleBase]; s != model.NoStr {
			visit(m.Strings.At(s))
		}
	}
}

// moduleOf is the module row of a module node, of a unit node's repository module and of a repository callable's
// unit's (the unit table's Module column); false when the node names none.
func (gr *Graph) moduleOf(n uint32) (uint32, bool) {
	u := model.NoIndex
	switch gr.Kinds[n] {
	case KindModule:
		return n - gr.moduleBase, true
	case KindUnit:
		u = n - gr.unitBase
	case KindCallable:
		u = gr.cl.Nodes.Unit[n]
	}
	units := &gr.g.Manifest.Units
	if u == model.NoIndex || int(u) >= len(units.Module) || units.Module[u] == model.NoIndex ||
		int(units.Module[u]) >= len(gr.g.Manifest.Modules.Kind) {
		return 0, false
	}
	return units.Module[u], true
}

// hasModuleOf: a module node, a unit and a repository callable carry their module's language facts.
func hasModuleOf(gr *Graph, n uint32) bool {
	switch gr.Kinds[n] {
	case KindModule, KindUnit:
		return true
	case KindCallable:
		return repoCallable(gr, n)
	}
	return false
}

// moduleLangUnknown is why a node's module language facts are not known: it names no module, or its module's row
// does not record them (NotBuilt).
func moduleLangUnknown(gr *Graph, n uint32) model.Reason {
	if !hasModuleOf(gr, n) {
		return model.ReasonInvalid
	}
	m, ok := gr.moduleOf(n)
	if !ok || gr.g.Manifest.Modules.Flags[m]&model.ModuleLangRecorded == 0 {
		return model.ReasonNotBuilt
	}
	return model.ReasonInvalid
}

// moduleLang visits a node's module's recorded language fact of column col (nothing when not recorded or none
// stated).
func moduleLang(col func(*model.Modules) []model.StrIx) func(gr *Graph, n uint32, visit func(string)) {
	return func(gr *Graph, n uint32, visit func(string)) {
		if !hasModuleOf(gr, n) {
			return
		}
		m, ok := gr.moduleOf(n)
		mods := &gr.g.Manifest.Modules
		if !ok || mods.Flags[m]&model.ModuleLangRecorded == 0 || int(m) >= len(col(mods)) {
			return
		}
		if s := col(mods)[m]; s != model.NoStr {
			visit(gr.g.Manifest.Strings.At(s))
		}
	}
}

// pathOf is the file path of a file node, of a repository callable's file and of a value's callable's file.
func (gr *Graph) pathOf(n uint32) (string, bool) {
	switch gr.Kinds[n] {
	case KindFile:
		return gr.rowPath(n - gr.fileBase), true
	case KindCallable:
		if !gr.Fn(n) {
			return "", false
		}
		return gr.rowPath(gr.fns[n].fileNode - gr.fileBase), true
	case KindValue:
		return gr.pathOf(gr.Owner[n])
	case KindDecl:
		p, ok := gr.declPlaces[n]
		return p.file, ok
	}
	return "", false
}

// languageOf is the language id of a file row (0 when no language or format claims the file, as stored), of a unit
// row, and of a repository callable's file row.
func (gr *Graph) languageOf(n uint32) (model.LanguageID, bool) {
	switch gr.Kinds[n] {
	case KindFile:
		return gr.g.Manifest.Files.Lang[n-gr.fileBase], true
	case KindUnit:
		return model.LanguageID(gr.g.Manifest.Units.Lang[n-gr.unitBase]), true
	case KindCallable:
		if gr.Fn(n) {
			return gr.g.Manifest.Files.Lang[gr.fns[n].fileNode-gr.fileBase], true
		}
	case KindValue, KindBlock, KindPred: // a callable's local node is in its callable's language
		if c := gr.Owner[n]; c != model.NoIndex && gr.Kinds[c] == KindCallable {
			return gr.languageOf(c)
		}
	}
	return 0, false
}

// lineTable is a callable's file offset its body sites count from and its file's line starts (store.Origin).
type lineTable struct {
	origin uint32
	starts []uint32
}

// lineCol is the 1-based line and column of byte offset off in a file with line starts starts (store.Line's rule).
func lineCol(starts []uint32, off uint32) (line, col uint32) {
	i := sort.Search(len(starts), func(i int) bool { return starts[i] > off })
	if i == 0 {
		return 0, 0
	}
	return uint32(i), off - starts[i-1] + 1
}

// valueLines is callable c's line table, read once per question.
func (r *run) valueLines(c uint32) (*lineTable, error) {
	if t, ok := r.lines[c]; ok {
		return t, nil
	}
	t, err := r.gr.lineTableOf(r.ctx, c)
	if err != nil {
		return nil, err
	}
	if r.lines == nil {
		r.lines = map[uint32]*lineTable{}
	}
	r.lines[c] = t
	return t, nil
}

// valueLineHolds reports whether value n's op starts on a line in p: its callable's span first (no decoding when
// the span is outside p), then the op's site.
func (r *run) valueLineHolds(n uint32, p NumPred) bool {
	gr := r.gr
	c := gr.Owner[n]
	f := gr.fns[c]
	i := gr.Local(n)
	if i >= uint32(len(f.b.Ops.Kind)) {
		return false // a merge has no site
	}
	if f.d.Head.Status == model.DeriveComplete && (f.line > p.Hi || f.line+f.d.Head.Lines-1 < p.Lo) {
		return false
	}
	t, err := r.valueLines(c)
	if err != nil {
		r.fail(err)
		return false
	}
	line, _ := lineCol(t.starts, t.origin+f.b.Ops.Site[i].Start)
	return p.holds(line)
}
