package maven

import (
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Files reports whether the resolution reads the file at path p of a checkout.
func Files(p string) bool {
	switch path.Base(p) {
	case "pom.xml", "gradle.lockfile", "dependencies.lock", "verification-metadata.xml":
		return true
	}
	return strings.HasSuffix(p, ".versions.toml")
}

// gradle adds the libraries that Gradle's files of the checkout state with their versions: its own locks, those of Nebula's plugin, and the
// version catalogs. A lock names all that is on a class path; a catalog what the build may name, whose own libraries their poms say.
func (r *resolver) gradle(paths []string, files map[string][]byte, add func(Coord)) {
	locked := false
	for _, p := range paths {
		switch path.Base(p) {
		case "gradle.lockfile":
			locked = true
			lockfile(string(files[p]), add)
		case "dependencies.lock":
			locked = true
			if err := nebula(files[p], add); err != nil {
				r.tell(p, "it is not read: %v", err)
			}
		}
	}
	if locked {
		return
	}
	for _, p := range paths {
		if !strings.HasSuffix(p, ".versions.toml") {
			continue
		}
		m := &model{Coord: Coord{"", p, ""}, managed: map[string]dependency{}, whole: true}
		for _, c := range r.catalog(p, string(files[p])) {
			m.deps = append(m.deps, dependency{Group: c.Group, Artifact: c.Artifact, Version: c.Version})
		}
		r.module(m, add)
	}
}

// compiles reports whether the configuration named is one that source is compiled with, tests' left out as they are from Maven's.
func compiles(configuration string) bool {
	c := strings.ToLower(configuration)
	return strings.HasSuffix(c, "compileclasspath") && !strings.Contains(c, "test")
}

// lockfile reads gradle.lockfile: "group:artifact:version=configuration,configuration" a line.
func lockfile(text string, add func(Coord)) {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		name, in, ok := strings.Cut(line, "=")
		f := strings.Split(name, ":")
		if !ok || strings.HasPrefix(line, "#") || len(f) != 3 || !slices.ContainsFunc(strings.Split(in, ","), compiles) {
			continue
		}
		if c := (Coord{f[0], f[1], f[2]}); c.valid() {
			add(c)
		}
	}
}

// nebula reads the dependencies.lock of Netflix's plugin: configuration → "group:artifact" → {"locked": version}. A project of the same
// build has no version.
func nebula(b []byte, add func(Coord)) error {
	var all map[string]map[string]struct {
		Locked string `json:"locked"`
	}
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	configurations := make([]string, 0, len(all))
	for c := range all {
		if compiles(c) {
			configurations = append(configurations, c)
		}
	}
	slices.Sort(configurations)
	for _, conf := range configurations {
		names := make([]string, 0, len(all[conf]))
		for n := range all[conf] {
			names = append(names, n)
		}
		slices.Sort(names)
		for _, n := range names {
			g, a, _ := strings.Cut(n, ":")
			if c := (Coord{g, a, all[conf][n].Locked}); c.valid() {
				add(c)
			}
		}
	}
	return nil
}

var (
	section  = regexp.MustCompile(`^\[([\w.-]+)\]`)
	assigned = regexp.MustCompile(`^([\w.-]+)\s*=\s*(.+)$`)
	quoted   = regexp.MustCompile(`^["']([^"']*)["']`)
	field    = regexp.MustCompile(`\b(module|group|name|version\.ref|version)\s*=\s*["']([^"']*)["']`)
)

// catalog reads a version catalog: its [versions], and of its [libraries] those whose version is written out there. The form is a part of
// TOML with one entry a line, as Gradle documents it; an entry of another form is told.
func (r *resolver) catalog(p, text string) []Coord {
	versions := map[string]string{}
	type entry struct{ alias, value string }
	var libraries []entry
	in := ""
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if m := section.FindStringSubmatch(line); m != nil {
			in = m[1]
			continue
		}
		m := assigned.FindStringSubmatch(line)
		if m == nil || strings.HasPrefix(line, "#") {
			continue
		}
		switch in {
		case "versions":
			if q := quoted.FindStringSubmatch(m[2]); q != nil {
				versions[m[1]] = q[1]
			}
		case "libraries":
			libraries = append(libraries, entry{m[1], m[2]})
		}
	}
	var out []Coord
	for _, l := range libraries {
		var c Coord
		if q := quoted.FindStringSubmatch(l.value); q != nil {
			if f := strings.Split(q[1], ":"); len(f) == 3 {
				c = Coord{f[0], f[1], f[2]}
			}
		} else {
			for _, m := range field.FindAllStringSubmatch(l.value, -1) {
				switch m[1] {
				case "module":
					c.Group, c.Artifact, _ = strings.Cut(m[2], ":")
				case "group":
					c.Group = m[2]
				case "name":
					c.Artifact = m[2]
				case "version":
					c.Version = m[2]
				case "version.ref":
					c.Version = versions[m[2]]
				}
			}
		}
		if !c.valid() {
			r.tell(p+" "+l.alias, "its version is not written out there")
			continue
		}
		out = append(out, c)
	}
	return out
}

// hashes are the SHA-256 of jars that the checkout states: Gradle's verification-metadata.xml.
func hashes(r *resolver, paths []string, files map[string][]byte) map[Coord]string {
	out := map[Coord]string{}
	for _, p := range paths {
		if path.Base(p) != "verification-metadata.xml" {
			continue
		}
		var v struct {
			Components []struct {
				Group     string `xml:"group,attr"`
				Name      string `xml:"name,attr"`
				Version   string `xml:"version,attr"`
				Artifacts []struct {
					Name   string `xml:"name,attr"`
					SHA256 []struct {
						Value string `xml:"value,attr"`
					} `xml:"sha256"`
				} `xml:"artifact"`
			} `xml:"components>component"`
		}
		err := strict(files[p])
		if err == nil {
			err = decoder(files[p]).Decode(&v)
		}
		if err != nil {
			r.tell(p, "it is not read: %v", err)
			continue
		}
		for _, c := range v.Components {
			for _, a := range c.Artifacts {
				if a.Name == c.Name+"-"+c.Version+".jar" && len(a.SHA256) > 0 {
					out[Coord{c.Group, c.Name, c.Version}] = "sha256:" + strings.ToLower(a.SHA256[0].Value)
				}
			}
		}
	}
	return out
}

// Newest is the newest of the versions; "" of none.
func Newest(versions []string) string {
	if len(versions) == 0 {
		return ""
	}
	return slices.MaxFunc(versions, compareVersions)
}

// compareVersions orders two versions as Maven does in what matters here: part by part, numbers as numbers, and a word such as rc or beta
// before the version without it.
func compareVersions(a, b string) int {
	x, y := versionParts(a), versionParts(b)
	for i := 0; i < len(x) || i < len(y); i++ {
		var p, q string
		if i < len(x) {
			p = x[i]
		}
		if i < len(y) {
			q = y[i]
		}
		if c := comparePart(p, q); c != 0 {
			return c
		}
	}
	return 0
}

var versionPart = regexp.MustCompile(`\d+|[A-Za-z]+`)

func versionParts(v string) []string { return versionPart.FindAllString(strings.ToLower(v), -1) }

func comparePart(p, q string) int {
	rank := func(s string) int { // a word before the release, nothing (0), the release's own words, a number
		switch {
		case s == "":
			return 1
		case s[0] >= '0' && s[0] <= '9':
			return 3
		case slices.Contains([]string{"ga", "final", "release"}, s):
			return 1
		case slices.Contains([]string{"alpha", "a", "beta", "b", "milestone", "m", "rc", "cr", "snapshot"}, s):
			return 0
		}
		return 2
	}
	if i, j := rank(p), rank(q); i != j {
		if (i == 3 && strings.Trim(p, "0") == "" && q == "") || (j == 3 && strings.Trim(q, "0") == "" && p == "") {
			return 0 // 1.0 is 1
		}
		return i - j
	} else if i == 3 {
		p, q = strings.TrimLeft(p, "0"), strings.TrimLeft(q, "0")
		if len(p) != len(q) {
			return len(p) - len(q)
		}
	} else if i == 1 {
		return 0
	}
	return strings.Compare(p, q)
}
