package link

import (
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// linkedBodies writes the EdgeKLinked rows of the unit's declarations without a body that something binds
// (spec 7 S-1): per linker directive (AttributeLinkedBody: the language names the bound declaration's package and
// member) one row from the body-less declaration to each declaration that name resolves to — Exact when it is a
// repository declaration with a body; Open ReasonDeclarationWithoutBody when that has none either; Open
// ReasonRuntime when it is in the standard library (its code is the runtime's or the library's, not indexed); Open
// ReasonMissingDependency when its package is not in the checkout. A declaration a foreign file of the unit
// defines (AttributeForeignBody) has one row to itself, Open ReasonForeignCode: its code is not in a language the
// index reads. Rows are written in file and attribute order.
func (l *linker) linkedBodies(parts []*partView) {
	for pi, pv := range parts {
		var files []uint32
		for k := range pv.files {
			files = append(files, k)
		}
		sort.Slice(files, func(i, j int) bool { return files[i] < files[j] })
		for _, k := range files {
			fr := pv.files[k]
			d, a := &fr.Decls, &fr.Attributes
			for x, kind := range a.Kind {
				di := a.Target[x]
				if di == model.NoDecl || int(di) >= len(d.Key) || kind != model.AttributeLinkedBody && kind != model.AttributeForeignBody {
					continue
				}
				l.part = uint32(pi)
				src := model.FullRef{Unit: 0, Key: d.Key[di]}
				if kind == model.AttributeForeignBody {
					l.add(edge{kind: model.EdgeKLinked, src: src, dst: src, prov: open, reason: model.ReasonForeignCode})
					continue
				}
				if a.Key[x] == model.NoStr || a.Value[x] == model.NoStr {
					continue
				}
				s := sym{kind: model.SymFunction, pkg: fr.Strings.At(a.Key[x]), name: fr.Strings.At(a.Value[x])}
				if recv, name, method := strings.Cut(s.name, " "); method { // "T m": a method, as the language wrote it
					s.kind, s.recv, s.name = model.SymMethod, recv, name
				}
				for _, t := range l.lk.resolve(nil, s) {
					prov, reason := l.targetProv(t)
					switch {
					case !t.repo && l.cat != nil && l.cat.Standard(s.pkg):
						prov, reason = open, model.ReasonRuntime
					case !t.repo && t.ext.kind != model.LinkUnitFailed:
						prov, reason = open, model.ReasonMissingDependency
					}
					l.add(edge{kind: model.EdgeKLinked, src: src, dst: l.ref(t, 0), prov: prov, reason: reason})
				}
			}
		}
	}
}
