// Package withheld decides which values of a repository's files are not stored, for they are, or look like, a key, a
// password or another thing only its owner may know (Secrets).
package withheld

import (
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/corbulo-ai/scrinia/internal/localchain/published"
)

// Mark stands in a stored text for what is withheld. No text a format reads holds this byte.
const Mark = "\x00"

// Two that say what a withheld key is, and never which one. Both hold Mark: who only looks for that takes them as withheld, as they are.
const (
	Published   = Mark + "\x01" // one everyone knows, or the phrase such keys are made from (localchain/published)
	Unpublished = Mark + "\x02" // a text written as a key is, and none everyone knows. A hash is written so too: it is a key where what takes it takes one
)

// EnvironmentFile reports a file of variables given to a program, by its path: .env, .env.<name>, <name>.env. Passwords stand in such
// files beside settings, and no name and no form tells them apart: none of their values is stored or shown.
func EnvironmentFile(p string) bool {
	base := path.Base(p)
	return base == ".env" || strings.HasPrefix(base, ".env.") || path.Ext(base) == ".env"
}

// ownKey is a text that is a private key of 32 bytes and nothing else, or the words one is made of (BIP 39: 12, 15, 18, 21 or 24).
var ownKey = regexp.MustCompile(`^(0[xX])?[0-9a-fA-F]{64}$|^[a-z]{3,8}(([ \t]+[a-z]{3,8}){11}|([ \t]+[a-z]{3,8}){14}|([ \t]+[a-z]{3,8}){17}|([ \t]+[a-z]{3,8}){20}|([ \t]+[a-z]{3,8}){23})$`)

// MarkOf is what stands for text, a value that is withheld: what each of its keys is, a comma between them, where it is nothing but keys.
func MarkOf(text string) string {
	keys := strings.Split(text, ",")
	for i, k := range keys {
		switch k = strings.TrimSpace(k); {
		case k == Published || published.Known(k):
			keys[i] = Published
		case k == Unpublished || ownKey.MatchString(k):
			keys[i] = Unpublished
		default:
			return Mark
		}
	}
	if keys = slices.Compact(slices.Sorted(slices.Values(keys))); len(keys) == 1 {
		return keys[0]
	}
	return strings.Join(keys, ",")
}

// Reason is why a value is withheld.
type Reason uint8

// Reasons.
const (
	No     Reason = iota // it is not
	ByName               // the name it is given to says that it is a secret
	ByForm               // it is written as a secret is, whatever it is given to
)

// secret are the words of a name that say its value is one, and hashes those that say a value is a hash: on a chain a setting
// that decides which chain it is (a genesis hash, a state root), and no secret. PK is a private key's name in deploy scripts
// (safe-global/safe-smart-account, hardhat.config.ts: accounts: [PK]).
var (
	secret = []string{"KEY", "PK", "PRIVATE", "SECRET", "TOKEN", "PASSWORD", "PASSWD", "PASSPHRASE", "PASS", "MNEMONIC", "SEED", "CREDENTIAL", "JWT", "AUTH", "APIKEY"}
	hashes = []string{"HASH", "HASHES", "ROOT", "DIGEST", "CHECKSUM", "SHA256", "COMMIT"}
)

// Named reports a name that says its value is a secret. PIN says it alone: with other words it is mostly a wire's (LED_PIN).
func Named(name string) bool {
	words := wordsOf(name)
	return has(words, secret) || joined(words) || len(words) == 1 && words[0] == "PIN"
}

// Value decides text, the value given to name ("" where it is given to none).
func Value(name, text string) Reason {
	words := wordsOf(name)
	named := Named(name)
	switch {
	case Peers(text):
		return No
	case named && !plain(text) && !quantity(words, text) && !keyOfMap(words, text):
		return ByName
	case formed(text, !named && has(words, hashes)):
		return ByForm
	}
	return No
}

// quantities are the words of a name that say its value is how much or how long, and periods those that say it in the plural alone: a
// SECOND password is another one.
var (
	quantities = []string{"MAX", "MAXIMUM", "MIN", "MINIMUM", "LIMIT", "COUNT", "SIZE", "LENGTH", "LEN", "TTL", "TIMEOUT", "EXPIRY", "EXPIRE", "EXPIRATION", "LIFETIME", "AGE", "ROTATION", "PER"}
	periods    = []string{"DAYS", "HOURS", "MINUTES", "SECONDS"}
	amount     = regexp.MustCompile(`^\d+(\.\d+)?$|^(\d+(\.\d+)?(ns|us|µs|ms|s|m|h|d|w|y))+$|^\d+ ?(second|minute|hour|day|week|month|year)s?$`)
)

// quantity reports text as a number or a duration that a name of these words says something about its secrets with, and is none itself:
// PASSWORD_MIN_LENGTH=12, TOKEN_TTL=1h, MAX_TOKENS=4096. The word that says so stands after the last one that says secret, or before it where
// that is in the plural: MAX_PASSWORD may be the password of Max.
func quantity(words []string, text string) bool {
	if !amount.MatchString(text) {
		return false
	}
	secrets := func(w string) bool { return has([]string{w}, secret) || joined([]string{w}) }
	last := -1
	for i, w := range words {
		if secrets(w) {
			last = i
		}
	}
	if last < 0 {
		return false
	}
	measures := func(w string) bool { return has([]string{w}, quantities) || slices.Contains(periods, w) }
	one, several := strings.CutSuffix(words[last], "S")
	return slices.ContainsFunc(words[last+1:], measures) || several && secrets(one) && slices.ContainsFunc(words[:last], measures)
}

// whereKey are the words after KEY that say a key's place or name among others, as that of a map, is meant: key_path, key_name.
var whereKey = []string{"PATH", "NAME", "PREFIX", "FIELD", "COLUMN"}

// part is small words with _ between them, each with a number of up to three digits after it or alone (28d).
const part = `[a-z]+[0-9]{0,3}(_([a-z]+[0-9]{0,3}|[0-9]{1,3}[a-z]?))*`

var (
	dotted   = regexp.MustCompile(`^` + part + `(\.` + part + `)+$`)
	letters  = regexp.MustCompile(`[a-z]+`)
	spoken   = regexp.MustCompile(`[aeiouy]`)
	stumbles = regexp.MustCompile(`[bcdfghjklmnpqrstvwxz]{6}`)
)

// keyOfMap reports text as the place of a key among others (key_path: counts_monthly.deployments), where the name of it says so and has no
// other word of a secret: small words parted by dots, each of which could be said. Anything that looks drawn at random is none, and neither
// is a word alone, which may be a password.
func keyOfMap(words []string, text string) bool {
	at := slices.Index(words, "KEY")
	if at < 0 || at+1 >= len(words) || !slices.Contains(whereKey, words[at+1]) || joined(words) {
		return false
	}
	for i, w := range words {
		if i != at && (has([]string{w}, secret) || w == "API" || w == "ACCESS" || w == "SIGNING" || w == "ENCRYPTION") {
			return false
		}
	}
	if !dotted.MatchString(text) {
		return false
	}
	said := 0
	for _, w := range letters.FindAllString(text, -1) {
		switch {
		case len(w) <= 4:
		case !spoken.MatchString(w) || stumbles.MatchString(w):
			return false
		default:
			said++
		}
	}
	return said > 0
}

// peer is an entry of a node's list of others: the hash of the other's public key, or in an enode that key itself, and where it
// listens. Without a port the first may be a password: 40 hexadecimal digits before a host are how a token was given to git.
var peer = regexp.MustCompile(`^([0-9a-f]{40}@|enode://[0-9a-f]{128}@)([\w.-]+|\[[0-9a-fA-F:.]+\]):[0-9]{1,5}(\?discport=[0-9]{1,5})?$`)

// Peers reports a list of nothing but a node's peers, parted by commas: a setting, though it holds what is written as a key is.
func Peers(text string) bool {
	return !slices.ContainsFunc(strings.Split(text, ","), func(p string) bool { return !peer.MatchString(strings.TrimSpace(p)) })
}

var (
	header = regexp.MustCompile(`(?i)(?:^|["'\s])(?:(?:proxy-)?authorization|(?:set-)?cookie|api-?key|(?:x-)?[a-z-]*-(?:key|token|secret|auth|password))["']?\s*:\s*(?:(?:bearer|basic|token|digest)\s+)?`)
	member = regexp.MustCompile(`\\*"([\w .-]+)\\*"\s*:\s*\\*"?`)
	bearer = regexp.MustCompile(`\b(?:Bearer|Basic)[ \t]+`)                      // of the header, without its name
	entry  = regexp.MustCompile(`(?:^|[\s,{]|\\n)([A-Za-z][\w.-]*):[ \t]+["']?`) // name: value, as a YAML text has it
	number = regexp.MustCompile(`^-?[0-9.]+$`)
	filled = regexp.MustCompile(`^(\$|%[sqdv])`) // a variable's value, or what printf puts there
)

// members are the words of a member's name in a JSON text that say its value is a secret. KEY alone is none: it names the key of
// a map as often.
var members = []string{"PASSWORD", "PASSWD", "PASSPHRASE", "SECRET", "TOKEN", "MNEMONIC", "PRIVATE", "APIKEY"}

// names reports a member's name that says its value is a secret.
func names(member string) bool {
	words := wordsOf(member)
	return has(words, members) || joined(words) || strings.Contains(strings.Join(words, ""), "APIKEY")
}

// Inside is where in text the first secret starts that the text itself gives to a name: the value of a header (Authorization:
// Bearer …; what follows Bearer or Basic, wherever it stands), of a member of a JSON text ("password": "…"), whose quotes may be
// escaped, or of an entry of a YAML text (password: …). -1 for none.
func Inside(text string) int {
	at := -1
	found := func(i int) {
		if at < 0 || i < at {
			at = i
		}
	}
	starts := func(at int) bool { // a value starts there
		value := text[at:]
		return value != "" && !strings.ContainsAny(value[:1], "\"'\n"+Mark) && !filled.MatchString(value)
	}
	for _, m := range slices.Concat(header.FindAllStringIndex(text, -1), bearer.FindAllStringIndex(text, -1)) {
		if starts(m[1]) {
			found(m[1])
		}
	}
	for _, m := range entry.FindAllStringSubmatchIndex(text, -1) {
		value, _, _ := strings.Cut(text[m[1]:], "\n")
		value = strings.TrimRight(value, " \t\"'")
		if name := text[m[2]:m[3]]; names(name) && starts(m[1]) && !plain(value) && !quantity(wordsOf(name), value) {
			found(m[1])
		}
	}
	for _, m := range member.FindAllStringSubmatchIndex(text, -1) {
		value := text[m[1]:]
		if end := strings.IndexAny(value, "\"\\,}\n"); end >= 0 {
			value = value[:end]
		}
		if value = strings.TrimSpace(value); names(text[m[2]:m[3]]) && !plain(value) && !number.MatchString(value) && !filled.MatchString(value) && !strings.HasPrefix(value, Mark) && value != "null" && value != "{" && value != "[" && !quantity(wordsOf(text[m[2]:m[3]]), value) {
			found(m[1])
		}
	}
	return at
}

// given is a name with a value in a text: NAME=value, --flag=value, a parameter of an address, a setting of one host
// (//host/:_authToken=value).
var given = regexp.MustCompile(`(?:^|[\s,;&?:])(-{0,2}[A-Za-z_][\w.-]*)=`)

// Names are the places of the names text gives a value with a =. The value starts after that sign, which follows the name.
func Names(text string) []Span {
	var out []Span
	for _, m := range given.FindAllStringSubmatchIndex(text, -1) {
		out = append(out, Span{m[2], m[3]})
	}
	return out
}

// Given is where in text the first value starts that the text gives with a = to a name that says it is a secret, -1 for none.
func Given(text string) int {
	for _, name := range Names(text) {
		at := name.J + len("=")
		value := text[at:]
		if strings.HasPrefix(value, "=") || strings.HasPrefix(value, Mark) || value == "" || !Named(text[name.I:name.J]) { // a comparison, or withheld already
			continue
		}
		if end := strings.IndexAny(value, "&;, \t\n"); end >= 0 {
			value = value[:end]
		}
		if !plain(value) && !filled.MatchString(value) && !quantity(wordsOf(text[name.I:name.J]), strings.Trim(value, `"'`)) {
			return at
		}
	}
	return -1
}

// wordsOf are the words of a name in capitals: parted by what is no letter or digit, and where small letters go over into
// capitals.
func wordsOf(name string) []string {
	var out []string
	var word []rune
	end := func() {
		if len(word) > 0 {
			out = append(out, strings.ToUpper(string(word)))
		}
		word = nil
	}
	runes := []rune(name)
	for i, r := range runes {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			end()
			continue
		case unicode.IsUpper(r) && i > 0 && (unicode.IsLower(runes[i-1]) || unicode.IsUpper(runes[i-1]) && i+1 < len(runes) && unicode.IsLower(runes[i+1])):
			end()
		}
		word = append(word, r)
	}
	end()
	return out
}

// endings are the words that say it of a name written as one word too: PGPASSWORD, AUTHTOKEN, requirepass. KEY and PASS alone end
// others (monkey, bypass).
var endings = []string{"PASSWORD", "PASSWD", "PASSPHRASE", "SECRET", "TOKEN", "MNEMONIC", "PRIVATEKEY", "SECRETKEY", "ACCESSKEY", "APIKEY", "REQUIREPASS", "STOREPASS", "KEYPASS"}

// joined reports a word that ends in one of them.
func joined(words []string) bool {
	return slices.ContainsFunc(words, func(w string) bool {
		return slices.ContainsFunc(endings, func(end string) bool { return strings.HasSuffix(w, end) || strings.HasSuffix(w, end+"S") })
	})
}

// numberedPK is one of several private keys (PK1, PK2). Of the other words a number makes another name: AUTH0 is a company.
var numberedPK = regexp.MustCompile(`^PK\d+$`)

// has reports one of the list among the words, in the singular or the plural.
func has(words, list []string) bool {
	return slices.ContainsFunc(words, func(w string) bool {
		return slices.Contains(list, w) || slices.Contains(list, strings.TrimSuffix(w, "S")) || slices.Contains(list, "PK") && numberedPK.MatchString(w)
	})
}

var (
	reference = regexp.MustCompile(`^\$(\w+|\{!?\w+\})$`)
	address   = regexp.MustCompile(`^0x[0-9a-fA-F]{40}$`)
	filePath  = regexp.MustCompile(`^(~|\.|\.\.|\$\w+|\$\{\w+\})?/[\w./@${} -]*$`)
	yesOrNo   = []string{"", "0", "1", "true", "false", "yes", "no", "on", "off", "none"} // none: that there is no secret
)

// plain reports a text that is no secret even where the name says so: it says where the value is (a variable, a path), whose
// it is (an address: of a token, of an account), or yes or no.
func plain(text string) bool {
	return slices.Contains(yesOrNo, strings.ToLower(text)) || reference.MatchString(text) || address.MatchString(text) || filePath.MatchString(text) && !random(text)
}

var (
	digits = regexp.MustCompile(`[0-9a-fA-F]+`)
	forms  = []*regexp.Regexp{
		phrase,
		pem,
		regexp.MustCompile(`\beyJ[\w-]+\.[\w-]+\.[\w-]*`),      // a signed web token (RFC 7519): eyJ is {" in base 64
		regexp.MustCompile(`\b(AKIA|ASIA)[0-9A-Z]{16}\b`),      // AWS
		regexp.MustCompile(`\b(gh[pousr]_|github_pat_)\w{16}`), // GitHub
		regexp.MustCompile(`\b[sr]k_(live|test)_\w{8}`),        // Stripe
		regexp.MustCompile(`\bxox[a-z]-\w{8}`),                 // Slack
		issued,
	}
	phrase = regexp.MustCompile(`\b[a-z]{3,8}([ \t]+[a-z]{3,8}){11}\b`) // twelve words and more on one line, what a wallet's keys are made from (BIP 39: 3 to 8 letters each)
	pem    = regexp.MustCompile(`-{5}BEGIN [A-Z ]*PRIVATE KEY`)         // PEM (RFC 7468)
	// issued are the forms other issuers give their tokens, each with its fixed beginning and the length it has at the least.
	issued = regexp.MustCompile(`\b(?:` + strings.Join([]string{
		`[a-z]{2,8}_[A-Za-z0-9]{36}\b`,                    // npm, GitHub: a short word, and 36 letters and digits of which six are a checksum
		`dckr_[po]at_[\w-]{20}`,                           // Docker: of a person, of an organization
		`pypi-[\w-]{50}`,                                  // PyPI and TestPyPI
		`AIza[\w-]{35}`,                                   // Google: an API key
		`GOCSPX-[\w-]{28}`,                                // Google: the secret of an OAuth client
		`ya29\.[\w-]{20}`,                                 // Google: an access token
		`sk-ant-[\w-]{20}`,                                // Anthropic
		`sk-(?:proj|svcacct|admin)-[\w-]{20}`,             // OpenAI
		`sk-[A-Za-z0-9]{48}`,                              // OpenAI, before it had projects
		`pplx-[A-Za-z0-9]{48}`,                            // Perplexity
		`hf_[A-Za-z0-9]{34}`,                              // Hugging Face
		`gl(?:pat|dt|rt|cbt|ptt|soat|agent|ft)-[\w-]{16}`, // GitLab: of a person, a deployment, a runner, a job, a trigger, a service account, an agent, a feed
		`ATATT3[\w-]{40}`,                                 // Atlassian
		`AKCp[A-Za-z0-9]{69}`,                             // Artifactory
		`SG\.[\w-]{22}\.[\w-]{43}`,                        // SendGrid
		`shp(?:at|ca|pa|ss)_[0-9a-fA-F]{32}`,              // Shopify
		`whsec_[A-Za-z0-9+/]{32}`,                         // Stripe: the secret of a webhook
		`xapp-[0-9]-[A-Z0-9]+-[0-9]+-[0-9a-f]{32}`,        // Slack: of an app
		`hvs\.[\w-]{24}`,                                  // HashiCorp Vault
		`[A-Za-z0-9]{14}\.atlasv1\.[\w-]{60}`,             // HashiCorp Terraform
		`rubygems_[0-9a-f]{48}`,                           // RubyGems
		`cio[A-Za-z0-9]{32}\b`,                            // crates.io
		`dapi[0-9a-f]{32}`,                                // Databricks
		`do[opr]_v1_[0-9a-f]{64}`,                         // DigitalOcean
		`dt0c01\.[A-Za-z0-9]{24}\.[A-Za-z0-9]{64}`,        // Dynatrace
		`(?:fo1|fm1[ar]|fm2)_[\w+/-]{43}`,                 // Fly.io
		`lin_api_[A-Za-z0-9]{40}`,                         // Linear
		`ntn_[0-9]{11}[A-Za-z0-9]{35}`,                    // Notion
		`glsa_[A-Za-z0-9]{32}_[0-9a-fA-F]{8}`,             // Grafana: of a service account
		`glc_[A-Za-z0-9+/]{32}`,                           // Grafana Cloud
		`NRAK-[A-Z0-9]{27}`,                               // New Relic
		`sntryu_[0-9a-f]{64}`,                             // Sentry: of a person
		`sntrys_eyJ[\w+/=]{20}`,                           // Sentry: of an organization
		`PMAK-[0-9a-f]{24}-[0-9a-f]{34}`,                  // Postman
		`pul-[0-9a-f]{40}`,                                // Pulumi
		`ops_eyJ[\w+/-]{40}`,                              // 1Password: of a service account
		`AGE-SECRET-KEY-1[0-9A-Z]{58}`,                    // age
		`[0-9]{8,10}:AA[\w-]{33}`,                         // Telegram: of a bot
	}, "|") + `)`)
	login = regexp.MustCompile(`(?:^|[^\w:/@.-])([\w.+-]+):([^$/\s:@"'][^/\s:@"']*)@([\w.-]+)`) // user:password@host
	old   = regexp.MustCompile(`\b[0-9a-f]{40}@[\w.-]+(:\d+)?`)                                 // the same with a token, which takes no port
	link  = regexp.MustCompile(`://[^/\s?#"']+[/?#][^\s"']*`)
)

// Lengths of a key in hexadecimal digits: of 32 bytes, and of 32 with the public half after them.
const keyDigits, pairDigits = 64, 128

// formed reports a secret by its form. hash says that the name says a hash.
func formed(text string, hash bool) bool {
	var hashes map[int]bool
	for _, at := range digits.FindAllStringIndex(text, -1) {
		n := at[1] - at[0]
		if n != keyDigits && n != pairDigits || hash || strings.HasSuffix(text[:at[0]], "sha256:") {
			continue
		}
		if hashes == nil {
			hashes = explored(text)
		}
		if !hashes[at[0]] {
			return true
		}
	}
	if len(Logins(text)) > 0 {
		return true
	}
	if slices.ContainsFunc(forms, func(r *regexp.Regexp) bool { return r.MatchString(text) }) {
		return true
	}
	if slices.ContainsFunc(login.FindAllStringSubmatch(text, -1), func(m []string) bool { return m[1] != "mailto" && m[3] != "sha256" }) ||
		slices.ContainsFunc(old.FindAllStringSubmatch(text, -1), func(m []string) bool { return m[1] == "" }) {
		return true
	}
	return keyed(text)
}

// keyed reports an address in text with a provider's key behind its host, in the path or the query
// (https://eth-mainnet.g.alchemy.com/v2/<key>).
func keyed(text string) bool { return len(providerKeys(text)) > 0 }

// providerKeys are the places of such keys in text.
func providerKeys(text string) []Span {
	var out []Span
	hashes := explored(text)
	for _, m := range link.FindAllStringIndex(text, -1) {
		from := m[0] + len("://")
		from += strings.IndexAny(text[from:m[1]], "/?#") + 1
		for _, p := range pieces.FindAllStringIndex(text[from:m[1]], -1) {
			at := Span{from + p[0], from + p[1]}
			if word := text[at.I:at.J]; random(word) && !hashes[at.I] && (!strings.HasPrefix(word, "0x") || !hashes[at.I+len("0x")]) {
				out = append(out, at)
			}
		}
	}
	return out
}

// explorer is a page of a block explorer on a transaction or a block (EIP-3091): what it names is a hash.
var explorer = regexp.MustCompile(`://[^\s"'?#]*/(?:tx|block)/(?:0x)?([0-9a-fA-F]{64})(?:[^\w-]|$)`)

// explored is where the hashes start that such pages in text name.
func explored(text string) map[int]bool {
	out := map[int]bool{}
	for _, m := range explorer.FindAllStringSubmatchIndex(text, -1) {
		out[m[2]] = true
	}
	return out
}

// versioned is an address whose path has a segment of a key's length after its version, however it is written (a provider's key may
// be a UUID).
var versioned = regexp.MustCompile(`(?i)://\S*/v\d+/[0-9a-z_-]{20,}`)

// Address reports an address in text that carries what its host asks for: a login, a parameter named as a credential, or a
// provider's key. The public key of a node's peer is none. It is for a value that may be one: a long name after a version is taken
// for a key too, where Value looks at its letters.
func Address(text string) bool {
	return !Peers(text) && (WithoutCredentials(text) != text || keyed(text) || versioned.MatchString(text))
}

// keyHex is a key's form in a value that code reads as one: 32 bytes or more in hexadecimal, alone or in a list.
var keyHex = regexp.MustCompile(`[0-9a-fA-F]{64,}`)

// around is what may stand on both sides of a key in a text: its quotes, and the brackets of a list.
const around = " \t\r\n\"'[]"

// Key reports a text that has a key's form in it, or that is the words one is made of and nothing else. It is for a value that code may read as a
// key: a hash has the form too, where Value tells them apart by the name.
func Key(text string) bool { return keyHex.MatchString(text) || words(text) }

// words reports the words a wallet's keys are made of, as ownKey has them (BIP 39, whose English words have 3 to 8 small letters): parted by white
// space, lines among it, or by commas as a list has them, in quotes or not; or several such phrases with commas between them. A sentence has a
// capital, a comma, a shorter word or another count. Left out: the lists of other languages, words in capitals, and a phrase with its password after it.
func words(text string) bool {
	var items []string
	one := true // each item is one word
	for _, item := range strings.Split(text, ",") {
		if w := strings.Fields(strings.Trim(item, around)); len(w) > 0 {
			items, one = append(items, strings.Join(w, " ")), one && len(w) == 1
		}
	}
	if one {
		return ownKey.MatchString(strings.Join(items, " "))
	}
	return !slices.ContainsFunc(items, func(i string) bool { return !ownKey.MatchString(i) })
}

var (
	pieces = regexp.MustCompile(`[A-Za-z0-9_-]{20,}`)
	run    = regexp.MustCompile(`[A-Za-z0-9]{20,}`)
	commit = regexp.MustCompile(`^(0x)?[0-9a-f]{40}$`)
)

// random reports a part of 20 or more letters and digits mixed, as what a node provider's address ends in: a run of them, or
// with - and _ between them where there are small letters, capitals and digits. A commit or an address, 40 hexadecimal
// digits, is none.
func random(text string) bool {
	mixed := func(s string, all bool) bool {
		small, large, digit := strings.ContainsFunc(s, unicode.IsLower), strings.ContainsFunc(s, unicode.IsUpper), strings.ContainsFunc(s, unicode.IsDigit)
		return digit && (small && large || !all && (small || large))
	}
	return slices.ContainsFunc(pieces.FindAllString(text, -1), func(s string) bool {
		return !commit.MatchString(s) && (mixed(s, true) || slices.ContainsFunc(run.FindAllString(s, -1), func(r string) bool { return mixed(r, false) }))
	})
}
