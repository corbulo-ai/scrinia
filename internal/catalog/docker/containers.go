package docker

import (
	"maps"
	"slices"
	"strings"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// containers are the tools that build images and start containers. The flags are those docker 27 and docker-compose
// 1.29.2 print of themselves, of compose 5.6.1 those before its subcommand; those of its subcommands, of podman and of buildah are from their documentation.
var containers = []c.CommandRule{
	{Words: []string{"docker"}, Container: &c.ContainerForm{Builds: []string{"Dockerfile"},
		Flags: flags("-D --debug --tls --tlsverify", "--config -c --context -H --host -l --log-level --tlscacert --tlscert --tlskey", nil),
		Tasks: slices.Concat([]c.ContainerTask{{Words: []string{"compose"}, Of: services(serviceFiles)},
			{Words: []string{"buildx", "build"}, Does: model.ContainerDoesBuilds, Flags: build}}, images(build, start, enter), idle("", "context")),
	},
		Source: "docs.docker.com/reference/cli/docker (build, run, exec: the image or container is the first word that is no option, the words after it are the command)"},
	{Words: []string{"podman"}, Container: &c.ContainerForm{Builds: podmanFiles, Store: "podman", Local: "localhost/",
		Flags: flags("--remote --syslog --transient-store -r", "--cdi-spec-dir --cgroup-manager --config --conmon --connection --events-backend --hooks-dir --identity --imagestore --log-level --module "+
			"--network-config-dir --out --root --runroot --runtime --runtime-flag --ssh --storage-driver --storage-opt --tls-ca --tls-cert --tls-details --tls-key "+
			"--tmpdir --url --volumepath -c", nil),
		Tasks: images(podmanBuild, podmanStart, podmanEnter)},
		Source: "docs.podman.io/en/latest/markdown (podman-run.1, podman-build.1, podman-exec.1: docker's options and some more; -f: Containerfile, then Dockerfile; an image built without a registry is localhost/NAME). Options that change which word the image or the container is (exec --latest, run --rootfs), or the variables as a whole (--env-host, --unsetenv), are not listed: such a call is not read"},
	{Words: []string{"buildah"}, Container: &c.ContainerForm{Builds: podmanFiles, Store: "podman", Local: "localhost/", Tasks: []c.ContainerTask{
		{Words: []string{"build"}, Does: model.ContainerDoesBuilds, Flags: podmanBuild}, {Words: []string{"bud"}, Does: model.ContainerDoesBuilds, Flags: podmanBuild}}},
		Source: "github.com/containers/buildah: podman's build, in the same store"},
	// Of these only the name is known: a call of one has a row that says that it is not read.
	{Words: []string{"podman-compose"}, Container: &c.ContainerForm{}, Source: "github.com/containers/podman-compose"},
	{Words: []string{"nerdctl"}, Container: &c.ContainerForm{}, Source: "github.com/containerd/nerdctl"},
	{Words: []string{"docker-compose"}, Container: services(olderFiles),
		Source: "docs.docker.com/reference/cli/docker/compose; github.com/docker/compose 1.29.2 compose/cli/main.py, compose/config/config.py (SUPPORTED_FILENAMES)"},
}

// images are the subcommands of a tool of images, with the flags of its build, run and exec.
func images(build, start, enter map[string]c.ContainerFlag) []c.ContainerTask {
	return append([]c.ContainerTask{
		{Words: []string{"build"}, Does: model.ContainerDoesBuilds, Flags: build},
		{Words: []string{"image", "build"}, Does: model.ContainerDoesBuilds, Flags: build},
		{Words: []string{"builder", "build"}, Does: model.ContainerDoesBuilds, Flags: build},
		{Words: []string{"run"}, Does: model.ContainerDoesStarts, One: true, Flags: start},
		{Words: []string{"container", "run"}, Does: model.ContainerDoesStarts, One: true, Flags: start},
		{Words: []string{"exec"}, Does: model.ContainerDoesEnters, One: true, Flags: enter},
		{Words: []string{"container", "exec"}, Does: model.ContainerDoesEnters, One: true, Flags: enter},
		{Words: []string{"tag"}, Names: true},
		{Words: []string{"image", "tag"}, Names: true},
		{Words: []string{"container", "stop"}, Ends: true},
		{Words: []string{"container", "kill"}, Ends: true},
		{Words: []string{"container", "rm"}, Ends: true},
		{Words: []string{"container", "ls"}},
		{Words: []string{"container", "logs"}},
		{Words: []string{"container", "inspect"}},
		{Words: []string{"container", "prune"}},
	}, idle("stop kill rm", "pull push save login logout images image ps logs inspect info version wait port top stats events diff history search network volume system manifest rmi")...)
}

var (
	podmanFiles = []string{"Containerfile", "Dockerfile"}
	podmanBuild = with(build, "--all-platforms --compat-volumes --created-annotation --disable-compression --disable-content-trust --force-compression --help --http-proxy "+
		"--identity-label --inherit-labels --layers --no-hostname --no-hosts --omit-history --rewrite-timestamp --save-stages --skip-unused-stages --squash-all "+
		"--stage-labels --stdin --tls-verify -D -h",
		"--arch --authfile --cache-ttl --cap-add --cap-drop --cert-dir --cgroupns --compression-format --compression-level --cpp-flag --creds --cw "+
			"--decryption-key --device --dns --dns-option --dns-search --env --format --from --group-add --hooks-dir --ignorefile --iidfile --iidfile-raw "+
			"--inherit-annotations --ipc --jobs --layer-label --logfile --logsplit --manifest --metadata-file --no-cache-filter --os --os-feature --os-version --pid "+
			"--retry --retry-delay --runtime --runtime-flag --sbom-image-output --sbom-image-purl-output --sbom-merge-strategy --sbom-output --sbom-purl-output "+
			"--sbom-scanner-command --sbom-scanner-image --sign-by --source-date-epoch --source-policy-file --timestamp --unsetannotation --unsetenv --unsetlabel "+
			"--userns --userns-gid-map --userns-gid-map-group --userns-uid-map --userns-uid-map-user --uts --variant --volume -v")
	podmanStart = with(start, "--disable-content-trust --http-proxy --no-hostname --no-hosts --passwd --read-only-tmpfs --replace --rmi --tls-verify",
		"--arch --authfile --cert-dir --cgroup-conf --cgroups --chrootdirs --conmon-pidfile --creds --decryption-key --gidmap --group-entry "+
			"--health-log-destination --health-max-log-count --health-max-log-size --health-on-failure --health-startup-cmd --health-startup-interval "+
			"--health-startup-retries --health-startup-success --health-startup-timeout --hosts-file --hostuser --image-volume --init-path --os --passwd-entry "+
			"--personality --pidfile --pod --pod-id-file --preserve-fd --preserve-fds --rdt-class --requires --retry --retry-delay --sched-policy --sdnotify "+
			"--seccomp-policy --secret --shm-size-systemd --subgidname --subuidname --systemd --timeout --tz --uidmap --umask --variant --volumes-from")
	podmanEnter = with(enter, "--no-session", "--preserve-fd --preserve-fds")

	serviceFiles = c.ServiceFiles{Names: []string{"compose.yaml", "compose.yml", "docker-compose.yml", "docker-compose.yaml"},
		Overrides: []string{"compose.override.yml", "compose.override.yaml", "docker-compose.override.yml", "docker-compose.override.yaml"},
		Variables: ".env", Files: "COMPOSE_FILE", Profiles: "COMPOSE_PROFILES"}
	olderFiles = c.ServiceFiles{Names: serviceFiles.Names, Overrides: serviceFiles.Overrides, Variables: serviceFiles.Variables, Files: serviceFiles.Files,
		Profiles: serviceFiles.Profiles, Older: []string{"docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml"}}

	build = flags("--compress --force-rm --no-cache --pull -q --quiet --rm --squash --load --push",
		"--iidfile --metadata-file --no-cache-filter --add-host --cache-from --cache-to --cgroup-parent --cpu-period --cpu-quota -c --cpu-shares --cpuset-cpus --cpuset-mems --isolation --label -m --memory --memory-swap --network --platform --progress "+
			"--provenance --sbom --secret --security-opt --shm-size --ssh --ulimit --builder --attest --annotation --allow",
		map[string]c.ContainerFlag{"-f": c.ContainerFlagFile, "--file": c.ContainerFlagFile, "-t": c.ContainerFlagTag, "--tag": c.ContainerFlagTag,
			"--target": c.ContainerFlagStage, "--build-arg": c.ContainerFlagArgument})
	enter = flags("-i --interactive --privileged -t --tty", "--detach-keys -u --user", map[string]c.ContainerFlag{"-d": c.ContainerFlagDetached, "--detach": c.ContainerFlagDetached,
		"-e": c.ContainerFlagSets, "--env": c.ContainerFlagSets, "--env-file": c.ContainerFlagSetsFile, "-w": c.ContainerFlagDirectory, "--workdir": c.ContainerFlagDirectory})
	start = flags("--help --init -i --interactive --no-healthcheck --oom-kill-disable --privileged -P --publish-all -q --quiet --read-only --rm --sig-proxy -t --tty --use-api-socket",
		"--add-host --annotation -a --attach --blkio-weight --blkio-weight-device --cap-add --cap-drop --cgroup-parent --cgroupns --cidfile --cpu-period --cpu-quota --cpu-rt-period --cpu-rt-runtime "+
			"-c --cpu-shares --cpus --cpuset-cpus --cpuset-mems --detach-keys --device --device-cgroup-rule --device-read-bps --device-read-iops --device-write-bps --device-write-iops --dns --dns-option "+
			"--dns-search --domainname --expose --gpus --group-add --health-cmd --health-interval --health-retries --health-start-interval --health-start-period --health-timeout -h --hostname --ip --ip6 "+
			"--ipc --isolation -l --label --label-file --link --link-local-ip --log-driver --log-opt --mac-address -m --memory --memory-reservation --memory-swap --memory-swappiness --network-alias "+
			"--oom-score-adj --pid --pids-limit --platform --pull --restart --runtime --security-opt --shm-size --stop-signal --stop-timeout --storage-opt --sysctl --ulimit -u --user --userns --uts --volume-driver",
		map[string]c.ContainerFlag{"-d": c.ContainerFlagDetached, "--detach": c.ContainerFlagDetached, "-e": c.ContainerFlagSets, "--env": c.ContainerFlagSets, "--env-file": c.ContainerFlagSetsFile,
			"-v": c.ContainerFlagMount, "--volume": c.ContainerFlagMount, "--mount": c.ContainerFlagMountParts, "--tmpfs": c.ContainerFlagEmpty, "-w": c.ContainerFlagDirectory, "--workdir": c.ContainerFlagDirectory,
			"--entrypoint": c.ContainerFlagEntrypoint, "--name": c.ContainerFlagName, "-p": c.ContainerFlagPort, "--publish": c.ContainerFlagPort, "--network": c.ContainerFlagNetwork, "--net": c.ContainerFlagNetwork})
)

// services is a tool of services that reads files.
func services(files c.ServiceFiles) *c.ContainerForm {
	return &c.ContainerForm{Services: &files,
		Flags: flags("--all-resources --compatibility --verbose --no-ansi --tls --tlsverify --skip-hostname-check", "--ansi --parallel --progress -p --project-name -c --context --log-level -H --host --tlscacert --tlscert --tlskey",
			map[string]c.ContainerFlag{"-f": c.ContainerFlagFile, "--file": c.ContainerFlagFile, "--profile": c.ContainerFlagProfile, "--project-directory": c.ContainerFlagProject, "--env-file": c.ContainerFlagVariables}),
		Tasks: append([]c.ContainerTask{
			{Words: []string{"up"}, Does: model.ContainerDoesStarts, Flags: flags("--abort-on-container-exit --abort-on-container-failure --always-recreate-deps --attach-dependencies --build --force-recreate --menu --no-build "+
				"--no-color --no-log-prefix --no-recreate --quiet-build --quiet-pull --remove-orphans -V --renew-anon-volumes --timestamps -w --watch -y --yes",
				"--attach --exit-code-from --no-attach --pull --scale -t --timeout --wait-timeout",
				map[string]c.ContainerFlag{"-d": c.ContainerFlagDetached, "--detach": c.ContainerFlagDetached, "--wait": c.ContainerFlagDetached, "--no-deps": c.ContainerFlagNoNeeds})},
			{Words: []string{"run"}, Does: model.ContainerDoesStarts, One: true, Flags: flags("--build -i --interactive -T --no-TTY --no-tty -q --quiet --quiet-build --quiet-pull --remove-orphans --rm -P --service-ports --use-aliases",
				"--cap-add --cap-drop -l --label --pull -u --user",
				map[string]c.ContainerFlag{"-d": c.ContainerFlagDetached, "--detach": c.ContainerFlagDetached, "--no-deps": c.ContainerFlagNoNeeds, "-e": c.ContainerFlagSets, "--env": c.ContainerFlagSets,
					"--env-from-file": c.ContainerFlagSetsFile, "-v": c.ContainerFlagMount, "--volume": c.ContainerFlagMount, "-w": c.ContainerFlagDirectory, "--workdir": c.ContainerFlagDirectory,
					"--entrypoint": c.ContainerFlagEntrypoint, "--name": c.ContainerFlagName, "-p": c.ContainerFlagPort, "--publish": c.ContainerFlagPort})},
			{Words: []string{"exec"}, Does: model.ContainerDoesEnters, One: true, Flags: flags("--privileged -T --no-TTY --no-tty", "--index -u --user",
				map[string]c.ContainerFlag{"-d": c.ContainerFlagDetached, "--detach": c.ContainerFlagDetached, "-e": c.ContainerFlagSets, "--env": c.ContainerFlagSets, "-w": c.ContainerFlagDirectory, "--workdir": c.ContainerFlagDirectory})},
			{Words: []string{"build"}, Does: model.ContainerDoesBuilds, Flags: flags("--check --compress --force-rm --no-cache --no-rm --parallel --print --pull --push -q --quiet --with-dependencies",
				"--builder -m --memory --progress --provenance --sbom --ssh", map[string]c.ContainerFlag{"--build-arg": c.ContainerFlagArgument})},
		}, idle("down stop kill rm", "config convert events images logs ls pause port ps pull push stats top version volumes wait")...)}
}

// idle are the subcommands that build and start nothing: those of ends end containers.
func idle(ends, others string) []c.ContainerTask {
	var out []c.ContainerTask
	for w := range strings.FieldsSeq(ends) {
		out = append(out, c.ContainerTask{Words: []string{w}, Ends: true})
	}
	for w := range strings.FieldsSeq(others) {
		out = append(out, c.ContainerTask{Words: []string{w}})
	}
	return out
}

// with is flags of, and more that are alone, or take a value.
func with(of map[string]c.ContainerFlag, alone, values string) map[string]c.ContainerFlag {
	return flags(alone, values, of)
}

// flags are the flags alone, those that take a value, and those read.
func flags(alone, values string, read map[string]c.ContainerFlag) map[string]c.ContainerFlag {
	out := maps.Clone(read)
	if out == nil {
		out = map[string]c.ContainerFlag{}
	}
	for w := range strings.FieldsSeq(alone) {
		out[w] = c.ContainerFlagAlone
	}
	for w := range strings.FieldsSeq(values) {
		out[w] = c.ContainerFlagValue
	}
	return out
}
