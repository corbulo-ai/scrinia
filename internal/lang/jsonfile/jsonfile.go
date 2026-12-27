// Package jsonfile is the format of the JSON files a tool keeps as its records of deployed contracts: each file is one
// key tree, with the place of every member. It claims those files alone, by the directory the tool
// writes them to: any other JSON file is its language's or nobody's. What a member means is the catalogue's.
package jsonfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// ID is the format's identity.
const ID model.LanguageID = 71

// maxDepth is how deep a document may nest: the bound encoding/json itself reads a value with.
const maxDepth = 10000

// Format is the JSON format.
type Format struct{ lang.FormatBase }

// New returns the format.
func New() (*Format, error) {
	code, err := codeversion.OfPackages(codePackages...)
	if err != nil {
		return nil, err
	}
	return &Format{lang.NewFormatBase(ID, "json", code)}, nil
}

// recordForm is which kind of record a path holds.
type recordForm uint8

const (
	recordNone recordForm = iota
	recordSent            // a run that sent its transactions
	recordDry             // a run that sent none
)

// broadcastRecord is the kind of the run's record at p, by the paths foundry writes them to:
// broadcast/<script file>/<chain id>/<name>.json for a run on one chain, broadcast/multi/<script file>-<when>/<name>.json
// for a run on several, each with a directory dry-run before the last part for a run that sent nothing
// (foundry v1.11.0, script-sequence/src/sequence.rs and script/src/multi_sequence.rs, get_paths).
func broadcastRecord(p string) recordForm {
	segs := strings.Split(p, "/")
	if path.Ext(p) != ".json" {
		return recordNone
	}
	for i, s := range segs {
		if s != "broadcast" {
			continue
		}
		below := segs[i+1 : len(segs)-1] // the directories between it and the file
		switch {
		case len(below) == 2 && below[0] == "multi", len(below) == 2 && digits(below[1]):
			return recordSent
		case len(below) == 3 && below[0] == "multi" && below[1] == dryRun, len(below) == 3 && digits(below[1]) && below[2] == dryRun:
			return recordDry
		}
	}
	return recordNone
}

const dryRun = "dry-run"

func digits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

// journalName is the file hardhat-ignition appends the messages of a deployment to, one JSON document a line, in
// ignition/deployments/<deployment id>/ (@nomicfoundation/ignition-core, file-deployment-loader.ts and file-journal.ts).
const journalName = "journal.jsonl"

// manifestDir is the directory the OpenZeppelin upgrades plugins keep a file per network in (openzeppelin-upgrades,
// packages/core/src/manifest.ts).
const manifestDir = ".openzeppelin"

// Claims reports a record by its path.
func (*Format) Claims(p string) bool {
	dir := path.Dir(p)
	return broadcastRecord(p) != recordNone || path.Base(p) == journalName && path.Base(path.Dir(dir)) == "deployments" ||
		path.Base(dir) == manifestDir && path.Ext(p) == ".json" || bookName(p)
}

// bookName reports a file a project may keep a list of its accounts by chain in: its name says addresses or deployments.
// Only one of that shape is read (book).
func bookName(p string) bool {
	base := strings.ToLower(path.Base(p))
	return path.Ext(base) == ".json" && (strings.Contains(base, "addresses") || strings.Contains(base, "deployments"))
}

// afterMark is content with a byte order mark made blanks: the runtimes a project's own JSON file is loaded by skip one
// (Node.js documentation, "Modules": require of a .json file). A tool that keeps a record refuses it.
func afterMark(content []byte) []byte {
	if rest, ok := bytes.CutPrefix(content, []byte("\ufeff")); ok {
		return append([]byte("   "), rest...)
	}
	return content
}

// book reports whether content is an object with a member named by a chain's id that is an object: what a list of accounts by
// chain is at least.
func book(content []byte) bool {
	var top map[string]json.RawMessage
	if json.Unmarshal(afterMark(content), &top) != nil {
		return false
	}
	for k, v := range top {
		if digits(k) && len(v) > 0 && v[0] == '{' {
			return true
		}
	}
	return false
}

// Classify classifies a claimed file. The record of a run that sent nothing records no deployment, so it is none of the
// format's (IgnoredNotLanguage: the file table says the file is not read). One below the library directory of a project is
// a dependency's own (Vendored): what others deployed.
func (f *Format) Classify(p string, content []byte, t lang.Tree) (lang.Classification, error) {
	c, err := f.FormatBase.Classify(p, content, t)
	if err != nil {
		return c, err
	}
	recorded := broadcastRecord(p) == recordSent || path.Base(path.Dir(p)) == manifestDir || path.Base(p) == journalName
	if broadcastRecord(p) == recordDry || !recorded && !book(content) {
		c.Ignored = lang.IgnoredNotLanguage
	}
	segs := strings.Split(p, "/")
	for i, s := range segs[:len(segs)-1] {
		if s == "lib" && t.Exists(path.Join(path.Join(segs[:i]...), "foundry.toml")) {
			c.Class = model.CodeClassVendored
		}
	}
	return c, nil
}

// Read reads the file's document.
func (f *Format) Read(file lang.File, content []byte) (*lang.DataFile, error) {
	keys := lastKey
	if broadcastRecord(file.Path) != recordNone {
		keys = oneKey
	}
	parse := Parse
	if path.Base(file.Path) == journalName {
		parse = ParseLines
	}
	if bookName(file.Path) {
		content = afterMark(content)
	}
	root, err := parse(content, keys)
	if err != nil {
		return nil, run.Fail(run.ClassDeterministic, model.ReasonParseRecovery, "%s: %v", file.Path, err)
	}
	return &lang.DataFile{Docs: []lang.DataDoc{{Root: root, Site: root.Site}}}, nil
}

// Keys says what a key stated twice in one object is, by the tool whose file it is: RFC 8259 leaves it to the reader.
type Keys uint8

const (
	oneKey  Keys = iota // an error, as for serde_json reading a record into its fields (foundry)
	lastKey             // the last one counts, as for JSON.parse (ECMA-262, JSON.parse: a tool written in JavaScript)
)

// Parse reads the one document of a JSON file. A number, true and false are their text; null is no value. Text after the
// document is an error, with the line; so is a key stated twice, where keys says so.
func Parse(content []byte, keys Keys) (*lang.DataNode, error) {
	r := &reader{src: content, dec: json.NewDecoder(bytes.NewReader(content)), keys: keys}
	r.dec.UseNumber()
	tok, site, err := r.next()
	if err != nil {
		return nil, r.fail(err)
	}
	root, err := r.node(tok, site, 0)
	if err != nil {
		return nil, r.fail(err)
	}
	if _, _, err := r.next(); !errors.Is(err, io.EOF) {
		return nil, r.fail(errors.New("text after the document"))
	}
	return root, nil
}

// ParseLines reads a file of JSON documents one after another: a list of them.
func ParseLines(content []byte, keys Keys) (*lang.DataNode, error) {
	r := &reader{src: content, dec: json.NewDecoder(bytes.NewReader(content)), keys: keys}
	r.dec.UseNumber()
	out := &lang.DataNode{Kind: lang.DataList, Site: model.Site{End: uint32(len(content))}}
	for {
		tok, site, err := r.next()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, r.fail(err)
		}
		n, err := r.node(tok, site, 0)
		if err != nil {
			return nil, r.fail(err)
		}
		out.Members = append(out.Members, n)
	}
}

type reader struct {
	src  []byte
	dec  *json.Decoder
	keys Keys
}

// fail is err with the line reading stopped at.
func (r *reader) fail(err error) error {
	at := int(r.dec.InputOffset())
	var syntax *json.SyntaxError
	if errors.As(err, &syntax) {
		at = int(syntax.Offset)
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		at, err = len(r.src), errors.New("the document ends before it is closed")
	}
	return fmt.Errorf("line %d: %w", 1+bytes.Count(r.src[:min(max(at, 0), len(r.src))], []byte("\n")), err)
}

// next is the next token and where it is written.
func (r *reader) next() (json.Token, model.Site, error) {
	start := int(r.dec.InputOffset())
	tok, err := r.dec.Token()
	if err != nil {
		return nil, model.Site{}, err
	}
	for start < len(r.src) && strings.IndexByte(" \t\r\n,:", r.src[start]) >= 0 {
		start++
	}
	return tok, model.Site{Start: uint32(start), End: uint32(r.dec.InputOffset())}, nil
}

// node reads the value whose first token is tok, at site.
func (r *reader) node(tok json.Token, site model.Site, depth int) (*lang.DataNode, error) {
	if depth > maxDepth {
		return nil, errors.New("the document nests too deep")
	}
	out := &lang.DataNode{Kind: lang.DataScalar, Site: site}
	switch v := tok.(type) {
	case nil:
		out.Kind = lang.DataNull
	case string:
		out.Text = v
	case json.Number:
		out.Text = v.String()
	case bool:
		out.Text = fmt.Sprint(v)
	case json.Delim:
		out.Kind = lang.DataList
		if v == '{' {
			out.Kind = lang.DataMap
		}
		return out, r.members(out, depth)
	default:
		return nil, fmt.Errorf("a token of unknown kind %T", tok)
	}
	return out, nil
}

// members reads the members of the object or list out up to its closing bracket.
func (r *reader) members(out *lang.DataNode, depth int) error {
	stated := map[string]int{} // where each key's member is
	for r.dec.More() {
		tok, site, err := r.next()
		if err != nil {
			return err
		}
		key, start := "", site.Start
		if out.Kind == lang.DataMap {
			k, ok := tok.(string)
			if !ok {
				return fmt.Errorf("a key that is no string: %v", tok)
			}
			if _, twice := stated[k]; twice && r.keys == oneKey {
				return fmt.Errorf("the key %s is stated twice in one object", k)
			}
			key = k
			if tok, site, err = r.next(); err != nil {
				return err
			}
		}
		m, err := r.node(tok, site, depth+1)
		if err != nil {
			return err
		}
		m.Key, m.Site.Start = key, start
		if out.Kind == lang.DataMap {
			if i, twice := stated[key]; twice {
				out.Members[i] = m
				continue
			}
			stated[key] = len(out.Members)
		}
		out.Members = append(out.Members, m)
	}
	_, end, err := r.next()
	if err != nil {
		return err
	}
	out.Site.End = end.End
	return nil
}
