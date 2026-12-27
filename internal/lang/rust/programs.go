package rust

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// programs writes the programs each package makes: its binaries and examples. One a manifest states whose file is not among
// the index's sources (a symbolic link, a tree the repository's scope leaves out, a file that is not there) is Open.
func (b *moduleRows) programs(p *plan) {
	t := &b.f.Programs
	for _, pk := range p.pkgs {
		module, ok := b.repo[pk.m.dir]
		if !ok || pk.m.pkg == nil {
			continue
		}
		lines := &lang.TOMLLines{}
		if len(pk.m.file.Bin)+len(pk.m.file.Example) > 0 {
			lines = lang.ReadTOMLLines(pk.m.raw)
		}
		for _, k := range []struct {
			kind   kind
			tables []targetTable
			key    string
		}{{kindBin, pk.m.file.Bin, "bin"}, {kindExample, pk.m.file.Example, "example"}} {
			example := uint8(0)
			if k.kind == kindExample {
				example = 1
			}
			add := func(name, file, features string, line uint32, why model.Reason) {
				compl := model.CompletenessExact
				if why != model.ReasonInvalid {
					compl = model.CompletenessOpen
				}
				t.Module, t.Name, t.File = append(t.Module, module), append(t.Name, b.str(name)), append(t.File, b.str(file))
				t.Line, t.Features, t.Example = append(t.Line, line), append(t.Features, b.str(features)), append(t.Example, example)
				t.Compl, t.Reason = append(t.Compl, compl), append(t.Reason, why)
			}
			found := map[string]string{} // the main file of each target of the kind
			for _, g := range pk.targets {
				if g.kind == k.kind {
					found[g.name] = g.root
				}
			}
			for i, table := range k.tables {
				if table.Name == "" {
					continue // cargo refuses the manifest: the module row says so
				}
				line, why := uint32(0), model.ReasonInvalid
				if at := lines.Arrays[k.key]; i < len(at) {
					line = at[i].Line
				}
				root, is := found[table.Name]
				switch {
				case is:
				case pk.err != "":
					why = model.ReasonConfiguration
				default:
					why = model.ReasonNotBuilt
				}
				add(table.Name, root, strings.Join(table.Features, ","), line, why)
				delete(found, table.Name)
			}
			for _, g := range pk.targets {
				if _, left := found[g.name]; left && g.kind == k.kind {
					add(g.name, g.root, "", 0, model.ReasonInvalid)
				}
			}
		}
	}
}
