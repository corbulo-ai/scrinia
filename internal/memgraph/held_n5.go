package memgraph

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// reachedBits name the entry kinds a callable's reach column holds (ReachRecord.Reached).
var reachedBits = map[string]uint32{"ByMain": uint32(model.CallableMain), "ByInit": uint32(model.CallableInit),
	"ByTest": uint32(model.CallableTest), "ByOutside": uint32(model.CallableOutside)}

func reachedMask() uint32 {
	var m uint32
	for _, b := range reachedBits {
		m |= b
	}
	return m
}

// The N5 held attributes, on callable nodes:
//   - fileClass: the class of the callable's file (the manifest's file table, the language's own rules); a file
//     node's own row's class; a node of a callable's range holds its callable's (owner_attrs.go);
//   - callableRole: what the test runner or runtime calls it as, read only through rolesOf (lane rule 2);
//   - callableKind: FunctionMetrics.Kind; deriveStatus: its derived facts' DerivedHead.Status;
//   - reached: the entry kinds whose calls reach it (CallLayerNodes.Reached bits).
//
// On value nodes: keyRead, the literal key a configuration read names (KeyReads, KeyStateLiteral). On declaration
// nodes: tagKey, the name a struct field's catalogue tag binds (TagKeys).
func init() {
	registerAttrs(
		&heldAttr{Name: "fileClass", Carriers: kinds(KindCallable, KindFile), FromOwner: ownedK, Vocab: enumVocab(model.CodeClassValues()),
			Valid: func(v uint32) bool { return model.CodeClass(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				switch gr.Kinds[n] {
				case KindCallable:
					if c, ok := gr.classOf[n]; ok {
						visit(uint32(c))
					}
				case KindFile:
					if c := gr.g.Manifest.Files.Class[n-gr.fileBase]; c != model.CodeClassInvalid { // a file no language claims has no class
						visit(uint32(c))
					}
				}
			}},
		&heldAttr{Name: "callableRole", Carriers: kinds(KindCallable), Vocab: enumVocab(model.CallableRoleValues()),
			Valid: func(v uint32) bool { return model.CallableRole(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				for _, r := range gr.rolesOf(n) {
					visit(uint32(r))
				}
			}},
		&heldAttr{Name: "callableKind", Carriers: kinds(KindCallable), Vocab: enumVocab(model.CallableKindValues()),
			Valid: func(v uint32) bool { return model.CallableKind(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if p, i, ok := gr.aggRow(n); ok && i < uint32(len(p.Metrics.Kind)) {
					visit(uint32(p.Metrics.Kind[i]))
				}
			}},
		&heldAttr{Name: "deriveStatus", Carriers: kinds(KindCallable), Vocab: enumVocab(model.DeriveStatusValues()),
			Valid: func(v uint32) bool { return model.DeriveStatus(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if gr.Kinds[n] == KindCallable && gr.Fn(n) && gr.fns[n].d != nil {
					visit(uint32(gr.fns[n].d.Head.Status))
				}
			}},
		// deriveReason: why a callable's derived facts are absent (its stored DerivedHead.Reason), held on a callable
		// whose facts are absent only: a break takes its reason from it (fromAttr).
		&heldAttr{Name: "deriveReason", Carriers: kinds(KindCallable), Vocab: enumVocab(model.ReasonValues()), Reasons: true,
			Valid: func(v uint32) bool { return model.Reason(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if gr.Kinds[n] == KindCallable && gr.Fn(n) && gr.fns[n].d != nil && gr.fns[n].d.Head.Status != model.DeriveComplete {
					visit(uint32(gr.fns[n].d.Head.Reason))
				}
			}},
		&heldAttr{Name: reachedAttr, Carriers: kinds(KindCallable), Bits: true, Unknown: reachFailed,
			Vocab: func() map[string]uint32 { return reachedBits },
			Valid: func(v uint32) bool { return v&^reachedMask() == 0 },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if gr.Kinds[n] == KindCallable && gr.reach != nil && int(n) < len(gr.reach.Reached) && gr.reach.Reached[n] != 0 {
					visit(uint32(gr.reach.Reached[n]))
				}
			}},
		&heldAttr{Name: "keyRead", Carriers: kinds(KindValue), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if gr.Kinds[n] == KindValue {
				for _, k := range gr.keyReads[n] {
					visit(k)
				}
			}
		}},
		&heldAttr{Name: "tagKey", Carriers: kinds(KindDecl), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if gr.Kinds[n] == KindDecl {
				for _, k := range gr.tagKeys[n] {
					visit(k)
				}
			}
		}},
	)
}

// rolesOf is THE accessor of a callable's role (lane rule 2: every role read of the reader goes through it, so the
// stored form decided on the indexer lane — today Callables.Role per file, read here from the aggregate's TestShapes
// rows — changes in one place). A callable the runner calls has its role; any other callable states none here: the
// file's Callables table, where RoleNone is stored, has no read outside store/ (Known gaps), so no role is guessed.
func (gr *Graph) rolesOf(n uint32) []model.CallableRole {
	if gr.Kinds[n] != KindCallable || !gr.Fn(n) {
		return nil
	}
	u := gr.cl.Nodes.Unit[n]
	if int(u) >= len(gr.aggs) || gr.aggs[u] == nil {
		return nil
	}
	gr.rolesOnce.Do(gr.holdRoles)
	out := slices.Clone(gr.testRoles[[2]uint32{u, gr.cl.Nodes.Row[n]}])
	if gr.rowWork != nil {
		gr.rowWork(1) // one map read
	}
	for _, role := range gr.entryRoles[gr.cl.Nodes.Key[n]] {
		if !slices.Contains(out, role) {
			out = append(out, role)
		}
	}
	return out
}

// holdRoles makes the role maps rolesOf reads, once per held graph: per (unit, callable row) its aggregate TestShapes
// rows' roles (a test file's other callables have rows with RoleNone, left out), in row order, and per callable key
// the runner roles of the entry table's registrations (a test framework's it or t.Run callback). One pass over each
// unit's TestShapes rows and the entry table.
func (gr *Graph) holdRoles() {
	gr.testRoles = map[[2]uint32][]model.CallableRole{}
	for u, p := range gr.aggs {
		if p == nil {
			continue
		}
		ts := &p.Tests
		if gr.rowWork != nil {
			gr.rowWork(len(ts.Callable))
		}
		for r, c := range ts.Callable {
			if ts.Role[r] != model.RoleNone {
				k := [2]uint32{uint32(u), c}
				gr.testRoles[k] = append(gr.testRoles[k], ts.Role[r])
			}
		}
	}
	e := &gr.g.Manifest.Entries
	gr.entryRoles = map[model.KeyHash][]model.CallableRole{}
	for i, kind := range e.Entry {
		if role, ok := entryRoles[kind]; ok && e.Callable[i] != (model.KeyHash{}) && !slices.Contains(gr.entryRoles[e.Callable[i]], role) {
			gr.entryRoles[e.Callable[i]] = append(gr.entryRoles[e.Callable[i]], role)
		}
	}
}

// entryRoles are the roles of the callables an entry of a test runner's kind names.
var entryRoles = map[model.EntryKind]model.CallableRole{model.EntryTest: model.RoleTestEntry, model.EntryBenchmark: model.RoleBenchmark,
	model.EntryFuzz: model.RoleFuzz, model.EntryExample: model.RoleExample}

// aggRow is repository callable n's unit aggregate portion and its row in the per-callable tables (unit-wide index).
func (gr *Graph) aggRow(n uint32) (*model.AggregatePortion, uint32, bool) {
	if gr.Kinds[n] != KindCallable || !gr.Fn(n) {
		return nil, 0, false
	}
	u := gr.cl.Nodes.Unit[n]
	if int(u) >= len(gr.aggs) || gr.aggs[u] == nil {
		return nil, 0, false
	}
	return gr.aggs[u], gr.cl.Nodes.Row[n], true
}

// holdUnitRows holds the per-node rows of unit u's aggregate portion: key reads on their read ops (each such read a
// configuration read, FlagConfigKey) and tag keys on their field declarations.
func (gr *Graph) holdUnitRows(u uint32, p *model.AggregatePortion) {
	kr := &p.KeyReads
	for r, s := range kr.State {
		if s != model.KeyStateLiteral || kr.Text[r] == model.NoStr {
			continue
		}
		if v, ok := gr.opNode(u, kr.Callable[r], kr.Op[r]); ok {
			gr.keyReads[v] = append(gr.keyReads[v], p.Strings.At(kr.Text[r]))
			// a read naming its variable by a literal key is a configuration read with a constant key, whatever
			// form it takes: a call a bind item names (os.Getenv, getenv) or a member read (process.env.X)
			gr.Flags[v] |= FlagConfigKey
		}
	}
	tk := &p.TagKeys
	recorded := len(tk.Default) == len(tk.Field)
	if len(tk.Field) > 0 && len(tk.Role) != len(tk.Field) {
		gr.tagRolesOpen = true
	}
	for r, f := range tk.Field {
		n, ok := gr.Decls[DeclKey{Unit: u, Key: f, Plane: KindDecl}]
		if ok && tk.Key[r] != model.NoStr && tk.TagRoleOf(r) == model.TagPrefix {
			gr.tagPrefixes[n] = append(gr.tagPrefixes[n], p.Strings.At(tk.Key[r]))
			continue
		}
		if ok && tk.Key[r] != model.NoStr {
			gr.tagKeys[n] = append(gr.tagKeys[n], p.Strings.At(tk.Key[r]))
			switch {
			case !recorded:
				gr.tagDefaultsOpen[n] = true
			case tk.Default[r] != model.NoStr:
				gr.tagDefaults[n] = append(gr.tagDefaults[n], p.Strings.At(tk.Default[r]))
			}
		}
	}
}
