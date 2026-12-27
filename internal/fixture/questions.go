package fixture

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// The parity form (e2e TestParity, the corpus runner): a capability is one small program written in every language
// where the concept exists, and questions.txt, GraphQL documents each with its true answer in a language-neutral form
// written from the source's meaning.
//
// questions.txt: lines before the first question are comments. A question is a line "? <id>", the GraphQL document
// (any lines), a line "=>" and the expected answer, one line each, until the next question; "=>.<lang>" starts an
// answer that replaces the neutral one for that language only (a concept that differs there, said in a # comment).
// In a document, a string "@label" is the place ("file:line") of the line its language's source marks with the
// comment "// @label" (or "# @label"), so one document asks every language the same thing.
//
// The answer form (Render): every leaf of the response's data is a line "path: value", the path the fields' names
// (aliases) from the root; a list of scalars is one line "[a,b]" (sorted, each once); a list of objects is a line per
// element "path: k=v k2=v2" (sorted, each once), its nested objects' fields as "k.sub=v" and its lists as k=[…]; an
// empty list is "path: -". Every place of a fixture file is its marker "@label", or "?file:line" for a line no marker
// names. A Function's or a callee's name is its short form: the unit's prefix (Go's package path, a file's or module's
// path, Rust's module path, the c-family program) dropped, the type kept before a method ("Box.set"), lower case with
// no "_" ("box.set", "teststore"); a file's or module's initialiser is "init", a dispatch node "node:<its method>".
// A path's rows (path { rows { place } }) are its marked places in order, as
// "@a>@b>…". A value's identity (valueIdentity) is an id of one generation: it is shown as the places of the answer's
// rows that hold it, "[@a,@b]", so two rows of one value show the same places. A GraphQL error is a line
// "error: <message>".

// Langs are the parity matrix's columns, in order: Go is the reference.
var Langs = []string{"go", "ts", "js", "py", "rust", "sol", "c", "cpp", "java", "ruby"}

// Question is one question of a capability's questions.txt: its id, its GraphQL document, its answer in the parity
// form and the answers that replace it for one language.
type Question struct {
	ID       string
	Doc      string
	Want     []string
	WantLang map[string][]string
}

// Expected is q's answer for the language l.
func (q Question) Expected(l string) []string {
	if w, ok := q.WantLang[l]; ok {
		return w
	}
	return q.Want
}

// ReadQuestions parses a capability's questions.txt.
func ReadQuestions(file string) ([]Question, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", file, err)
	}
	var qs []Question
	var cur *Question
	var target *[]string // the answer being read; nil while reading a document
	var doc []string
	type override struct {
		q    int
		lang string
		want *[]string
	}
	var overrides []override
	for i, line := range strings.Split(string(b), "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "? "):
			if cur != nil && target == nil {
				return nil, fmt.Errorf("%s:%d: question %s has no answer", file, i+1, cur.ID)
			}
			qs = append(qs, Question{ID: strings.TrimSpace(line[2:]), WantLang: map[string][]string{}})
			cur, target, doc = &qs[len(qs)-1], nil, nil
		case cur == nil:
			continue
		case trimmed == "=>":
			if target == nil {
				cur.Doc = strings.Join(doc, "\n")
			}
			cur.Want = []string{}
			target = &cur.Want
		case strings.HasPrefix(trimmed, "=>."):
			if target == nil {
				cur.Doc = strings.Join(doc, "\n")
			}
			l := strings.TrimPrefix(trimmed, "=>.")
			if !isLang(l) {
				return nil, fmt.Errorf("%s:%d: no language %q", file, i+1, l)
			}
			w := &[]string{}
			overrides = append(overrides, override{q: len(qs) - 1, lang: l, want: w})
			target = w
		case target == nil:
			doc = append(doc, line)
		case trimmed == "" || strings.HasPrefix(trimmed, "#"):
			continue
		default:
			*target = append(*target, trimmed)
		}
	}
	if cur != nil && target == nil {
		return nil, fmt.Errorf("%s: question %s has no answer", file, cur.ID)
	}
	for _, o := range overrides {
		qs[o.q].WantLang[o.lang] = *o.want
	}
	for _, q := range qs {
		if strings.TrimSpace(q.Doc) == "" {
			return nil, fmt.Errorf("%s: question %s has no document", file, q.ID)
		}
	}
	return qs, nil
}

func isLang(l string) bool { return slices.Contains(Langs, l) }

// Program is one language's source of one capability: its files by checkout-relative path, and its markers.
type Program struct {
	Lang   string
	Dir    string
	Files  map[string][]byte
	labels map[string]string // "file:line" → "@label"
	places map[string]string // "@label" → "file:line"
	stems  []string          // the prefixes a name of the fixture's code may carry, longest first
}

var markerRe = regexp.MustCompile(`(?://|#)\s*@([A-Za-z]\w*)\s*$`)

// ReadProgram reads the source of the language l in dir and its "// @label" markers.
func ReadProgram(dir, l string) (*Program, error) {
	f := &Program{Lang: l, Dir: dir, Files: map[string][]byte{}, labels: map[string]string{}, places: map[string]string{}}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		f.Files[rel] = b
		for i, line := range strings.Split(string(b), "\n") {
			m := markerRe.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			label, place := "@"+m[1], rel+":"+strconv.Itoa(i+1)
			if prev, ok := f.places[label]; ok {
				return fmt.Errorf("%s: marker %s on %s and %s", dir, label, prev, place)
			}
			f.places[label], f.labels[place] = place, label
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", dir, err)
	}
	for rel := range f.Files {
		f.stems = append(f.stems, rel+".")
		if strings.HasSuffix(rel, ".py") {
			f.stems = append(f.stems, strings.ReplaceAll(strings.TrimSuffix(rel, ".py"), "/", ".")+".")
		}
	}
	sort.Slice(f.stems, func(i, j int) bool { return len(f.stems[i]) > len(f.stems[j]) })
	return f, nil
}

var (
	labelRef  = regexp.MustCompile(`"@([A-Za-z]\w*)"`)
	goPrefix  = regexp.MustCompile(`^example\.com/parity(/[\w/-]+)?\.`)
	rsPrefix  = regexp.MustCompile(`^[\w-]+/(lib|main)\.`)
	rsAs      = regexp.MustCompile(`<([\w:]+?)(?: as [^>]+)?>`)
	rsModules = regexp.MustCompile(`^(\w+::)+`)
)

// Document is doc with every "@label" replaced by the place its marker names.
func (f *Program) Document(doc string) (string, error) {
	var missing []string
	out := labelRef.ReplaceAllStringFunc(doc, func(s string) string {
		label := s[1 : len(s)-1]
		p, ok := f.places[label]
		if !ok {
			missing = append(missing, label)
			return s
		}
		return strconv.Quote(p)
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("no marker %s in the source", strings.Join(missing, ", "))
	}
	return out, nil
}

// shortName is a function's name in the answer form (see the top of this file).
func (f *Program) shortName(n string) string {
	if rest, ok := strings.CutPrefix(n, "node "); ok {
		return "node:" + f.shortName(rest) // a dispatch node, not a function
	}
	if i := strings.LastIndex(n, "@"); i > 0 {
		if _, ok := f.Files[n[i+1:]]; ok {
			n = n[:i] // a C main is named by its file
		}
	}
	switch {
	case goPrefix.MatchString(n):
		n = goPrefix.ReplaceAllString(n, "")
	case strings.HasPrefix(n, "python/program."):
		n = strings.TrimPrefix(n, "python/program.")
		for _, s := range f.stems {
			if strings.HasPrefix(n, s) {
				n = strings.TrimPrefix(n, s)
				break
			}
		}
	case strings.HasPrefix(n, "c-family/program."):
		n = strings.TrimPrefix(n, "c-family/program.")
	case f.Lang == "rust" && rsPrefix.MatchString(n):
		n = rsPrefix.ReplaceAllString(n, "")
		n = rsAs.ReplaceAllStringFunc(n, func(s string) string {
			m := rsAs.FindStringSubmatch(s)
			parts := strings.Split(m[1], "::")
			return parts[len(parts)-1]
		})
		n = rsModules.ReplaceAllString(n, "")
	default:
		for _, s := range f.stems {
			if strings.HasPrefix(n, s) {
				n = strings.TrimPrefix(n, s)
				break
			}
		}
	}
	if strings.HasPrefix(n, "init:") { // a file's or module's initialiser: init, named by its file
		for _, s := range f.stems {
			if p := "init:" + strings.TrimSuffix(s, "."); strings.HasPrefix(n, p) {
				n = "init" + n[len(p):]
				break
			}
		}
	}
	n = strings.ReplaceAll(n, "::", ".")
	parts := strings.Split(n, ".")
	if len(parts) >= 2 {
		typ := parts[len(parts)-2]
		if typ != "" && typ[0] >= 'A' && typ[0] <= 'Z' {
			n = typ + "." + parts[len(parts)-1]
		} else {
			n = parts[len(parts)-1]
		}
	}
	return strings.ToLower(strings.ReplaceAll(n, "_", ""))
}

// nameKeys are the fields whose strings are function names.
var nameKeys = map[string]bool{"name": true, "callee": true, "functions": true}

var placeRe = regexp.MustCompile(`^(.+):(\d+)$`)

// scalar is one value in the answer form; key is the field it is the value of.
func (f *Program) scalar(key string, v any) string {
	switch v := v.(type) {
	case nil:
		return "null"
	case string:
		if m := placeRe.FindStringSubmatch(v); m != nil {
			if _, ok := f.Files[m[1]]; ok {
				if l, ok := f.labels[v]; ok {
					return l
				}
				return "?" + v
			}
		}
		if nameKeys[key] {
			return f.shortName(v)
		}
		return strings.ReplaceAll(v, " ", "~")
	case json.Number:
		return v.String()
	case bool:
		return strconv.FormatBool(v)
	}
	return fmt.Sprintf("%v", v)
}

func lastKey(p string) string {
	if i := strings.LastIndex(p, "."); i >= 0 {
		return p[i+1:]
	}
	return p
}

// identityKey is the field whose value is the identity of the value an operation computes (Op.valueIdentity).
const identityKey = "valueIdentity"

// identitiesAsPlaces is data with every identity replaced by the places of the objects of data that hold it beside
// a place: an id says nothing outside its generation; what an answer tells with it is which rows share one.
func identitiesAsPlaces(data any) any {
	places := map[string][]any{}
	var collect func(v any)
	collect = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			id, isID := v[identityKey].(string)
			if p, ok := v["place"].(string); ok && isID {
				places[id] = append(places[id], p)
			}
			for _, e := range v {
				collect(e)
			}
		case []any:
			for _, e := range v {
				collect(e)
			}
		}
	}
	collect(data)
	var rewrite func(v any) any
	rewrite = func(v any) any {
		switch v := v.(type) {
		case map[string]any:
			out := make(map[string]any, len(v))
			for k, e := range v {
				if id, ok := e.(string); ok && k == identityKey {
					out[k] = append([]any{}, places[id]...)
					continue
				}
				out[k] = rewrite(e)
			}
			return out
		case []any:
			out := make([]any, len(v))
			for i, e := range v {
				out[i] = rewrite(e)
			}
			return out
		}
		return v
	}
	return rewrite(data)
}

// Render is the answer form of data: its lines, sorted.
func (f *Program) Render(data any) []string {
	data = identitiesAsPlaces(data)
	var out []string
	var walk func(prefix string, v any)
	walk = func(prefix string, v any) {
		switch v := v.(type) {
		case map[string]any:
			for _, k := range sortedKeys(v) {
				walk(joinPath(prefix, k), v[k])
			}
		case []any:
			if len(v) == 0 {
				out = append(out, prefix+": -")
				return
			}
			if !anyObject(v) {
				out = append(out, prefix+": "+f.scalarList(lastKey(prefix), v))
				return
			}
			for _, e := range uniqueSorted(f.inlineAll(v)) {
				out = append(out, prefix+": "+e)
			}
		default:
			out = append(out, prefix+": "+f.scalar(lastKey(prefix), v))
		}
	}
	walk("", data)
	sort.Strings(out)
	return out
}

func joinPath(prefix, k string) string {
	if prefix == "" {
		return k
	}
	return prefix + "." + k
}

func sortedKeys(m map[string]any) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func anyObject(v []any) bool {
	for _, e := range v {
		if _, ok := e.(map[string]any); ok {
			return true
		}
	}
	return false
}

func uniqueSorted(xs []string) []string {
	sort.Strings(xs)
	out := xs[:0]
	for i, x := range xs {
		if i == 0 || x != xs[i-1] {
			out = append(out, x)
		}
	}
	return out
}

func (f *Program) scalarList(key string, v []any) string {
	xs := make([]string, len(v))
	for i, e := range v {
		xs[i] = f.scalar(key, e)
	}
	return "[" + strings.Join(uniqueSorted(xs), ",") + "]"
}

func (f *Program) inlineAll(v []any) []string {
	xs := make([]string, len(v))
	for i, e := range v {
		if m, ok := e.(map[string]any); ok {
			xs[i] = f.inline(m)
		} else {
			xs[i] = f.scalar("", e)
		}
	}
	return xs
}

// inline is one list element in the answer form: its leaves as k=v, sorted by path.
func (f *Program) inline(m map[string]any) string {
	var toks []string
	var walk func(prefix string, v any)
	walk = func(prefix string, v any) {
		switch v := v.(type) {
		case map[string]any:
			if rows, ok := v["rows"].([]any); ok && lastKey(prefix) == "path" {
				toks = append(toks, prefix+"="+f.pathForm(rows))
				return
			}
			for _, k := range sortedKeys(v) {
				walk(joinPath(prefix, k), v[k])
			}
		case []any:
			switch {
			case len(v) == 0:
				toks = append(toks, prefix+"=-")
			case anyObject(v):
				xs := f.inlineAll(v)
				for i := range xs {
					xs[i] = "{" + xs[i] + "}"
				}
				toks = append(toks, prefix+"=["+strings.Join(uniqueSorted(xs), ",")+"]")
			default:
				toks = append(toks, prefix+"="+f.scalarList(lastKey(prefix), v))
			}
		default:
			toks = append(toks, prefix+"="+f.scalar(lastKey(prefix), v))
		}
	}
	walk("", m)
	sort.Strings(toks)
	return strings.Join(toks, " ")
}

// pathForm is a path's rows as their marked places in order, each run of one place once.
func (f *Program) pathForm(rows []any) string {
	var out []string
	for _, r := range rows {
		m, ok := r.(map[string]any)
		if !ok {
			continue
		}
		p, ok := m["place"].(string)
		if !ok {
			continue
		}
		l, ok := f.labels[p]
		if !ok || (len(out) > 0 && out[len(out)-1] == l) {
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, ">")
}

// FirstDifference is the first line, in sorted order, that one of want and got holds and the other does not.
func FirstDifference(want, got []string) string {
	w, g := uniqueSorted(append([]string(nil), want...)), uniqueSorted(append([]string(nil), got...))
	i, j := 0, 0
	for i < len(w) || j < len(g) {
		switch {
		case j == len(g) || (i < len(w) && w[i] < g[j]):
			return "missing " + strconv.Quote(w[i])
		case i == len(w) || g[j] < w[i]:
			return "extra " + strconv.Quote(g[j])
		}
		i, j = i+1, j+1
	}
	return ""
}

// Answer is the answer form of a GraphQL response written as JSON ({"data": …, "errors": [{"message": …}]}): its
// errors as "error: <message>" lines and its data rendered, sorted.
func (f *Program) Answer(response []byte) ([]string, error) {
	var res struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(response, &res); err != nil {
		return nil, fmt.Errorf("reading the GraphQL response: %w", err)
	}
	var lines []string
	for _, e := range res.Errors {
		lines = append(lines, "error: "+e.Message)
	}
	if len(res.Data) > 0 && string(res.Data) != "null" {
		dec := json.NewDecoder(bytes.NewReader(res.Data))
		dec.UseNumber()
		var data any
		if err := dec.Decode(&data); err != nil {
			return nil, fmt.Errorf("reading the GraphQL response's data: %w", err)
		}
		lines = append(lines, f.Render(data)...)
	}
	sort.Strings(lines)
	return lines, nil
}
