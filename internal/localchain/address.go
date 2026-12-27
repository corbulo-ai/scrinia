// Package localchain says what of the chains a repository's commands and configurations name is a developer's own: the addresses of the
// machine itself, and what is stored of a network a configuration states. The keys such a chain starts with are
// localchain/published's, which imports nothing: internal/withheld asks it, and this package asks internal/withheld.
package localchain

import (
	"net/netip"
	"net/url"
	"regexp"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/withheld"
)

var (
	// variable is a text that is one variable, of a shell, of make, of a workflow's expression or of foundry.toml.
	variable = regexp.MustCompile(`^(?:\$(\w+)|\$\{(\w+)\}|\$\((\w+)\)|\$\{\{\s*([\w.-]+)\s*\}\})$`)
	scheme   = regexp.MustCompile(`^(?i:https?|wss?)://`)
	hostPort = regexp.MustCompile(`^[\w.-]+:\d+$`)
	// unsaid is what stands in a text for a part no file says: two of them need not be one.
	unsaid = regexp.MustCompile(`\$X\b`)
	braced = regexp.MustCompile(`\$\{(\w+)\}`)
)

// Address is text, which names a chain, as it is stored: its scheme, host and port, and nothing after them, for a path or a query may hold
// a provider's key; or the variable it is, as $NAME. ok is false for any other text: a name, or a file.
func Address(text string) (address string, ok bool) {
	text = strings.TrimSpace(text)
	if m := variable.FindStringSubmatch(text); m != nil {
		return "$" + m[1] + m[2] + m[3] + m[4], true
	}
	if !scheme.MatchString(text) {
		if !hostPort.MatchString(text) {
			return "", false
		}
		text = "http://" + text // as the tools read it
	}
	text = withheld.WithoutCredentials(braced.ReplaceAllString(text, "$$$1"))
	at := strings.Index(text, "://") + len("://")
	host := text[at:]
	if i := strings.LastIndexByte(host, '@'); i >= 0 && !strings.ContainsAny(host[:i], "/?#") {
		host = host[i+1:]
	}
	if i := strings.IndexAny(host, "/?# \t\"'"); i >= 0 {
		host = host[:i]
	}
	if host == "" {
		return "", false
	}
	return strings.ToLower(text[:at]) + host, true
}

// Block is the block a tool copies a chain at that text, an address, names after it (url@block), "" for none, and the address alone.
func Block(text string) (address, block string) {
	if i := strings.LastIndexByte(text, '@'); i > strings.Index(text, "://")+2 && i+1 < len(text) && strings.Trim(text[i+1:], "0123456789") == "" {
		return text[:i], text[i+1:]
	}
	return text, ""
}

// Reach is where an address leads.
type Reach uint8

// Where.
const (
	Unsaid  Reach = iota // a variable or a name decides it: a machine of a private network, or a container
	Machine              // the machine itself
	Outside              // elsewhere
)

// near are the names no public server has (RFC 6761, RFC 6762, RFC 8375, and the one cloud and container networks use).
var near = []string{".local", ".internal", ".test", ".localhost", ".example", ".invalid", ".lan", ".home.arpa", ".svc"}

// ReachOf is where address, as Address gives it, leads.
func ReachOf(address string) Reach {
	host, _ := split(address)
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return Machine
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		switch {
		case ip.IsLoopback() || ip.IsUnspecified():
			return Machine
		case ip.IsPrivate() || ip.IsLinkLocalUnicast():
			return Unsaid
		}
		return Outside
	}
	if strings.Contains(host, "$") || !strings.Contains(host, ".") {
		return Unsaid
	}
	for _, end := range near {
		if strings.HasSuffix(host, end) {
			return Unsaid
		}
	}
	return Outside
}

// Same reports that a call to address a reaches what is served at b on the machine itself; known is false where a variable decides it.
func Same(a, b string) (same, known bool) {
	ah, ap := split(a)
	bh, bp := split(b)
	if ReachOf(a) == Outside || ReachOf(b) == Outside {
		return false, true
	}
	if a == b && !unsaid.MatchString(a) {
		return true, true
	}
	if ReachOf(a) == Unsaid && !strings.Contains(ah, "$") {
		return ah == bh && ap == bp, true // another machine's name
	}
	if strings.Contains(ah+ap+bh+bp, "$") {
		return false, false
	}
	return ap == bp, true
}

// split is the host of an address, in small letters, and its port, the scheme's own where it names none.
func split(address string) (host, port string) {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" { // a variable in it
		_, rest, _ := strings.Cut(address, "://")
		if i := strings.LastIndexByte(rest, ':'); i >= 0 {
			return strings.ToLower(rest[:i]), rest[i+1:]
		}
		if rest == "" {
			return address, ""
		}
		return strings.ToLower(rest), ""
	}
	host, port = strings.ToLower(u.Hostname()), u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" || u.Scheme == "wss" {
			port = "443"
		}
	}
	return host, port
}
