package indexer_test

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/indexer"
)

// TestLibrarySummaries_widths: the summaries of TypeScript's libraries read their files side by side, and the graph is the
// same, part for part, as with one unit at a time: packages with declarations and running code of both module systems, a
// file that several configurations and summaries need, one that does not parse and one that is not there.
func TestLibrarySummaries_widths(t *testing.T) {
	t.Parallel()
	libs := t.TempDir()
	write := func(root, name, text string) {
		p := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(text), 0o644))
	}
	repo := map[string]string{
		"tsconfig.json":     `{"compilerOptions": {"strict": true, "module": "commonjs", "esModuleInterop": true}, "include": ["src"]}`,
		"web/tsconfig.json": `{"compilerOptions": {"strict": false, "module": "esnext", "moduleResolution": "bundler"}, "include": ["."]}`,
	}
	deps, locked, src := []string{}, []string{}, ""
	for i := range 12 {
		name := fmt.Sprintf("lib%d", i)
		deps = append(deps, fmt.Sprintf("%q: %q", name, "1.0.0"))
		locked = append(locked, fmt.Sprintf(`"node_modules/%s": {"version": "1.0.0", "integrity": "sha512-%s"}`, name, name))
		at := "npm/" + name + "/@v/1.0.0/"
		write(libs, at+"VERIFIED", "sha512-"+name+"\n")
		write(libs, at+"package.json", fmt.Sprintf(`{"name": %q, "version": "1.0.0", "main": "index.js", "types": "index.d.ts"}`, name))
		write(libs, at+"index.d.ts", "export declare function keep(x: string): string;\nexport declare function call(f: (x: string) => void): void;\nexport declare class Box { constructor(x: string); get(): string }\n")
		body := "const inner = require('./inner');\nexports.keep = function keep(x) { return inner.pass(x); };\nfunction call(f) { f('a'); }\nexports.call = call;\nclass Box { constructor(x) { this.x = x; } get() { return this.x; } }\nexports.Box = Box;\n"
		switch i {
		case 3:
			body = "exports.keep = function (x { return\n" // does not parse
		case 4:
			body = "" // is not there
		case 5:
			body = strings.Repeat("exports.pad = function (a) { return [a, { b: a }] };\n", 2000) + body
		}
		if body != "" {
			write(libs, at+"index.js", body)
		}
		write(libs, at+"inner.js", "exports.pass = (x) => x;\n")
		src += fmt.Sprintf("import * as l%d from %q;\nexport const k%d = l%d.keep('k');\nl%d.call((x) => { console.log(x); });\nexport const b%d = new l%d.Box('b').get();\n", i, name, i, i, i, i, i)
	}
	repo["package.json"] = `{"name": "app", "version": "1.0.0", "dependencies": {` + strings.Join(deps, ", ") + `}}`
	repo["package-lock.json"] = `{"name": "app", "lockfileVersion": 3, "packages": {"": {"name": "app", "dependencies": {` + strings.Join(deps, ", ") + `}}, ` +
		strings.Join(locked, ", ") + `}}`
	repo["src/a.ts"], repo["web/b.ts"] = src, src
	stored := func(width int) map[string]int64 {
		cfg := config(t, repo, "c1")
		cfg.Width, cfg.Claim, cfg.Libraries = width, 1<<30, libs
		rec := &recorder{}
		res, err := indexer.Index(t.Context(), cfg, indexer.WalkSource(), rec)
		require.NoError(t, err)
		require.Equal(t, indexer.ExitClean, res.Exit, res.Report.Text)
		t.Log(res.Report.Text)
		out := map[string]int64{}
		require.NoError(t, filepath.WalkDir(cfg.Store, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || filepath.Base(filepath.Dir(filepath.Dir(p))) != "blob" {
				return err
			}
			at, err := d.Info()
			if err != nil {
				return err
			}
			out[d.Name()] = at.Size() // a part is named by its content
			return nil
		}))
		return out
	}
	one := stored(1)
	require.NotEmpty(t, one)
	for _, width := range []int{4, 16} {
		require.Equal(t, one, stored(width), "at width %d", width)
	}
}
