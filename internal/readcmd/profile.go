package readcmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime/pprof"
	"time"

	"github.com/corbulo-ai/scrinia/internal/capacity"
)

// startProfiles starts the session's profiles the flags ask for: a CPU profile (-cpuprofile) and heap profiles
// (-memprofile, for "why does one query hold so much"): one written to <path>.<n> every -memprofile-every while the
// session lasts (n counts from 1), so a session killed for memory leaves the live heap of its last tick, and
// <path>.final when it ends. stop ends them and tells of any failure. Profiling stays in the command; no
// library code knows of it.
func (p Program) startProfiles(ctx context.Context, f Flags) (stop func(), err error) {
	var stops []func() error
	stop = func() {
		for i := len(stops) - 1; i >= 0; i-- {
			if err := stops[i](); err != nil {
				p.Tell("profiles:", err)
			}
		}
	}
	if f.cpuProfile != "" {
		stopCPU, err := CPUProfile(f.cpuProfile)
		if err != nil {
			return nil, err
		}
		stops = append(stops, stopCPU)
	}
	if f.memProfile != "" {
		if f.memEvery <= 0 {
			stop()
			return nil, fmt.Errorf("-memprofile-every %v: want a positive interval", f.memEvery)
		}
		n := 0
		stopTick := capacity.Every(ctx, p.Name+" heap profiles", f.memEvery, func(context.Context) {
			n++
			if err := writeHeap(fmt.Sprintf("%s.%d", f.memProfile, n)); err != nil {
				p.Tell(p.Now().Format(time.TimeOnly), err)
			}
		})
		stops = append(stops, func() error { return errors.Join(stopTick(), writeHeap(f.memProfile+".final")) })
	}
	return stop, nil
}

// CPUProfile writes a CPU profile of the process to name until stop.
func CPUProfile(name string) (stop func() error, err error) {
	f, err := os.Create(name)
	if err != nil {
		return nil, fmt.Errorf("CPU profile: %w", err)
	}
	if err := pprof.StartCPUProfile(f); err != nil {
		return nil, errors.Join(fmt.Errorf("CPU profile %s: %w", name, err), f.Close())
	}
	return func() error {
		pprof.StopCPUProfile()
		if err := f.Close(); err != nil {
			return fmt.Errorf("closing the CPU profile: %w", err)
		}
		return nil
	}, nil
}

// writeHeap writes the heap profile (live objects at the last collection) to name.
func writeHeap(name string) error {
	f, err := os.Create(name)
	if err != nil {
		return fmt.Errorf("heap profile: %w", err)
	}
	if err := pprof.Lookup("heap").WriteTo(f, 0); err != nil {
		return errors.Join(fmt.Errorf("heap profile %s: %w", name, err), f.Close())
	}
	return f.Close()
}
