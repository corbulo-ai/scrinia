package run

import (
	"bufio"
	"context"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestHelperKilledRun is the child process of TestRun_killThenResume: it runs a plan whose units from 4 on block
// forever, prints "blocked" once one of them started, and waits to be killed. It is skipped when run without the
// child's argument.
func TestHelperKilledRun(t *testing.T) {
	args := flag.Args()
	if len(args) != 1 {
		t.Skip("child process of TestRun_killThenResume")
	}
	cfg := testConfig(t, args[0])
	cfg.Width = 1
	p := newPlan(8, true)
	p.block = func(ctx context.Context, i int) error {
		if i >= 4 {
			_, err := os.Stdout.WriteString("blocked\n")
			require.NoError(t, err)
			<-ctx.Done()
		}
		return nil
	}
	e := open(t, cfg, ModeRun)
	_, err := e.Step(context.Background(), p.step())
	require.NoError(t, err)
}

// A run killed with SIGKILL mid-step resumes: finished units are reused, the unit that was running becomes
// pending and runs again, the ledger is consistent, and the outputs equal those of an uninterrupted run.
func TestRun_killThenResume(t *testing.T) {
	root := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperKilledRun$", "--", root)
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	line, err := bufio.NewReader(stdout).ReadString('\n')
	require.NoError(t, err)
	require.Equal(t, "blocked\n", line)
	require.NoError(t, cmd.Process.Signal(syscall.SIGKILL))
	require.Error(t, cmd.Wait())

	cfg := testConfig(t, root)
	cfg.Width = 1
	snap, err := Status(cfg.Out, newClock().Now())
	require.NoError(t, err)
	require.False(t, snap.Closed)
	require.Len(t, snap.Running, 1, "the killed unit is visible as running")

	e := open(t, cfg, ModeRun)
	res := runStep(t, e, newPlan(8, true).step())
	_, err = e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Equal(t, map[State]int{StateReused: 4, StateDone: 4}, states(res))

	clean := testConfig(t, t.TempDir())
	clean.Width = 1
	e = open(t, clean, ModeRun)
	runStep(t, e, newPlan(8, true).step())
	_, err = e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Equal(t, cacheFiles(t, clean.Cache), cacheFiles(t, cfg.Cache))
	_, err = os.Stat(filepath.Join(cfg.Out, "report.txt"))
	require.NoError(t, err)
}
