package typescript

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/lang/npm"
)

// runOption is an option of a configuration's "ts-node" part: on says that it changes what ts-node runs.
type runOption struct {
	on   bool
	line uint32
}

// runNames are the options that have ts-node load a module before the program, or compile it with another's code
// (ts-node 10.9.1, dist/configuration.js: filterRecognizedTsConfigTsNodeOptions lists all).
var runNames = []string{"compiler", "require", "swc", "transpiler"}

// runOptions are those the configuration v, with content b, states. One stated so that it changes nothing is among them,
// for it takes back what a base states.
func runOptions(v *npm.Value, b []byte) map[string]runOption {
	part, ok := v.Get("ts-node")
	if !ok || part.Kind != npm.KindObject {
		return nil
	}
	out := map[string]runOption{}
	for _, name := range runNames {
		x, ok := part.Get(name)
		if !ok {
			continue
		}
		off := x.Kind == npm.KindNull || name == "require" && x.Kind == npm.KindArray && len(x.Items) == 0 ||
			name == "swc" && x.Kind == npm.KindBool && !x.Bool || name == "compiler" && x.Kind == npm.KindString && x.Str == "typescript"
		out[name] = runOption{on: !off, line: npm.KeyLine(part, b, name)}
	}
	return out
}

// tsNodeSettings is what the configuration at path p says of what ts-node runs, by its own part and those of the
// configurations it extends, the nearest first: a row per option that changes it, at the line of p that states it or
// extends the one that does, and the row of no name. A configuration has no row where it, or one it extends, is not read or
// not in the checkout; ts-node reads no list of them.
func (m *manifests) tsNodeSettings(p string) []managerSetting {
	stated := map[string]runOption{}
	var chain []string
	for at := p; ; {
		rc := m.raw[at]
		if rc.err != "" || rc.listed || slices.Contains(chain, at) {
			return nil
		}
		chain = append(chain, at)
		for name, o := range rc.runs {
			if _, ok := stated[name]; ok {
				continue // the nearer one counts
			}
			if at != p {
				o.line = m.raw[p].extLine
			}
			stated[name] = o
		}
		if len(rc.extends) == 0 {
			break
		}
		base, ok := m.extendsTarget(rc.dir, rc.extends[0])
		if !ok {
			return nil
		}
		at = base
	}
	out := []managerSetting{{file: p}}
	for _, name := range runNames {
		if o := stated[name]; o.on {
			out = append(out, managerSetting{file: p, name: name, line: o.line})
		}
	}
	return out
}
