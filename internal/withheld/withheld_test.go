package withheld

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestValue: each form of the rule beside a near miss. The values are made up here.
func TestValue(t *testing.T) {
	t.Parallel()
	const (
		hex64   = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
		id      = "00112233445566778899aabbccddeeff00112233"
		address = "0x00112233445566778899aabbccddeeff00112233"
		words   = "apple banana cherry orange lemon melon grape peach plum mango papaya fig"
	)
	for _, c := range []struct {
		name, text string
		want       Reason
	}{
		{"PRIVATE_KEY", "abc", ByName},
		{"privateKey", "abc", ByName},
		{"RPCApiKeys", "abc", ByName},
		{"--password", "abc", ByName},
		{"db.credentials", "abc", ByName},
		{"PK", "abc", ByName},
		{"PK1", "abc", ByName},
		{"AUTH0_DOMAIN", "a.example", No},
		{"KEYRING", "test", No}, // no word of the list
		{"MONKEY", "abc", No},
		{"COMPASS", "north", No},
		{"PRIVATE_KEY", "$DEPLOYER_KEY", No},
		{"PRIVATE_KEY", "${DEPLOYER_KEY}", No},
		{"PRIVATE_KEY", "${DEPLOYER_KEY:-abc}", ByName},
		{"KEY_FILE", "/run/secrets/key", No},
		{"KEY_FILE", "$HOME/keys/validator.json", No},
		{"KEY", "/abcDEF123456ghiJKL7890mnop", ByName}, // starts as a path does, and is none
		{"FEE_TOKEN", address, No},
		{"USE_AUTH", "true", No},
		{"PASS", "", No},
		{"X", hex64, ByForm},
		{"X", "--key=0x" + hex64 + " --http", ByForm},
		{"X", hex64 + hex64, ByForm},
		{"X", hex64[1:], No},
		{"X", hex64 + "00", No},
		{"IMAGE", "geth@sha256:" + hex64, No},
		{"IMAGE", "docker://geth:v1@sha256:" + hex64, No},
		{"IMAGE", "docker://me:pw@h.example/geth:v1@sha256:" + hex64, ByForm},
		{"X", "https://me:pw@x@sha256:" + hex64, ByForm},
		{"TOKEN", "none", No},
		{"GENESIS_HASH", "0x" + hex64, No},
		{"--state-root", hex64, No},
		{"KEY_HASH", hex64, ByName},
		{"X", address, No},
		{"X", words[:strings.LastIndex(words, " ")] + " guava", ByForm},
		{"X", words[:strings.LastIndex(words, " ")], No},
		{"X", "run this again after the node has caught up with its peers and is not behind", No},
		{"X", "-----BEGIN EC PRIVATE KEY-----", ByForm},
		{"X", "-----BEGIN CERTIFICATE-----", No},
		{"X", "eyJhbGciOiJub25lIn0.eyJhIjoxfQ.", ByForm},
		{"X", "AKIA" + "ABCDEFGHIJKLMNOP", ByForm},
		{"X", "ghp_" + "abcdefghijklmnopqrst", ByForm},
		{"X", "sk_live_" + "abcdefgh", ByForm},
		{"X", "xoxb-" + "12345678", ByForm},
		{"X", "postgres://me:pw@db/x", ByForm},
		{"X", "postgres://me:$PW@db/x", No},
		{"X", "postgres://db:5432/x", No},
		{"X", "https://rpc.example/v3/0123456789abcdef0123456789abcdef", ByForm},
		{"X", "https://rpc.example/v2/aBc-123_dEf-456_gHi-789", ByForm},
		{"X", "https://rpc.example/?k=0123456789abcdef0123", ByForm},
		{"X", "https://example.org/dl/tool_nightly_linux_amd64.tar.gz", No},
		{"X", "https://example.org/raw/" + address[2:] + "/genesis.json", No},
		{"X", "https://0123456789abcdef0123.example.org/", No},
		{"CHAIN_ID", "8453", No},
		{"SEEDS", id + "@seed.example:26656", No},
		{"SEEDS", id + "@seed.example:26656, " + id + "@10.0.0.1:26656," + id + "@[::1]:26656", No},
		{"SEEDS", id + "@seed.example:26656," + id + "@seed.example", ByName},
		{"SEEDS", id + "@seed.example:26656,abc", ByName},
		{"SEEDS", "seed.example:26656", ByName},
		{"PEERS", id + "@seed.example:26656," + id + "@10.0.0.1:26656", No},
		{"BOOTNODES", "enode://" + hex64 + hex64 + "@10.0.0.1:30303?discport=30301", No},
		{"BOOTNODES", "enode://" + hex64 + "@10.0.0.1:30303", ByForm}, // half a key
		{"X", id + "@github.com", ByForm},
		{"X", "https://" + id + "@github.com/a/b", ByForm},
		{"X", "me:pw@db.example", ByForm},
		{"X", "me:pw@tcp(db.example)/x", ByForm},
		{"X", "me:$PW@db.example", No},
		{"X", "git@github.com:a/b.git", No},
		{"X", "mailto:me@example.org", No},
		{"X", "geth:v1@sha256:" + hex64, No},
	} {
		require.Equal(t, c.want, Value(c.name, c.text), "%s=%s", c.name, c.text)
	}
}

// TestValue_issued: a token as its issuer writes it is one whatever it is given to, and one that is too short for it is none. The letters
// are made up here, and put together so that no reader of this file takes one for a token.
func TestValue_issued(t *testing.T) {
	t.Parallel()
	a := func(n int) string { return strings.Repeat("a", n) }
	for _, parts := range [][2]string{
		{"np" + "m_", a(36)}, {"dckr" + "_pat_", a(20)}, {"dckr" + "_oat_", a(20)}, {"pypi" + "-", a(50)}, {"AI" + "za", a(35)}, {"GOC" + "SPX-", a(28)},
		{"ya" + "29.", a(20)}, {"sk" + "-ant-", a(20)}, {"sk" + "-proj-", a(20)}, {"sk" + "-", a(48)}, {"pp" + "lx-", a(48)}, {"hf" + "_", a(34)},
		{"gl" + "pat-", a(7) + "-" + a(8)}, {"gl" + "dt-", a(16)}, {"gl" + "rt-", a(16)}, {"gl" + "cbt-", a(16)}, {"ATA" + "TT3", a(40)}, {"AK" + "Cp", a(69)},
		{"SG" + "." + a(22) + ".", a(43)}, {"shp" + "at_", a(32)}, {"wh" + "sec_", a(32)}, {"xa" + "pp-1-A1-1-", a(32)}, {"hv" + "s.", a(24)},
		{a(14) + ".atlas" + "v1.", a(60)}, {"rub" + "ygems_", a(48)}, {"ci" + "o", a(32)}, {"da" + "pi", a(32)}, {"do" + "p_v1_", a(64)},
		{"dt" + "0c01." + a(24) + ".", a(64)}, {"fo" + "1_", a(43)}, {"lin" + "_api_", a(40)}, {"nt" + "n_12345678901", a(35)}, {"gl" + "sa_" + a(32) + "_", a(8)},
		{"gl" + "c_", a(32)}, {"NR" + "AK-", strings.Repeat("A", 27)}, {"sn" + "tryu_", a(64)}, {"sn" + "trys_eyJ", a(20)}, {"PM" + "AK-" + a(24) + "-", a(34)},
		{"pu" + "l-", a(40)}, {"op" + "s_eyJ", a(40)}, {"AGE-SECRET-" + "KEY-1", strings.Repeat("A", 58)}, {"12345678" + ":AA", a(33)},
	} {
		token := parts[0] + parts[1]
		require.Equal(t, ByForm, Value("X", token), token)
		require.Equal(t, ByForm, Value("", "run --with "+token+" b"), token)
		require.Equal(t, No, Value("X", token[:len(token)-1]), "one letter short: %s", token)
	}
}

// TestValue_quantity: a name that says how much or how long gives a number or a duration that is no secret; any other value of it, and a number
// under a name that says a secret alone, is one.
func TestValue_quantity(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, text string
		want       Reason
	}{
		{"MAX_TOKENS", "4096", No},
		{"max_tokens", "4096", No},
		{"--max-tokens", "4096", No},
		{"maxTokens", "4096", No},
		{"TOKENS_PER_MINUTE", "90000", No},
		{"TOKEN_LIMIT", "100", No},
		{"TOKEN_TTL", "3600", No},
		{"TOKEN_TTL", "1h30m", No},
		{"JWT_EXPIRES_IN", "7d", No},
		{"JWT_EXPIRY", "15 minutes", No},
		{"PASSWORD_MIN_LENGTH", "12", No},
		{"PASSWORD_MAX", "64", No},
		{"MIN_PASSWORD_LENGTH", "12", No},
		{"KEY_ROTATION_DAYS", "90", No},
		{"KEY_SIZE", "2048", No},
		{"AUTH_TIMEOUT", "2.5", No},
		{"SECRETS_COUNT", "3", No},
		// a number, and nothing says how much of what
		{"PIN", "1234", ByName},
		{"DB_PASSWORD", "12345", ByName},
		{"TOKEN", "4096", ByName},
		{"TOKENS", "4096", ByName},
		{"API_KEY", "20", ByName},
		// the word stands before one secret: it may be whose it is
		{"MAX_PASSWORD", "1234", ByName},
		{"SECOND_PASSWORD", "1234", ByName},
		{"PASSWORD_SECOND", "1234", ByName},
		{"TOKEN_LIMIT_KEY", "1234", ByName},
		{"MAX_PASS", "1234", ByName},
		// no number and no duration
		{"MAX_TOKENS", "abc", ByName},
		{"TOKEN_TTL", "3600abc", ByName},
		{"PASSWORD_MIN_LENGTH", "12,hunter", ByName},
		// a number of a key's form is one, whatever the name says
		{"KEY_SIZE", strings.Repeat("1", 64), ByForm},
		{"LED_PIN", "1234", No},
	} {
		require.Equal(t, c.want, Value(c.name, c.text), "%s=%s", c.name, c.text)
	}
	for text, want := range map[string]int{
		"token_ttl: 3600": -1, "api_token: 3600": len("api_token: "), `{"token_ttl":"1h"}`: -1, `{"token":"1h"}`: len(`{"token":"`),
	} {
		require.Equal(t, want, Inside(text), text)
	}
	for text, want := range map[string]int{
		"MAX_TOKENS=4096 TOKEN_TTL=1h": -1, "MAX_TOKENS=4096 TOKEN=4096": len("MAX_TOKENS=4096 TOKEN="), "https://host/x?max_tokens=5": -1,
	} {
		require.Equal(t, want, Given(text), text)
	}
	require.Equal(t, "https://host.example/x?max_tokens=5&token="+Mark, Addresses("https://host.example/x?max_tokens=5&token=5"))
}

// TestInside: where the secret of a header or of a member of a JSON text starts, with | there, beside what stays.
func TestInside(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		"Authorization: |abc",
		"authorization:|abc",
		"Authorization: Bearer |abc",
		"Proxy-Authorization: Basic |abc",
		"X-Api-Key: |abc",
		"Api-Key: |abc",
		"PRIVATE-TOKEN: |abc",
		"Cookie: |a=b",
		"-H Accept:x -H 'X-Auth-Token: |abc'",
		`{"password":"|abc"}`,
		`{"user": "me", "password" : "|abc", "token": "d"}`,
		`{\"password\":\"|abc\"}`,
		`{\\\"api_key\\\": \\\"|abc\\\"}`,
		`{"private key":"|abc"}`,
		`{"accessToken":"|abc"}`,
		`{"client_secret":|abc}`,
		"Bearer |abc",
		"--auth Basic |abc",
		"password: |abc",
		"user: me\n  password: '|abc'\n",
		`user: me\ndb-password: |abc\n`,
		// what stays: it holds no value, or says where it comes from
		"Authorization: Bearer ${TOKEN}",
		"Authorization: Bearer %s",
		"Authorization:",
		"Content-Type: application/json",
		`{"password":"${PW}"}`,
		`{"password":"%s"}`,
		`{"password":""}`,
		`{"token":"0x00112233445566778899aabbccddeeff00112233"}`,
		`{"max_tokens":5}`,
		`{"use_token":true}`,
		"Bearer $TOKEN",
		"password: ${PW}",
		"password: %s",
		"password: /run/secrets/pw",
		"Enter a password: ",
		"key: abc",
		// forms no rule sees: they are stored
		`{"key":"abc"}`,
		`{"auth":"abc"}`,
		"me:abc",
		"<password>abc</password>",
		"the password is abc",
	} {
		want := strings.IndexByte(text, '|')
		require.Equal(t, want, Inside(strings.Replace(text, "|", "", 1)), text)
	}
}

// TestKey: a text of a key's form, whatever it is, beside the near misses.
func TestKey(t *testing.T) {
	t.Parallel()
	const hex64 = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
	const twelve = "apple banana cherry orange lemon melon grape peach plum mango papaya fig"
	const known = "test test test test test test test test test test test junk"
	for text, want := range map[string]bool{
		hex64: true, "0x" + hex64: true, "0X" + strings.ToUpper(hex64): true, "0x" + hex64 + ",0x" + hex64: true, "[0x" + hex64 + "]": true,
		hex64[:63]: false, "0x00112233445566778899aabbccddeeff00112233": false, "31337": false, "": false,
		twelve: true, strings.ReplaceAll(twelve, " ", ","): true, strings.ReplaceAll(twelve, " ", "  "): true,
		strings.TrimSuffix(twelve, " fig"): false,
		twelve + " " + twelve:              true, twelve + " lime olive pear": true, `"` + twelve + `"`: true, `'` + twelve + " " + twelve + `'`: true, // in quotes
		`["` + strings.ReplaceAll(twelve, " ", `", "`) + `"]`: true, `["` + twelve + `", "` + twelve + `", "` + twelve + `"]`: true, // a list of the words, and one of phrases
		strings.Replace(twelve, " grape", "\ngrape", 1): true, twelve + "\r\n" + twelve + "\n": true, // over two lines
		known: true, known + "\n": true,
		twelve + " lime": false, twelve + " " + twelve + " lime": false, "[]": false, " , ": false, // another count
		strings.Replace(twelve, "apple", "Apple", 1): false, strings.Replace(twelve, "melon", "melon,", 1): false, strings.Replace(twelve, "melon", "a", 1): false,
		twelve + " " + strings.Replace(twelve, "apple", "Apple", 1): false, twelve + ".": false, "say: " + twelve: false,
	} {
		require.Equal(t, want, Key(text), text)
	}
}

// TestAddress: each thing an address may carry for its host, beside an address without. The keys are made up here.
func TestAddress(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]bool{
		"https://me:abc@rpc.example.org":                                  true,
		"https://abc@rpc.example.org/x":                                   true,
		"https://rpc.example.org/?access_token=abc":                       true,
		"https://rpc.example.org/v2/abcdefghijklmnopqrstuvwxyz012345":     true,
		"https://rpc.example.org/v3/00112233-4455-6677-8899-aabbccddeeff": true,
		"https://rpc.example.org/AbCdEfGhIjKl0123456789MnOp/":             true,
		"a,https://rpc.example.org/v2/abcdefghijklmnopqrstuvwxyz012345":   true,
		"https://rpc.example.org/v2/mainnet":                              false,
		"https://rpc.example.org:8545":                                    false,
		"https://rpc.example.org/?chain=1":                                false,
		"ssh://git@example.org/org/repo":                                  false,
		"00112233445566778899aabbccddeeff00112233@192.0.2.1:26656":        false, // a node's peer
		"rpc.example.org": false,
		"":                false,
	} {
		require.Equal(t, want, Address(text), text)
	}
}

// TestGiven: where a value given to a secret's name starts, at the bar.
func TestGiven(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		"PORT=1 KEY=|abc", "--define=A,API_TOKEN=|abc", "https://host/x?a=1&access_token=|abc&b=2",
		"//registry.example/:_authToken=|abc", "//registry.example/:_password=|abc", "//registry.example/:always-auth=true", "//registry.example/:_authToken=${T}",
		"KEY=$A", "KEY=", "KEY==abc", "KEY=./a.pem", "PORT=1", "abc", "",
	} {
		at := strings.IndexByte(text, '|')
		require.Equal(t, at, Given(strings.Replace(text, "|", "", 1)), text)
	}
}

// TestValue_keyOfMap: the place of a key among others is no secret for the word KEY in its name; with any other word of a secret in the name,
// for a word alone, and for what looks drawn at random, it stays one.
func TestValue_keyOfMap(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]Reason{
		"counts_monthly.deployments": No, "redis_hll_counters.analytics.p_analytics_pipelines_monthly": No, "counts.i_ci_runners_28d.total_views2": No,
		"deployments": ByName, "counts_monthly": ByName, "opensesame": ByName,
		"kqzjxw.fhwqpt": ByName, "counts.zxcvbnm": ByName, "ab.cd.ef": ByName, "aB3dE5.monthly": ByName, "counts.a8f3k2m9x1": ByName, "Counts.Monthly": ByName,
		"counts.monthly=": ByName, "counts monthly.total": ByName, "counts.monthly.": ByName, "https://host.example/monthly": ByName,
		"monthly.00112233445566778899aabbccddeeff": ByName, "count.eyjhbgcioi.payload1234": ByName,
	} {
		require.Equal(t, want, Value("key_path", text), text)
	}
	const text = "counts_monthly.deployments"
	for name, want := range map[string]Reason{"KEY_NAME": No, "cacheKeyPrefix": No, "metric.key_path": No,
		"key": ByName, "keys": ByName, "private_key_path": ByName, "secret_key_name": ByName, "api_key_name": ByName, "access_key_name": ByName, "encryption_key_path": ByName,
		"key_password": ByName, "password": ByName, "key_path_secret": ByName, "token_key_path": ByName, "path_key": ByName} {
		require.Equal(t, want, Value(name, text), name)
	}
}
