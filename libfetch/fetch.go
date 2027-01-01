package libfetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/mod/module"

	"github.com/corbulo-ai/scrinia/fanout"
	"github.com/corbulo-ai/scrinia/internal/lang"
)

// registries are the configured registry and proxy URLs, one per ecosystem; none has a default.
type registries struct {
	goProxy, npm, crates, pypiFiles string
	maven                           []string     // the folders on this machine that poms and jars are read from
	pypiIndex                       string       // the PEP 691 index a pypi archive is looked up on by its lock hash
	gitURLs                         []string     // the URL prefixes a git repository is fetched under
	git                             string       // the git program, which reads what was fetched, offline
	auth                            []credential // the project's credentials, by URL prefix
}

// credential is an Authorization header value sent on requests whose URL starts with prefix.
type credential struct {
	prefix, value string
}

// parseCredentials reads credential lines "<url-prefix> <header value>" ("#" lines and blank lines ignored); the
// value is the rest of the line. A prefix with no scheme and host is an error (it would match too much).
func parseCredentials(text string) ([]credential, error) {
	var out []credential
	for n, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		prefix, value, ok := strings.Cut(l, " ")
		u, err := neturl.Parse(prefix)
		if !ok || err != nil || u.Scheme == "" || u.Host == "" || strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("line %d: not <url-prefix> <header value>", n+1)
		}
		out = append(out, credential{prefix: prefix, value: strings.TrimSpace(value)})
	}
	return out, nil
}

// authorization is the header value of the longest credential prefix of target; "" when none.
func (r registries) authorization(target string) string {
	best, value := "", ""
	for _, c := range r.auth {
		if strings.HasPrefix(target, c.prefix) && len(c.prefix) > len(best) {
			best, value = c.prefix, c.value
		}
	}
	return value
}

// archiveURL is where it's archive is fetched from.
func (r registries) archiveURL(it item) (string, error) {
	if it.registry != "" {
		// a private registry the requirement names: the same layout under its URL
		switch it.eco {
		case ecoGo:
			r.goProxy = it.registry
		case ecoNPM:
			r.npm = it.registry
		case ecoCrates:
			r.crates = it.registry
		case ecoPyPI:
			r.pypiFiles = it.registry
		}
	}
	need := func(url, flag string) (string, error) {
		if url == "" {
			return "", fmt.Errorf("%w: %s %s@%s: %s is not given (it has no default)", ErrUsage, it.eco, it.module, it.version, flag)
		}
		return strings.TrimSuffix(url, "/"), nil
	}
	switch it.eco {
	case ecoGo:
		base, err := need(r.goProxy, "-go-proxy")
		if err != nil {
			return "", err
		}
		p, err := module.EscapePath(it.module)
		if err != nil {
			return "", err
		}
		v, err := module.EscapeVersion(it.version)
		if err != nil {
			return "", err
		}
		return base + "/" + p + "/@v/" + v + ".zip", nil
	case ecoNPM:
		base, err := r.npmBase(it)
		if err != nil {
			return "", err
		}
		return base + "/" + it.module + "/-/" + path.Base(it.module) + "-" + it.version + ".tgz", nil
	case ecoCrates:
		base, err := need(r.crates, "-crates-dl")
		if err != nil {
			return "", err
		}
		return base + "/" + it.module + "/" + it.module + "-" + it.version + ".crate", nil
	case ecoPyPI:
		base, err := need(r.pypiFiles, "-pypi-files")
		if err != nil {
			return "", err
		}
		if !strings.HasPrefix(it.url, base+"/") {
			return "", fmt.Errorf("%s %s@%s: URL %s is not under -pypi-files %s", it.eco, it.module, it.version, it.url, base)
		}
		return it.url, nil
	case ecoGit:
		if _, err := need(r.git, "-git"); err != nil {
			return "", err
		}
		return r.gitURL(it.url)
	}
	return "", fmt.Errorf("ecosystem %q", it.eco)
}

// npmBase is the npm registry it's version is fetched from: the registry its lock names, else the configured one.
func (r registries) npmBase(it item) (string, error) {
	base := r.npm
	if it.registry != "" {
		base = it.registry
	}
	if base == "" {
		return "", fmt.Errorf("%w: %s %s@%s: -npm-registry is not given (no registry URL has a default)", ErrUsage, it.eco, it.module, it.version)
	}
	return strings.TrimSuffix(base, "/"), nil
}

// readMaliciousFile reads the OSV report at name (readMalicious).
func readMaliciousFile(name string) (malicious, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	m, err := readMalicious(f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return m, nil
}

// Outcome is what a fetch did with one listed dependency version.
type Outcome int

// The outcomes.
const (
	Held      Outcome = iota + 1 // its source was already held: nothing was fetched
	Fetched                      // downloaded, verified against its lock hash and unpacked
	Malicious                    // OSV lists it as a malicious package: never fetched
	OverBound                    // its archive or its source does not fit what the held directory's bound leaves
	Failed                       // not held: its download, verification or unpacking failed
)

var outcomeNames = [...]string{"", "held", "fetched", "malicious", "over-bound", "failed"}

func (o Outcome) String() string {
	if o > 0 && int(o) < len(outcomeNames) {
		return outcomeNames[o]
	}
	return fmt.Sprintf("Outcome(%d)", int(o))
}

// Result is what a fetch did with one listed dependency version.
type Result struct {
	Dependency
	Outcome Outcome
	Dir     string // Fetched: the directory its source is held in
	Bytes   int64  // Fetched: the bytes of its source
	Err     error  // Malicious, OverBound, Failed: why it is not held, naming the dependency
	// Timing is where a version that was requested spent its time (Fetched, and Failed or OverBound after its
	// request): zero for one that was held or refused before any request.
	Timing Timing
	// Provenance, for a Fetched version whose archive hash came from its registry's signature (a Yarn Berry lock's
	// npm version), states the signed integrity and the key that signed it; for a Fetched git version, that no
	// advisory could have refused it (noGitAdvisories); "" for one checked against its lock hash.
	Provenance string
}

// noGitAdvisories is the provenance of a git version: its content is its commit's, and the refusal of malicious
// packages, which every other ecosystem's versions pass, has no list to read for it.
const noGitAdvisories = "git commit; OSV lists no malicious git repositories"

// Timing is where one version's fetch spent its time: the registry request with its body, the check against the
// lock's hash, and the unpacking. ArchiveBytes is the archive's size as downloaded.
type Timing struct {
	Download     time.Duration
	Verify       time.Duration
	Unpack       time.Duration
	ArchiveBytes int64
}

// Total is the version's whole fetch.
func (t Timing) Total() time.Duration { return t.Download + t.Verify + t.Unpack }

// ErrOverBound is wrapped by the Err of an OverBound result.
var ErrOverBound = errors.New("over the held directory's bound")

// space is what a fetch may still write under the held directory: every archive downloaded and every source
// unpacked is counted against it. A fetch with no bound counts only.
type space struct {
	bounded bool
	left    int64
}

// copy copies r to w, refusing the byte that would pass what is left, and returns the bytes copied.
func (sp *space) copy(w io.Writer, r io.Reader) (int64, error) {
	if !sp.bounded {
		return io.Copy(w, r)
	}
	n, err := io.Copy(w, io.LimitReader(r, sp.left+1))
	if err == nil && n > sp.left {
		return n, ErrOverBound
	}
	return n, err
}

// fetchEach fetches every item not held, beside of them side by side, and hands each item's result to report in list
// order. An item mal lists is refused before any request (and is not reported as held when an earlier fetch holds
// it). With bound > 0 the held directory holds at most bound bytes, what is being fetched included: an item whose
// archive or source does not fit what is left is OverBound, alone, and the others are still tried (a smaller one may
// fit). The items that succeeded stay held. The error is the context's, or report's; the items done before the
// context ended are reported.
//
// An item is fetched alone after the others, in list order, when it may not share: a git version, whose pack git reads in
// memory of its own (gitMemory); a second line of a version the list names already; and one that did not fit its share
// of the bound, which then has all that is left.
// now times each requested version (Result.Timing); nil times none (fetchAll prints no timing).
func fetchEach(ctx context.Context, c *http.Client, reg registries, mal malicious, held string, bound int64, items []item,
	beside int, now func() time.Time, report func(Result) error) error {
	f := &fetcher{c: c, reg: reg, mal: mal, kr: &keyring{of: map[string]map[string]npmKey{}}, held: held, now: now}
	if bound > 0 {
		used, err := HeldBytes(held)
		if err != nil {
			return err
		}
		f.space = space{bounded: true, left: max(bound-used, 0)}
	}
	width := fanout.Width{Lane: "library fetch", N: max(beside, 1), Derivation: "what the request gives (FetchRequest.Beside)"}
	share := f.space.left / int64(width.N)
	results := make([]*Result, len(items))
	g, err := fanout.NewGroup(ctx, fanout.Config{Width: width.Within(len(items))})
	if err != nil {
		return err
	}
	seen := map[Dependency]bool{}
	for i, it := range items {
		d := it.dependency()
		if it.eco == ecoGit || seen[d] {
			continue
		}
		seen[d] = true
		err := g.Go(fanout.Unit{Index: i, Name: d.String()}, func(ctx context.Context) error {
			r, err := f.fetch(ctx, it, share)
			if err == nil && r.Outcome != OverBound {
				results[i] = &r
			}
			return err
		})
		if err != nil {
			break // stopped: Wait says why
		}
	}
	err = g.Wait()
	for i, it := range items {
		if err == nil && results[i] == nil {
			var r Result
			if r, err = f.fetch(ctx, it, f.space.left); err == nil {
				results[i] = &r
			}
		}
		if results[i] == nil {
			continue
		}
		if rerr := report(*results[i]); rerr != nil {
			return rerr
		}
	}
	if cerr := ctx.Err(); err != nil && cerr != nil {
		return cerr
	}
	return err
}

// fetcher is one fetch into a held directory.
type fetcher struct {
	c    *http.Client
	reg  registries
	mal  malicious
	kr   *keyring
	held string
	now  func() time.Time

	mu    sync.Mutex
	space space // what the fetches under way have not taken
}

// take takes up to n bytes of what is left for one item.
func (f *fetcher) take(n int64) space {
	f.mu.Lock()
	defer f.mu.Unlock()
	sp := space{bounded: f.space.bounded, left: min(n, f.space.left)}
	f.space.left -= sp.left
	return sp
}

// giveBack returns what an item took of the space and does not hold.
func (f *fetcher) giveBack(n int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.space.left += n
}

// fetch fetches one item, unless it is held or refused, within room bytes of what is left. The error is the context's.
func (f *fetcher) fetch(ctx context.Context, it item, room int64) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	r := Result{Dependency: it.dependency()}
	if ids := f.mal.of(it); len(ids) > 0 {
		r.Outcome = Malicious
		r.Err = fmt.Errorf("%s %s@%s: OSV lists it as a malicious package (%s): never fetched", it.eco, it.module, it.version, strings.Join(ids, ", "))
		return r, nil
	}
	ok, err := isHeld(f.held, it)
	switch {
	case err != nil:
		r.Outcome, r.Err = Failed, err
		return r, nil
	case ok:
		r.Outcome = Held
		return r, nil
	}
	sp := f.take(room)
	dir, n, err := fetchOne(ctx, f.c, f.reg, f.kr, f.held, it, sp, f.now, &r.Timing, &r.Provenance)
	if err != nil {
		f.giveBack(sp.left)
		if cerr := ctx.Err(); cerr != nil {
			return Result{}, cerr
		}
		r.Outcome, r.Err = Failed, fmt.Errorf("%s %s@%s: %w", it.eco, it.module, it.version, err)
		if errors.Is(err, ErrOverBound) {
			r.Outcome = OverBound
		}
		return r, nil
	}
	f.giveBack(sp.left - n)
	r.Outcome, r.Dir, r.Bytes = Fetched, dir, n
	return r, nil
}

// fetchAll is fetchEach with no bound, reporting each item on w. Every failed item is named in the error.
func fetchAll(ctx context.Context, c *http.Client, reg registries, mal malicious, held string, items []item, w io.Writer) error {
	var errs []error
	err := fetchEach(ctx, c, reg, mal, held, 0, items, 1, nil, func(r Result) error {
		var err error
		switch r.Outcome {
		case Held:
			_, err = fmt.Fprintf(w, "held %s %s %s\n", r.Ecosystem, r.Module, r.Version)
		case Fetched:
			_, err = fmt.Fprintf(w, "fetched %s %s %s %s\n", r.Ecosystem, r.Module, r.Version, r.Dir)
		default:
			errs = append(errs, r.Err)
		}
		return err
	})
	return errors.Join(append(errs, err)...)
}

// fetchOne downloads it's archive, checks its hash and unpacks it into its held directory, VERIFIED last, and
// returns that directory and the bytes of its source. An unfinished earlier fetch's directory (no VERIFIED) is
// removed first. Neither the archive nor the source may pass what sp leaves.
func fetchOne(ctx context.Context, c *http.Client, reg registries, kr *keyring, held string, it item, sp space, now func() time.Time,
	tm *Timing, provenance *string) (_ string, _ int64, err error) {
	// since is the time from start on now's clock; 0 with no clock (fetchEach)
	since := func(start time.Time) time.Duration {
		if now == nil {
			return 0
		}
		return now().Sub(start)
	}
	at := func() time.Time {
		if now == nil {
			return time.Time{}
		}
		return now()
	}
	start := at()
	if it.eco == ecoPyPI && it.url == "" {
		if it.url, err = reg.pypiArchive(ctx, c, it); err != nil {
			return "", 0, err
		}
	}
	url := ""
	if it.eco != ecoMaven && it.eco != ecoMavenPom { // no request is made for those
		url, err = reg.archiveURL(it)
	}
	if err != nil {
		return "", 0, err
	}
	dir, err := heldDir(held, it)
	if err != nil {
		return "", 0, err
	}
	if err := os.RemoveAll(dir); err != nil {
		return "", 0, err
	}
	tmpRoot := filepath.Join(held, tmpDir)
	if err := os.MkdirAll(tmpRoot, 0o755); err != nil {
		return "", 0, err
	}
	tmp, err := os.MkdirTemp(tmpRoot, "fetch-")
	if err != nil {
		return "", 0, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(tmp)) }()
	if it.eco == ecoMaven || it.eco == ecoMavenPom {
		verified, unpacked, n, err := readMaven(reg.maven, tmp, it, sp)
		if err != nil {
			return "", 0, err
		}
		return dir, n + int64(len(verified)), hold(unpacked, dir, verified)
	}
	archive := filepath.Join(tmp, "archive")
	if it.eco == ecoGit {
		err = downloadGit(ctx, c, reg, url, it.version, archive, sp)
	} else {
		err = download(ctx, c, url, reg.authorization(url), archive, sp)
	}
	tm.Download = since(start)
	if err != nil {
		return "", 0, err
	}
	start = at()
	verified := it.hash + "\n"
	checked := it
	if signedByRegistry(it) {
		// The lock's Yarn checksum names the version but is no hash of its archive (lang.YarnChecksumPrefix): the
		// archive is checked against the integrity its registry signs.
		att, err := kr.attest(ctx, c, reg, it)
		if err != nil {
			tm.Verify = since(start)
			return "", 0, err
		}
		checked.hash = att.integrity
		verified += att.line() + "\n"
		*provenance = att.line()
	}
	var pack gitStore
	if it.eco == ecoGit {
		pack, err = verifyGit(ctx, reg.git, it.version, archive)
	} else {
		err = verify(checked, archive)
	}
	tm.Verify = since(start)
	if err != nil {
		if checked.hash != it.hash {
			return "", 0, fmt.Errorf("checked against the integrity its registry signs (the lock's hash being %s): %w", it.hash, err)
		}
		return "", 0, err
	}
	// The archive is on the same disk until the fetch ends: the source is unpacked into what is left beside it.
	st, err := os.Stat(archive)
	if err != nil {
		return "", 0, err
	}
	tm.ArchiveBytes = st.Size()
	start = at()
	defer func() { tm.Unpack = since(start) }()
	beside := sp
	beside.left -= st.Size()
	unpacked := filepath.Join(tmp, "src")
	var n int64
	if it.eco == ecoGit {
		var left []string
		n, left, err = pack.unpackGit(ctx, it.version, unpacked, beside)
		for _, l := range left {
			verified += l + "\n"
		}
	} else {
		n, err = unpack(it, archive, unpacked, beside)
	}
	if err != nil {
		return "", 0, err
	}
	if beside.bounded && n+int64(len(verified)) > beside.left {
		return "", 0, ErrOverBound
	}
	if it.eco == ecoGit {
		*provenance = noGitAdvisories
	}
	return dir, n + int64(len(verified)), hold(unpacked, dir, verified)
}

// hold puts what was unpacked at its place in the held directory, verified the last file of it.
func hold(unpacked, dir, verified string) error {
	if err := os.WriteFile(filepath.Join(unpacked, lang.HeldVerified), []byte(verified), 0o644); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	return os.Rename(unpacked, dir)
}

// tmpDir is the directory under the held directory a fetch downloads and unpacks in, before the rename that holds a
// verified source.
const tmpDir = ".tmp"

// RemoveUnfinished removes what fetches that never ended (a process killed at a deploy) left in the held directory's
// temporary directory, and returns its bytes: they count against the bound (HeldBytes) and nothing reads them. The
// caller holds the directory exclusively: no fetch of its own is in flight.
func RemoveUnfinished(held string) (int64, error) {
	dir := filepath.Join(held, tmpDir)
	n, err := HeldBytes(dir)
	if err != nil {
		return 0, err
	}
	if err := os.RemoveAll(dir); err != nil {
		return 0, fmt.Errorf("removing unfinished fetches in %s: %w", dir, err)
	}
	return n, nil
}

// HeldBytes is the bytes of every regular file under the held directory; 0 when it does not exist.
func HeldBytes(held string) (int64, error) {
	var n int64
	err := filepath.WalkDir(held, func(_ string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			n += info.Size()
		}
		return nil
	})
	if os.IsNotExist(err) {
		return 0, nil
	}
	return n, err
}

// download writes the body of a GET of url to the file at to; any status but 200 is an error, and so is a body
// larger than sp leaves.
func download(ctx context.Context, c *http.Client, url, auth, to string, sp space) (err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return err
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, resp.Body.Close()) }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	f, err := os.Create(to)
	if err != nil {
		return err
	}
	_, err = sp.copy(f, resp.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("GET %s: %w", url, err)
	}
	return nil
}
