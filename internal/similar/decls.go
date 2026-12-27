package similar

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// fragment is one file fragment with its declarations' children, by parent, in Order.
type fragment struct {
	f        *model.FileFragment
	children map[model.DeclIx][]model.DeclIx
}

func newFragment(f *model.FileFragment) *fragment {
	fr := &fragment{f: f, children: map[model.DeclIx][]model.DeclIx{}}
	ds := &f.Decls
	for i, p := range ds.Parent {
		if p != model.NoDecl {
			fr.children[p] = append(fr.children[p], model.DeclIx(i))
		}
	}
	for _, kids := range fr.children {
		sort.SliceStable(kids, func(a, b int) bool { return ds.Order[kids[a]] < ds.Order[kids[b]] })
	}
	return fr
}

// signature fills s from callable declaration d's rows: its name, visibility, receiver, its parameters' normalised
// types with their markers (... variadic or rest, ? optional), its result kinds (an async callable's: of the awaited
// type; a type guard or assertion: guard), and whether it is a factory (§4.2).
func (fr *fragment) signature(s *sig, d model.DeclIx, res Resolver) error {
	ds := &fr.f.Decls
	n := &normer{f: fr.f, own: map[string]int{}, owner: map[string]int{}, res: res, st: &normState{seen: map[aliasAt]bool{}}}
	s.name = n.str(ds.Name[d])
	s.exported = ds.Flags[d]&model.DeclExported != 0
	s.method = model.CallableKind(ds.Sub[d]) == model.CallableMethod
	var params, results []model.DeclIx
	recv := model.NoDecl
	for _, c := range fr.children[d] {
		switch ds.Kind[c] {
		case model.DeclTypeParam:
			n.own[n.str(ds.Name[c])] = int(ds.Order[c])
		case model.DeclParam:
			if model.ParamKind(ds.Sub[c]) == model.ParamReceiver {
				recv = c
				continue
			}
			if ds.Flags[c]&model.DeclSignatureOnly != 0 {
				continue // no position of the callable's type: the positional shape compared here has none of it
			}
			params = append(params, c)
		case model.DeclResult:
			results = append(results, c)
		case model.DeclInvalid, model.DeclImport, model.DeclTypeDecl, model.DeclField, model.DeclCallable, model.DeclVariable,
			model.DeclNamespace, model.DeclVariant, model.DeclBase:
		}
	}
	if s.method && recv != model.NoDecl {
		if n.unresolvedIn(ds.Type[recv], 0) {
			n.miss(model.ReasonMissingType)
		}
		if id, rparams, ok := n.receiver(ds.Type[recv]); ok {
			s.recv = id
			for i, p := range rparams {
				if p != "" {
					n.owner[p] = i
				}
			}
		}
	}
	if p := ds.Parent[d]; s.method && p != model.NoDecl && int(p) < len(ds.Kind) && ds.Kind[p] == model.DeclTypeDecl {
		for _, c := range fr.children[p] {
			if name := n.str(ds.Name[c]); ds.Kind[c] == model.DeclTypeParam {
				if _, set := n.owner[name]; !set {
					n.owner[name] = int(ds.Order[c])
				}
			}
		}
	}
	seen := map[string]bool{}
	for _, p := range params {
		var sl slot
		switch model.ParamKind(ds.Sub[p]) {
		case model.ParamVariadic, model.ParamRest:
			sl = append(sl, token{s: "..."})
		case model.ParamInvalid, model.ParamPositional, model.ParamReceiver, model.ParamOptional, model.ParamKeywordOnly,
			model.ParamKeywordRest:
		}
		sl = n.norm(ds.Type[p], sl)
		if model.ParamKind(ds.Sub[p]) == model.ParamOptional {
			sl = append(sl, token{s: "?"})
		}
		for _, t := range sl {
			if t.name && !seen[t.s] {
				seen[t.s] = true
				s.names = append(s.names, t.s)
			}
		}
		s.params = append(s.params, sl)
	}
	async := ds.Flags[d]&model.DeclAsync != 0
	for _, r := range results {
		switch model.ResultKind(ds.Sub[r]) {
		case model.ResultTypeGuard, model.ResultAssertion:
			s.results = append(s.results, "guard")
			continue
		case model.ResultInvalid, model.ResultUnnamed, model.ResultNamed:
		}
		t := ds.Type[r]
		if async {
			t = n.awaited(t)
		}
		if k := n.resultKind(t); k != "" {
			s.results = append(s.results, k)
		}
	}
	if s.method && s.recv != "" && len(params) > 0 && len(results) > 0 {
		id, _, ok := n.receiver(ds.Type[results[0]])
		s.factory = ok && id == s.recv
	}
	s.untyped, s.why = n.st.untyped, n.st.why
	return n.st.err
}
