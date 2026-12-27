package lang

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// A library may be kept as a git repository at a commit (a submodule): no registry serves it and no lock states a hash
// of an archive. The commit does: it is the hash of the commit object, which names its tree, which names every file. So
// the version of such a library is its commit, its module the repository, and its hash the commit again.

// GitEcosystem is the ecosystem of a library taken from a git repository at a commit.
const GitEcosystem = "git"

// GitHashPrefix starts the hash of a version of GitEcosystem: "git-commit:<commit>".
const GitHashPrefix = "git-commit:"

var gitCommitID = regexp.MustCompile(`^[0-9a-f]{40}$`)

// GitHash is the hash of a version of GitEcosystem; ok is false for a version that is no commit id in full (a branch, a
// tag or an abbreviated commit may name other code tomorrow).
func GitHash(commit string) (hash string, ok bool) {
	return GitHashPrefix + commit, gitCommitID.MatchString(commit)
}

// gitPathSegment is a segment of a repository's path taken as it is written: no escape, no space, nothing the module's
// directory or a run path gives a meaning.
var gitPathSegment = regexp.MustCompile(`^[A-Za-z0-9._~-]+$`)

// GitModule is the module of a git repository's URL: its host and path without scheme and ".git"
// ("github.com/OpenZeppelin/openzeppelin-contracts"). A URL that is not http(s), or states more than a host and a plain
// path (an account, a query, an escape, "..") is an error: it is a repository's own text, so what it could mean beside
// that is refused, never interpreted.
func GitModule(repository string) (string, error) {
	u, err := url.Parse(repository)
	if err != nil {
		return "", errors.New("its repository is no URL") // the parse error quotes the text, which may hold a password
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return "", fmt.Errorf("its repository %q is not an http(s) URL", u.Redacted())
	}
	if u.Host == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", fmt.Errorf("its repository %q states more or less than a host and a path", u.Redacted())
	}
	p := strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(u.EscapedPath(), "/"), "/"), ".git")
	for _, seg := range strings.Split(p, "/") {
		if !gitPathSegment.MatchString(seg) || strings.Contains(seg, "..") || seg == "." {
			return "", fmt.Errorf("its repository %q has no plain path", u.Redacted())
		}
	}
	return strings.ToLower(u.Host) + "/" + p, nil
}
