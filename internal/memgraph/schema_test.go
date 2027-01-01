package memgraph

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestWrittenQueriesPassTheSchema decodes every file under queries/ and checks every query against the schema: each passes.
func TestWrittenQueriesPassTheSchema(t *testing.T) {
	t.Parallel()
	qs, err := Queries()
	require.NoError(t, err)
	var names []string
	for n := range qs.Descs {
		names = append(names, n)
	}
	sort.Strings(names)
	require.Equal(t, []string{"advisories", "advisory-reachable", "allocation-origins", "callee-values", "callees", "caller-tests", "callers", "calls", "chan-origins", "claimed-by", "collection-fields", "conditions", "could-arrive", "endpoint-calls", "endpoint-origins", "endpoint-parts", "guarded", "guards", "held-locks", "input-ends", "invokes", "library-barrier-reach", "library-cut-origins", "library-origins", "literal-origins", "object", "open-origins", "origins", "origins-control", "parts", "reach", "reach-control", "reach-tested", "reach-tested-own", "reachable", "readers", "recovered", "result-used", "returned", "router-values", "routes", "store-collections", "store-reach", "store-readers", "store-refs", "store-transactions", "store-writers", "summary-origins", "sync-events", "transitive-callers", "unmapped-calls", "uses", "value-calls", "wait-limits", "wait-unlimited", "writers"}, names)
	require.Contains(t, qs.Subs, "callee-query")
}

// TestWrongQueriesFail adds each deliberately wrong query of testdata/wrong-queries to the written ones: decoding
// or the schema check must fail with the error its "wrong" key states (one file per rule S1–S10).
func TestWrongQueriesFail(t *testing.T) {
	t.Parallel()
	base, err := embeddedQueryFiles()
	require.NoError(t, err)
	paths, err := filepath.Glob("testdata/wrong-queries/*.json")
	require.NoError(t, err)
	rules := map[string]bool{}
	for _, p := range paths {
		t.Run(filepath.Base(p), func(t *testing.T) {
			b, err := os.ReadFile(p)
			require.NoError(t, err)
			var m map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(b, &m))
			var wrong string
			require.NoError(t, json.Unmarshal(m["wrong"], &wrong), "a wrong query states its error under \"wrong\"")
			delete(m, "wrong")
			var name string
			require.NoError(t, json.Unmarshal(m["name"], &name))
			body, err := json.Marshal(m)
			require.NoError(t, err)
			files := map[string][]byte{}
			for k, v := range base {
				files[k] = v
			}
			files[name] = body
			qs, err := DecodeQueries(files)
			if err == nil {
				err = qs.Check()
			}
			require.Error(t, err, "the wrong query passes")
			require.Contains(t, err.Error(), wrong)
			rules[strings.SplitN(filepath.Base(p), "-", 2)[0]] = true
		})
	}
	for _, r := range []string{"s1", "s2", "s3", "s4", "s5", "s6", "s7", "s8", "s9", "s10", "s11"} {
		require.True(t, rules[r], "no wrong query for %s", r)
	}
}

// modelRecords are the struct records model/REFERENCE.md lists under "Records and other types" (the generated
// reference, held to the model by modelgen -check).
func modelRecords(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile("../model/REFERENCE.md")
	require.NoError(t, err)
	s := string(b)
	i := strings.Index(s, "\n## Records and other types\n")
	require.GreaterOrEqual(t, i, 0, "REFERENCE.md has no records section")
	s = s[i+1:]
	if j := strings.Index(s[3:], "\n## "); j >= 0 {
		s = s[:j+3]
	}
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if name, rest, ok := strings.Cut(strings.TrimPrefix(l, "### "), " ("); ok && strings.HasPrefix(l, "### ") && strings.HasPrefix(rest, "struct") {
			out = append(out, name)
		}
	}
	return out
}

// TestRecordHoldingTable is S11: the holding table covers the model's record list exactly, and every held row's
// names are named by a written query; a record the table does not list fails it.
func TestRecordHoldingTable(t *testing.T) {
	used := heldQueryNames(t)
	records := modelRecords(t)
	require.Len(t, records, 290) // what calls print: Prints; the interfaces whose values become another interface's: InterfaceTurns; what a library callee writes to state that outlives the call: LibrarySummaryStores; the programs that run a command of a script or a target: CommandRuns, CommandRunPlaces; what turns the features of the modules on, and the sets the builds of programs have: FeatureLinks, FeatureSets; the addresses programs declare of themselves: DeclaredAddresses; the programs the modules make: Programs; the builds that made the programs started: StartBuilds, StartBuildGaps; the library functions the repository's types give code outside: LibraryEntries; what a library callee asks before it returns or invokes an input: LibrarySummaryConditions, LibrarySummaryValues; the calls that run the tests of packages: TestRuns, TestPackages; the commands and scripts no program is followed through: StartUnfollowed; the settings commands change in files: SettingChanges, SettingReads, SettingBranches, SettingGaps; what steps run from outside and send out: Uses, UseSecrets, HeldSecrets, Publishes, PublishCredentials, PublishGaps; the images and containers commands build and start: ContainerCalls, ContainerFiles, ContainerSets, ContainerGaps; the chains commands open and talk to: ChainCalls, ChainGaps; the names libraries publish their declarations under: LinkPublished; what a language does where languages differ: Profile; how a module is built: BuildSettings, CompiledWith, PackageBuilds; the commands no program runs: CommandStarts; the scripts of the modules' manifests, where their configurations compile to and what their package managers are told: Scripts, Outputs, ManagerSettings; the functions programs start: StartRecord, StartHead, Starts, StartPlaces, StartGaps; the value flow: ValueFlowRecord, ValueFlowHead; the values a program discards by name: Discards; the operands whose code raises nothing into the function: AcrossNoUnwind; each field access's path: AcrossAccessPaths; what every normal exit runs past: ExitGuards; the values that are a body's own receiver: ReceiverOps; derive's per-body facts the load walked bodies for: LoopMembers, CleanupSteps, CleanupOpen, DeferBefore; the names a unit's modules export its callables under: ScanExportNames; DispatchLibraryHops removed (derive across applies a dispatch node's library candidates' rules at the call); the persisted-data run: PersistRecord, PersistHead, and the files' schema steps: SchemaSteps, SchemaConstraints and their specs; the network run's payload rows: NetworkPayloads; the concurrency events of ops: AcrossEvents; the closer record kept for older generations: CloserRecord, CloserHead; the calls whose callee's rule states it may panic: AcrossCalleePanics; the sync run (the closer run folded in): SyncRecord, SyncHead; a Store or File call's direction: EffectAccesses; the ops a macro wrote: Expansions; the keys a fallback node reads: FallbackReads; the enum names (EnumNames: code-side metadata); the advisories: AdvisoryRecord, AdvisoryHead, AdvisoryNames, AdvisoryTargets, AdvisoryReach; the library summaries at the calls: LibraryCallRecord, LibraryCallHead, LibrarySummaryFlows, LibrarySummaryWrites, LibrarySummaryCallbacks, LibrarySummaryCallbackArgs, LibrarySummaryCallbackResults, LibrarySummaryEffects, LibrarySummaryCalls, LibrarySummaryOpen, LibraryCallArgs; the demand list: Demand; the input read rows: InputReads; derive's recover covers: RecoverCovers; the network run: NetworkRecord, NetworkHead; the below run: BelowRecord, BelowHead; index-rebuild's 184 (callable values: AcrossResolve, AcrossFuncValues, ReachRecord, ReachHead; value classes: AcrossValueClasses; the graph index's eight record types retired (nothing read them); the wiring run: WiringRecord, WiringHead; the similarity layer: SimilarityRecord, SimilarityHead) and lang-final's eight (the Solidity declaration tables: Visibilities, StateEffects, Overrides, StorageSlots, StorageBases, UsingFor and their specs)
	require.NoError(t, checkHoldings(records, used))
	err := checkHoldings(append(append([]string{}, records...), "NewRecord"), used)
	require.ErrorContains(t, err, "S11: model record NewRecord has no row in the holding table")
	counts := map[holdState]int{}
	for _, r := range recordHoldings {
		counts[r.State]++
	}
	t.Logf("records: %d held, %d not held yet, %d reader-less", counts[held], counts[notHeldYet], counts[readerLess])
}

// heldQueryNames are the names the written queries use: memgraph/queries and the held facts' fixture finds
// (e2e/testdata/held/queries, steps 4.5–4.10), each set decoded and checked.
func heldQueryNames(t *testing.T) map[string]bool {
	t.Helper()
	qs, err := Queries()
	require.NoError(t, err)
	used := qs.queryNames()
	paths, err := filepath.Glob("testdata/held-queries/*.json")
	require.NoError(t, err)
	require.NotEmpty(t, paths)
	files := map[string][]byte{}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		require.NoError(t, err)
		files[strings.TrimSuffix(filepath.Base(p), ".json")] = b
	}
	held, err := DecodeQueries(files)
	require.NoError(t, err)
	require.NoError(t, held.Check())
	for n := range held.queryNames() {
		used[n] = true
	}
	return used
}

// TestHeldAttrUnknownValue is lane rule 1 for the held attributes: a stored enum value the model this reader is
// built with does not define fails the load, naming the attribute, the node and the value.
func TestHeldAttrUnknownValue(t *testing.T) {
	t.Parallel()
	gr := &Graph{Kinds: []Kind{KindValue, KindBlock}}
	pred := heldAttrs["pred"]
	require.NotNil(t, pred)
	unknown := uint32(len(model.PredKindValues()) + 1)
	require.False(t, pred.Valid(unknown))
	fake := &heldAttr{Name: "pred", Carriers: pred.Carriers, Valid: pred.Valid,
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			if gr.Kinds[n] == KindBlock {
				visit(unknown)
			}
		}}
	err := gr.checkAttrs(context.Background(), checkLimits(t, 1), []*heldAttr{fake})
	require.ErrorContains(t, err, fmt.Sprintf("node 1 (block) holds pred value %d", unknown))
	ok := &heldAttr{Name: "pred", Carriers: pred.Carriers, Valid: pred.Valid,
		Each: func(_ *Graph, _ uint32, visit func(uint32)) { visit(uint32(model.PredIsNil)) }}
	require.NoError(t, gr.checkAttrs(context.Background(), checkLimits(t, 1), []*heldAttr{ok}))
}

// checkLimits are limits of the given width for checkAttrs.
func checkLimits(t *testing.T, width int) *capacity.Limits {
	t.Helper()
	lim, err := capacity.Effective(1<<30, width)
	require.NoError(t, err)
	return lim
}

// TestCheckAttrsWidthIdentical: checkAttrs over node ranges at any width names what one pass over the nodes names:
// the first attribute (in the order given) at its first bad node, wherever the ranges split the nodes. Two
// attributes are bad on several nodes each; every width from 1 to past the node count gives the same error.
func TestCheckAttrsWidthIdentical(t *testing.T) {
	t.Parallel()
	pred := heldAttrs["pred"]
	require.NotNil(t, pred)
	unknown := uint32(len(model.PredKindValues()) + 1)
	kinds := make([]Kind, 97)
	for i := range kinds {
		kinds[i] = KindBlock
	}
	gr := &Graph{Kinds: kinds}
	badAt := func(name string, nodes ...uint32) *heldAttr {
		return &heldAttr{Name: name, Carriers: pred.Carriers, Valid: pred.Valid,
			Each: func(_ *Graph, n uint32, visit func(uint32)) {
				for _, b := range nodes {
					if n == b {
						visit(unknown)
						return
					}
				}
				visit(uint32(model.PredIsNil))
			}}
	}
	as := []*heldAttr{badAt("first", 90, 61, 40), badAt("second", 3, 77)}
	want := fmt.Sprintf("node 40 (block) holds first value %d", unknown)
	for _, width := range []int{1, 2, 3, 7, 16, 96, 97, 200} {
		err := gr.checkAttrs(context.Background(), checkLimits(t, width), as)
		require.ErrorContains(t, err, want, "width %d", width)
	}
}

// TestCheckAttrsCancelledAndPanic: a cancelled check returns the context's error; a panic in an attribute's read is
// a returned error, not a crash.
func TestCheckAttrsCancelledAndPanic(t *testing.T) {
	t.Parallel()
	pred := heldAttrs["pred"]
	gr := &Graph{Kinds: []Kind{KindBlock, KindBlock, KindBlock, KindBlock}}
	ok := &heldAttr{Name: "pred", Carriers: pred.Carriers, Valid: pred.Valid,
		Each: func(_ *Graph, _ uint32, visit func(uint32)) { visit(uint32(model.PredIsNil)) }}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := gr.checkAttrs(ctx, checkLimits(t, 2), []*heldAttr{ok})
	require.ErrorIs(t, err, context.Canceled)

	boom := &heldAttr{Name: "pred", Carriers: pred.Carriers, Valid: pred.Valid,
		Each: func(*Graph, uint32, func(uint32)) { panic("read") }}
	err = gr.checkAttrs(context.Background(), checkLimits(t, 2), []*heldAttr{boom})
	var pe *capacity.PanicError
	require.True(t, errors.As(err, &pe), "the panic is returned: %v", err)
}

// TestHeldOpSubNamesDisjoint: opSub names OperatorKind and ConvertKind values in one vocabulary, so no name may be
// both (a model change adding one would make a query's name ambiguous).
func TestHeldOpSubNamesDisjoint(t *testing.T) {
	t.Parallel()
	ops := enumVocab(model.OperatorKindValues())()
	for n := range enumVocab(model.ConvertKindValues())() {
		_, both := ops[n]
		require.False(t, both, "%s names an operator and a conversion", n)
	}
	require.Len(t, opSubVocab(), len(model.OperatorKindValues())+len(model.ConvertKindValues()))
}

// TestFlowQuestionsStateTheirFlow: every written query that is an origins or reach question either states its flow in
// its file (a barrier, sinks by end name, or all) or is one of these, which an asker states it for (query.Flow: the
// reader refuses one asked with none). A new origins or reach query that states nothing joins this list: a visible
// diff a reviewer accepts or sends back with its barrier or sinks.
func TestFlowQuestionsStateTheirFlow(t *testing.T) {
	t.Parallel()
	qs, err := Queries()
	require.NoError(t, err)
	var asked []string
	for n, d := range qs.Descs {
		if d.flowQuestion() && !d.statesFlow() {
			asked = append(asked, n)
		}
	}
	sort.Strings(asked)
	require.Equal(t, []string{"callee-values", "chan-origins", "claimed-by", "endpoint-origins", "object", "origins", "origins-control", "reach",
		"reach-control", "reach-tested", "router-values", "summary-origins", "value-calls", "wait-limits", "wait-unlimited"}, asked)
}
