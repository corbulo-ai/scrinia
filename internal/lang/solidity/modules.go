package solidity

import (
	"errors"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// ecosystem is the module ecosystem the language declares: Foundry projects and their library
// dependencies.
const ecosystem = "foundry"

// hardhatEcosystem is the ecosystem of a Hardhat project (its hardhat.config).
const hardhatEcosystem = "hardhat"

// Modules is the language's module portion: each Foundry project (its foundry.toml), each Hardhat
// project (its hardhat.config, for how it is built), and each library
// of its library directories, with the version, the commit and the repository the checkout's files state of it
// (libraries.go). node_modules packages are the package manager's, whose manifests the JavaScript tooling's language
// reads.
func (s *steps) Modules() (*model.ModuleFacts, error) {
	if s.plan == nil {
		return nil, errors.New("solidity: modules asked for before the resolve step was planned")
	}
	p := s.plan
	f := &model.ModuleFacts{}
	in := model.NewInterner(&f.Strings)
	str := func(x string) model.StrIx {
		if x == "" {
			return model.NoStr
		}
		return in.Intern(x)
	}
	add := func(kind model.ModuleKind, name, version, manifest, location string, compl model.Completeness, reason model.Reason) uint32 {
		m := &f.Modules
		row := uint32(len(m.Kind))
		m.Kind, m.Ecosystem, m.Name = append(m.Kind, kind), append(m.Ecosystem, str(ecosystem)), append(m.Name, str(name))
		m.Version, m.Manifest, m.Location = append(m.Version, str(version)), append(m.Manifest, str(manifest)), append(m.Location, str(location))
		m.Integrity, m.Flags = append(m.Integrity, model.NoStr), append(m.Flags, 0)
		m.Compl, m.Reason = append(m.Compl, compl), append(m.Reason, reason)
		m.LangVersion, m.Toolchain = append(m.LangVersion, model.NoStr), append(m.Toolchain, model.NoStr) // not recorded
		return row
	}
	deps := map[[3]string]uint32{} // a library two projects hold at one version of one repository is one module
	dep := func(name, version, location string) uint32 {
		k := [3]string{name, version, location}
		row, ok := deps[k]
		if !ok {
			row = add(model.ModuleDependency, name, version, "", location, model.CompletenessExact, model.ReasonInvalid)
			deps[k] = row
		}
		return row
	}
	found, im := false, p.importFacts()
	for _, pr := range p.projects {
		if pr.kind != projFoundry {
			continue
		}
		found = true
		manifest := joinPath(pr.root, foundryName)
		if pr.err != "" || pr.librariesErr != "" { // a file that states its requirements does not read
			row := add(model.ModuleRepository, pr.label(), "", manifest, "", model.CompletenessOpen, model.ReasonConfiguration)
			if pr.err != "" {
				pr.build = []*buildProfile{{name: "default", bad: true}} // how it is built is not known either
			}
			p.buildRows(f, str, row, pr, im)
			continue
		}
		from := add(model.ModuleRepository, pr.label(), "", manifest, "", model.CompletenessExact, model.ReasonInvalid)
		for _, l := range pr.libraries {
			p.libraryRequirement(f, str, dep, from, pr, l)
		}
		p.buildRows(f, str, from, pr, im)
		networkRows(f, str, manifest, pr.networks)
	}
	for _, h := range p.hardhats {
		found = true
		compl, why := model.CompletenessExact, model.ReasonInvalid
		if h.sets == nil {
			compl, why = model.CompletenessOpen, model.ReasonConfiguration
		}
		m := &f.Modules
		from := add(model.ModuleRepository, h.label(), "", h.file, "", compl, why)
		m.Ecosystem[from] = str(hardhatEcosystem)
		p.hardhatRows(f, str, from, h, im)
		hardhatRun(f, str, h)
	}
	if !found {
		return nil, nil
	}
	return f, nil
}
