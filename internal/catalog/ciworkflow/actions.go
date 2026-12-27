package ciworkflow

import (
	"strings"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
)

// runner is GitHub's runner, and those of Gitea and Forgejo, which give a step the same.
var runner = &c.RunnerRule{
	Workspace: c.RunnerPath{Variable: "GITHUB_WORKSPACE", Expression: "github.workspace"},
	Action:    c.RunnerPath{Variable: "GITHUB_ACTION_PATH", Expression: "github.action_path"}, ActionFiles: []string{"action.yml", "action.yaml"}, Inputs: "inputs.", Own: "./", Same: "$/", Images: "docker://", Nested: 9, Main: "main", Post: "post", Program: "node",
	Files: []c.RunnerPath{{Variable: "GITHUB_ENV", Expression: "github.env"}, {Variable: "GITHUB_PATH", Expression: "github.path"},
		{Variable: "GITHUB_OUTPUT", Expression: "github.output"}, {Variable: "GITHUB_STEP_SUMMARY"}, {Variable: "GITHUB_STATE"},
		{Variable: "RUNNER_TEMP", Expression: "runner.temp"}, {Variable: "HOME"}},
	Sets: "GITHUB_ENV", Paths: "GITHUB_PATH", Prints: "echo",
	Plain: []string{"github.sha", "github.run_id", "github.run_number", "github.run_attempt", "github.repository", "github.repository_owner",
		"github.repository_id", "github.actor", "github.event_name", "github.token", "github.server_url", "secrets.GITHUB_TOKEN", "runner.os", "runner.arch"},
	ImageInputs: []c.ActionImages{{Action: "docker/build-push-action", Input: "tags"}, {Action: "docker/metadata-action", Input: "images", AnyTag: true}},
	Shells:      []string{"bash", "sh"},
	Systems:     []string{"ubuntu", "macos", "linux"},
	Unread:      []string{"windows"},
	Writers:     []string{"push", "release", "workflow_dispatch", "repository_dispatch", "schedule", "create", "delete", "merge_group", "label", "milestone"},
	Forks:       []string{"pull_request", "pull_request_review", "pull_request_review_comment"}, Called: "workflow_call",
	Levels: 10, Declared: "on.workflow_call.inputs.", InputDefault: "default", InputType: "type", InputTruth: "boolean",
	Unsaid: map[string]string{"boolean": "false", "number": "0"}, Shared: []string{"github", "vars"},
	Types: "types", OfPulls: []string{"pull_request", "pull_request_target"},
	Marked:     []string{"labeled", "unlabeled", "assigned", "unassigned", "milestoned", "demilestoned"},
	Regardless: []string{"always", "cancelled", "failure"},
	Hosted:     []string{"ubuntu-", "macos-", "windows-"}, Sizes: []string{"-arm", "-large", "-xlarge", "-intel", "-slim"},
	EventName: "github.event_name", Repository: "github.repository", Identity: "id-token",
	Settled: []string{"github.repository", "github.repository_owner"}, Grants: []string{"write", "write-all"},
	Heads: []c.RunnerHead{
		{Events: []string{"pull_request", "pull_request_target", "pull_request_review", "pull_request_review_comment"}, Name: "github.event.pull_request.head.repo.full_name", Fork: "github.event.pull_request.head.repo.fork"},
		{Events: []string{"workflow_run"}, Name: "github.event.workflow_run.head_repository.full_name", Fork: "github.event.workflow_run.head_repository.fork"},
	},
	Source: "docs.github.com/en/actions/reference/workflows-and-actions: variables (GITHUB_ENV, GITHUB_PATH, GITHUB_WORKSPACE, RUNNER_TEMP), " +
		"workflow-commands (environment files), workflow-syntax (jobs.<job_id>.steps[*].shell and its defaults), contexts; actions/runner src/Runner.Common/Constants.cs (CompositeActionsMaxDepth) and src/Runner.Worker/Handlers/ScriptHandler.cs (a step of an action takes no default of the job), NodeScriptActionHandler.cs (the program of an action, its directory and variables); " +
		"github.com/docker/build-push-action README.md (tags), github.com/docker/metadata-action README.md (images); " +
		"reusing-workflow-configurations (what a called workflow is given: levels, env, github context, permissions), workflow-syntax (on.workflow_call.inputs); " +
		"security-guides: script injections (the contexts another person writes); organizations/repository-roles (who may write, merge, make labels and milestones: write; apply labels and milestones, assign: triage)",
}

// actions are the actions from outside whose work is known.
var actions = []c.ActionRule{
	{Name: "actions/checkout", Versions: []string{"v2", "v3", "v4", "v5", "v6", "v7"}, Releases: released("actions/checkout"), Checkout: &c.CheckoutForm{Path: "path", Repository: "repository", Version: "ref", Keeps: "clean", Own: []string{"github.repository"},
		Same: []string{"github.sha", "github.ref", "github.ref_name", "github.head_ref", "github.event.pull_request.head.sha", "github.event.pull_request.head.ref"}},
		Source: "github.com/actions/checkout README.md: Usage (repository, ref, path, clean), v2 to v7; v1 is a part of the runner"},
	{Name: "actions/setup-go", Versions: []string{"v1", "v2", "v3", "v4", "v5", "v6", "v7"}, Releases: released("actions/setup-go"), Outside: true, Sets: []string{"GOROOT", "GOTOOLCHAIN", "GOPATH", "GOBIN"},
		Source: "github.com/actions/setup-go src of v1 to v7: the toolchain in the runner's tool cache"},
	{Name: "actions/setup-node", Versions: []string{"v1", "v2", "v3", "v4", "v5", "v6", "v7"}, Releases: released("actions/setup-node"), Outside: true, Writes: []string{".yarn"}, SetsWith: "registry-url", SetsGiven: []c.ActionSet{{Name: "NODE_AUTH_TOKEN"}, {Name: "NPM_CONFIG_USERCONFIG", File: "RUNNER_TEMP/.npmrc"}},
		Source: "github.com/actions/setup-node src of v1 to v7: with cache: yarn it restores the packages yarn keeps, which may be .yarn/cache; authutil.ts: the .npmrc it writes stands in RUNNER_TEMP and holds a registry and the token's variable, nothing of scripts"},
	{Name: "foundry-rs/foundry-toolchain", Versions: []string{"v1"}, Releases: released("foundry-rs/foundry-toolchain"), Outside: true, Source: "github.com/foundry-rs/foundry-toolchain src of v1.0.0 to v1.9.2: ~/.foundry and the tool cache"},
	{Name: "dtolnay/rust-toolchain", Versions: []string{"v1", "1", "stable", "beta", "nightly", "master"}, Releases: released("dtolnay/rust-toolchain"), Outside: true, Sets: []string{"CARGO_HOME", "CARGO_INCREMENTAL", "CARGO_TERM_COLOR", "CARGO_REGISTRIES_CRATES_IO_PROTOCOL", "CARGO_HTTP_MULTIPLEXING"},
		Source: "github.com/dtolnay/rust-toolchain action.yml of v1 and of its branches, which are its versions by its README.md: one for each toolchain (stable, 1.97.1)"},
	{Name: "rui314/setup-mold", Versions: []string{"v1"}, Releases: released("rui314/setup-mold"), Outside: true, Source: "github.com/rui314/setup-mold action.yml of v1: /usr/local"},
	{Name: "mozilla-actions/sccache-action", Versions: []string{"v0.0"}, Releases: released("mozilla-actions/sccache-action"), Outside: true, Sets: []string{"SCCACHE_PATH", "ACTIONS_CACHE_URL", "ACTIONS_CACHE_SERVICE_V2", "ACTIONS_RESULTS_URL", "ACTIONS_RUNTIME_TOKEN"},
		Source: "github.com/mozilla-actions/sccache-action src/setup.ts of v0.0.1 to v0.0.11"},
	{Name: "swatinem/rust-cache", Versions: []string{"v2"}, Releases: released("swatinem/rust-cache"), Outside: true, Writes: []string{"target"}, Elsewhere: []string{"workspaces", "cache-directories"}, Sets: []string{"CACHE_ON_FAILURE", "CARGO_INCREMENTAL"},
		Source: "github.com/Swatinem/rust-cache src/restore.ts, src/config.ts (cachePaths) of v2; v1 takes its directories by other inputs"},
	{Name: "docker/setup-buildx-action", Versions: []string{"v1", "v2", "v3", "v4"}, Releases: released("docker/setup-buildx-action"), Outside: true,
		Source: "github.com/docker/setup-buildx-action src of v1 to v4, github.com/docker/actions-toolkit src/buildx/install.ts: ~/.docker, the tool cache and directories below the system's temporary one"},
	{Name: "actions/upload-artifact", Versions: []string{"v2", "v3", "v4", "v5", "v6", "v7"}, Releases: released("actions/upload-artifact"), Outside: true,
		Source: "github.com/actions/upload-artifact src of v2 to v7: it reads the files it is told; v1 is a part of the runner"},
}

// released is the tag of each commit that is a release of the action name.
func released(name string) map[string]string {
	out, of := map[string]string{}, ""
	for line := range strings.Lines(releases) {
		commit, tag, is := strings.Cut(strings.TrimSpace(line), " ")
		if !is {
			of = commit
		} else if of == name {
			out[commit] = tag
		}
	}
	return out
}
