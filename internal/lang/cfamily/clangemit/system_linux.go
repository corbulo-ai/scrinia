package clangemit

import (
	"context"
	"os/exec"
)

// Command is the clang driver with args, to compile with the system's headers.
func Command(ctx context.Context, driver string, args ...string) (*exec.Cmd, error) {
	return exec.CommandContext(ctx, driver, args...), nil
}

// linkFlags are what the system's linker needs beside -shared to leave clang's own functions to the clang that loads the
// plugin: nothing.
var linkFlags []string
