package store

import "github.com/corbulo-ai/scrinia/internal/model"

// runnerTests are the entry kinds the test runner calls: a callable an entry row of one of them names is a test
// entry (CallableTest) whether or not the language marks its declaration (a subtest's function, registered by the
// test that runs it).
var runnerTests = map[model.EntryKind]bool{model.EntryTest: true, model.EntryBenchmark: true, model.EntryFuzz: true, model.EntryExample: true}

// entryMarks marks the callables derive across's entry portions (the manifest's entry table) name as test-runner
// entries. The program's main, its initialisers and its exported callables keep link's marks: link decides them
// with what the entry table does not hold (an initialiser is an entry only when an entry loads its unit). A row
// without a callable (its handler is no one known function) marks nothing: the row itself is the entry and the
// handler is continued over hops. A row naming a callable with no node (in a unit whose link failed, or a key no
// published callable has) marks nothing and is counted: its callable's test mark is unknown, never "not a test",
// and the count is reported with the layer (pipeline's coverage line); the row stays in the entry table.
func (w *layerBuild) entryMarks() (unplaced int) {
	e := &w.g.Manifest.Entries
	for i, kind := range e.Entry {
		if !runnerTests[kind] || e.Callable[i] == (model.KeyHash{}) {
			continue
		}
		ns, ok := w.byKey[e.Callable[i]]
		if !ok {
			unplaced++
			continue
		}
		for _, n := range ns {
			w.flags[n] |= model.CallableTest
		}
	}
	return unplaced
}
