package typescript

import (
	"path"
	"regexp"
	"strings"
	"unicode"

	"github.com/corbulo-ai/scrinia/internal/lang/npm"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// npmrcName is the file npm, pnpm and yarn 1 read settings from, beside a package.json or in a home directory.
const npmrcName = ".npmrc"

// managerField is package.json's field naming the client the package is for, and its version.
const managerField = "packageManager"

// publishField is package.json's object of settings that hold when the package is published, above those of any file.
const publishField = "publishConfig"

// managerSetting is a row of model.ManagerSettings.
type managerSetting struct {
	file, name, value string
	line              uint32
}

// runSettings are the settings of a .npmrc that change which scripts a client runs, of which package, with what shell, or what
// node loads before them: of npm's (@npmcli/config, lib/definitions/definitions.js, all others read and left out), npm 6's
// onload-script, and pnpm's own two last. One marked true changes nothing where it is false, its default.
var runSettings = map[string]bool{"ignore-scripts": true, "script-shell": false, "node-options": false, "prefix": false,
	"workspace": false, "workspaces": false, "global": true, "location": false, "dry-run": true, "package-lock-only": true, "onload-script": false,
	"enable-pre-post-scripts": false, "verify-deps-before-run": true}

// npmrcLine is a line of a .npmrc that states a key: up to the first equals sign, alone for true (stated is false).
type npmrcLine struct {
	name, value string
	stated      bool
	line        uint32
}

// npmrcLines are the lines of a .npmrc that state a setting, as npm's ini package reads them (2.0.1 and 6.0.0, lib/ini.js, decode): a key a line,
// a comment after a semicolon or a hash sign. whole is false where the file may state another that is not among them:
//
//   - A line [section] makes an object of the keys below it, to the next section, and npm takes that object for the value of one setting of the
//     section's name (@npmcli/config, #loadObject). So what stands above the first section are settings, and nothing below it is. The rows end
//     there all the same, and the file is not said to be read: whether a line with something beside the brackets is a section differs by the version.
//   - A name in quotes, with an escape, a variable or a byte order mark in it is a setting whose name is not read. npm reads on after it.
func npmrcLines(b []byte) (out []npmrcLine, whole bool) {
	whole = true
	for i, line := range strings.Split(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(string(b)), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == ';' || line[0] == '#' {
			continue
		}
		if line[0] == '[' {
			return out, false
		}
		name, value, stated := strings.Cut(line, "=")
		if name = strings.TrimSpace(name); strings.ContainsAny(name, "\"'\\$\ufeff") {
			whole = false
			continue
		}
		out = append(out, npmrcLine{name: name, value: strings.TrimSpace(value), stated: stated, line: uint32(i + 1)})
	}
	return out, whole
}

// readNpmrc is what the .npmrc at path p says of the scripts run: a row per setting of runSettings, and the row of no name where all of the
// file was read (npmrcLines). Nothing of any other line is kept, a token least of all.
func readNpmrc(p string, b []byte) (out []managerSetting) {
	lines, whole := npmrcLines(b)
	if whole {
		out = append(out, managerSetting{file: p})
	}
	for _, l := range lines {
		is := npmrcKey(l.name)
		off, changes := runSettings[is]
		if !changes || off && l.stated && l.value == "false" {
			continue
		}
		out = append(out, managerSetting{file: p, name: is, line: l.line})
	}
	return out
}

// isRegistry reports that name is npm's setting of the registry, or of that of the packages of one scope.
func isRegistry(name string) bool {
	return name == "registry" || strings.HasPrefix(name, "@") && strings.HasSuffix(name, ":registry")
}

// tokenVariable is a value that is one variable, as npm writes them.
var tokenVariable = regexp.MustCompile(`^\$\{([A-Za-z_][A-Za-z0-9_]*)[?]?\}$`)

// readRegistries is what the .npmrc at path p says of where packages go: a row per registry, without what an address holds of a credential, and one
// per credential for one (//host/:_authToken), whose value is the variable it is, or nothing: a token is never kept.
func readRegistries(p string, b []byte) []managerSetting {
	var out []managerSetting
	lines, _ := npmrcLines(b)
	for _, l := range lines {
		name, value := l.name, strings.Trim(l.value, `"'`)
		at, field, credential := strings.Cut(name, ":_")
		switch {
		case isRegistry(name):
			value = withheld.WithoutCredentials(value)
		case credential && strings.HasPrefix(at, "//") && field != "" && !strings.ContainsAny(field, " \t"): // with a space it is no field npm knows, and what follows may be the token
			if m := tokenVariable.FindStringSubmatch(value); m != nil {
				value = m[1]
			} else {
				value = ""
			}
		default:
			continue
		}
		out = append(out, managerSetting{file: p, name: name, value: value, line: l.line})
	}
	return out
}

// npmrcKey is the setting name names: the clients take ignore_scripts and ignoreScripts for ignore-scripts, and a name
// ending in [] adds to a list.
func npmrcKey(name string) string {
	name, _, _ = strings.Cut(name, ";")
	name, _, _ = strings.Cut(name, "#")
	name = strings.TrimSuffix(strings.TrimSpace(name), "[]")
	var out strings.Builder
	for _, c := range name {
		switch {
		case c == '_':
			out.WriteByte('-')
		case unicode.IsUpper(c):
			out.WriteString("-" + string(unicode.ToLower(c)))
		default:
			out.WriteRune(c)
		}
	}
	return out.String()
}

// lockManager is the client the lock file l, with content b, is written by, as its format tells: yarn's alone, of which
// version 1 heads its file with a comment and a later one with a __metadata entry.
func lockManager(l *npm.Lockfile, b []byte) []managerSetting {
	if path.Base(l.Path) != "yarn.lock" || l.Err != "" {
		return nil
	}
	of := managerSetting{file: l.Path, name: managerField, line: 1}
	switch {
	case l.Berry != nil:
		of.value = "yarn@2"
	case strings.Contains(string(b), "# yarn lockfile v1\n"), strings.Contains(string(b), "# yarn lockfile v1\r\n"):
		of.value = "yarn@1"
	default:
		return nil
	}
	return []managerSetting{of}
}
