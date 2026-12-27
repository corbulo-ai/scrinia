package golang

import (
	"path"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// generatedInput is the input a generated file was generated from: its path in the checkout, how it is known and
// whether the file is in the checkout. ok false: the file names no input and no naming rule gives one.
type generatedInput struct {
	path    string
	basis   model.Basis
	present bool
	ok      bool
}

// generatedSuffixes are the naming rules of generators whose output names its input: x.pb.go and x_grpc.pb.go are
// generated from x.proto beside them.
var generatedSuffixes = []struct{ out, in string }{{"_grpc.pb.go", ".proto"}, {".pb.go", ".proto"}}

// generatedFrom is the input of generated file fi. A header line "// source: <file>" names it (BasisSyntax): the
// file is looked for beside the generated file, then at that path from the checkout's root, then by its base name
// beside the generated file; when none is in the checkout the row names the path beside the generated file and is
// Open. A header naming none: a naming rule gives the input when that file is in the checkout (BasisConvention).
func (p *plan) generatedFrom(fi int) generatedInput { return p.generated[fi] }

// findGenerated looks up the input of every generated file once, when the plan is built: the keys and the
// translation of the units read the result (units run concurrently).
func (p *plan) findGenerated() {
	for fi := range p.files {
		if p.isGo(fi) && p.headers[fi].Generated {
			p.generated[fi] = p.lookupGenerated(fi)
		}
	}
}

func (p *plan) lookupGenerated(fi int) generatedInput {
	g := generatedInput{}
	h, f := p.headers[fi], p.files[fi]
	dir, base := path.Dir(f.Path), path.Base(f.Path)
	exists := func(name string) bool {
		if p.src == nil {
			return false
		}
		_, err := p.src.Read(name)
		return err == nil
	}
	switch {
	case !h.Generated:
	case h.Source != "":
		g = generatedInput{path: path.Join(dir, h.Source), basis: model.BasisSyntax, ok: true}
		for _, c := range []string{path.Join(dir, h.Source), path.Clean(h.Source), path.Join(dir, path.Base(h.Source))} {
			if exists(c) {
				g.path, g.present = c, true
				break
			}
		}
	default:
		for _, r := range generatedSuffixes {
			if stem, ok := strings.CutSuffix(base, r.out); ok {
				if c := path.Join(dir, stem+r.in); exists(c) {
					g = generatedInput{path: c, basis: model.BasisConvention, present: true, ok: true}
				}
				break
			}
		}
	}
	return g
}

// unresolvedReason is why a name that resolves to nothing does not: the program does not type-check there, or,
// when a file of the package has a generate directive, code a generator would produce is not in the checkout.
func (t *unitTrans) unresolvedReason() model.Reason {
	if t.generates {
		return model.ReasonGeneratedCodeAbsent
	}
	return model.ReasonTypeCheckError
}

// addGenerated appends one generated-from row (model.EdgeDGeneratedFrom) to a unit record's rows.
func addGenerated(gr *model.GeneratedFrom, file uint32, input model.StrIx, basis model.Basis, compl model.Completeness, reason model.Reason) {
	gr.File, gr.Input, gr.Basis = append(gr.File, file), append(gr.Input, input), append(gr.Basis, basis)
	gr.Compl, gr.Reason = append(gr.Compl, compl), append(gr.Reason, reason)
}
