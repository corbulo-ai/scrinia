package ciworkflow

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const (
	gh      = "cli.github.com/manual/gh_release_create, gh_release_upload, gh_help_environment"
	docker  = "docs.docker.com/reference/cli/docker"
	forge   = "github.com/foundry-rs/foundry v1.8.5 crates/forge/src/cmd/create.rs, crates/script/src/lib.rs (should_broadcast), crates/wallets/src/opts.rs, wallet_multi/mod.rs"
	ownRepo = "${{ github.repository }}"
)

// publishes are the commands and actions known to send something out of the repository.
var publishes = &c.PublishRules{Commands: []c.PublishRule{
	{Words: []string{"npm", "publish"}, What: model.PublishedPackage, Package: true, Manifest: "package.json", Files: []string{".npmrc"}, Into: []string{"--registry"}, Env: []string{"npm_config_registry", "NPM_CONFIG_REGISTRY"}, Default: "https://registry.npmjs.org/",
		Values: []string{"--access", "--tag", "--otp", "--provenance-file", "--loglevel", "--cache", "--userconfig"},
		Alone:  []string{"--provenance", "--no-provenance", "--json", "--foreground-scripts", "--ignore-scripts", "--no-git-checks", "-f", "--force", "-s", "--silent", "-q", "--quiet"},
		Dry:    []string{"--dry-run"}, Unsaid: "the token of the file of settings npm reads",
		Source: "npm 11.19 lib/commands/publish.js, lib/utils/oidc.js, npm-registry-fetch lib/index.js (pickRegistry), lib/auth.js"},
	{Words: []string{"cargo", "publish"}, What: model.PublishedPackage, Into: []string{"--index", "--registry"}, Env: []string{"CARGO_REGISTRY_DEFAULT"}, Default: "crates.io", Manifest: "Cargo.toml", Files: []string{".cargo/config.toml", ".cargo/config"}, Apart: []string{"-p", "--package", "--manifest-path", "--workspace"},
		Values: []string{"-p", "--package", "--exclude", "-F", "--features", "-j", "--jobs", "--target", "--target-dir", "--manifest-path", "--color"},
		Alone:  []string{"--no-verify", "--allow-dirty", "-v", "-vv", "--verbose", "-q", "--quiet", "--workspace", "--all-features", "--no-default-features", "--keep-going", "--locked", "--offline", "--frozen"},
		Dry:    []string{"-n", "--dry-run"}, Token: []string{"--token"}, TokenEnv: []string{"CARGO_REGISTRY_TOKEN"}, TokenOf: "CARGO_REGISTRIES_*_TOKEN", Unsaid: "what cargo login kept",
		Source: "doc.rust-lang.org/cargo/commands/cargo-publish.html, reference/config.html (registry.token, registries.<name>.token, registry.default), reference/manifest.html (publish)"},
	{Words: []string{"cargo", "login"}, Login: true, Into: []string{"--registry"}, Default: "crates.io", Source: "doc.rust-lang.org/cargo/commands/cargo-login.html: the token is the operand, else read from what it is given"},
	{Words: []string{"docker", "login"}, Login: true, Operand: true, Values: []string{"-u", "--username"}, Token: []string{"-p", "--password"}, Stdin: []string{"--password-stdin"}, Image: true, Source: docker + "/login"},
	dockerPush("docker", "push"), dockerPush("docker", "image", "push"), dockerPush("docker", "manifest", "push"),
	{Words: []string{"docker", "buildx", "imagetools", "create"}, What: model.PublishedImage, Image: true, Into: []string{"-t", "--tag"}, Elsewhere: "a tag it is given", Dry: []string{"--dry-run"},
		Values: []string{"--annotation", "--builder", "-f", "--file", "--metadata-file", "-p", "--platform", "--progress"}, Alone: []string{"--append", "-D", "--debug", "--prefer-index"}, Source: docker + "/buildx/imagetools/create"},
	dockerBuild("docker", "buildx", "build"), dockerBuild("docker", "build"),
	{Words: []string{"gh", "release", "create"}, What: model.PublishedRelease, Into: []string{"-R", "--repo"}, Env: []string{"GH_REPO"}, Default: ownRepo, TokenEnv: []string{"GH_TOKEN", "GITHUB_TOKEN"}, Unsaid: "what gh was logged in with",
		Values: []string{"--discussion-category", "-n", "--notes", "-F", "--notes-file", "--notes-start-tag", "--target", "-t", "--title"},
		Alone:  []string{"-d", "--draft", "--generate-notes", "--latest", "-p", "--prerelease", "--verify-tag", "--fail-on-no-commits"}, Source: gh},
	{Words: []string{"gh", "release", "upload"}, What: model.PublishedRelease, Into: []string{"-R", "--repo"}, Env: []string{"GH_REPO"}, Default: ownRepo, TokenEnv: []string{"GH_TOKEN", "GITHUB_TOKEN"}, Unsaid: "what gh was logged in with",
		Alone: []string{"--clobber"}, Source: gh},
	{Words: []string{"forge", "script"}, What: model.PublishedContract, Needs: []string{"--broadcast", "--resume"}, Into: forgeInto, Env: []string{"FOUNDRY_ETH_RPC_URL"}, Elsewhere: "eth_rpc_url of foundry.toml, or the script,", Values: append([]string{"--tc", "--target-contract", "-s", "--sig"}, forgeValues...),
		Alone: forgeAlone, Token: forgeKeys, TokenEnv: forgeKeyEnv, Unsaid: "the key it signs with: no flag names it, and the script may read one", Source: forge},
	{Words: []string{"forge", "create"}, What: model.PublishedContract, Needs: []string{"--broadcast"}, Into: forgeInto, Env: []string{"FOUNDRY_ETH_RPC_URL"}, Elsewhere: "eth_rpc_url of foundry.toml, or the script,", Values: forgeValues,
		Alone: forgeAlone, Token: forgeKeys, TokenEnv: forgeKeyEnv, Unsaid: "the key it signs with: no flag names it", Source: forge},
}, Actions: []c.PublishAction{
	{Name: "actions/setup-node", Versions: []string{"v1", "v2", "v3", "v4", "v5", "v6", "v7"}, Releases: released("actions/setup-node"), Login: true, Package: true, Into: []string{"registry-url"}, Scope: "scope", TokenEnv: []string{"NODE_AUTH_TOKEN"},
		Source: "github.com/actions/setup-node src/authutil.ts of v1 to v7: the .npmrc it writes states the registry and the token as that variable, for a scope where one is given"},
	{Name: "docker/login-action", Versions: []string{"v1", "v2", "v3", "v4"}, Releases: released("docker/login-action"), Login: true, Into: []string{"registry"}, Token: []string{"password"}, Image: true,
		Source: "github.com/docker/login-action action.yml of v1 to v4"},
	{Name: "docker/build-push-action", Versions: []string{"v2", "v3", "v4", "v5", "v6", "v7"}, Releases: released("docker/build-push-action"), What: model.PublishedImage, When: "push", Outputs: "outputs", Into: []string{"tags"}, Image: true,
		Source: "github.com/docker/build-push-action action.yml of v2 to v7; v1 logs in itself, by other inputs"},
	{Name: "depot/build-push-action", Versions: []string{"v1"}, Releases: released("depot/build-push-action"), What: model.PublishedImage, When: "push", Outputs: "outputs", Into: []string{"tags"}, Image: true,
		Source: "github.com/depot/build-push-action action.yml of v1"},
	{Name: "docker/bake-action", Versions: []string{"v1", "v2", "v3", "v4", "v5", "v6", "v7"}, Releases: released("docker/bake-action"), What: model.PublishedImage, When: "push", Elsewhere: bakeFiles, Image: true, Source: "github.com/docker/bake-action action.yml of v1 to v7"},
	{Name: "depot/bake-action", Versions: []string{"v1"}, Releases: released("depot/bake-action"), What: model.PublishedImage, When: "push", Elsewhere: bakeFiles, Image: true, Source: "github.com/depot/bake-action action.yml of v1"},
	{Name: "softprops/action-gh-release", Versions: []string{"v1", "v2", "v3"}, Releases: released("softprops/action-gh-release"), What: model.PublishedRelease, Into: []string{"repository"}, Default: ownRepo,
		Token: []string{"token"}, TokenEnv: []string{"GITHUB_TOKEN"}, TokenDefault: "${{ github.token }}",
		Source: "github.com/softprops/action-gh-release src/util.ts of v1 to v3: of the variable and the input v1 takes the first, v3 the second"},
}, Names: []c.NamingAction{{Name: "docker/metadata-action", Images: "images", Outputs: []string{"tags", "json"}, Source: "github.com/docker/metadata-action action.yml: tags are those of images"}},
	Keeps: []string{"docker", "echo", "printf"}, Prints: []string{"echo", "printf"}}

const bakeFiles = "the file of targets, and what its input set gives"

func dockerPush(words ...string) c.PublishRule {
	return c.PublishRule{Words: words, What: model.PublishedImage, Image: true, Operand: true, Values: []string{"--platform"}, Alone: []string{"-a", "--all-tags", "-q", "--quiet", "-p", "--purge", "--insecure"}, Source: docker}
}

func dockerBuild(words ...string) c.PublishRule {
	return c.PublishRule{Words: words, What: model.PublishedImage, Image: true, Needs: []string{"--push"}, Into: []string{"-t", "--tag"}, Elsewhere: "an output it is given",
		Values: []string{"-f", "--file", "--build-arg", "--platform", "--target", "--cache-from", "--cache-to", "--label", "--annotation", "--builder", "--secret", "--ssh", "--progress", "--provenance", "--sbom", "--network",
			"--build-context", "--iidfile", "--metadata-file", "--add-host", "--shm-size", "--ulimit"},
		Alone: []string{"--pull", "--no-cache", "--load", "-q", "--quiet"}, Source: docker + "/buildx/build"}
}

var (
	forgeInto   = []string{"-r", "--rpc-url", "--fork-url"}
	forgeKeys   = []string{"--private-key", "--private-keys", "--mnemonic", "--mnemonics", "--mnemonic-path", "--mnemonic-paths", "--keystore", "--keystores", "--account", "--accounts"}
	forgeKeyEnv = []string{"ETH_KEYSTORE", "ETH_KEYSTORE_ACCOUNT"}
	forgeValues = []string{"--constructor-args-path", "--gas-price", "--gas-limit", "--priority-gas-price", "--value", "--nonce", "--timeout", "-e", "--etherscan-api-key", "--chain", "--chain-id", "--verifier", "--verifier-url",
		"--from", "--sender", "--password", "--password-file", "--use", "--evm-version", "--optimizer-runs", "--libraries", "--root", "-g", "--gas-estimate-multiplier", "--retries", "--delay", "--fork-block-number", "--mnemonic-indexes", "--mnemonic-passphrases", "--mnemonic-derivation-paths"}
	forgeAlone = []string{"--verify", "--legacy", "--unlocked", "--json", "--slow", "--batch", "--multi", "--non-interactive", "--skip-simulation", "--ffi", "--via-ir", "--force", "--no-cache", "--optimize", "-i", "--interactive", "-l", "--ledger", "-t", "--trezor",
		"--aws", "--gcp", "-v", "-vv", "-vvv", "-vvvv", "-vvvvv", "--constructor-args", "--disable-code-size-limit", "--offline"}
)
