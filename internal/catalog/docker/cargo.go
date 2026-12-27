package docker

import c "github.com/corbulo-ai/scrinia/internal/catalog"

// cargo builds the programs of a workspace's packages. Every rule was tried with the command itself: the files made were
// looked for where it says.
var cargo = c.BuildForm{
	Works: []c.BuildWork{
		{Names: []string{"build", "b"}, Profile: "dev"},
		{Names: []string{"run", "r"}, Profile: "dev", Runs: true},
		{Names: []string{"install"}, Profile: "release", From: []string{"--path"}},
		{Names: []string{"check", "c", "clippy", "fmt", "fetch", "tree", "metadata", "update", "vendor", "clean"}, Profile: "dev", Nothing: true},
	},
	Lead: "+", File: "Cargo.toml", Manifest: []string{"--manifest-path"},
	Profile: []string{"--profile"}, Release: []string{"--release", "-r"}, Optimised: "release", Plain: []string{"--debug"}, Unoptimised: "dev",
	Module: []string{"-p", "--package"}, All: []string{"--workspace", "--all"}, Except: []string{"--exclude"},
	Program: []string{"--bin"}, Example: []string{"--example"}, Programs: []string{"--bins"}, Examples: []string{"--examples"},
	Others:   []string{"--lib"},
	Features: []string{"--features", "-F"}, EveryFeature: []string{"--all-features"}, Bare: []string{"--no-default-features"},
	SetsSetting: "resolver", OneSet: "1",
	Machine: []string{"--target"}, Into: []string{"--target-dir"}, Settings: []string{"--config"},
	Alone: []string{"--locked", "--frozen", "--offline", "-q", "--quiet", "-v", "-vv", "--verbose", "--keep-going", "--timings", "--force", "-f",
		"--ignore-rust-version", "--no-track"},
	Values: []string{"-j", "--jobs", "--color", "--message-format", "-Z", "--lockfile-path"},
	Dir:    "target", Dirs: map[string]string{"dev": "debug", "test": "debug", "bench": "release"}, Samples: "examples",
	Bin: "bin", Root: []string{"--root"}, RootEnv: []string{"CARGO_INSTALL_ROOT", "CARGO_HOME"}, Roots: []string{"/usr/local/cargo", "/root/.cargo"},
	IntoEnv: []string{"CARGO_TARGET_DIR", "CARGO_BUILD_TARGET_DIR"}, MachineEnv: []string{"CARGO_BUILD_TARGET"},
	FlagsEnv:   []string{"CARGO_ENCODED_RUSTFLAGS", "RUSTFLAGS", "CARGO_BUILD_RUSTFLAGS"},
	SettingEnv: "CARGO_PROFILE_", Decides: []string{"OVERFLOW_CHECKS", "INHERITS"},
	Words:   []string{"overflow-checks", "overflow_checks", "debug-assertions", "debug_assertions", "opt-level", "opt_level", "inherits", "rustflags", "-O", "@"},
	Configs: []string{".cargo/config", ".cargo/config.toml"}, HomeConfigs: []string{"config", "config.toml"}, HomeEnv: []string{"CARGO_HOME"},
	IntoSetting: "build.target-dir", MachineSetting: "build.target", Places: []string{"target-dir", "build.target", "build=", "build ="},
	ChosenSetting: "default-run", ModulesSetting: "default-members",
}

const cargoSource = "doc.rust-lang.org/cargo/commands/cargo-build.html, cargo-run, cargo-install; reference/config.html, environment-variables.html; the files cargo 1.101 makes"
