package typescript

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestTypeUses: what each top-level declaration names in its types, outside its bodies, each name once and as written.
func TestTypeUses(t *testing.T) {
	l, err := New()
	require.NoError(t, err)
	h, err := l.readHeader(context.Background(), DialectTypeScript, []byte(`import type { A, B, C, D, E, F } from "./t";
import * as ns from "./ns";
export const make = (a: A): Promise<B> => { const inner: Hidden = a as Hidden; return inner; };
export function over(a: A): A;
export function over(a: any): any { let x: Hidden; }
export class K extends Base implements I { f: C; m(d: ns.D): void { let x: Hidden; } }
type Same = Pick<E, "x"> & { f: typeof value };
export default function (f: F) {}
const { p, q } = load() as D;
run();
`))
	require.NoError(t, err)
	require.Equal(t, []typeUse{
		{Of: "make", Names: []string{"A", "Promise", "B"}},
		{Of: "over", Names: []string{"A"}},
		{Of: "K", Names: []string{"Base", "I", "C", "ns.D"}},
		{Of: "Same", Names: []string{"Pick", "E", "value"}},
		{Of: "default", Names: []string{"F"}},
		{Of: "p", Names: []string{"D"}},
		{Of: "q", Names: []string{"D"}},
	}, h.Types)
}
