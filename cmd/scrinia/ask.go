package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"runtime"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/gql/codepack"
	"github.com/corbulo-ai/scrinia/gql/keycalls"
	"github.com/corbulo-ai/scrinia/gql/recipes"
	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/internal/local"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/readcmd"
)

// question is what ask and overview share: the graph and how it is read.
type question struct {
	in         string
	generation int
	json       bool
	memory     local.ByteSize
	cpus       int
	limit      time.Duration
	session    string
	verbose    bool
	cpuProfile string // the file that a CPU profile of answering is written to, "" for none
	hints      bool   // say what can be changed in the question to be told more
	code       bool   // show the answer as code
	budget     int    // the most bytes of it; 0: no limit
	layer      string // a file that names the calls of the project that are a layer over its store
}

// codeFlag declares the most an answer shown as code may hold.
func (q *question) codeFlag(fs *flag.FlagSet) {
	fs.IntVar(&q.budget, "budget", 0, "code: the most bytes to print; what matters least is cut first, and what was cut is named (default: no limit)")
}

func (q *question) flags(fs *flag.FlagSet) {
	fs.StringVar(&q.in, "in", "", "the checkout to ask about: its name or a path in it (default: the current directory)")
	fs.IntVar(&q.generation, "graph", 0, "the graph to ask, by its number (default: the newest)")
	fs.BoolVar(&q.json, "json", false, "answer in JSON")
	fs.Var(&q.memory, "memory", "memory to use, such as 8G (default: half of what is free)")
	fs.IntVar(&q.cpus, "cpus", runtime.NumCPU(), "processors to use")
	fs.DurationVar(&q.limit, "limit", 0, "the most time a document may take, such as 30s: a list then has the rows that were ready and is not complete, and any other field not answered is null, with an error (default: no limit)")
	fs.StringVar(&q.layer, "layer", "", "a file that says which calls of the project are a layer over its store, so that its tables are known (docs/graphql.md)")
	fs.BoolVar(&q.verbose, "v", false, "say how long loading and answering took")
}

func runAsk(ctx context.Context, std streams, args []string) error {
	fs := flags("ask", std)
	var q question
	q.flags(fs)
	fs.StringVar(&q.session, "session", "", "a directory to keep answer ids in, so that a later command can use them (within: \"a1\")")
	fs.BoolVar(&q.code, "code", false, "show the answer as code: the lines it names, each with its facts, read from the checkout")
	q.codeFlag(fs)
	fs.StringVar(&q.cpuProfile, "cpuprofile", "", "write a CPU profile of answering to this file, for the question why it is slow (go tool pprof); a running scrinia serve is then not asked")
	noHints := fs.Bool("no-hints", false, "leave out what can be changed in the question to be told more")
	var files []string
	fs.Func("f", "read a document from this file (- for standard input); may be repeated", func(f string) error {
		files = append(files, f)
		return nil
	})
	if err := parse(fs, args); err != nil {
		return err
	}
	q.hints = !*noHints && !q.code
	docs := fs.Args()
	for _, f := range files {
		var b []byte
		var err error
		if f == "-" {
			b, err = io.ReadAll(os.Stdin)
		} else {
			b, err = os.ReadFile(f)
		}
		if err != nil {
			return usage("-f %s: %w", f, err)
		}
		docs = append(docs, string(b))
	}
	if len(docs) == 0 {
		return usage("give a GraphQL document, such as\n  scrinia ask '{ functions(named: \"main\") { rows { name place } } }'\nscrinia recipes has a document for most questions; scrinia schema says what can be asked")
	}
	return answer(ctx, std, q, docs)
}

func runOverview(ctx context.Context, std streams, args []string) error {
	fs := flags("overview", std)
	var q question
	q.flags(fs)
	if err := parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return usage("overview takes no argument: -in names the checkout")
	}
	return answer(ctx, std, q, []string{gql.OverviewDocument})
}

// runCode shows the code around a line or a function, each line with what the graph knows of it.
func runCode(ctx context.Context, std streams, args []string) error {
	fs := flags("code", std)
	q := question{code: true}
	q.flags(fs)
	q.codeFlag(fs)
	if err := parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return usage("give a line or a function, such as\n  scrinia code store/store.go:22\n  scrinia code store.Remove")
	}
	var docs []string
	for _, what := range fs.Args() {
		if doc, err := codepack.SiteDocument(what); err == nil {
			docs = append(docs, doc)
		} else {
			docs = append(docs, codepack.FunctionDocument(what))
		}
	}
	return answer(ctx, std, q, docs)
}

// answer answers the documents, all on one load of the graph: from a running `scrinia serve`, else loaded here.
func answer(ctx context.Context, std streams, q question, docs []string) (err error) {
	switch {
	case q.cpus < 1:
		return usage("-cpus %d: want 1 or more", q.cpus)
	case q.generation < 0:
		return usage("-graph %d: want the number of a graph", q.generation)
	case q.budget < 0:
		return usage("-budget %d: want a number of bytes", q.budget)
	case q.code && q.json:
		return usage("-code and -json are two forms of an answer: give one")
	case q.limit < 0:
		return usage("-limit %s: want a positive time", q.limit)
	}
	h, err := local.OpenHome()
	if err != nil {
		return err
	}
	x, err := h.Find(q.in)
	if err != nil {
		return err
	}
	var layers []held.Layer
	if q.layer != "" {
		if layers, err = readLayers(q.layer); err != nil {
			return usage("-layer %s: %w", q.layer, err)
		}
	} else if q.cpuProfile == "" { // a graph that is kept in memory has no layers, and is not profiled
		if ok, err := askServer(ctx, std, h, x, q, docs); ok {
			return err
		}
	}
	r, err := newReader(h, q.memory, q.cpus, layers)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, r.close()) }()
	return r.answer(ctx, std, x, q, docs)
}

// answer answers the documents of q about x.
func (r *reader) answer(ctx context.Context, std streams, x local.Index, q question, docs []string) (err error) {
	start := time.Now()
	pin, err := r.holder.Pin(ctx, r.store, x.ID, local.Repository, q.generation)
	if err != nil {
		return reading(x, err)
	}
	defer func() { err = errors.Join(err, pin.Release()) }()
	if q.verbose {
		fmt.Fprintf(std.err, "graph %d of %s loaded in %s, %s of memory\n", pin.Generation().Generation, x.Name, time.Since(start).Round(time.Millisecond), local.Sized(pin.Charged()))
	}
	if now := moved(ctx, x, pin.Generation().Commit); now != "" {
		fmt.Fprintf(std.err, "note: this graph is of commit %s and the checkout is at %s; `scrinia index` brings it up to date\n", pin.Generation().Commit, now)
	}
	for _, u := range x.Unread {
		fmt.Fprintf(std.err, "note: %s. No answer covers them, `complete` included; `scrinia doctor` says what is missing\n", u)
	}
	session, err := gql.OpenSession(q.session)
	if err != nil {
		return fmt.Errorf("opening the session: %w", err)
	}
	keys, err := keycalls.Table()
	if err != nil {
		return err
	}
	format := gql.Text
	if q.json || q.code {
		format = gql.JSON
	}
	if q.cpuProfile != "" {
		stop, err := readcmd.CPUProfile(q.cpuProfile)
		if err != nil {
			return usage("-cpuprofile: %w", err)
		}
		defer func() { err = errors.Join(err, stop()) }()
	}
	invalid := false
	for _, doc := range docs {
		asked := time.Now()
		cfg := gql.Config{Pin: pin, Session: session, CallRoles: keys, Checkout: x.Path, Bound: q.limit, Hints: q.hints, RefuseAbsent: true}
		out, err := gql.Run(ctx, cfg, doc, format)
		if err == nil && q.code {
			out, err = asCode(ctx, cfg, doc, out, q.budget)
		}
		if q.json && len(x.Unread) > 0 {
			if out, err = withUnread(out, x.Unread, err); err != nil && !errors.Is(err, gql.ErrInvalid) {
				return reading(x, err)
			}
		}
		if out != "" {
			fmt.Fprintln(std.out, out)
		}
		if q.verbose {
			fmt.Fprintf(std.err, "answered in %s\n", time.Since(asked).Round(time.Millisecond))
		}
		switch {
		case errors.Is(err, gql.ErrInvalid):
			invalid = true // the answer says what is wrong with it; the other documents are answered
		case err != nil:
			return reading(x, err)
		}
	}
	if invalid {
		return failure{exitUsage, nil}
	}
	return nil
}

// asCode is a document's JSON answer as code (codepack). It asks the digest of every file it shows: one that changed since it was
// indexed is named and not shown, as its lines are no longer the ones the graph means.
func asCode(ctx context.Context, cfg gql.Config, doc, answer string, budget int) (string, error) {
	files, err := codepack.Files(doc, []byte(answer))
	if err != nil {
		return "", fmt.Errorf("showing the answer as code: %w", err)
	}
	digests := map[string]codepack.DigestRows{}
	for page := range slices.Chunk(codepack.DigestFields(files), digestsAtOnce) {
		out, err := gql.Run(ctx, cfg, "{ "+strings.Join(page, " ")+" }", gql.JSON)
		if err != nil {
			return "", fmt.Errorf("asking which files changed: %w", err)
		}
		rows, err := codepack.ParseDigestRows([]byte(out))
		if err != nil {
			return "", fmt.Errorf("asking which files changed: %w", err)
		}
		maps.Copy(digests, rows)
	}
	out, err := codepack.Render(codepack.Input{Document: doc, Answer: []byte(answer), Checkout: codepack.Checkout{FS: os.DirFS(cfg.Checkout)},
		Digests: codepack.Digests(digests), Libraries: codepack.LibraryFiles(digests), Budget: budget})
	if err != nil {
		return "", fmt.Errorf("showing the answer as code: %w", err)
	}
	return out, nil
}

// withUnread is a JSON answer with what the graph lacks under `extensions`, where a GraphQL response holds what is not data;
// err is the answer's own, passed through.
func withUnread(answer string, unread []string, err error) (string, error) {
	if answer == "" {
		return answer, err
	}
	var fields map[string]json.RawMessage
	if e := json.Unmarshal([]byte(answer), &fields); e != nil {
		return "", fmt.Errorf("reading the answer: %w", e)
	}
	extensions := map[string]json.RawMessage{}
	if old, ok := fields["extensions"]; ok {
		if e := json.Unmarshal(old, &extensions); e != nil {
			return "", fmt.Errorf("reading the answer's extensions: %w", e)
		}
	}
	list, e := json.Marshal(unread)
	if e != nil {
		return "", fmt.Errorf("writing what the graph lacks: %w", e)
	}
	extensions["unread"] = list
	ext, e := json.Marshal(extensions)
	if e != nil {
		return "", fmt.Errorf("writing what the graph lacks: %w", e)
	}
	fields["extensions"] = ext
	out, e := json.Marshal(fields)
	if e != nil {
		return "", fmt.Errorf("writing the answer: %w", e)
	}
	return string(out), err
}

// digestsAtOnce is how many files one document asks the digests of: a document holds at most 64 KB, and a field with a path of 400
// bytes is under 500.
const digestsAtOnce = 120

// reading is err for a reader who can index again.
func reading(x local.Index, err error) error {
	if errors.Is(err, query.ErrStale) || errors.Is(err, query.ErrNeedsReindex) {
		return fmt.Errorf("the graph of %s was written by another version of Scrinia: run `scrinia index` again (%w)", x.Name, err)
	}
	return fmt.Errorf("reading the graph of %s: %w", x.Name, err)
}

// moved is the commit x's checkout is at where that is not the graph's; "" where it is, and where it cannot be told.
func moved(ctx context.Context, x local.Index, commit string) string {
	if len(x.Members) > 0 {
		return ""
	}
	out, err := gitIn(ctx, x.Path, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return ""
	}
	if head := strings.TrimSpace(string(out)); head != strings.TrimSuffix(commit, changedMark) {
		return head
	}
	return ""
}

// silent drops the events of reading: what an answer lacks is in the answer.
type silent struct{}

func (silent) Emit(held.Event) {}

func runSchema(_ context.Context, std streams, args []string) error {
	fs := flags("schema", std)
	search := fs.String("search", "", "list the types, fields, arguments and values whose name or description has all of these words")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *search != "" {
		return searchSchema(std, append(strings.Fields(*search), fs.Args()...))
	}
	if fs.NArg() == 0 {
		fmt.Fprint(std.out, gql.SchemaText())
		return nil
	}
	text, err := gql.SchemaTypes(fs.Args()...)
	if err != nil {
		return usage("%s", err)
	}
	fmt.Fprint(std.out, text)
	return nil
}

// mostFound is how many entries a search of the schema prints: about 6 KB, so that a tool that cuts long output shows all of it.
const mostFound = 30

func searchSchema(std streams, words []string) error {
	found, err := gql.SearchSchema(words...)
	if err != nil {
		return err
	}
	for _, f := range found[:min(len(found), mostFound)] {
		fmt.Fprint(std.out, f.Name)
		if f.Type != "" {
			fmt.Fprint(std.out, ": ", f.Type)
		}
		if f.Text != "" {
			fmt.Fprint(std.out, "\n    ", f.Text)
		}
		fmt.Fprintln(std.out)
	}
	switch {
	case len(found) == 0:
		fmt.Fprintf(std.out, "Nothing in the schema has all of: %s. Ask with fewer words.\n", strings.Join(words, " "))
	case len(found) > mostFound:
		fmt.Fprintf(std.out, "… and %d more: add a word.\n", len(found)-mostFound)
	}
	rs, err := recipes.Find(strings.Join(words, " "))
	if err != nil {
		return err
	}
	if len(rs) > 0 {
		fmt.Fprintln(std.out, "\nRecipes (scrinia recipes <name>):")
		listRecipes(std, rs[:min(len(rs), 3)])
	}
	return nil
}

// runRecipes lists the recipes, or prints the ones nearest to the words given.
func runRecipes(_ context.Context, std streams, args []string) error {
	fs := flags("recipes", std)
	if err := parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		all, err := recipes.All()
		if err != nil {
			return err
		}
		listRecipes(std, all)
		return nil
	}
	found, err := recipes.Find(strings.Join(fs.Args(), " "))
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return usage("no recipe is about %q: `scrinia recipes` lists them, `scrinia schema -search` looks in the schema", strings.Join(fs.Args(), " "))
	}
	fmt.Fprintf(std.out, "%s\nThe names in it are of an example: put yours in. Then: scrinia ask '…'\n", strings.TrimSpace(found[0].Text))
	if len(found) > 1 {
		fmt.Fprintln(std.out, "\nAlso near (scrinia recipes <name>):")
		listRecipes(std, found[1:min(len(found), 6)])
	}
	return nil
}

func listRecipes(std streams, rs []recipes.Recipe) {
	for _, r := range rs {
		fmt.Fprintf(std.out, "  %-19s %s\n", r.Name, r.Question)
	}
}

func runList(ctx context.Context, std streams, args []string) error {
	fs := flags("list", std)
	if err := parse(fs, args); err != nil {
		return err
	}
	h, err := local.OpenHome()
	if err != nil {
		return err
	}
	all, err := h.Indexes()
	if err != nil {
		return err
	}
	if len(all) == 0 {
		fmt.Fprintln(std.out, "Nothing is indexed yet. In a repository, run: scrinia index")
		return nil
	}
	store, err := held.OpenStore(h.Dir("store"))
	if err != nil {
		return fmt.Errorf("opening the store: %w", err)
	}
	w := tabwriter.NewWriter(std.out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tGRAPH\tCOMMIT\tPATH")
	for _, x := range all {
		p, err := store.Latest(ctx, x.ID, local.Repository)
		if err != nil {
			return fmt.Errorf("reading the graphs of %s: %w", x.Name, err)
		}
		where := x.Path
		if len(x.Members) > 0 {
			where = strings.Join(x.Members, ", ")
		}
		fmt.Fprintf(w, "%s\t%d\t%s\t%s\n", x.Name, p.Generation, short(p.Commit), where)
	}
	return w.Flush()
}

// short is the beginning of a commit, with the mark of a changed checkout.
func short(commit string) string {
	c, changed := strings.CutSuffix(commit, changedMark)
	if len(c) > 12 {
		c = c[:12]
	}
	if changed {
		c += changedMark
	}
	return c
}

func runRemove(ctx context.Context, std streams, args []string) error {
	fs := flags("remove", std)
	if err := parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return usage("remove takes one name or path (scrinia list shows them)")
	}
	h, err := local.OpenHome()
	if err != nil {
		return err
	}
	x, err := h.Find(fs.Arg(0))
	if err != nil {
		return err
	}
	store, err := held.OpenStore(h.Dir("store"))
	if err != nil {
		return fmt.Errorf("opening the store: %w", err)
	}
	if _, err := send(ctx, std, h, asked{Index: x.ID, Drop: true}); err != nil {
		return err
	}
	if err := store.DropProject(ctx, x.ID); err != nil {
		return fmt.Errorf("deleting the graphs of %s: %w", x.Name, err)
	}
	dirs := []string{h.Dir("cache", x.ID), h.Dir("runs", x.ID), h.Dir("libraries", x.ID)}
	if len(x.Members) > 0 {
		dirs = append(dirs, x.Path) // links and generated files, never a checkout
	}
	for _, d := range dirs {
		if err := os.RemoveAll(d); err != nil {
			return fmt.Errorf("deleting the files of %s: %w", x.Name, err)
		}
	}
	if err := os.Remove(h.Dir("indexes", x.ID+".json")); err != nil {
		return fmt.Errorf("deleting the entry of %s: %w", x.Name, err)
	}
	fmt.Fprintf(std.out, "The index of %s is deleted. The checkout is untouched.\n", x.Name)
	return nil
}

// readLayers reads the file that names the calls of the project that are a layer over its store.
func readLayers(file string) ([]held.Layer, error) {
	text, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	return held.ReadLayers(text)
}
