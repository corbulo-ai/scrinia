package conformance

import (
	"fmt"
	"path/filepath"
	"strings"
)

var sprintf = fmt.Sprintf

// role is what a package is to the rules here: a language's, a library catalogue's, shared by all of them, or none of these.
type role string

const (
	roleLangPkg role = "language"
	roleCatPkg  role = "catalogue"
	roleShared  role = "shared"
	roleOther   role = "other"
)

// sharedRoles are the roles whose code stays free of any one language's or framework's names.
var sharedRoles = map[role]bool{roleShared: true}

// sharedDirs are the shared packages below internal.
var sharedDirs = map[string]bool{"model": true, "lang": true, "catalog": true, "translate": true, "capacity": true, "config": true,
	"kit": true, "run": true, "store": true, "link": true, "derive": true, "discover": true, "pipeline": true}

// classify is the role of the package in dir, relative to the module's root.
func classify(dir string) (r role, own string, ok bool) {
	rest, found := strings.CutPrefix(filepath.ToSlash(dir), "internal/")
	if !found {
		return roleOther, "", true
	}
	parts := strings.Split(rest, "/")
	switch {
	case parts[0] == "lang" && len(parts) > 1 && parts[1] != "artifact":
		return roleLangPkg, "lang/" + parts[1], true
	case parts[0] == "catalog" && len(parts) > 1 && parts[1] != "record":
		return roleCatPkg, "catalog/" + parts[1], true
	case sharedDirs[parts[0]]:
		return roleShared, "", true
	}
	return roleOther, "", true
}

func hasPrefixAny(path string, prefixes []string) bool {
	for _, p := range prefixes {
		if path == p || strings.HasPrefix(path, p+"/") {
			return true
		}
	}
	return false
}
