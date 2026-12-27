package rust

import (
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/featureset"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// deployedProfile is the profile cargo build-sbf and anchor build take for a program.
const deployedProfile = "release"

// addresses writes the address each Solana program of the checkout declares of itself: of a package whose library is
// made as a file that is loaded, what declare_id! at the root of the library gives. One in a module below states another program's.
func (b *moduleRows) addresses(p *plan) error {
	var links *featureset.Links
	for _, pk := range p.pkgs {
		module, ok := b.repo[pk.m.dir]
		if !ok || pk.m.pkg == nil || pk.m.file.Lib == nil || !slices.Contains(pk.m.file.Lib.CrateType, "cdylib") {
			continue
		}
		i := slices.IndexFunc(pk.targets, func(t target) bool { return t.kind == kindLib })
		if i < 0 {
			continue
		}
		lib := pk.targets[i]
		rows, err := p.declaredIn(pk, lib.root)
		if err != nil {
			return err
		}
		if links == nil {
			links = b.links()
		}
		has := b.usualFeatures(links, pk)
		root, ok := b.repo[pk.root().dir]
		if !ok {
			root = model.NoIndex
		}
		t := &b.f.Addresses
		for _, r := range rows {
			compl := model.CompletenessExact
			if r.why != model.ReasonInvalid {
				compl = model.CompletenessOpen
			}
			t.Module, t.Root = append(t.Module, module), append(t.Root, root)
			t.Name, t.Profile = append(t.Name, b.str(crateName(lib.name))), append(t.Profile, b.str(deployedProfile))
			t.Address, t.When = append(t.Address, b.str(r.address)), append(t.When, b.str(r.when.String()))
			t.Default = append(t.Default, r.when.in(has))
			t.File, t.Line = append(t.File, b.str(lib.root)), append(t.Line, r.line)
			t.Compl, t.Reason = append(t.Compl, compl), append(t.Reason, r.why)
		}
	}
	return nil
}

// declaredAddress is a row of DeclaredAddresses before it is written.
type declaredAddress struct {
	address string
	when    *cond
	line    uint32
	why     model.Reason
}

// declaredIn are the addresses the library of package pk, whose root is the file at path root, declares: none for a package that is no
// Solana program, and one row of no address for a program that declares none there.
func (p *plan) declaredIn(pk *pkg, root string) ([]declaredAddress, error) {
	names := map[string]string{} // the package by the name the code has for its crate
	program := false
	for _, d := range pk.deps {
		if d.group == groupNormal {
			names[crateName(d.key)] = d.pkgName
			program = program || procMacroTable[[2]string{d.pkgName, declareID}] != nil
		}
	}
	at, ok := p.byPath[root]
	if !ok || p.headers[at] == nil {
		if !program {
			return nil, nil
		}
		return []declaredAddress{{address: root, why: model.ReasonParseRecovery}}, nil
	}
	h := p.headers[at]
	uses := slices.DeleteFunc(slices.Clone(h.Uses), func(u useFact) bool { return u.Parent != -1 })
	own := false // the package has a macro of the name itself
	for i, f := range p.files {
		if x := p.headers[i]; x != nil && under(f.Path, pk.m.dir) {
			own = own || slices.ContainsFunc(x.Defs, func(d macroDefFact) bool { return d.Name == declareID })
		}
	}
	var out, others []declaredAddress
	var text []byte
	for _, c := range h.Calls {
		if c.Parent != -1 {
			continue
		}
		name := c.Path[strings.LastIndex(c.Path, ":")+1:]
		r := declaredAddress{address: name + "!", when: and(h.FileCfg, c.Cfg), line: c.Line, why: model.ReasonUnexpandedMacro}
		if name != declareID {
			others = append(others, r)
			continue
		}
		if !own && procMacroOf(c.Path, uses, func() []useFact { return uses }, func(crate string) string { return names[crate] }) != nil {
			if text == nil {
				var err error
				if text, err = p.src.Read(root); err != nil {
					return nil, fmt.Errorf("reading %s: %w", root, err)
				}
			}
			r.address, r.why = addressGiven(text, c)
		}
		out = append(out, r)
	}
	switch {
	case len(out) > 0:
		return out, nil
	case !program:
		return nil, nil
	case len(others) > 0: // one of them may make it
		return others[:1], nil
	}
	return []declaredAddress{{}}, nil
}

// addressGiven is the address invocation c of declare_id! in text gives; where it writes none, what it writes, and why that is not read.
func addressGiven(text []byte, c macroCallFact) (string, model.Reason) {
	ts, err := lexTrees(text, c.Start, c.End)
	if err != nil || len(ts) == 0 || ts[len(ts)-1].kind != tkGroup {
		return declareID + "!", model.ReasonParseRecovery
	}
	args, written := ts[len(ts)-1].kids, string(text[c.Start:c.End])
	written = strings.TrimSpace(written[strings.IndexAny(written, "([{")+1 : len(written)-1])
	if s, ok := oneText(args); ok {
		if _, is := lang.Account(s); is {
			return s, model.ReasonInvalid
		}
		return s, model.ReasonConfiguration // the compiler refuses it
	}
	if slices.ContainsFunc(args, func(t tt) bool { return t.kind == tkPunct && t.text == "!" }) {
		return written, model.ReasonUnexpandedMacro
	}
	return written, model.ReasonDynamicName
}
