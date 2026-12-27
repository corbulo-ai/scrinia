package link

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestImageName(t *testing.T) {
	for text, want := range map[string]string{
		"app": "app:latest", "docker.io/library/app": "app:latest", "org/app:v1": "org/app:v1", "host:5000/app": "host:5000/app:latest", "app@sha256:00": "", "": "",
	} {
		require.Equal(t, want, imageName(text), text)
	}
}

func TestFill(t *testing.T) {
	values := map[string]string{"A": "1", "E": "", "U": unsaid}
	for text, want := range map[string]string{
		"x$A": "x1", "x${A}": "x1", "${A:-2}": "1", "${B:-2}": "2 by B", "${B-2}": "2 by B", "${E:-2}": "2 by E", "${E-2}": "", "x${A:+2}": "x${A:+2} open", "$$A": "$A", "$B": "$B open", "${U}": "${U} open", "${U:-2}": "${U:-2} open", "${U-2}": "${U-2} open", unsaid: unsaid + " open",
		"${B:?no}": "${B:?no} open", "$PWD/x": "/d/x", "$(pwd)/x": "/d/x", "$(id)": "$(id) open",
	} {
		out, by, known := fill(text, "/d", func(name string) (string, bool) { v, ok := values[name]; return v, ok })
		if len(by) > 0 {
			out += " by " + by[0]
		}
		if !known {
			out += " open"
		}
		require.Equal(t, want, out, text)
	}
	_, _, known := fill("$PWD/x", "", func(string) (string, bool) { return "", false })
	require.False(t, known)
}

func TestStartPorts(t *testing.T) {
	var p startPorts
	for key, text := range map[string]string{"a[0]": "8547:8545", "a[1]": "127.0.0.1:1:2/tcp", "a[2]": "3", "a[3]": "${P:-4}:5", "a[4].target": "6", "a[4].published": "7"} {
		p.add(key, startWord{text: text, exact: true})
	}
	got := map[string]string{}
	for item, x := range p.by {
		got[item] = x.published.text + ">" + x.target.text
	}
	require.Equal(t, map[string]string{"a[0]": "8547>8545", "a[1]": "1>2", "a[2]": ">3", "a[3]": "${P:-4}>5", "a[4]": "7>6"}, got)
}

// TestLacks_file: of a variable that a file sets to a value the index does not hold the file is named, and it is not said that none sets it: the
// file a command's container takes whole (RPC), and the one beside the files of services (TAG), unless the command sets the variable itself (OWN).
func TestLacks_file(t *testing.T) {
	r := &scripter{env: map[string]string{"RPC": unsaid, "KNOWN": "1", "OWN": unsaid}, kept: map[string]string{"RPC": "web.env", "KNOWN": "web.env"}}
	require.Equal(t, "the network: $RPC decides it, which web.env sets to a value the index does not hold", r.lacks("the network", "http://$RPC"))
	require.Equal(t, "the network: $KNOWN decides it, and no file read sets it", r.lacks("the network", "$KNOWN"))
	x := &containerCall{scripter: r, values: map[string]string{"TAG": unsaid, "OWN": unsaid}, valued: ".env"}
	require.Equal(t, "the image: $TAG decides it, which .env sets to a value the index does not hold", x.lacks("the image", "a:${TAG}"))
	require.Equal(t, "the image: $OWN decides it, and no file read sets it", x.lacks("the image", "a:$OWN"))
	require.Equal(t, "the image: $NONE decides it, and no file read sets it", x.lacks("the image", "a:$NONE"))
}
