package withheld

import (
	"net/url"
	"regexp"
	"strings"
)

// schemeEnd is where the scheme of an address ends: "://", also as a lock file writes it inside another address ("%3A//").
var schemeEnd = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*)(?::|%3a)(?://|%2f%2f)`)

// authorityEnd is where the host of an address ends.
var authorityEnd = regexp.MustCompile(`(?i)[/?#\s"'<>]|%2f`)

// portForm is a port, or none.
var portForm = regexp.MustCompile(`^\d*$`)

// secretParameter is the name of a query's parameter that carries a credential.
var secretParameter = regexp.MustCompile(`(?i)token|password|passwd|secret|signature|api_?key|credential|^sig$|^auth$`)

// WithoutCredentials is text, an address or a text holding some (a requirement, a lock's resolution), without what an
// address may carry to log in with: the user part (https://token@host/x, https://user:pw@host/x) and the query's
// parameters named as a credential (access_token, private_token). The user git of an ssh address is no secret: it says how
// the host is asked and stays, without a password. An address like git@host:org/repo has no scheme and stays as it is.
// Whatever a manifest or a lock file says of where code comes from is read through it, before it is compared or stored: both
// sides of a comparison are then without credentials.
//
// An address that is none (a password with a '/' or a '#' in it) loses everything up to its last '@': its text is never
// kept as written.
func WithoutCredentials(text string) string {
	var out strings.Builder
	for {
		at := schemeEnd.FindStringSubmatchIndex(text)
		if at == nil {
			break
		}
		scheme := strings.ToLower(text[at[2]:at[3]])
		out.WriteString(text[:at[1]])
		text = text[at[1]:]
		end, word := len(text), len(text)
		if m := authorityEnd.FindStringIndex(text); m != nil {
			end = m[0]
		}
		if i := strings.IndexAny(text, " \t\r\n\"'<>"); i >= 0 {
			word = i
		}
		user := strings.LastIndexByte(text[:end], '@')
		if user < 0 && !isHost(text[:end], text[end:word]) {
			user = strings.LastIndexByte(text[:word], '@')
		}
		if user < 0 {
			continue
		}
		if name, _, _ := strings.Cut(text[:user], ":"); name == "git" && strings.HasSuffix(scheme, "ssh") {
			out.WriteString("git@")
		}
		text = text[user+1:]
	}
	out.WriteString(text)
	return withoutSecretParameters(out.String())
}

// isHost reports whether host, an address's text up to its path, query or fragment (rest), may be a host with its port: a
// port is a number, and a host with no path before its query or fragment is one unless an '@' follows before any path.
func isHost(host, rest string) bool {
	if !strings.HasPrefix(host, "[") {
		if _, port, ok := strings.Cut(host, ":"); ok && !portForm.MatchString(port) {
			return false
		}
	}
	if rest == "" || rest[0] != '?' && rest[0] != '#' {
		return true
	}
	before, _, _ := strings.Cut(rest, "/")
	return !strings.Contains(before, "@")
}

// withoutSecretParameters is text without the parameters of its queries that carry a credential.
func withoutSecretParameters(text string) string {
	var out strings.Builder
	for {
		before, query, ok := strings.Cut(text, "?")
		out.WriteString(before)
		if !ok {
			return out.String()
		}
		end := strings.IndexAny(query, "?# \t\r\n\"'<>")
		if end < 0 {
			end = len(query)
		}
		var kept []string
		dropped := false
		for _, p := range strings.Split(query[:end], "&") {
			name, _, _ := strings.Cut(p, "=")
			if n, err := url.QueryUnescape(name); err == nil {
				name = n
			}
			if secretParameter.MatchString(name) && strings.Contains(p, "=") {
				dropped = true
				continue
			}
			kept = append(kept, p)
		}
		if !dropped || len(kept) > 0 {
			out.WriteString("?" + strings.Join(kept, "&"))
		}
		text = query[end:]
	}
}
