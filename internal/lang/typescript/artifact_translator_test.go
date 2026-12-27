package typescript

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// A library artifact is stored data: its records are the same whatever the translator's code version, so a front-end edit leaves the Standard types and the stubs as they are.
// Each build runs twice, under the language's version and under a salted one, and the records must be equal.
func TestArtifactRecordsDoNotHoldTheTranslatorVersion(t *testing.T) {
	t.Parallel()
	salted := func(l *Language) *Language {
		c := *l
		c.version[0] ^= 0xff
		return &c
	}
	std := StandardInput{
		Libs: map[string][]byte{
			"lib.es5.d.ts":        []byte("/// <reference lib=\"decorators\" />\ninterface Array<T> { length: number }\ndeclare function parseInt(s: string): number;\n"),
			"lib.decorators.d.ts": []byte("type ClassDecorator = <T>(t: T) => T | void;\n"),
		},
		Node: map[string][]byte{
			"package.json": []byte(`{"name": "@types/node", "version": "1.0.0", "types": "index.d.ts"}`),
			"index.d.ts":   []byte("declare module \"fs\" {\n  export function readFileSync(p: string): string;\n  export class Stats extends Error { constructor(o: string); dev: number; get size(): number; }\n}\n"),
		},
	}
	t.Run("standard", func(t *testing.T) {
		l, err := NewWithoutArtifacts()
		require.NoError(t, err)
		a, err := l.BuildStandard(context.Background(), std)
		require.NoError(t, err)
		b, err := salted(l).BuildStandard(context.Background(), std)
		require.NoError(t, err)
		require.Equal(t, a.Record, b.Record, "the Standard types record holds the translator's version")
	})
	t.Run("stubs", func(t *testing.T) {
		ls, err := NewWithStandard()
		require.NoError(t, err)
		pkgs := append([]StubPackage{{Name: "cls", Files: map[string][]byte{
			"package.json": []byte(`{"name": "cls", "version": "1.0.0", "types": "index.d.ts"}`),
			"index.d.ts":   []byte("export declare class Item extends Error { constructor(o: string); id: number; }\n"),
		}}}, stubFixture...)
		sa, err := ls.BuildStubs(context.Background(), pkgs)
		require.NoError(t, err)
		sb, err := salted(ls).BuildStubs(context.Background(), pkgs)
		require.NoError(t, err)
		require.Len(t, sb, len(sa))
		for i := range sa {
			require.Equal(t, sa[i].Record, sb[i].Record, "the stub record of %s holds the translator's version", sa[i].Name)
		}
	})
}
