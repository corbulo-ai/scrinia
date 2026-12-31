// Package clangemit holds the code index's clang emitter (src/okemit.cpp, a clang plugin) and builds it against the clang
// it will run in: a plugin is bound to the exact clang build that loads it.
package clangemit

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

//go:embed src/okemit.cpp
var source []byte

// Toolchain is the clang an emitter runs in: its C and C++ drivers and its llvm-config.
type Toolchain struct {
	CC, CXX, LLVMConfig string
}

// Plugin is the emitter for one clang. Its identity (the emitter source, the clang's version and the flags it is
// built with) is known without building it; the plugin itself is compiled on first use (Path), once, and kept in
// the directory it was identified for, where a later run of the same identity finds it.
type Plugin struct {
	Identity [32]byte

	cxx   string
	flags []string
	dir   string

	mu    sync.Mutex
	built bool  // the build was tried and decided: path and err hold its outcome
	err   error // why the plugin could not be built
}

// Major is the clang release the emitter and the class list (cfamily's, StmtNodes.inc of this release) are written
// for: another release has other statement classes, and a plugin is bound to the clang build that loads it.
const Major = "14"

// Identify is the emitter of toolchain tc kept in dir: its identity, from the clang's version and build flags (a few
// commands that compile nothing). Every program of tc must run and be clang Major's. Nothing is built: a run that
// compiles no C or C++ file never pays for the plugin (28 s of one thread, 1,300 lines against the clang headers).
func Identify(ctx context.Context, tc Toolchain, dir string) (*Plugin, error) {
	if tc.CC == "" || tc.CXX == "" || tc.LLVMConfig == "" {
		return nil, fmt.Errorf("clang toolchain: CC, CXX and LLVMConfig are required (%+v)", tc)
	}
	ccVer, err := said(ctx, tc.CC, "--version")
	if err != nil {
		return nil, fmt.Errorf("%s --version: %w", tc.CC, err)
	}
	ver, err := said(ctx, tc.CXX, "--version")
	if err != nil {
		return nil, fmt.Errorf("%s --version: %w", tc.CXX, err)
	}
	llvmVer, err := said(ctx, tc.LLVMConfig, "--version")
	if err != nil {
		return nil, fmt.Errorf("%s --version: %w", tc.LLVMConfig, err)
	}
	for _, v := range []struct{ prog, out string }{{tc.CC, string(ccVer)}, {tc.CXX, string(ver)}} {
		if !strings.Contains(v.out, "clang version "+Major+".") {
			return nil, fmt.Errorf("%s is not clang %s (%s): the emitter and its class list are clang %s's", v.prog, Major,
				strings.TrimSpace(strings.SplitN(v.out, "\n", 2)[0]), Major)
		}
	}
	if !strings.HasPrefix(string(llvmVer), Major+".") {
		return nil, fmt.Errorf("%s is LLVM %s: the emitter is built against clang %s's headers", tc.LLVMConfig,
			strings.TrimSpace(string(llvmVer)), Major)
	}
	flags, err := said(ctx, tc.LLVMConfig, "--cxxflags")
	if err != nil {
		return nil, fmt.Errorf("%s --cxxflags: %w", tc.LLVMConfig, err)
	}
	id := sha256.Sum256(append(append(append([]byte(nil), source...), ver...), flags...))
	return &Plugin{Identity: id, cxx: tc.CXX, flags: strings.Fields(string(flags)), dir: dir}, nil
}

// said is what program answers to arg. It is not run in the directory scrinia was started in, which may be the checkout:
// a version manager's program is chosen by a file of the directory.
func said(ctx context.Context, program, arg string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, program, arg)
	cmd.Dir = string(filepath.Separator)
	return cmd.Output()
}

// Path is the built plugin's path, building it on the first call: an existing plugin of the same identity is
// reused, else the emitter is compiled. Calls made while it builds wait for that one build; its outcome stands for
// every later call, except a build the caller's context stopped, which decides nothing.
func (p *Plugin) Path(ctx context.Context) (string, error) {
	out := filepath.Join(p.dir, fmt.Sprintf("okemit-%x.so", p.Identity[:8]))
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.built {
		return out, p.err
	}
	err := p.build(ctx, out)
	if err != nil && ctx.Err() != nil {
		return "", err
	}
	p.built, p.err = true, err
	return out, err
}

// build compiles the emitter to out unless it is there. It is compiled beside out under a name of this build's own
// and renamed into place, so two runs sharing the directory never read or write a half-written plugin.
func (p *Plugin) build(ctx context.Context, out string) (rerr error) {
	if _, err := os.Stat(out); err == nil {
		return nil
	}
	if err := os.MkdirAll(p.dir, 0o755); err != nil {
		return err
	}
	src := strings.TrimSuffix(out, ".so") + ".cpp"
	if err := os.WriteFile(src, source, 0o644); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(p.dir, filepath.Base(out)+".*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if rerr != nil {
			rerr = errors.Join(rerr, os.Remove(tmp.Name()))
		}
	}()
	if err := tmp.Close(); err != nil {
		return err
	}
	args := append(append([]string(nil), p.flags...), "-fno-rtti", "-fPIC", "-shared", "-O1", src, "-o", tmp.Name())
	args = append(args, linkFlags...)
	cmd, err := Command(ctx, p.cxx, args...)
	if err != nil {
		return err
	}
	cmd.Dir = p.dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("building the clang emitter: %w: %s", err, stderr.String())
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), out)
}
