package docker

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
)

// TestReadContainer: where the flags of a call end and its image, service and command begin.
func TestReadContainer(t *testing.T) {
	for line, want := range map[string]string{
		"docker run -it --rm -v a:/b -eA=1 -p80:80 img run -d x": "Starts img run -d x | Mount a:/b | Sets A=1 | Port 80:80",
		"docker run -dit --name=n img":                           "Starts img | Detached | Name n",
		"docker run --rm=false -d=true img":                      "Starts img | Detached",
		"docker run -- img -x":                                   "Starts img -x",
		"docker --context c container run img":                   "Starts img",
		"docker run --what img":                                  "Starts unread --what",
		"docker run $FLAGS img":                                  "Starts unread $FLAGS",
		"docker run $IMG":                                        "Starts $IMG",
		"docker run -e":                                          "Starts unread -e",
		"docker build . -t a -t b --target s":                    "Builds . | Tag a | Tag b | Stage s",
		"docker buildx build -f D -":                             "Builds - | File D",
		"docker buildx bake":                                     "unread buildx",
		"docker compose -f a -f b --profile p up -d x y":         "Starts x y | File a | File b | Profile p | Detached",
		"/usr/bin/docker-compose up x --no-deps":                 "Starts x | NoNeeds",
		"docker compose run --rm --entrypoint sh x -c y":         "Starts x -c y | Entrypoint sh",
		"docker compose exec -T x sh":                            "Enters x sh",
		"docker compose down -v":                                 "nothing",
		"docker image inspect x":                                 "nothing",
		"docker tag a b":                                         "nothing a b",
		"podman run --replace --pod p -e A=1 img x":              "Starts img x | Sets A=1",
		"podman run --env-host img":                              "Starts unread --env-host",
		"podman build --layers -t a .":                           "Builds . | Tag a",
		"buildah bud -f D .":                                     "Builds . | File D",
		"podman-compose up":                                      "unread up",
		"docker start x":                                         "unread start",
	} {
		var words []c.CommandWord
		for w := range strings.FieldsSeq(line) {
			words = append(words, c.CommandWord{Text: w, Exact: !strings.Contains(w, "$")})
		}
		call, ok := c.ReadContainer(commands, words)
		require.True(t, ok, line)
		var got []string
		if call.Task != nil {
			got = append(got, strings.Replace(call.Task.Does.String(), "Invalid", "nothing", 1))
		}
		if call.Unread != "" {
			got = append(got, "unread "+call.Unread)
		}
		for _, w := range call.Operands {
			got = append(got, w.Text)
		}
		out := strings.Join(got, " ")
		for _, f := range []struct {
			name string
			flag c.ContainerFlag
		}{{"File", c.ContainerFlagFile}, {"Mount", c.ContainerFlagMount}, {"Sets", c.ContainerFlagSets}, {"Port", c.ContainerFlagPort}, {"Profile", c.ContainerFlagProfile}, {"Detached", c.ContainerFlagDetached},
			{"NoNeeds", c.ContainerFlagNoNeeds}, {"Name", c.ContainerFlagName}, {"Tag", c.ContainerFlagTag}, {"Stage", c.ContainerFlagStage}, {"Entrypoint", c.ContainerFlagEntrypoint}} {
			for _, w := range call.All(f.flag) {
				out += " | " + strings.TrimSpace(f.name+" "+w.Text)
			}
		}
		require.Equal(t, want, out, line)
	}
	_, ok := c.ReadContainer(commands, []c.CommandWord{{Text: "crane", Exact: true}, {Text: "run", Exact: true}})
	require.False(t, ok)
}
