package typescript

import (
	"fmt"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang/npm"
)

// algorithm is a module resolution algorithm (TypeScript's moduleResolution).
type algorithm uint8

const (
	algNode10 algorithm = iota + 1
	algNode16
	algNodeNext
	algBundler
	algClassic
)

var algorithmNames = map[algorithm]string{algNode10: "node10", algNode16: "node16", algNodeNext: "nodenext",
	algBundler: "bundler", algClassic: "classic"}

// str returns a string option, lower-cased (TypeScript reads enumerated options case-insensitively).
func (c *config) str(name string) string {
	o, ok := c.opts[name]
	if !ok || o.v.Kind != npm.KindString {
		return ""
	}
	return strings.ToLower(o.v.Str)
}

// flag returns a boolean option, or dflt when unset.
func (c *config) flag(name string, dflt bool) bool {
	o, ok := c.opts[name]
	if !ok || o.v.Kind != npm.KindBool {
		return dflt
	}
	return o.v.Bool
}

// dirOpt returns a path option resolved against the config that set it; "" when unset or outside the checkout.
func (c *config) dirOpt(name string) string {
	o, ok := c.opts[name]
	if !ok || o.v.Kind != npm.KindString {
		return ""
	}
	return join(c.from(o.dir, o.v.Str))
}

// from is a path of the configuration and the directory it counts from: dir, of the file that states it, or, for one that
// starts with ${configDir}, the directory of the configuration read, whichever base says so (TypeScript 5.5's
// getSubstitutedPathWithConfigDirTemplate, for path options, paths, files, include and exclude).
func (c *config) from(dir, p string) (at, rel string) {
	if rest, ok := strings.CutPrefix(p, "${configDir}"); ok {
		return c.dir, "./" + strings.TrimPrefix(rest, "/")
	}
	return dir, p
}

// algorithm is the configuration's resolution algorithm as TypeScript 5.9 computes it: moduleResolution, else
// from module (commonjs → node10, node16/nodenext alike, preserve → bundler, every other module → classic), the
// module defaulting from target (ES5, the default, → commonjs; ES2015 and later → es2015).
func (c *config) algorithm() algorithm {
	if c.synthetic {
		return algNodeNext
	}
	switch c.str("moduleresolution") {
	case "node", "node10":
		return algNode10
	case "node16":
		return algNode16
	case "nodenext":
		return algNodeNext
	case "bundler":
		return algBundler
	case "classic":
		return algClassic
	}
	module := c.str("module")
	if module == "" {
		switch c.str("target") {
		case "", "es3", "es5":
			module = "commonjs"
		default:
			module = "es2015"
		}
	}
	switch module {
	case "commonjs":
		return algNode10
	case "node16", "node18", "node20":
		return algNode16
	case "nodenext":
		return algNodeNext
	case "preserve":
		return algBundler
	}
	return algClassic
}

// allowJS reports whether JavaScript files are part of the program (jsconfig and the default configuration: on).
func (c *config) allowJS() bool { return c.flag("allowjs", c.jsconfig || c.synthetic) }

// pathMapping is one "paths" entry: a pattern with at most one "*" and its substitutions, resolved to checkout paths.
type pathMapping struct {
	pattern string
	targets []string
}

// pathMappings returns "paths" with its targets resolved against baseUrl, or else the config that set paths.
func (c *config) pathMappings() ([]pathMapping, error) {
	o, ok := c.opts["paths"]
	if !ok {
		return nil, nil
	}
	if o.v.Kind != npm.KindObject {
		return nil, fmt.Errorf(`"paths" is not an object`)
	}
	base := c.dirOpt("baseurl")
	if base == "" {
		base = o.dir
	}
	var out []pathMapping
	for i, k := range o.v.Keys {
		ts, err := o.v.Vals[i].Strings()
		if err != nil {
			return nil, fmt.Errorf(`"paths" %q: %w`, k, err)
		}
		pm := pathMapping{pattern: k}
		for _, t := range ts {
			if j := join(c.from(base, t)); j != "" {
				pm.targets = append(pm.targets, j)
			}
		}
		out = append(out, pm)
	}
	return out, nil
}

// conditions are the customConditions the configuration adds.
func (c *config) conditions() ([]string, error) {
	o, ok := c.opts["customconditions"]
	if !ok {
		return nil, nil
	}
	xs, err := o.v.Strings()
	if err != nil {
		return nil, fmt.Errorf(`"customConditions": %w`, err)
	}
	sort.Strings(xs)
	return xs, nil
}
