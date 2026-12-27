package clangemit

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
)

// Command is the clang driver with args, to compile with the system's headers. They are in the SDK of the installed
// developer tools. A clang that is not Apple's looks for the SDK of the release it was built on (Homebrew's clang 14: of
// macOS 14 at most), which a later macOS does not have, so it is told where the SDK is, unless the user has said.
func Command(ctx context.Context, driver string, args ...string) (*exec.Cmd, error) {
	cmd := exec.CommandContext(ctx, driver, args...)
	if os.Getenv("SDKROOT") != "" {
		return cmd, nil
	}
	sdk, err := sdkPath()
	if err != nil {
		return nil, err
	}
	cmd.Env = append(os.Environ(), "SDKROOT="+sdk)
	return cmd, nil
}

// sdkPath is where the SDK of the installed developer tools is.
var sdkPath = sync.OnceValues(func() (string, error) {
	out, err := exec.Command("xcrun", "--show-sdk-path").Output()
	if err != nil {
		return "", fmt.Errorf("finding the macOS SDK (xcode-select --install installs it): %w", err)
	}
	return strings.TrimSpace(string(out)), nil
})

// ownFlags are what clang 14 needs to accept the system's headers whole. From the SDK of macOS 15 on, math.h declares
// functions of _Float16, a type clang 14 does not have on Intel. No source of Scrinia's own uses the type, so there it may be
// any other. A file that is indexed is not given the flag: what it says of _Float16 would be read as float.
var ownFlags = map[string][]string{"amd64": {"-D_Float16=float"}}[runtime.GOARCH]

// linkFlags are what the system's linker needs beside -shared to leave clang's own functions to the clang that loads the
// plugin: macOS's refuses undefined symbols unless it is told to look them up at load.
var linkFlags = []string{"-Wl,-undefined,dynamic_lookup"}
