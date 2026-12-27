package link

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// callableFact is what the aggregate portion needs of one callable's declaration.
type callableFact struct {
	file   uint32 // file ordinal in the unit
	kind   model.CallableKind
	params uint32 // parameters its signature declares (a receiver is not one)
	role   model.CallableRole
	// parent is the callable a closure is declared inside (its declaration's Parent); zero for any other callable
	parent model.KeyHash
}

// fileImport is one import declaration: the file (its ordinal in the unit) and the package path it imports.
type fileImport struct {
	file uint32
	path string
}

// aggregateFacts are what the aggregate portion reads of the unit's mapped parts: copied out while they are mapped,
// since the portion is built after they are released.
type aggregateFacts struct {
	callables map[model.KeyHash]callableFact
	imports   []fileImport // in (file, path) order, each once
}

// aggregateFactsOf reads the facts of the unit's bodies and file fragments.
func aggregateFactsOf(fns []*fn, parts []*partView) *aggregateFacts {
	a := &aggregateFacts{callables: make(map[model.KeyHash]callableFact, len(fns))}
	for _, f := range fns {
		var params uint32
		if t := f.frag.Decls.Type[f.decl]; t != model.NoType && int(t) < len(f.frag.Types.Kind) && f.frag.Types.Kind[t] == model.TypeFunc {
			sp := f.frag.Types.Members[t]
			for m := sp.Off; m < sp.Off+sp.N; m++ {
				if f.frag.TypeMembers.Kind[m] == model.MemberParam {
					params++
				}
			}
		}
		role := model.RoleNone
		if int(f.row) < len(f.frag.Callables.Role) {
			role = f.frag.Callables.Role[f.row]
		}
		var parent model.KeyHash
		if f.kind == model.CallableClosure {
			if p := f.frag.Decls.Parent[f.decl]; p != model.NoDecl && int(p) < len(f.frag.Decls.Key) && f.frag.Decls.Kind[p] == model.DeclCallable {
				parent = f.frag.Decls.Key[p]
			}
		}
		a.callables[f.key] = callableFact{file: f.file, kind: f.kind, params: params, role: role, parent: parent}
	}
	seen := map[fileImport]bool{}
	for _, pv := range parts {
		for fo, fr := range pv.files {
			tab := fileTables(fr)
			for i, k := range fr.Decls.Kind {
				if k != model.DeclImport {
					continue
				}
				im := fileImport{file: fo, path: tab.sym(fr.Decls.Target[i]).pkg}
				if im.path != "" && !seen[im] {
					seen[im] = true
					a.imports = append(a.imports, im)
				}
			}
		}
	}
	sort.Slice(a.imports, func(i, j int) bool {
		if a.imports[i].file != a.imports[j].file {
			return a.imports[i].file < a.imports[j].file
		}
		return a.imports[i].path < a.imports[j].path
	})
	return a
}
