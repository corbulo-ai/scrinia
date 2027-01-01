package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/corbulo-ai/scrinia/indexer"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/local"
	"github.com/corbulo-ai/scrinia/internal/readcmd"
)

// checkout is one directory to index: its files and the commit they are at.
type checkout struct {
	path       string
	commit     string
	files      []string // relative to path; nil without git: every file is read
	submodules indexer.Submodules
}

func runIndex(ctx context.Context, std streams, args []string) (err error) {
	fs := flags("index", std)
	var mem local.ByteSize
	fs.Var(&mem, "memory", "memory to use, such as 8G (default: half of what is free)")
	cpus := fs.Int("cpus", runtime.NumCPU(), "processors to use")
	keep := fs.Int("keep", 3, "how many graphs of the checkout to keep, the new one among them")
	name := fs.String("name", "", "the name to index a checkout under (default: its directory's)")
	as := fs.String("as", "", "index the checkouts given as one graph with this name: calls between them are followed")
	offline := fs.Bool("offline", false, "send nothing to the network: only libraries fetched before are read from their sources")
	maven := fs.String("maven", "", "the folder that Java libraries are read from, as Maven or Gradle keeps it, or the .m2 or .gradle it is in (default: ~/.m2/repository and ~/.gradle/caches/modules-2)")
	verbose := fs.Bool("v", false, "print the whole report of the run")
	cpuProfile := fs.String("cpuprofile", "", "write a CPU profile of the run to this file, for the question why it is slow (go tool pprof)")
	given := toolFlags{}
	for _, l := range languages() {
		given[l.flag] = fs.String(strings.TrimPrefix(l.flag, "-"), "", "the program "+l.name+" is read with: "+l.needs+" (default: looked for on PATH)")
	}
	if err := parse(fs, args); err != nil {
		return err
	}
	switch {
	case *as != "" && *name != "":
		return usage("-as names the graph: leave -name out")
	case *as == "" && fs.NArg() > 1:
		return usage("%d checkouts are given: index them as one graph with -as NAME, or one at a time", fs.NArg())
	case *as != "" && fs.NArg() < 2:
		return usage("-as joins checkouts: give two or more")
	case *cpus < 1:
		return usage("-cpus %d: want 1 or more", *cpus)
	case *keep < 1:
		return usage("-keep %d: want 1 or more", *keep)
	}
	if *cpuProfile != "" {
		stop, err := readcmd.CPUProfile(*cpuProfile)
		if err != nil {
			return usage("-cpuprofile: %w", err)
		}
		defer func() { err = errors.Join(err, stop()) }()
	}
	h, err := local.OpenHome()
	if err != nil {
		return err
	}
	claim, err := local.Memory(mem)
	if err != nil {
		return err
	}
	x, src, cfg, err := sourceOf(ctx, h, *as, *name, fs.Args())
	if err != nil {
		return err
	}
	if local.Within(x.Path, string(h)) && len(x.Members) == 0 {
		return usage("Scrinia keeps its files in %s, inside the checkout: set %s to a directory outside it", h, local.EnvHome)
	}
	t, unread, err := found(ctx, h, given, func(l language) bool { return holds(src.paths, l.endings) })
	if err != nil {
		return err
	}
	for _, note := range x.Unread {
		fmt.Fprintf(std.err, "%s.\n", note)
	}
	for _, l := range languages() {
		if why := unread[l.name]; why != nil {
			note := fmt.Sprintf("%s files are left out: reading them needs %s", l.name, l.needs)
			fmt.Fprintf(std.err, "%s (%s).\n", note, strings.ReplaceAll(why.Error(), "\n", "; "))
			x.Unread = append(x.Unread, note)
		}
	}
	share, err := local.DiskShare(string(h))
	if err != nil {
		return err
	}
	limit, err := capacity.RuntimeMemoryLimit(claim)
	if err != nil {
		return usage("-memory: %w", err)
	}
	debug.SetMemoryLimit(limit)
	// a package's functions are translated at the run's width inside a step that has the same width: the processors are
	// what bounds both together
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(min(*cpus, runtime.NumCPU())))

	cfg.Checkout, cfg.Project, cfg.Repository = x.Path, x.ID, local.Repository
	cfg.Out, cfg.Cache, cfg.Scratch, cfg.Store = h.Dir("runs", x.ID, cfg.Commit), h.Dir("cache"), h.Dir("scratch"), h.Dir("store")
	cfg.Claim, cfg.Width, cfg.Retain, cfg.Now = claim, *cpus, *keep, time.Now
	cfg.CacheBound, cfg.ScratchBound, cfg.GC, cfg.StoreBound = share, share, true, share
	cfg.Python, cfg.Java, cfg.Ruby, cfg.ClangCC, cfg.ClangCXX, cfg.LLVMConfig = t.python, t.java, t.ruby, t.clang, t.clangxx, t.llvmCfg
	if err := os.MkdirAll(cfg.Out, 0o700); err != nil {
		return fmt.Errorf("making the run's directory: %w", err)
	}
	fmt.Fprintf(std.err, "Indexing %s with %s of memory and %d processors.\n", x.Name, local.Sized(claim), *cpus)
	start := time.Now()
	libs, err := openLibraries(h, x, filepath.Join(cfg.Out, "libraries.txt"), std.err)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, libs.close()) }()
	cfg.Libraries = libs.dir
	from := public
	if from.Maven, err = mavenFolders(*maven); err != nil {
		return err
	}
	if err := libs.fetch(ctx, &cfg, src.source, from, share, *offline); err != nil {
		return err
	}
	res, err := indexer.Index(ctx, cfg, src.source, &progress{w: std.err, all: *verbose})
	if *verbose {
		fmt.Fprint(std.out, res.Report.Text)
	}
	if errors.Is(err, indexer.ErrInFlight) {
		return fmt.Errorf("%s is being indexed by another process", x.Name)
	}
	return finish(std.out, h, x, cfg, res, err, time.Since(start))
}

// finish records what the run published and says how it went.
func finish(w io.Writer, h local.Home, x local.Index, cfg indexer.Config, res indexer.Result, err error, took time.Duration) error {
	report := filepath.Join(cfg.Out, "report.txt")
	if err != nil {
		if int(res.Exit) == exitUsage {
			return failure{exitUsage, err}
		}
		if res.Report.Text != "" {
			return fmt.Errorf("%w (the run's report: %s)", err, report)
		}
		return err
	}
	if res.Pointer == nil {
		return fmt.Errorf("the run published no graph (%s): its report is %s", strings.Join(res.Systemic, "; "), report)
	}
	if err := h.Save(x); err != nil {
		return err
	}
	fmt.Fprintf(w, "%s is indexed: graph %d, commit %s, %s.\n", x.Name, res.Pointer.Generation, cfg.Commit, took.Round(100*time.Millisecond))
	if n := res.Report.Unread; n > 0 {
		why := ""
		if hs := res.Report.AbsentHeaders; len(hs) > 0 {
			why = " Headers that were not found: " + strings.Join(hs[:min(len(hs), 5)], ", ")
			if len(hs) > 5 {
				why += fmt.Sprintf(" and %d more (all: %s)", len(hs)-5, report)
			}
			why += "."
		}
		fmt.Fprintf(w, "Functions with a part that was not read: %d. Answers say where it matters.%s\n", n, why)
	}
	for _, s := range res.Report.BudgetStops {
		if s.Claim > 0 {
			fmt.Fprintf(w, "%s ran out of memory and is left open in the graph; it needs -memory %dG.\n", s.Unit, (s.Claim+(1<<30)-1)>>30)
		}
	}
	if res.Report.Failed > 0 {
		fmt.Fprintf(w, "%d of %d parts of the work failed. Answers they touch are marked not complete. Which ones, and why: %s\n",
			res.Report.Failed, res.Report.Units, report)
		return failure{exitPartial, nil}
	}
	if res.Exit != indexer.ExitClean {
		return fmt.Errorf("the run ended with status %d: its report is %s", res.Exit, report)
	}
	fmt.Fprintf(w, "Look around: scrinia overview -in %s\n", quoted(x))
	if len(x.Unread) > 0 {
		return failure{exitPartial, nil}
	}
	return nil
}

// quoted is how x is named on a command line.
func quoted(x local.Index) string {
	if local.Plain(x.Name) == x.Name {
		return x.Name
	}
	return "'" + strings.ReplaceAll(x.Name, "'", `'\''`) + "'"
}

// source is what a run reads: the files, and their paths where git lists them.
type source struct {
	source indexer.Source
	paths  []string
}

// sourceOf is the index the command line asks for, with the files and the commit of its run.
func sourceOf(ctx context.Context, h local.Home, as, name string, given []string) (local.Index, source, indexer.Config, error) {
	if as != "" {
		return joined(ctx, h, as, given)
	}
	path := ""
	if len(given) == 1 {
		path = given[0]
	}
	dir, err := local.RealPath(path)
	if err != nil {
		return local.Index{}, source{}, indexer.Config{}, failure{exitUsage, err}
	}
	if path == "" { // the repository the current directory is in
		top, _, err := gitDirOf(dir)
		if err != nil {
			return local.Index{}, source{}, indexer.Config{}, err
		}
		if top != "" {
			dir = top
		}
	}
	co, err := open(ctx, dir)
	if err != nil {
		return local.Index{}, source{}, indexer.Config{}, err
	}
	if name == "" {
		name = filepath.Base(dir)
	}
	src := source{source: indexer.WalkSource()}
	if co.files != nil {
		if src.source, err = indexer.ListSource(co.files); err != nil {
			return local.Index{}, source{}, indexer.Config{}, fmt.Errorf("listing the files of %s: %w", dir, err)
		}
		src.paths = co.files
	} else if src.paths, err = walk(ctx, dir); err != nil {
		return local.Index{}, source{}, indexer.Config{}, err
	}
	return local.NewIndex(name, dir), src, indexer.Config{Commit: co.commit, Submodules: co.submodules}, nil
}

// joined is one graph of several checkouts: a directory with a link to each and the workspace files that join them.
func joined(ctx context.Context, h local.Home, as string, given []string) (local.Index, source, indexer.Config, error) {
	fail := func(err error) (local.Index, source, indexer.Config, error) {
		return local.Index{}, source{}, indexer.Config{}, err
	}
	root := h.Dir("groups", local.Plain(as))
	if err := os.RemoveAll(root); err != nil { // links and generated files alone
		return fail(fmt.Errorf("clearing the joint checkout: %w", err))
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return fail(fmt.Errorf("making the joint checkout: %w", err))
	}
	x := local.NewIndex(as, root)
	var cos []indexer.Checkout
	seen := map[string]string{}
	for _, g := range given {
		dir, err := local.RealPath(g)
		if err != nil {
			return fail(failure{exitUsage, err})
		}
		co, err := open(ctx, dir)
		if err != nil {
			return fail(err)
		}
		if co.files == nil {
			return fail(usage("%s is no git repository: checkouts are joined by the files git lists", dir))
		}
		name := filepath.Base(dir)
		if other := seen[name]; other != "" {
			return fail(usage("%s and %s have one name: their files could not be told apart", other, dir))
		}
		seen[name] = dir
		link := filepath.Join(root, name)
		if err := os.Symlink(dir, link); err != nil {
			return fail(fmt.Errorf("joining %s: %w", dir, err))
		}
		cos = append(cos, indexer.Checkout{Name: name, Dir: link, Commit: co.commit, Files: co.files, Submodules: co.submodules})
		x.Members = append(x.Members, dir)
	}
	comp, err := indexer.Compose(root, x.ID, cos, nil)
	if err != nil {
		return fail(err)
	}
	for _, r := range comp.Refused {
		x.Members = slices.DeleteFunc(x.Members, func(dir string) bool { return dir == seen[r.Name] })
		x.Unread = append(x.Unread, fmt.Sprintf("%s is left out: %v", r.Name, r.Why))
	}
	cfg := indexer.Config{Commit: comp.Commit, Scope: comp.Scope, CompositionNotes: comp.Notes}
	if cfg.Submodules, err = indexer.ReadSubmodules(comp.SubmodulesFile); err != nil {
		return fail(err)
	}
	list, err := os.ReadFile(comp.FileList)
	if err != nil {
		return fail(fmt.Errorf("reading the joint checkout's files: %w", err))
	}
	return x, source{source: comp.Source, paths: strings.Split(strings.TrimSpace(string(list)), "\n")}, cfg, nil
}

// changedMark follows the commit of a checkout that has changes git holds in no commit: the graph is of the files as they are.
const changedMark = "-changed"

// open reads what git knows of the checkout at dir: its files (new ones that are not ignored among them) and its commit. A directory
// outside git, or a repository with no commit, is at "none".
func open(ctx context.Context, dir string) (_ checkout, err error) {
	st, err := os.Stat(dir)
	if err != nil {
		return checkout{}, failure{exitUsage, err}
	}
	if !st.IsDir() {
		return checkout{}, usage("%s is not a directory", dir)
	}
	co := checkout{path: dir, commit: "none"}
	repo, err := openRepository(ctx, dir)
	if err != nil {
		return checkout{}, err
	}
	if repo == nil {
		return co, nil
	}
	defer func() { err = errors.Join(err, repo.Close()) }()
	out, err := repo.git(ctx, "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--deduplicate")
	if err != nil {
		return checkout{}, err
	}
	if string(out) == "./\x00" { // dir is the place of a submodule that is not checked out: the repository above says no more of it
		return co, nil
	}
	co.files = []string{}
	for _, f := range strings.Split(strings.TrimRight(string(out), "\x00"), "\x00") {
		if f == "" {
			continue
		}
		switch _, err := os.Lstat(filepath.Join(dir, f)); {
		case err == nil:
			co.files = append(co.files, f)
		case !errors.Is(err, os.ErrNotExist): // a file deleted and not committed is not there
			return checkout{}, fmt.Errorf("listing the files of %s: %w", dir, err)
		}
	}
	if len(co.files) == 0 {
		return checkout{}, usage("git lists no file in %s", dir)
	}
	if co.submodules, err = repo.submodules(ctx); err != nil {
		return checkout{}, err
	}
	head, err := repo.git(ctx, "rev-parse", "--verify", "HEAD")
	if ctx.Err() != nil {
		return checkout{}, ctx.Err()
	}
	if err == nil { // else it has no commit yet
		co.commit = strings.TrimSpace(string(head))
		differs, err := changedIn(ctx, repo, co.submodules)
		if err != nil {
			return checkout{}, err
		}
		if differs {
			co.commit += changedMark
		}
	}
	return co, nil
}

// changedIn reports whether the checkout of repo, or a submodule checked out in it, is changed.
func changedIn(ctx context.Context, repo *gitRepository, submodules indexer.Submodules) (bool, error) {
	if yes, err := repo.changed(ctx); yes || err != nil {
		return yes, err
	}
	for p := range submodules {
		sub, err := openSubmodule(ctx, filepath.Join(repo.dir, filepath.FromSlash(p)))
		if err != nil {
			return false, fmt.Errorf("submodule %s: %w", p, err)
		}
		if sub == nil {
			continue
		}
		yes, err := sub.changed(ctx)
		if err = errors.Join(err, sub.Close()); yes || err != nil {
			return yes, err
		}
	}
	return false, nil
}

// walk lists the files under dir, for a directory without git: only which languages it holds is read from it.
func walk(ctx context.Context, dir string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out = append(out, p)
		}
		return errors.Join(err, ctx.Err())
	})
	if err != nil {
		return nil, fmt.Errorf("listing the files of %s: %w", dir, err)
	}
	return out, nil
}

// holds reports whether a path has one of the endings.
func holds(paths, endings []string) bool {
	return slices.ContainsFunc(paths, func(p string) bool { return slices.Contains(endings, strings.ToLower(filepath.Ext(p))) })
}

// progress prints a line per step, and what the run has to say while it runs.
type progress struct {
	w    io.Writer
	step string // the step under way
	all  bool   // the notices for a maintainer too (which rule of a library was kept over which)
}

// did is what each step does, for a reader who does not know the steps.
var did = map[string]string{"discover": "finding the files", "parse": "reading them", "resolve": "resolving names and types",
	"translate": "translating functions", "derive": "working out each function", "link": "linking calls", "across": "following values between functions",
	"publish": "writing the graph"}

func (p *progress) Emit(e indexer.Event) {
	switch e.Kind {
	case indexer.EventStepStarted:
		if e.Step == p.step { // a step may have several phases
			return
		}
		p.step = e.Step
		what := did[strings.ToLower(e.Step)]
		if what == "" {
			what = e.Step
		}
		fmt.Fprintf(p.w, "  %s\n", what)
	case indexer.EventStall:
		fmt.Fprintf(p.w, "  %s\n", e.Text)
	case indexer.EventNotice:
		if p.all {
			fmt.Fprintf(p.w, "  %s\n", e.Text)
		}
	}
}
