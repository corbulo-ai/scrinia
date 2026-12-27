package withheld

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
)

// Span is the bytes I to J of a text.
type Span struct{ I, J int }

var (
	scheme   = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*(?::|%3a)(?://|%2f%2f)`)
	host     = regexp.MustCompile(`^[^/?#\s"'<>@]*`)
	listed   = regexp.MustCompile(`^[^\s,"']*`)
	digest   = regexp.MustCompile(`^sha(?:256:[0-9a-f]{64}|512:[0-9a-f]{128})\b`)             // of an image (docker://name:tag@sha256:…): no host and port
	borrowed = regexp.MustCompile(`^[^:$]*:(\$(\{!?\w+\}|\w+)?)+$|^(\$(\{!?\w+\}|\w+)?:?)+$`) // $TOKEN, $USER:$PASSWORD, me:$PASSWORD
)

// Logins are the places of what the addresses in text hold to log in with (https://token@host, https://me:password@host), as
// WithoutCredentials finds them, without the @ after. What only variables give is none: the text holds their names. The
// parameters of a query are names with values, and looked at as those.
func Logins(text string) []Span {
	var out []Span
	at := scheme.FindAllStringIndex(text, -1)
	for i, m := range at {
		end := len(text)
		if i+1 < len(at) {
			end = at[i+1][0]
		}
		rest := text[m[1]:end]
		left := strings.TrimPrefix(WithoutCredentials(text[m[0]:end]), text[m[0]:m[1]])
		if left == rest || Peers(listed.FindString(text[m[0]:end])) { // a peer's public key stands where a login does
			continue
		}
		left = strings.TrimPrefix(left, "git@")
		user := strings.LastIndexByte(rest, '@')
		for user >= 0 && !strings.HasPrefix(left, host.FindString(rest[user+1:])) {
			user = strings.LastIndexByte(rest[:user], '@')
		}
		if user > 0 && digest.MatchString(rest[user+1:]) && !strings.Contains(rest[:user], "@") {
			continue
		}
		if user > 0 && !strings.Contains(rest[:user], Mark) && !borrowed.MatchString(rest[:user]) {
			out = append(out, Span{m[1], m[1] + user})
		}
	}
	return out
}

// parameter is one of an address's query, with its name and value.
var parameter = regexp.MustCompile(`[?&]([^=&?#\s"']+)=([^&#\s"']*)`)

// InAddresses are the places of what only its owner may know in the addresses text holds: a login (Logins), the value of a parameter
// named as a credential, and a provider's key in the path or the query (https://host/v2/<key>). The rest of the address, its
// host first, says where something is and stays.
func InAddresses(text string) []Span {
	all := slices.Concat(Logins(text), providerKeys(text))
	for _, m := range link.FindAllStringIndex(text, -1) {
		for _, p := range parameter.FindAllStringSubmatchIndex(text[m[0]:m[1]], -1) {
			name, value := text[m[0]+p[2]:m[0]+p[3]], text[m[0]+p[4]:m[0]+p[5]]
			if (secretParameter.MatchString(name) || Named(name)) && !plain(value) && !filled.MatchString(value) && !quantity(wordsOf(name), value) {
				all = append(all, Span{m[0] + p[4], m[0] + p[5]})
			}
		}
	}
	slices.SortFunc(all, func(a, b Span) int { return cmp.Or(cmp.Compare(a.I, b.I), cmp.Compare(b.J, a.J)) })
	var out []Span
	for _, s := range all {
		if n := len(out); n > 0 && s.I < out[n-1].J { // a password that reads as a path, too
			out[n-1].J = max(out[n-1].J, s.J)
			continue
		}
		out = append(out, s)
	}
	return out
}

// Addresses is text with Mark for what InAddresses finds in it.
func Addresses(text string) string {
	for _, s := range slices.Backward(InAddresses(text)) {
		text = text[:s.I] + Mark + text[s.J:]
	}
	return text
}

// Without is text without what InAddresses finds in it.
func Without(text string) string {
	var out strings.Builder
	from := 0
	for _, s := range InAddresses(text) {
		out.WriteString(text[from:s.I])
		from = s.J
	}
	return out.String() + text[from:]
}
