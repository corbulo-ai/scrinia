package shell

import "github.com/corbulo-ai/scrinia/internal/withheld"

// Options are the options programs take a secret by, and those whose value is known to be none, from their manuals; of forge, cast
// and anvil from the help of 1.8.5. Of two rows that have an option the first counts. What no row has is judged by its name and form.
var Options = withheld.Options{
	{Flags: []string{"--password", "--token", "--secret", "--api-key", "--private-key"}, After: []string{"script"}, Programs: []string{"forge"}, Several: true},
	{Programs: []string{"forge"}, After: []string{"script"}, Several: true, Flags: []string{"--private-keys", "--mnemonics", "--mnemonic-passphrases"}},
	{Flags: []string{"--password", "--token", "--secret", "--api-key", "--private-key"}}, // by custom, whatever the program
	{
		Programs: []string{"curl"}, Letters: "uU", Alone: "#012346BGIJLMNORSVZafgijklnpqsv",
		Flags: []string{"--user", "--proxy-user", "--pass", "--proxy-pass", "--oauth2-bearer"},
	},
	{Programs: []string{"curl"}, Letters: "b", Alone: "#012346BGIJLMNORSVZafgijklnpqsv", Flags: []string{"--cookie"}, From: "="},
	{Programs: []string{"curl"}, Letters: "E", Alone: "#012346BGIJLMNORSVZafgijklnpqsv", Flags: []string{"--cert", "--proxy-cert"}, From: ":"},
	{Programs: []string{"wget"}, Letters: "u", Flags: []string{"--user", "--password", "--http-user", "--http-password", "--ftp-user", "--ftp-password", "--proxy-user", "--proxy-password"}},
	{ // -p alone asks for it: the next word is the database
		Programs: []string{"mysql", "mysqldump", "mysqladmin", "mysqlimport", "mysqlcheck", "mariadb", "mariadb-dump", "mariadb-admin"},
		Joined:   "p", Alone: "ABCEGHLNXbfiqrstvw", Flags: []string{"--password"},
	},
	{Programs: []string{"sshpass"}, Leads: true, Letters: "p", Alone: "v"},
	{
		Programs: []string{"docker", "podman", "buildah", "skopeo", "helm", "nerdctl", "oras", "crane", "cosign"}, After: []string{"login"},
		Letters: "p", Flags: []string{"--password"}, Input: []string{"--password-stdin"},
	},
	{ // a user's name with the password, and a key's file with its phrase
		Programs: []string{"podman", "buildah", "skopeo"}, From: ":",
		Flags: []string{"--creds", "--src-creds", "--dest-creds", "--decryption-key"},
	},
	{Programs: []string{"skopeo"}, Flags: []string{"--src-password", "--dest-password", "--src-registry-token", "--dest-registry-token", "--registry-token"}},
	{Programs: []string{"chpasswd"}, Logins: true},
	{Programs: []string{"sudo"}, Input: []string{"-S", "--stdin"}, Alone: "ABbEHiKklnNPsVv"},
	{Programs: []string{"passwd"}, Input: []string{"--stdin"}},
	{Programs: []string{"gpg", "gpg2"}, Input: []string{"--passphrase-fd"}},
	{Programs: []string{"ssh-add"}, Input: []string{"-"}},
	{Programs: []string{"gh"}, After: []string{"auth", "login"}, Input: []string{"--with-token"}},
	{Programs: []string{"gh"}, After: []string{"secret", "set"}, Letters: "b", Flags: []string{"--body"}, Input: []string{""}},
	{Programs: []string{"glab"}, After: []string{"auth", "login"}, Letters: "t", Input: []string{"--stdin"}},
	{Programs: []string{"wrangler"}, After: []string{"secret", "put"}, Input: []string{""}},
	{Programs: []string{"twine"}, After: []string{"upload"}, Letters: "p"},
	{Programs: []string{"az"}, After: []string{"login"}, Letters: "p"},
	{Programs: []string{"kubectl", "oc"}, After: []string{"create", "secret"}, Flags: []string{"--from-literal"}, From: "="},
	// a secret by its place: a token alone, and the value of a setting whose name says so
	{Programs: []string{"cargo"}, After: []string{"login"}, Operand: true, Others: []string{"--registry", "--config", "--color", "-Z"}, Input: []string{""}},
	{Programs: []string{"vault"}, After: []string{"login"}, Operand: true, Others: []string{"-method", "-path", "-address", "-namespace"}, Input: []string{"-"}},
	{Programs: []string{"aws"}, After: []string{"configure", "set"}, Setting: true, Others: []string{"--profile", "--region"}},
	{Programs: []string{"npm", "pnpm", "yarn"}, After: []string{"set"}, Setting: true, Others: []string{"--location", "--userconfig", "--registry", "-L"}},
	{Programs: []string{"pip", "pip3"}, After: []string{"config", "set"}, Setting: true},
	{Programs: []string{"poetry"}, After: []string{"config"}, Setting: true},
	{Programs: []string{"redis-cli"}, Flags: []string{"-a", "--pass"}},
	{ // -e is --etherscan-api-key, and --entropy of cast wallet new-mnemonic: what the words are made from
		Programs: []string{"forge", "cast"}, Letters: "e", Flags: []string{
			"--private-keys", "--raw-private-key", "--mnemonic", "--mnemonics", "--mnemonic-passphrase", "--mnemonic-passphrases", "--unsafe-password",
			"--unsafe-new-password", "--etherscan-api-key", "--verifier-api-key", "--jwt-secret", "--entropy", "--access-key", "--tempo.access-key",
			"--session-private-key", "--session-mnemonic", "--session-mnemonic-passphrase", "--session-password",
		},
	},
	{Programs: []string{"anvil"}, Letters: "m", Flags: []string{"--mnemonic", "--mnemonic-seed-unsafe"}},
	{Programs: []string{"openssl"}, Flags: []string{"-pass", "-passin", "-passout"}, Prefix: "pass:"}, // env:, file:, fd: and stdin say where it is
	{Programs: []string{"openssl"}, Flags: []string{"-k", "-K"}},

	{Shown: true, Flags: []string{"--salt"}}, // by custom, whatever the program
	{
		Programs: []string{"forge", "cast"}, Shown: true, Letters: "bB", Flags: []string{
			"--block", "--from-block", "--to-block", "--tx-hash", "--creation-transaction-hash", "--resume-tx-hash", "--init-code-hash",
			"--password-file", "--session-password-file", "--mnemonic-index", "--mnemonic-indexes", "--session-mnemonic-index",
			"--mnemonic-derivation-path", "--mnemonic-derivation-paths", "--key-type", "--fee-token", "--gas-token", "--tempo.fee-token", "--tempo.key-id",
			"--tempo.nonce-key", "--seed", "--fuzz-seed", "--symbolic-corpus-seed-limit",
		},
	},
	{Programs: []string{"anvil"}, Shown: true, Flags: []string{"--fork-transaction-hash", "--mnemonic-random"}},
	{Programs: []string{"cast"}, After: []string{"tx"}, Shown: true, Operands: true},
	{Programs: []string{"cast"}, After: []string{"receipt"}, Shown: true, Operands: true},
	{Programs: []string{"cast"}, After: []string{"run"}, Shown: true, Operands: true},
	{Programs: []string{"cast"}, After: []string{"trace"}, Shown: true, Operands: true},
	{Programs: []string{"cast"}, After: []string{"block"}, Shown: true, Operands: true},
	{Programs: []string{"cast"}, After: []string{"block-number"}, Shown: true, Operands: true},
	{Programs: []string{"cast"}, After: []string{"storage"}, Shown: true, Operands: true},
	{Programs: []string{"cast"}, After: []string{"proof"}, Shown: true, Operands: true},
	{Programs: []string{"cast"}, After: []string{"logs"}, Shown: true, Operands: true},
	{Programs: []string{"cast"}, After: []string{"events"}, Shown: true, Operands: true},
}
