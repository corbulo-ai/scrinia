package discover

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/scope"
)

// listed is one entry with the content hash of a regular file the languages claim.
type listed struct {
	Entry
	content model.Hash
	lang    lang.Claimer // the first that claims its path
	readErr string       // why a claimed file could not be read ("" when it was)
}

// Listing is the result of Scan: every entry of the source, with content hashes of claimed files.
type Listing struct {
	entries []listed
	src     FileSource
	langs   []lang.Claimer // every language, then every format: the order they are asked in (owner)
	scope   *scope.Matcher // the scope the checkout is read under; nil when the run is given none
}

// Scan lists the source once and reads and hashes every regular file a language or a format claims (every language
// is asked first, then every format), width and memory bounded. Unclaimed files are counted
// but not read. sc is the scope the checkout is read under (nil: none): the census records what it says of every
// file and withholds from the languages the files it names third-party, build output or not code.
func Scan(ctx context.Context, src FileSource, langs []lang.Language, formats []lang.Format, sc *scope.Matcher, lim *capacity.Limits) (*Listing, error) {
	entries, err := src.Entries(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing the checkout: %w", err)
	}
	// The source's listing order is not an input: everything downstream (file ordinals, unit ownership among
	// build configurations, parts) follows path order.
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	claimers := make([]lang.Claimer, 0, len(langs)+len(formats))
	for _, lg := range langs {
		claimers = append(claimers, lg)
	}
	for _, f := range formats {
		claimers = append(claimers, f)
	}
	l := &Listing{entries: make([]listed, len(entries)), src: src, langs: claimers, scope: sc}
	var toRead []int
	units := []capacity.Unit{}
	for i, e := range entries {
		l.entries[i].Entry = e
		if e.Kind != EntryRegular {
			continue
		}
		for _, lg := range l.langs {
			if lg.Claims(e.Path) {
				l.entries[i].lang = lg
				break
			}
		}
		if l.entries[i].lang != nil {
			toRead = append(toRead, i)
			units = append(units, capacity.Unit{Name: e.Path, Cost: e.Size})
		}
	}
	err = capacity.Ordered(ctx, lim, capacity.DiscoverMemory, "discover-hash", units, nil,
		func(_ context.Context, j int) (listed, error) {
			e := l.entries[toRead[j]]
			e.content, e.readErr = hashFile(src, e.Path)
			return e, nil
		},
		func(j int, e listed) error { l.entries[toRead[j]] = e; return nil })
	if err != nil {
		return nil, fmt.Errorf("hashing files: %w", err)
	}
	return l, nil
}

// Key is the input key of the discover unit: every entry's path, kind, size, link target, content hash and read failure, the
// version of every language and format that classifies them, the rule that decides between them (ownerRule), the scope
// the checkout is read under, and what is read in any (workflowsRule). The census record's layout is not in it: a census another layout wrote is read by name
// (store.UseNames).
func (l *Listing) Key() run.Key {
	h := sha256.New()
	h.Write([]byte(ownerRule + "\x00" + workflowsRule + "\x00"))
	for _, lg := range l.langs {
		v := lg.Version()
		h.Write(v[:])
	}
	if l.scope != nil {
		d := l.scope.Digest()
		h.Write([]byte("scope\x00"))
		h.Write(d[:])
	}
	for _, e := range l.entries {
		line := fmt.Sprintf("%s\x00%d\x00%d\x00%s\x00", e.Path, e.Kind, e.Size, e.Target)
		h.Write([]byte(line))
		h.Write(e.content[:])
		h.Write([]byte(e.readErr + "\x00"))
	}
	return run.KeyOf(h.Sum(nil))
}

type tree map[string]bool

func (t tree) Exists(p string) bool { return t[p] }

// Step is the discover step: one unit (the checkout) whose output is the census.
func (l *Listing) Step() run.Step {
	return run.Step{Stage: model.StageDiscover, Memory: capacity.DiscoverMemory, Units: []run.Spec{{
		ID:       run.UnitID{Step: model.StageDiscover, Kind: run.UnitRepository, Name: "checkout"},
		Key:      func([]run.Result) (run.Key, error) { return l.Key(), nil },
		Work:     func(ctx context.Context, _ run.Unit, _ []run.Result) ([]byte, error) { return l.census(ctx) },
		PlanRuns: true,
	}}}
}

func (l *Listing) census(ctx context.Context) ([]byte, error) {
	t := tree{}
	for _, e := range l.entries {
		if e.Kind == EntryRegular {
			t[e.Path] = true
		}
	}
	c := &Census{Rows: make([]Row, 0, len(l.entries)), Scope: scopeOf(l.scope)}
	for _, e := range l.entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row, err := l.classify(e, t)
		if err != nil {
			return nil, err
		}
		c.Rows = append(c.Rows, row)
	}
	return c.Encode()
}

func (l *Listing) classify(e listed, t tree) (Row, error) {
	row, claimer, header, err := l.languageRow(e, t)
	if err != nil {
		return row, err
	}
	if err := applyScope(&row, claimer, l.scope, header); err != nil {
		return row, err
	}
	return row, nil
}

// ownerRule states what owner, named and wideText do; it is part of the unit's key (Key).
const ownerRule = "a link that leads out of the checkout has the language of its name; a text in UTF-16 or UTF-32 is unreadable; a file that is none of its claimer's is the next one's that claims it, unless the claimer knows its form; one claimed for its content alone that is nobody's has no language"

// owner is the claimer file p with content b belongs to, and its verdict: the first that claims the path and finds the
// content its own. A claim sees the path alone, so a file it takes may hold something else (IgnoredNotLanguage), which
// the next that claims the path may read, unless the claimer knows the content for a form nobody reads (KnownForm). A file
// that none finds its own is the first one's whose path it is, ignored; nil when they all claimed it for its content alone.
func (l *Listing) owner(p string, b []byte, t tree) (own lang.Claimer, c lang.Classification, err error) {
	for _, lg := range l.langs {
		if !lg.Claims(p) {
			continue
		}
		v, err := lg.Classify(p, b, t)
		if err != nil {
			return lg, v, fmt.Errorf("classifying %s: %w", p, err)
		}
		if v.Ignored != lang.IgnoredNotLanguage {
			return lg, v, nil
		}
		if own == nil && !byContent(lg, p) {
			own, c = lg, v
		}
		if v.KnownForm {
			break
		}
	}
	return own, c, nil
}

// named is the language whose the name of p is; 0 for none.
func (l *Listing) named(p string) model.LanguageID {
	for _, lg := range l.langs {
		if lg.Claims(p) && !byContent(lg, p) {
			return lg.ID()
		}
	}
	return 0
}

// wideText says of a text that begins with the mark of UTF-16 or UTF-32 that it is one; "" for any other content. The languages' readers take
// UTF-8: they find nothing in such a file, and not all of them say so.
func wideText(b []byte) string {
	for _, m := range []struct{ mark, name string }{{"\xff\xfe\x00\x00", "UTF-32"}, {"\x00\x00\xfe\xff", "UTF-32"}, {"\xff\xfe", "UTF-16"}, {"\xfe\xff", "UTF-16"}} {
		if bytes.HasPrefix(b, []byte(m.mark)) {
			return "the file is in " + m.name + ", and is read in UTF-8 alone"
		}
	}
	return ""
}

// byContent reports a claim of path p that only the file's content can bear out (lang.ContentClaimer).
func byContent(c lang.Claimer, p string) bool {
	cc, ok := c.(lang.ContentClaimer)
	return ok && cc.ClaimsByContent(p)
}

// languageRow is the row of one entry by its kind and its owner's own rules, its owner (nil for a file no language
// claims; the first that claims it for one that was not read), and whether its leading comment carries a generator's
// mark (scope.GeneratedHeader; false for a file no language claims or that was not read).
func (l *Listing) languageRow(e listed, t tree) (row Row, claimer lang.Claimer, header bool, err error) {
	claimer = e.lang
	row = Row{Path: e.Path, Size: e.Size, Content: Hash(e.content), Hints: pathHints(e.Path), Skip: SkipNone, ScopeEntry: model.NoIndex}
	switch e.Kind {
	case EntrySymlink:
		row.Skip, row.Message = SkipSymlink, linkLeads(e.Path, e.Target)
		if strings.HasSuffix(row.Message, linkOutside) { // of a link inside, the target is a row of its own
			row.Lang = l.named(e.Path)
		}
		return row, claimer, false, nil
	case EntryOther:
		row.Skip = SkipNotRegular
		return row, claimer, false, nil
	case EntryVCSDir:
		row.Skip = SkipVCSMetadata
		return row, claimer, false, nil
	case EntryMissing:
		row.Skip = SkipMissing
		return row, claimer, false, nil
	case EntryRegular:
	case EntryInvalid:
		return row, claimer, false, fmt.Errorf("entry %s has no kind", e.Path)
	}
	if e.lang == nil || e.readErr != "" && byContent(e.lang, e.Path) {
		row.Skip = SkipNoLanguage
		return row, nil, false, nil
	}
	row.Lang = e.lang.ID()
	if e.readErr != "" {
		row.Skip, row.Message = SkipUnreadable, e.readErr
		return row, claimer, false, nil
	}
	b, unreadable := readFile(l.src, e.Path)
	if unreadable != "" {
		row.Skip, row.Message = SkipUnreadable, unreadable
		return row, claimer, false, nil
	}
	if sha256.Sum256(b) != e.content {
		return row, claimer, false, run.Fail(run.ClassTransient, model.ReasonInternalFailure, "%s changed during the run", e.Path)
	}
	if wide := wideText(b); wide != "" {
		row.Skip, row.Message = SkipUnreadable, wide
		return row, claimer, false, nil
	}
	header = scope.GeneratedHeader(b)
	claimer, cl, err := l.owner(e.Path, b, t)
	if err != nil {
		return row, claimer, header, err
	}
	if claimer == nil {
		row.Lang, row.Skip = 0, SkipNoLanguage
		return row, nil, false, nil
	}
	row.Lang, row.Class, row.Role, row.Hints = claimer.ID(), cl.Class, cl.Role, row.Hints|cl.Hints
	switch cl.Ignored {
	case lang.NotIgnored:
	case lang.IgnoredByToolRule:
		row.Skip = SkipIgnoredByTool
	case lang.IgnoredNotLanguage:
		row.Skip = SkipNotContent
	case lang.IgnoredMinified:
		row.Skip = model.SkipMinified
	default:
		return row, claimer, header, fmt.Errorf("classifying %s: ignored reason %d", e.Path, cl.Ignored)
	}
	return row, claimer, header, nil
}

// hashFile reads and hashes one file; a read error is the file's recorded state (it is counted unreadable), not
// a failure of the scan, so it is returned as text.
func hashFile(src FileSource, p string) (sum model.Hash, failure string) {
	b, err := src.Read(p)
	if err != nil {
		return model.Hash{}, err.Error()
	}
	return sha256.Sum256(b), ""
}

// readFile reads one file, returning the error text when it cannot be read (the file is recorded unreadable).
func readFile(src FileSource, p string) (data []byte, failure string) {
	b, err := src.Read(p)
	if err != nil {
		return nil, err.Error()
	}
	return b, ""
}

// The two ends of a symbolic link's census message (linkLeads): the coverage counts the links by them.
const (
	linkInside  = ", inside the checkout: not followed; the target is read at its own path"
	linkOutside = ", outside the checkout: not read"
)

// linkLeads states where the symbolic link at p with the given target leads: a target inside the checkout
// is named by its checkout path, and is listed and read at that path (a link is never followed, so nothing is read
// twice); one outside it (above the checkout's root, or an absolute path, which names the machine the checkout lies
// on) is not read.
func linkLeads(p, target string) string {
	if path.IsAbs(target) {
		return "links to " + target + linkOutside
	}
	t := path.Join(path.Dir(p), target)
	if t == ".." || strings.HasPrefix(t, "../") {
		return "links to " + target + linkOutside
	}
	return "links to " + t + linkInside
}
