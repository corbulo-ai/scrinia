package rust

import (
	"path"
)

// settings writes what the files say of which programs a command builds or runs where it names none, and where cargo writes
// them: no value where that is in a form that is not read here. A configuration file that takes in another has no row: the row of
// no name says that it was read to its end.
func (b *moduleRows) settings(p *plan) {
	add := func(file, name, value string, line uint32) {
		t := &b.f.Settings
		t.File, t.Name = append(t.File, b.str(file)), append(t.Name, b.str(name))
		t.Value, t.Line = append(t.Value, b.str(value)), append(t.Line, line)
	}
	for _, m := range p.manifests {
		if m.err != "" {
			continue
		}
		if m.pkg != nil && m.pkg.DefaultRun != "" {
			add(m.path, "default-run", m.pkg.DefaultRun, keyLine(m.raw, []string{"package", "default-run"}))
		}
		if m.file.Workspace == nil || m.file.Workspace.Default == nil {
			continue
		}
		line := keyLine(m.raw, []string{"workspace", "default-members"})
		dirs := p.defaultMembers(m)
		for _, dir := range dirs {
			add(m.path, "default-members", p.pkgByDir[dir].m.path, line)
		}
		if len(dirs) == 0 {
			add(m.path, "default-members", "", line)
		}
	}
	for _, w := range p.workspaces {
		if value, line := resolverOf(w.root); value != "" {
			add(w.root.path, "resolver", value, line)
		}
	}
	for _, dir := range sortedNames(p.configs) {
		d := p.configs[dir]
		if d == nil || d.bad {
			continue
		}
		if _, more := d.doc["include"]; more {
			continue
		}
		add(d.path, "", "", 0)
		for _, key := range []string{"target-dir", "target"} {
			if text, stated := textAt(d.doc, "build", key, key == "target"); stated {
				add(d.path, "build."+key, text, d.at(nil, "build", key).line)
			}
		}
	}
}

// firstResolver is the version of cargo's resolver that works out one set of features for all that asks for a package.
const firstResolver = "1"

// resolverOf is the version of cargo's resolver that works out the features of what the workspace of root m builds, and the line
// stating it: 0 for the one the edition of the root's own package means, which is the first for a root without one. "" where the
// manifest is refused.
func resolverOf(m *manifest) (version string, line uint32) {
	if m.err != "" {
		return "", 0
	}
	if w := m.file.Workspace; w != nil && w.Resolver != "" {
		return w.Resolver, keyLine(m.raw, []string{"workspace", "resolver"})
	}
	if m.pkg == nil {
		return firstResolver, 0
	}
	if m.pkg.Resolver != "" {
		return m.pkg.Resolver, keyLine(m.raw, []string{"package", "resolver"})
	}
	edition, err := m.edition(m)
	switch {
	case err != nil:
		return "", 0
	case edition < "2021":
		return firstResolver, 0
	case edition < "2024":
		return "2", 0
	}
	return "3", 0
}

// textAt is the text at a key of a table, or with list the one text of a list there: "" for another value, and for one that is the
// path of a file describing a machine.
func textAt(doc map[string]any, table, key string, list bool) (text string, stated bool) {
	t, ok := doc[table].(map[string]any)
	if !ok {
		return "", false
	}
	v, stated := t[key]
	if l, is := v.([]any); is && list && len(l) == 1 {
		v = l[0]
	}
	if text, _ = v.(string); list && path.Ext(text) == ".json" {
		text = ""
	}
	return text, stated
}

// defaultMembers are the directories of the members a workspace's default-members name, nil where one of its entries names
// none: cargo refuses that.
func (p *plan) defaultMembers(ws *manifest) (out []string) {
	members := p.members(ws)
	named := map[string]bool{}
	for _, g := range ws.file.Workspace.Default {
		pattern, _ := join(ws.dir, g)
		found := false
		for _, dir := range sortedNames(p.pkgByDir) {
			if members[dir] && globMatch(pattern, dir) {
				named[dir], found = true, true
			}
		}
		if !found {
			return nil
		}
	}
	return sortedNames(named)
}
