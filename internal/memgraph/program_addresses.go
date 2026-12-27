package memgraph

import (
	"cmp"
	"context"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// ProgramAddresses are the programs with a declared or a listed address (query.Reader ProgramAddresses).
func (r *reader) ProgramAddresses(ctx context.Context) (*query.ProgramAddresses, error) {
	held, err := r.gr.dataRows(ctx)
	if err != nil {
		return nil, err
	}
	out := &query.ProgramAddresses{NotRecorded: !r.gr.stores("DeclaredAddresses"),
		Absent: r.gr.absentFiles(func(_ model.CodeClass, p string) bool { return lang.ClusterList(p) })}
	for _, g := range held.deployed.unread {
		if lang.ClusterList(fileOf(g.Place)) {
			out.Unread = append(out.Unread, g)
		}
	}
	rows, err := r.gr.declaringPrograms()
	if err != nil {
		return nil, err
	}
	r.gr.deployKeys(rows)
	rows = joinListed(rows, held.deployed.shown)
	for i := range rows {
		p := &rows[i]
		for j := range p.Listed {
			agree(&p.Listed[j], p.Declared, p.Package != "")
		}
		slices.SortStableFunc(p.Listed, func(a, b query.ListedAddress) int {
			return cmp.Or(strings.Compare(a.Cluster, b.Cluster), strings.Compare(a.Place, b.Place))
		})
	}
	slices.SortStableFunc(rows, func(a, b query.ProgramAddress) int {
		return cmp.Or(strings.Compare(a.Program, b.Program), strings.Compare(a.Package, b.Package))
	})
	out.Rows = rows
	return out, nil
}

// fileOf is the file of a place (path:line).
func fileOf(place string) string {
	if i := strings.LastIndexByte(place, ':'); i >= 0 {
		return place[:i]
	}
	return place
}

// declaringPrograms are the programs of the repository's packages, with what each declares and how it is built.
func (gr *Graph) declaringPrograms() ([]query.ProgramAddress, error) {
	m := &gr.g.Manifest
	t := &m.Addresses
	str := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return m.Strings.At(x)
	}
	var out []query.ProgramAddress
	for i, module := range t.Module {
		if i == 0 || t.Module[i-1] != module || t.Name[i-1] != t.Name[i] {
			if int(module) >= len(m.Modules.Manifest) || m.Modules.Manifest[module] == model.NoStr {
				return nil, fmt.Errorf("memgraph: a declared address names module row %d, which states no manifest", module)
			}
			p := query.ProgramAddress{Program: str(t.Name[i]), Package: path.Dir(str(m.Modules.Manifest[module]))}
			p.Gaps = onChain()
			if err := gr.chainBuild(&p, module, t.Root[i], str(t.Profile[i])); err != nil {
				return nil, err
			}
			out = append(out, p)
		}
		p := &out[len(out)-1]
		d := query.DeclaredAddress{Address: str(t.Address[i]), When: str(t.When[i]), InDefault: t.Default[i].String(), Place: fmt.Sprintf("%s:%d", str(t.File[i]), t.Line[i])}
		switch why := t.Reason[i]; {
		case t.Compl[i] == model.CompletenessExact && d.Address == "":
			continue // it declares none
		case why == model.ReasonParseRecovery:
			d.Read, d.Address = "the file could not be read", ""
		case why == model.ReasonUnexpandedMacro:
			d.Read, d.Address = "what the macro in "+d.Address+" gives", ""
		case why == model.ReasonConfiguration:
			d.Read, d.Address = "the text "+d.Address+" is no address, and the compiler refuses it", ""
		case t.Compl[i] != model.CompletenessExact:
			d.Read, d.Address = "the value of "+d.Address, ""
		}
		p.Declared = append(p.Declared, d)
	}
	return out, nil
}

// onChain are the gaps every program has: what no file of a repository says.
func onChain() []query.StartGap {
	why := model.ReasonOutsideCode.String()
	return []query.StartGap{
		{Reason: why, Read: "the program at each address now, and its upgrade authority, who may replace it: ask the chain"},
		{Reason: why, Read: "whether the program at each address was built from this code and with this configuration"},
	}
}

// chainBuild sets how the package of row module is built for a chain in profile, in the workspace of row root, its own; from every
// workspace that builds it where that is not known.
func (gr *Graph) chainBuild(p *query.ProgramAddress, module, root uint32, profile string) error {
	m := &gr.g.Manifest
	b := &m.Packages
	unknown := func(reason, place, read string) {
		p.Gaps = append(p.Gaps, query.StartGap{Reason: reason, Place: place, Read: "whether overflow is checked: " + read})
	}
	var elsewhere, differ bool
	for i := range b.Module {
		if b.Module[i] != module || root != model.NoIndex && b.Root[i] != root || b.Unit[i] != model.NoStr || b.Host[i] != 0 || m.Strings.At(b.Profile[i]) != profile {
			continue
		}
		o, err := overflowRow(m, i)
		if err != nil {
			return err
		}
		at := o.Workspace
		if o.Path != "" {
			at = fmt.Sprintf("%s:%d", o.Path, o.Line)
		}
		switch {
		case o.Elsewhere:
			elsewhere = true
			unknown(o.Open, at, "the setting there may say otherwise")
			continue
		case o.Open != "":
			unknown(o.Open, at, "the configuration "+profile+" does not decide it")
		}
		if p.Build == nil {
			p.Build = &o
		} else if p.Build.Checks != o.Checks || p.Build.Open != o.Open {
			differ = true
		}
	}
	switch {
	case p.Build == nil && !elsewhere:
		unknown(model.ReasonConfiguration.String(), p.Package, "no build in the configuration "+profile+" was read")
	case differ:
		unknown(model.ReasonConfiguration.String(), p.Package, "the workspaces that build it differ")
	}
	if elsewhere || differ {
		p.Build = nil
	}
	return nil
}

// deployKeys gives each program at or below the directory of a list the key file a deploy with the list's tool takes its address from.
func (gr *Graph) deployKeys(rows []query.ProgramAddress) {
	t := &gr.g.Manifest.Files
	at := func(i int) string { return t.Strings.At(t.Path[i]) }
	lists := map[string]string{} // by its directory
	for i := range t.Path {
		if p := at(i); lang.ClusterList(p) {
			lists[path.Dir(p)] = p
		}
	}
	for i := range rows {
		dir := rows[i].Package
		for lists[dir] == "" && dir != "." {
			dir = path.Dir(dir)
		}
		if lists[dir] == "" {
			continue
		}
		k := query.DeployKey{File: lang.ProgramKey(lists[dir], rows[i].Program)}
		n := sort.Search(len(t.Path), func(i int) bool { return at(i) >= k.File })
		k.Held = n < len(t.Path) && at(n) == k.File
		k.Gap = query.StartGap{Reason: model.ReasonOutsideCode.String(), Place: k.File, Read: "the address a deploy with the list's tool goes to: that of this key file, which is not in the repository"}
		if k.Held {
			k.Gap = query.StartGap{Reason: model.ReasonConfiguration.String(), Place: k.File, Read: "the address a deploy with the list's tool goes to: that of this key file, and a key is not read"}
		}
		rows[i].Key = &k
	}
}

// joinListed gives each program the addresses the lists state of it, and adds the programs only a list names. A list is of the
// packages at or below its directory that no list nearer to them is of.
func joinListed(rows []query.ProgramAddress, listed []query.Deployment) []query.ProgramAddress {
	dirs := map[string]bool{}
	list := func(d query.Deployment) (string, bool) {
		if len(d.Places) == 0 {
			return "", false
		}
		p := fileOf(d.Places[0])
		return path.Dir(p), lang.ClusterList(p)
	}
	for _, d := range listed {
		if dir, ok := list(d); ok {
			dirs[dir] = true
		}
	}
	nearest := func(dir string) string {
		for !dirs[dir] {
			if dir == "." {
				return ""
			}
			dir = path.Dir(dir)
		}
		return dir
	}
	type program struct{ dir, name string }
	at := map[program][]int{}
	for i, p := range rows {
		if dir := nearest(p.Package); dir != "" {
			k := program{dir, p.Program}
			at[k] = append(at[k], i)
		}
	}
	for _, d := range listed {
		dir, ok := list(d)
		if !ok {
			continue
		}
		_, cluster, _ := strings.Cut(d.Chain, ":")
		l := query.ListedAddress{Cluster: cluster, Address: d.Address, Place: d.Places[0]}
		k := program{dir, d.Contract}
		if len(at[k]) == 0 {
			if named := (program{dir, strings.ReplaceAll(d.Contract, "-", "_")}); named != k && len(at[named]) > 0 {
				k = named
				for _, i := range at[k] {
					rows[i].Gaps = append(rows[i].Gaps, query.StartGap{Reason: model.ReasonConfiguration.String(), Place: d.Places[0],
						Read: "whether a tool takes " + d.Contract + " for this program: its library is named " + k.name})
				}
			}
		}
		if len(at[k]) == 0 {
			at[k] = []int{len(rows)}
			rows = append(rows, query.ProgramAddress{Program: d.Contract, Gaps: append(onChain(), query.StartGap{Reason: model.ReasonOutsideCode.String(),
				Place: d.Places[0], Read: "the package of the program: none below the list has a library of the name that is made as a program"})})
		}
		for _, i := range at[k] {
			if len(at[k]) > 1 {
				rows[i].Gaps = append(rows[i].Gaps, query.StartGap{Reason: model.ReasonInstanceNotDecided.String(), Place: d.Places[0],
					Read: "which package the entry is of: several have a library of the name"})
			}
			rows[i].Listed = append(rows[i].Listed, l)
		}
	}
	return rows
}

// agree decides whether the code of a program declares the address l lists: only two addresses that were read, with no condition
// between them, are said to differ.
func agree(l *query.ListedAddress, declared []query.DeclaredAddress, found bool) {
	var when, others []string
	in := "" // whether any of when holds in a build that names no feature: the strongest of what is said of each
	for _, d := range declared {
		switch {
		case d.Address != l.Address || d.Read != "":
			what := d.Read
			if what == "" {
				what = "it declares " + d.Address
			}
			if d.When != "" {
				what += " in a build where " + d.When + " holds"
			}
			others = append(others, what+" ("+d.Place+")")
		case d.When == "":
			l.Agrees = query.AddressSame
			return
		default:
			when = append(when, d.When)
			if in == "" || d.InDefault == model.InBuildIn.String() || in == model.InBuildOut.String() {
				in = d.InDefault
			}
		}
	}
	switch {
	case len(when) > 0:
		l.Agrees, l.When, l.InDefault = query.AddressSameWhen, strings.Join(when, " or "), in
	case !found:
		l.Agrees, l.Read = query.AddressNotKnown, "the program's code: no package of the repository makes it"
	case len(declared) == 0:
		l.Agrees, l.Read = query.AddressNotKnown, "the program's own address: the root of its library declares none"
	case len(declared) == 1 && declared[0].Read == "" && declared[0].When == "":
		l.Agrees = query.AddressDiffers
	default:
		l.Agrees, l.Read = query.AddressNotKnown, strings.Join(others, "; ")
	}
}
