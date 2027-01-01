package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/mod/module"

	"github.com/corbulo-ai/scrinia/indexer"
	"github.com/corbulo-ai/scrinia/internal/local"
	leases "github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/libfetch"
)

// archiveTimeout is the longest one request to a registry may take: the go command's largest module, 500 MB, at under 1 MB/s.
const archiveTimeout = 10 * time.Minute

// fetchedBeside is how many libraries are fetched side by side: half of what npm itself opens to its registry (its
// maxsockets setting, 15). Most are small, and their time is the registry's answer.
const fetchedBeside = 8

// public are where library sources are asked for.
var public = libfetch.Registries{
	GoProxy: "https://proxy.golang.org", NPM: "https://registry.npmjs.org", CratesDL: "https://static.crates.io/crates",
	PyPIFiles: "https://files.pythonhosted.org/", PyPIIndex: "https://pypi.org/simple",
	GitURLs: []string{"https://github.com/", "https://gitlab.com/", "https://bitbucket.org/"},
}

// libraries is the directory of the library sources of one index, held by this process until it is released.
type libraries struct {
	dir   string
	close func() error
	log   string // where what was not read is written, with why
	w     io.Writer
}

// openLibraries takes the library directory of index id: one run at a time adds to it and reads it.
func openLibraries(h local.Home, x local.Index, log string, w io.Writer) (*libraries, error) {
	at := h.Dir("libraries", x.ID)
	l := &libraries{dir: filepath.Join(at, "held"), log: log, w: w}
	if err := os.MkdirAll(l.dir, 0o700); err != nil {
		return nil, fmt.Errorf("making the library directory: %w", err)
	}
	var err error
	if l.close, err = leases.Hold(at, x.ID); err != nil {
		if errors.Is(err, leases.ErrInFlight) {
			return nil, fmt.Errorf("%s is being indexed by another process", x.Name)
		}
		return nil, fmt.Errorf("locking the library directory: %w", err)
	}
	return l, nil
}

// fetch holds the versions cfg's checkout imports, each checked against the hash its lock file states. A version held may name types of another: it plans again until nothing more is asked for. What cannot be held is
// told and leaves calls into it open in the graph, as every call into a library that is not held; only a cancelled run, or a
// directory that cannot be used, is an error.
func (l *libraries) fetch(ctx context.Context, cfg *indexer.Config, src indexer.Source, from libfetch.Registries, bound int64, offline bool) error {
	private, note := func(*libfetch.Planned) string { return "" }, ""
	if !offline {
		private, note = goSettings(ctx, &from)
	}
	client := &http.Client{Timeout: archiveTimeout}
	if git, err := exec.LookPath("git"); err == nil {
		from.Git = git
	}
	if _, err := libfetch.RemoveUnfinished(l.dir); err != nil {
		return fmt.Errorf("clearing the library directory: %w", err)
	}
	if err := libfetch.ForgetMaven(l.dir); err != nil {
		return fmt.Errorf("clearing the library directory: %w", err)
	}
	var notes []string
	if note != "" {
		notes = append(notes, note)
	}
	fmt.Fprintln(l.w, "  looking for the libraries it uses")
	var planned []libfetch.Planned
	var added map[string]bool // the ecosystems the round before added versions of; nil: every one is planned
	if offline {
		added = map[string]bool{"maven": true, "maven-pom": true} // read from this machine: no request is made
	}
	fetched, said := 0, false
	failed := map[string]string{} // version → why it is not held
	var refused map[string]string // the same of what the last plan says cannot be fetched: an earlier one knew less
	for {
		now, _, err := indexer.PlanLibrariesOf(ctx, *cfg, src, &progress{w: io.Discard}, added)
		if err != nil {
			return fmt.Errorf("looking for the libraries: %w", err)
		}
		now = again(now, planned, added)
		for i := range now {
			if p := &now[i]; p.NotFetchable == "" {
				p.NotFetchable = private(p)
			}
		}
		planned = now
		list, err := libfetch.Plan(planned, l.dir)
		if err != nil {
			return fmt.Errorf("listing the libraries: %w", err)
		}
		refused = map[string]string{}
		for _, n := range list.NotFetchable {
			refused[n.String()] = n.Why
		}
		if list.Fetches() == 0 {
			break
		}
		if !said {
			if offline || onlyJava(now) {
				fmt.Fprintln(l.w, "  taking its Java libraries from the folders of Maven and Gradle on this machine")
			} else {
				fmt.Fprintf(l.w, "  fetching the sources of %d libraries\n", list.Fetches())
			}
			said = true
		}
		results, err := libfetch.Fetch(ctx, libfetch.FetchRequest{Client: client, Registries: from,
			Held: l.dir, Bound: bound, Beside: fetchedBeside, Now: time.Now}, list)
		if err != nil {
			return fmt.Errorf("fetching the libraries: %w", err)
		}
		added = map[string]bool{}
		for _, r := range results {
			switch r.Outcome {
			case libfetch.Fetched:
				added[r.Ecosystem] = true
				if r.Ecosystem != "maven-pom" && r.Ecosystem != "maven" { // those are taken from this machine
					fetched++
				}
			case libfetch.Held:
			default:
				failed[r.String()] = r.Err.Error()
			}
		}
		if len(added) == 0 {
			break
		}
	}
	maps.Copy(failed, refused)
	return l.end(planned, failed, notes, fetched, offline)
}

// onlyJava reports whether all libraries planned are Java's, which no server is asked for.
func onlyJava(planned []libfetch.Planned) bool {
	return !slices.ContainsFunc(planned, func(p libfetch.Planned) bool { return !strings.HasPrefix(p.Ecosystem, "maven") })
}

// again is the plan of a round: now, and of the ecosystems it did not plan again (all but added) what the last one had.
func again(now, last []libfetch.Planned, added map[string]bool) []libfetch.Planned {
	for _, p := range last {
		if !added[p.Ecosystem] && !slices.ContainsFunc(now, func(n libfetch.Planned) bool { return n.Dependency == p.Dependency }) {
			now = append(now, p)
		}
	}
	return now
}

// end removes the versions no longer used and says what is held and what is not.
func (l *libraries) end(planned []libfetch.Planned, failed map[string]string, notes []string, fetched int, offline bool) error {
	var keep []libfetch.Dependency
	for _, p := range planned {
		if p.Version != "" {
			keep = append(keep, p.Dependency)
		}
	}
	if !offline { // else the plan is of Java's alone
		if _, _, err := libfetch.Prune(l.dir, keep); err != nil {
			return fmt.Errorf("removing the libraries no longer used: %w", err)
		}
	}
	held, err := libfetch.HeldVersions(l.dir)
	if err != nil {
		return fmt.Errorf("listing the libraries: %w", err)
	}
	for _, d := range held {
		delete(failed, d.String())
	}
	if len(held)+len(failed) == 0 {
		return nil
	}
	n, java := 0, 0
	for _, d := range held {
		switch d.Ecosystem {
		case "maven-pom": // says what a Java library needs, and is none
		case "maven":
			java++
		default:
			n++
		}
	}
	if java > 0 {
		fmt.Fprintf(l.w, "  %d libraries are read from their class files (Java)\n", java)
	}
	if n > 0 || java == 0 {
		fmt.Fprintf(l.w, "  %d libraries are read from their sources (%d fetched now)\n", n, fetched)
	}
	for d, why := range failed {
		notes = append(notes, d+": "+why)
	}
	if len(notes) == 0 {
		return nil
	}
	slices.Sort(notes)
	if err := os.WriteFile(l.log, []byte(strings.Join(notes, "\n")+"\n"), 0o600); err != nil {
		return fmt.Errorf("writing what was not read: %w", err)
	}
	if len(failed) > 0 {
		fmt.Fprintf(l.w, "  %d are not, and calls into them are open: %s says why\n", len(failed), l.log)
	}
	return nil
}

// mavenFolders are the folders Java libraries are read from: dir, or, with none named, those of this user's Maven and Gradle.
func mavenFolders(dir string) ([]string, error) {
	if dir != "" {
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			return nil, usage("-maven %s: no such folder", dir)
		}
		// the folder that has it in it, Maven's ~/.m2 or Gradle's ~/.gradle, is meant as the one in it: no library is found there
		for _, in := range []string{"repository", filepath.Join("caches", "modules-2")} {
			if st, err := os.Stat(filepath.Join(dir, in)); err == nil && st.IsDir() {
				return []string{filepath.Join(dir, in)}, nil
			}
		}
		return []string{dir}, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("finding the folder of Maven: %w", err)
	}
	return libfetch.MavenFolders(home), nil
}

// goSettings sets the Go module proxy of r as the user's go command has it, and returns what says why a version is private: its name is
// sent to no public server. note says what of the settings is not followed.
func goSettings(ctx context.Context, r *libfetch.Registries) (private func(*libfetch.Planned) string, note string) {
	env := map[string]string{"GOPROXY": os.Getenv("GOPROXY"), "GONOPROXY": os.Getenv("GONOPROXY")}
	if env["GONOPROXY"] == "" {
		env["GONOPROXY"] = os.Getenv("GOPRIVATE")
	}
	if goCmd, err := exec.LookPath("go"); err == nil { // it reads the user's settings file too
		// Not in the checkout: the go line of its go.mod would have the go command fetch another release of itself, or fail
		// and leave a module the user's settings name private unknown as such.
		cmd := exec.CommandContext(ctx, goCmd, "env", "-json", "GOPROXY", "GONOPROXY")
		cmd.Dir = string(filepath.Separator)
		cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOWORK=off")
		out, err := cmd.Output()
		if err == nil {
			err = json.Unmarshal(out, &env)
		}
		if err != nil {
			note = fmt.Sprintf("the go command's settings were not read (%v): GOPROXY and GOPRIVATE of the environment were followed alone", err)
		}
	}
	first, _, _ := strings.Cut(strings.ReplaceAll(env["GOPROXY"], "|", ","), ",")
	switch first = strings.TrimSpace(first); {
	case strings.HasPrefix(first, "https://"), strings.HasPrefix(first, "http://"):
		if first != "https://proxy.golang.org" {
			r.GoProxy = first
		}
	case first != "": // off, direct, a directory: the user wants no proxy asked
		r.GoProxy = ""
	}
	noProxy := r.GoProxy == ""
	return func(p *libfetch.Planned) string {
		switch {
		case p.Registry != "":
			return "it comes from a private registry"
		case p.Ecosystem == "go" && noProxy:
			return "GOPROXY names no proxy to ask first"
		case p.Ecosystem == "go" && module.MatchPrefixPatterns(env["GONOPROXY"], p.Module):
			return "GOPRIVATE or GONOPROXY names it"
		}
		return ""
	}, note
}
