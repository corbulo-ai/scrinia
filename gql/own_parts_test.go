package gql_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// ownPartPrograms are, by language, a library that asks for a signer in three places and has one of its own, and a program with another
// signer: it gives it to the pool where that is made and to one handler by a method, and forgets the other handler.
var ownPartPrograms = map[string]struct{ files, library map[string]string }{
	"go": {map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.22\n\nrequire example.org/parts v1.0.0\n",
		"go.sum": "example.org/parts v1.0.0 h1:" + partsHash + "\nexample.org/parts v1.0.0/go.mod h1:" + partsHash + "\n",
		"m.go": `package m

import "example.org/parts"

type EthSigner struct{}

func (EthSigner) Sign(text string) string { return "eth " + text }

func Forgets() *parts.Handler {
	parts.NewPool(EthSigner{}) // with
	parts.NewPool(nil) // without
	h := parts.New() // without
	h.Start()
	return h
}

func Gives() *parts.Handler {
	h := parts.New() // with
	h.SetSigner(EthSigner{})
	return h
}

func Settings() {
	c := parts.Config{Name: "a"} // notKnown
	c.Signer = EthSigner{}
	parts.NewWith(c)             // notKnown
	parts.New(parts.WithSigner(EthSigner{})) // notKnown
	h := parts.New()             // notKnown
	h.Configure(c)
}
`}, map[string]string{
		"go/example.org/parts/@v/v1.0.0/VERIFIED": "h1:" + partsHash + "\n",
		"go/example.org/parts/@v/v1.0.0/go.mod":   "module example.org/parts\n\ngo 1.22\n",
		"go/example.org/parts/@v/v1.0.0/parts.go": `package parts

type Signer interface{ Sign(text string) string }

type plain struct{}

func (plain) Sign(text string) string { return text }

type Handler struct {
	signer Signer
	onSign func(Signer)
}

type Option func(*Handler)

func WithSigner(s Signer) Option { return func(h *Handler) { h.signer = s } }

func New(options ...Option) *Handler {
	h := &Handler{signer: plain{}}
	for _, o := range options {
		o(h)
	}
	return h
}

type Config struct {
	Name   string
	Signer Signer
}

func NewWith(c Config) *Handler { return &Handler{signer: c.Signer} }

func (h *Handler) SetSigner(s Signer) { h.signer = s }

func (h *Handler) Configure(c Config) { h.signer = c.Signer }

func (h *Handler) Start() {}

type Pool struct{ signer Signer }

func NewPool(s Signer) *Pool { return &Pool{signer: s} }
`}},
	"typescript": {map[string]string{
		"package.json":      `{"name":"m","version":"1.0.0","dependencies":{"parts":"1.0.0"}}`,
		"package-lock.json": `{"name":"m","version":"1.0.0","lockfileVersion":3,"packages":{"":{"name":"m","version":"1.0.0","dependencies":{"parts":"1.0.0"}},"node_modules/parts":{"version":"1.0.0","resolved":"https://registry.npmjs.org/parts/-/parts-1.0.0.tgz","integrity":"sha512-` + partsHash + `"}}}`,
		"tsconfig.json":     `{"compilerOptions":{"strict":true,"target":"es2022","module":"commonjs"}}`,
		"m.ts": `import { Handler, Pool, Signer } from "parts";

export class EthSigner implements Signer {
  sign(text: string): string { return "eth " + text; }
}

export function forgets(): Handler {
  new Pool(new EthSigner()); // with
  const h = new Handler(); // without
  h.start();
  return h;
}

export function gives(): Handler {
  const h = new Handler(); // with
  h.setSigner(new EthSigner());
  return h;
}

export function settings(): Handler {
  return new Handler({ signer: new EthSigner() }); // notKnown
}
`}, map[string]string{
		"npm/parts/@v/1.0.0/VERIFIED":     "sha512-" + partsHash + "\n",
		"npm/parts/@v/1.0.0/package.json": `{"name":"parts","version":"1.0.0","main":"index.js","types":"index.d.ts"}`,
		"npm/parts/@v/1.0.0/index.js":     "",
		"npm/parts/@v/1.0.0/index.d.ts": `export interface Signer { sign(text: string): string }

export declare class Handler {
  private signer: Signer;
  onSign: (signer: Signer) => void;
  constructor(options?: { signer?: Signer });
  setSigner(signer: Signer): void;
  start(): void;
}

export declare class Pool {
  private signer: Signer;
  constructor(signer: Signer);
}
`}},
}

// TestOwnParts: of a part that the program has its own version of, each place that makes an object of the library that holds such a part
// says whether it is given one. A field that holds a function of the part holds none.
func TestOwnParts(t *testing.T) {
	t.Parallel()
	for language, p := range ownPartPrograms {
		t.Run(language, func(t *testing.T) {
			t.Parallel()
			var got struct {
				OwnParts struct {
					Total    int
					Complete bool
					Gaps     []struct{ Read string }
					Rows     []struct {
						Part, Holder            struct{ Name string }
						Field                   *struct{ Name string }
						Ours                    []struct{ Name string }
						With, Without, NotKnown []struct{ Place string }
					}
				}
				Missing struct{ Total int }
			}
			askGQL(t.Context(), t, withHeld(t, p.files, p.library), newSession(t), `{ ownParts { total complete gaps { read } rows {
				part { name } ours { name } holder { name } field { name } with { place } without { place } notKnown { place } } } missing: ownParts(missing: true) { total } }`, &got)
			require.True(t, got.OwnParts.Complete, "%+v", got.OwnParts.Gaps)
			said := map[string]bool{}
			for _, r := range got.OwnParts.Rows {
				require.True(t, strings.HasSuffix(r.Part.Name, "Signer"), r.Part.Name)
				require.Len(t, r.Ours, 1)
				require.True(t, strings.HasSuffix(r.Ours[0].Name, "EthSigner"), r.Ours[0].Name)
				require.Regexp(t, `\.(Pool|Handler|Config)$`, r.Holder.Name)
				if language == "go" {
					require.True(t, strings.HasSuffix(strings.ToLower(r.Field.Name), ".signer"), r.Field.Name)
				}
				for _, at := range r.NotKnown {
					said[at.Place+" notKnown"] = true
				}
				for _, at := range r.With {
					said[at.Place+" with"] = true
				}
				for _, at := range r.Without {
					said[at.Place+" without"] = true
				}
			}
			want := map[string]bool{}
			for file, text := range p.files {
				for i, line := range strings.Split(text, "\n") {
					if _, is, ok := strings.Cut(line, " // "); ok {
						want[file+":"+strconv.Itoa(i+1)+" "+strings.TrimSpace(is)] = true
					}
				}
			}
			require.Equal(t, want, said)
			require.Equal(t, map[string]int{"go": 3, "typescript": 2}[language], got.OwnParts.Total)
			require.Equal(t, map[string]int{"go": 2, "typescript": 1}[language], got.Missing.Total)
		})
	}
}

// TestRecipe_libraryDefaultLeft: the recipe answers with the place that forgets the part, and the places beside it that give one.
func TestRecipe_libraryDefaultLeft(t *testing.T) {
	t.Parallel()
	p := ownPartPrograms["go"]
	var got struct {
		OwnParts struct {
			Rows []struct {
				Holder        struct{ Name string }
				Without, With []struct {
					Place string
					Owner struct{ Name string }
				}
			}
		}
	}
	answerOf(t, withHeld(t, p.files, p.library), "library-default-left", &got)
	require.Len(t, got.OwnParts.Rows, 2)
	row := got.OwnParts.Rows[0]
	require.Equal(t, "example.org/parts.Handler", row.Holder.Name)
	require.Equal(t, "m.go:12 example.com/m.Forgets", row.Without[0].Place+" "+row.Without[0].Owner.Name)
	require.Equal(t, "m.go:18 example.com/m.Gives", row.With[0].Place+" "+row.With[0].Owner.Name)
}
