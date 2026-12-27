package typescript

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// DeclOutside is stated for every declaration kind a published package entry exposes: an exported
// type, constant, class and its public members, an enum and its members; a private class member, a declaration the
// entry does not export and a module-private one are not; nothing is outside in a private package (the control).
func TestOutsideEveryDeclarationKind(t *testing.T) {
	l, err := New()
	require.NoError(t, err)
	src := "export type Opts = { v: number };\nexport const limit = 3;\n" +
		"export class Svc {\n  n = 1;\n  run(): number { return this.n; }\n  private hide(): void {}\n}\n" +
		"export enum Color { Red, Blue }\nexport interface Store { get(k: string): string }\n" +
		"const local = 1;\nexport function use(): number { return local; }\n"
	for _, tt := range []struct {
		name, pkg string
		want      map[string]bool // declaration name → Outside
	}{
		{name: "published", pkg: `{"name": "lib", "main": "dist/index.js"}`, want: map[string]bool{"Opts": true, "limit": true,
			"Svc": true, "n": true, "run": true, "hide": false, "Color": true, "Red": true, "Blue": true, "Store": true, "get": true,
			"local": false, "use": true}},
		{name: "private package (control)", pkg: `{"name": "lib", "private": true, "main": "dist/index.js"}`,
			want: map[string]bool{"Opts": false, "limit": false, "Svc": false, "run": false, "use": false}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tr := langtest.Translate(t, l, map[string]string{
				"package.json":  tt.pkg,
				"tsconfig.json": `{"compilerOptions": {"rootDir": "src", "outDir": "dist"}}`,
				"src/index.ts":  src,
			}, decodeCounts)
			require.Empty(t, tr.Errs)
			f := tr.Files["src/index.ts"]
			require.NotNil(t, f)
			got := map[string]bool{}
			for i := range f.Decls.Kind {
				if f.Decls.Name[i] == model.NoStr {
					continue
				}
				name := f.Strings.At(f.Decls.Name[i])
				if _, ok := tt.want[name]; ok {
					got[name] = got[name] || f.Decls.Flags[i]&model.DeclOutside != 0
				}
			}
			require.Equal(t, tt.want, got)
		})
	}
}
