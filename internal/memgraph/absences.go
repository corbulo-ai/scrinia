package memgraph

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	irun "github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// The absences of a held generation: the nodes whose stored facts a run unit that failed alone left
// absent, read from the units' absent portions and the manifest's failure table (store.FailureTable).

// unitAbsence is one node whose stored facts are partly or wholly absent because a run unit failed alone, with the first failure's reason and every absent portion and failure named: a published unit (an absent
// portion of its rows, or a failure-table row naming it), a file (a failure-table row naming its path: a unit that
// failed before publishing, a file that does not parse), or the KindGeneration node (failures that name no unit and
// no file: generationAbsence).
type unitAbsence struct {
	node   uint32
	reason model.Reason
	detail string
	// files: for a unit absent only through failures that name their files (a file that did not translate), those
	// file rows: the unit's other files are whole, so only a read that could hold these files' facts is affected; for
	// a callable a failed function group left absent (groupAbsences), its file's row: no other file holds its facts
	files []uint32
	// bodies: a file whose every failure is a translate sub-unit's (store.FailedRows): its bodies' calls are unknown,
	// stored as no caller set's openness, so a question crossing units carries this absence (crossesUnits)
	bodies bool
	// places: for a file with places the parser did not understand (unparsedParts), the first and last line of each:
	// the rest of the file is read, and what is declared there is not known. nil for every other absence
	places [][2]uint32
	// declares: what those places name of the repository's is stated elsewhere, so they hide declarations alone
	declares bool
}

// gap is the absence as an answer states it, at its node.
func (a unitAbsence) gap() ResBreak {
	b := ResBreak{At: a.node, Kind: "absent", Reason: a.reason, Detail: a.detail, Paths: 1, Far: a.node, NoneStored: true}
	if !whole(a) {
		b.Kind = "not_modelled"
	}
	for _, p := range a.places {
		b.LinesLost += int(p[1]-p[0]) + 1
	}
	return b
}

// failedBodies keeps the absences of files whose bodies failed to translate alone (unitAbsence.bodies).
func failedBodies(a unitAbsence) bool { return a.bodies }

// crossesUnits reports whether a question follows a family of code edges that leaves one callable's body (calls,
// callers, arguments, results): it may meet the unknown calls of a body that failed to translate.
func crossesUnits(d *Desc) bool {
	for i := range d.Rules {
		if f := familyDecl(d.Rules[i].Fam); !f.UnitLocal && codeFamily(f) {
			return true
		}
	}
	return false
}

// unitlessFailures are the coverage counters of failed sub-units whose outputs no unit, file or failure-table row
// names: a function group of derive across (its bodies' across facts are Absent, counted by reason). The count is
// all the generation stores of it.
var unitlessFailures = []irun.Counter{irun.CountAcrossGroupsFailed}

// failureText is a failure-table row as a break's detail prints it: the step, the run unit, the stored class and
// reason, and the message.
func failureText(f store.FailureRow) string {
	return fmt.Sprintf("%s unit %s failed: %v %v: %s", strings.ToLower(f.Stage.String()), f.Unit, f.Class, f.Reason, f.Message)
}

// absences are the generation's absent nodes: its published units in unit order, then its files in file-row order,
// then the generation's node (generationAbsence). A failure-table row naming units joins each unit's absence; a row
// naming files is an absence at every file row of each path (a path several units' configurations own is one row
// per unit: the failed unit's facts of it are missing whichever row is read).
func (gr *Graph) absences() ([]unitAbsence, error) {
	m := &gr.g.Manifest
	t := &m.Units
	failures, err := gr.g.Failures()
	if err != nil {
		return nil, fmt.Errorf("memgraph: %w", err)
	}
	byUnit := map[uint32][]store.FailureRow{}
	byFile := map[uint32][]store.FailureRow{}
	var unitless []store.FailureRow
	paths := map[string][]uint32{} // a file path → its file rows
	for i := range m.Files.Path {
		p := m.Files.Strings.At(m.Files.Path[i])
		paths[p] = append(paths[p], uint32(i))
	}
	for _, f := range failures {
		for _, u := range f.Units {
			byUnit[u] = append(byUnit[u], f)
		}
		for _, p := range f.Files {
			rows, ok := paths[p]
			if !ok {
				return nil, fmt.Errorf("memgraph: the failure of %s names file %s, which no file row holds", f.Unit, p)
			}
			for _, r := range rows {
				byFile[r] = append(byFile[r], f)
			}
		}
		if len(f.Units) == 0 && len(f.Files) == 0 {
			unitless = append(unitless, f)
		}
	}
	var out []unitAbsence
	for u := range t.ImportPath {
		var what []string
		why := model.ReasonInvalid
		note := func(r model.Reason, portion string) {
			if r == model.ReasonInvalid {
				return
			}
			if why == model.ReasonInvalid {
				why = r
			}
			what = append(what, portion)
		}
		note(at(t.LinkAbsent, u), "link facts")
		note(at(t.CallAbsent, u), "call layer")
		note(at(t.NodesAbsent, u), "node portion")
		note(at(t.FieldSetsAbsent, u), "field accessor sets")
		note(at(t.AggregateAbsent, u), "aggregate portion")
		for p := t.PartFirst[u]; p < t.PartFirst[u]+t.PartCount[u]; p++ {
			note(at(m.Parts.DerivedAbsent, int(p)), fmt.Sprintf("derived facts of part %d", p-t.PartFirst[u]))
			note(at(m.Parts.AcrossAbsent, int(p)), fmt.Sprintf("across facts of part %d", p-t.PartFirst[u]))
		}
		detail := strings.Join(what, ", ")
		scoped := len(what) == 0 // only failures naming their files: the absence is theirs
		var files []uint32
		for _, f := range byUnit[uint32(u)] {
			if why == model.ReasonInvalid {
				why = f.Reason
			}
			detail = strings.TrimPrefix(detail+"; "+failureText(f), "; ")
			if len(f.Files) == 0 {
				scoped = false
			}
			for _, p := range f.Files {
				files = append(files, paths[p]...)
			}
		}
		if why != model.ReasonInvalid {
			lead := "absent: "
			if t.Origin[u] == model.CodeOriginLibrary {
				// a defect reading a held library's code (run.Spec.Library): the library unit is unresolved; its
				// declarations are read from its file fragments, the facts named here are not stored
				lead = "unresolved library unit " + m.Strings.At(t.ImportPath[u]) + ": absent: "
			}
			a := unitAbsence{node: gr.unitBase + uint32(u), reason: why, detail: lead + detail}
			if scoped {
				a.files = files
			}
			out = append(out, a)
		}
	}
	for r := range m.Files.Path {
		fs := byFile[uint32(r)]
		if len(fs) == 0 {
			continue
		}
		what := make([]string, len(fs))
		bodies := true
		for i, f := range fs {
			what[i] = failureText(f)
			bodies = bodies && f.Stage == model.StageTranslate
		}
		out = append(out, unitAbsence{node: gr.fileBase + uint32(r), reason: fs[0].Reason, detail: "absent: " + strings.Join(what, "; "),
			bodies: bodies})
	}
	groups, err := gr.groupAbsences()
	if err != nil {
		return nil, err
	}
	out = append(out, groups...)
	gen := gr.generationAbsence(unitless, len(groups) > 0)
	if gen != nil {
		out = append(out, *gen)
	}
	return out, nil
}

// generationAbsence is the failures that name no unit and no file, nil when there are none: every such failure-table
// row (a merge range, whose unit name names the structure and its key range; a node range),
// with its stored class and reason, and every non-zero coverage row of a unitless sub-unit counter, printed as
// stored. Its reason is the first row's; with none, a coverage row's reason prints in its detail and decides
// nothing, so it is the absent default, InternalFailure. A publication run that failed alone is no failure of the
// generation's: its absence is the answers' that read what its record builds (runAbsences).
func (gr *Graph) generationAbsence(rows []store.FailureRow, groupsNamed bool) *unitAbsence {
	m := &gr.g.Manifest
	a := unitAbsence{node: gr.genNode}
	var what []string
	for _, f := range rows {
		if a.reason == model.ReasonInvalid {
			a.reason = f.Reason
		}
		what = append(what, failureText(f))
	}
	c := &m.Coverage
	for i, st := range c.Stage {
		if c.N[i] == 0 {
			continue
		}
		label := m.Strings.At(c.Label[i])
		for _, f := range unitlessFailures {
			if f == irun.CountAcrossGroupsFailed && groupsNamed {
				continue // the failed groups' bodies are named at their callables (groupAbsences)
			}
			if _, ok := f.Counts(st, label); ok {
				what = append(what, fmt.Sprintf("%s (%d)", label, c.N[i]))
			}
		}
	}
	if len(what) == 0 {
		return nil
	}
	a.reason, a.detail = absentOr(a.reason), "absent: "+strings.Join(what, "; ")
	return &a
}

// runFamilies are, per publication run whose record a load joins, the families built from its record: an
// answer reading one of them while the record is Absent (the run failed alone at publication), or made without an
// input record (its Lacks), carries the run's absence, and no other answer does.
//   - reach: the creation-call rows and the control flow through the calls the record closes (reachjoin.go), the
//     dispatch decisions the call rows carry (carriesDecision), and the arguments and results of calls through
//     function values (indirect.go); a callable's caller set and its reach attributes read the record at the node
//     (callerSetOpen, reachFailed)
//   - below: the registrations and callback rows of its run summary (runs_held.go); what runs below a call is
//     read at the call (belowAt)
//   - wiring: the router, mount, handler, instance and wrapper rows (wiring_held.go, wiring_inst_held.go,
//     wiring_wraps.go)
//   - similarity: the class members (similarity.go)
//   - sync: the event objects, the locks held at accesses and at entries, and the queue points (sync_held.go)
//   - network: the match rows, the sending calls and the payload rows (network_held.go, payload_held.go)
//   - persist: the collections' fields, the store calls' collections, field uses, transactions and flows, and the
//     references between fields (persist_held.go)
var runFamilies = map[string]famSet{
	"reach": {FamCreationCall: true, FamCflowValueCall: true, FamCflowValueRet: true, FamCflowInline: true,
		graphaccess.FamCall: true, FamBinds: true, FamCflowCall: true, FamCflowRet: true, FamArg: true, FamRet: true},
	"below":      {FamRegistration: true, FamCallbackEntry: true, FamCallbackCall: true},
	"wiring":     {FamOnRouter: true, FamMountedBy: true, FamHandler: true, FamInstance: true, FamInstanceHandler: true, FamWrappedBy: true},
	"similarity": {FamMember: true},
	"sync":       {FamEvent: true, FamHeld: true, FamHeldEntry: true, FamQueuedEntry: true},
	"network":    {FamNetwork: true, FamNetworkSent: true, FamPayload: true},
	"persist": {FamCollField: true, FamStoreTouch: true, FamStoreUse: true, FamStoreRef: true, FamStoreFlow: true,
		FamStoreTx: true},
}

// runAttrs are, per publication run whose record a load joins, the held attributes read from its record: a question
// selecting by one of them while the record is Absent or lacks an input carries the run's absence (each also breaks
// at the node it is not known at: reachFailed, wiringFailed, the wiring and similarity attributes' own Unknown).
var runAttrs = map[string]map[string]bool{
	"reach": {reachedAttr: true, "reachedClosed": true, "testReached": true, "untestedConfident": true, "escapes": true,
		"tested": true, "entryReached": true, "testOnly": true},
	"wiring": {"router": true, "routerRoot": true, "chainOpen": true, "fullPath": true, "fullPathCompleteness": true,
		"instCompl": true, "instPath": true, "instMethod": true},
	"similarity": {"shape": true, "basis": true, "complete": true},
	"sync":       {"closer": true, "closerOpen": true, "eventOpen": true, "syncOpen": true},
	"network":    {"unmapped": true},
	"persist": {"collectionFlags": true, "fieldType": true, "fieldDefault": true, "fieldFlags": true, "allowed": true,
		"constraints": true, "schemaSteps": true, "persistName": true, "storeUnread": true, "storeImplied": true, "storeText": true,
		"storeOpen": true, "persistOpen": true},
}

// runKinds are, per publication run, the node kinds its record makes: a question naming one of them (its starts, a
// node predicate) while the record is Absent or lacks an input carries the run's absence: no other record holds them.
var runKinds = map[string]map[Kind]bool{
	"persist": {KindCollection: true, KindStoreField: true},
}

// runAbsence is a publication run whose record is Absent (the run failed alone at publication) or was made without
// an input record (its Lacks): reason is why, text what failed or what the record lacks.
type runAbsence struct {
	run    string
	reason model.Reason
	text   string
}

// runAbsences are the generation's publication runs whose records are Absent or lack an input record, in
// runFamilies' order of reading.
func (gr *Graph) runAbsences() []runAbsence {
	var out []runAbsence
	add := func(run string, why model.Reason, detail string) {
		if why != model.ReasonInvalid {
			out = append(out, runAbsence{run: run, reason: why, text: run + " run failed at publication: " + detail})
		}
	}
	lacks := func(run, input string, why model.Reason) {
		if why != model.ReasonInvalid {
			out = append(out, runAbsence{run: run, reason: why, text: fmt.Sprintf("%s run made without the %s record (%v)", run, input, why)})
		}
	}
	add("reach", gr.reachAbsent, gr.reachDetail)
	add("below", gr.below.absent, gr.below.detail)
	add("wiring", gr.wiring.absent, gr.wiring.detail)
	lacks("wiring", "reach", gr.wiring.lacks)
	add("similarity", gr.sim.absent, gr.sim.detail)
	add("sync", gr.closer.absent, gr.closer.detail)
	lacks("sync", "reach", gr.closer.lacks)
	add("network", gr.network.absent, gr.network.detail)
	input := "reach" // the network record lacks the wiring record when that is Absent, else the reach record (pipeline networkLacks)
	if gr.wiring.absent != model.ReasonInvalid {
		input = "wiring"
	}
	lacks("network", input, gr.network.lacks)
	add("persist", gr.persist.absent, gr.persist.detail)
	lacks("persist", "reach", gr.persist.lacks)
	return out
}

// runBreaks are the absent breaks of the publication runs whose records are Absent or lack an input, and build a
// family, an attribute or a node kind reads names: one per run, at the generation's node, naming the run, what failed
// or what it lacks, and what of reads it built.
func (gr *Graph) runBreaks(reads readSet) []ResBreak {
	var out []ResBreak
	for _, a := range gr.runAbsences() {
		var hit []string
		for f := range runFamilies[a.run] {
			if reads.fams[f] {
				hit = append(hit, f.String())
			}
		}
		for at := range runAttrs[a.run] {
			if reads.attrs[at] {
				hit = append(hit, at)
			}
		}
		for k := range runKinds[a.run] {
			if reads.kinds[k] {
				hit = append(hit, k.String()+" nodes")
			}
		}
		if len(hit) == 0 {
			continue
		}
		slices.Sort(hit)
		detail := fmt.Sprintf("absent: %s; its %s are not known", a.text, strings.Join(hit, ", "))
		out = append(out, ResBreak{At: gr.genNode, Kind: "absent", Reason: a.reason, Detail: detail, Paths: 1, Far: gr.genNode, NoneStored: true})
	}
	return out
}

// groupAbsences are the absences of the callables a derive across function group that failed alone left Absent: a callable whose derived facts are whole and whose across facts are Absent, at the callable's node,
// with the stored reason and the callable's name. The coverage row counts such groups; the stored bodies say which
// they are, so an answer's absent gap names the function and its place, not the generation and a count.
func (gr *Graph) groupAbsences() ([]unitAbsence, error) {
	var out []unitAbsence
	for c, f := range gr.fns {
		if f == nil || f.d == nil || f.x == nil || f.d.Head.Status != model.DeriveComplete || f.x.Head.Status == model.DeriveComplete {
			continue
		}
		// the load reads the callable's row for its name (absences run at load, outside any question)
		_, file, name, err := gr.callableNames(context.Background(), uint32(c))
		if err != nil {
			return nil, fmt.Errorf("memgraph: the callable of a failed across group: %w", err)
		}
		why := absentOr(f.x.Head.Reason)
		out = append(out, unitAbsence{node: uint32(c), reason: why, files: []uint32{f.fileNode - gr.fileBase},
			detail: fmt.Sprintf("absent: across facts of %s (%s): its function group failed (%s)", name, file, why)})
	}
	return out, nil
}

func at(rs []model.Reason, i int) model.Reason {
	if i < len(rs) {
		return rs[i]
	}
	return model.ReasonInvalid
}

// absentInScope keeps the absences a find whose start predicate is w can be missing facts of: an absent file or
// unit is out of scope only when none of its files satisfies w's place predicates, the attributes file nodes carry
// (fileClass, language, path) and the path names its place is given by (in: a directory: completeness
// is scoped to the question). A find over production code carries no failed test unit, and a find over a place no
// failed unit of another place. Any other absence is kept.
func (gr *Graph) absentInScope(w *NodePred) func(unitAbsence) bool {
	var place []*AttrPred
	for i := range w.Attrs {
		if w.Attrs[i].Attr.Carriers&kinds(KindFile) != 0 {
			place = append(place, &w.Attrs[i])
		}
	}
	paths := placeNames(w)
	if len(place) == 0 && len(paths) == 0 {
		return nil
	}
	t := &gr.g.Manifest.Files
	fits := func(row uint32) bool {
		if !pathsMatch(paths, t.Strings.At(t.Path[row])) {
			return false
		}
		for _, a := range place {
			if t.Class[row] == model.CodeClassInvalid && (a.Attr.Name == "fileClass" || a.Attr.Name == "ownCode") {
				continue // a file that was not read (unreadFiles): what kind of code it holds is not known
			}
			if ok, u := gr.evalAttr(a, gr.fileBase+row, nil); !ok || u != nil {
				return u != nil // not decided on the file: kept
			}
		}
		return true
	}
	return func(a unitAbsence) bool {
		switch gr.Kinds[a.node] {
		case KindFile:
			return fits(a.node - gr.fileBase)
		case KindCallable: // a failed function group's callable: its facts lie in its file
			for _, row := range a.files {
				if fits(row) {
					return true
				}
			}
			return a.files == nil
		case KindUnit:
			if a.files != nil {
				for _, row := range a.files {
					if fits(row) {
						return true
					}
				}
				return false
			}
			u := a.node - gr.unitBase
			for row := range t.Unit {
				if t.Unit[row] == u && fits(uint32(row)) {
					return true
				}
			}
			return false
		}
		return true
	}
}

// placeNames are w's name predicates on a node's file path (a place given as a directory: in:).
func placeNames(w *NodePred) []*NamePred {
	var out []*NamePred
	for i := range w.Names {
		if w.Names[i].Of == "path" {
			out = append(out, &w.Names[i])
		}
	}
	return out
}

// pathsMatch reports whether a file path satisfies every path name predicate.
func pathsMatch(names []*NamePred, path string) bool {
	for _, p := range names {
		if !p.matches(path) {
			return false
		}
	}
	return true
}

// dataOnly reports whether absence a can hold no code: every file it stands for is a data format's (a .env file, a
// SQL schema: store.LanguageTable.Format), whose unit publishes data entries and no callable, value or call. A
// generation that does not record which ids are formats knows of none: its absences may all hold code.
func (gr *Graph) dataOnly(a unitAbsence) bool {
	if gr.langFormat == nil {
		return false
	}
	t := &gr.g.Manifest.Files
	format := func(row uint32) bool { return int(row) < len(t.Lang) && gr.langFormat[t.Lang[row]] }
	switch gr.Kinds[a.node] {
	case KindFile:
		return format(a.node - gr.fileBase)
	case KindUnit:
		rows := a.files
		if rows == nil {
			u := a.node - gr.unitBase
			for r := range t.Unit {
				if t.Unit[r] == u {
					rows = append(rows, uint32(r))
				}
			}
		}
		if len(rows) == 0 {
			return false
		}
		for _, r := range rows {
			if !format(r) {
				return false
			}
		}
		return true
	}
	return false
}

// failedDataOnly reports whether failed unit f can hold no code: every file and every published unit it names is a data
// format's (dataOnly). One that names neither is a unit of the whole generation.
func (gr *Graph) failedDataOnly(f store.FailureRow) bool {
	for _, p := range f.Files {
		rows := gr.fileRows(p)
		if len(rows) == 0 || slices.ContainsFunc(rows, func(r uint32) bool { return !gr.dataOnly(unitAbsence{node: gr.fileBase + r}) }) {
			return false
		}
	}
	for _, u := range f.Units {
		if !gr.dataOnly(unitAbsence{node: gr.unitBase + u}) {
			return false
		}
	}
	return len(f.Files)+len(f.Units) > 0
}

// dataKinds are the node kinds a data format's unit can hold facts of, or an answer over data reads: the structure
// nodes (a file's own listing), persisted data (a SQL schema's collections and fields) and wiring (a configuration
// file's entries). Every other kind is code: no data format holds a node of it.
var dataKinds = kinds(KindFile, KindUnit, KindModule, KindGeneration, KindCollection, KindStoreField, KindWiring)

// codeFamily reports whether every edge of a family runs between code nodes (no dataKinds end): a data format's unit
// holds none of its edges.
func codeFamily(d famDecl) bool {
	if len(d.Pairs) == 0 {
		return false
	}
	for _, p := range d.Pairs {
		if dataKinds&kinds(p[0], p[1]) != 0 {
			return false
		}
	}
	return true
}

// codeFind reports whether a find's starts are code nodes only: it names kinds, none of them a dataKinds kind.
func codeFind(ks []Kind) bool {
	if len(ks) == 0 {
		return false
	}
	return dataKinds&kinds(ks...) == 0
}

// codeOnly keeps the absences an answer over code only can be missing facts of: none that is data only (dataOnly).
// The filter only narrows inner (nil: every absence).
func (gr *Graph) codeOnly(inner func(unitAbsence) bool) func(unitAbsence) bool {
	return func(a unitAbsence) bool {
		if gr.dataOnly(a) {
			return false
		}
		return inner == nil || inner(a)
	}
}
