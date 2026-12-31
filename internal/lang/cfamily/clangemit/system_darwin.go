package clangemit

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
)

// Command is the clang driver with args, to compile with the system's headers. They are in the SDK of the installed
// developer tools. A clang that is not Apple's looks for the SDK of the release it was built on (Homebrew's clang 14: of
// macOS 14 at most), which a later macOS does not have, so it is told where the SDK is.
func Command(ctx context.Context, driver string, args ...string) (*exec.Cmd, error) {
	sdk, err := sdkPath()
	if err != nil {
		return nil, err
	}
	// --sysroot, not SDKROOT in its environment: the linker clang starts is given the former only
	return exec.CommandContext(ctx, driver, append([]string{"--sysroot=" + sdk}, args...)...), nil
}

// sdkPath is where the SDK is: what the user has said in SDKROOT, else that of the installed developer tools.
var sdkPath = sync.OnceValues(func() (string, error) {
	if sdk := os.Getenv("SDKROOT"); sdk != "" {
		return sdk, nil
	}
	cmd := exec.Command("xcrun", "--show-sdk-path")
	cmd.Dir = "/" // see said
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("finding the macOS SDK (xcode-select --install installs it): %w", err)
	}
	return strings.TrimSpace(string(out)), nil
})

// linkFlags are what the system's linker needs beside -shared to leave clang's own functions to the clang that loads the
// plugin: macOS's refuses undefined symbols unless it is told to look them up at load.
var linkFlags = []string{"-Wl,-undefined,dynamic_lookup"}
