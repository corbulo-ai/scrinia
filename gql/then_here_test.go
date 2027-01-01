package gql_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// verdictsHere are, by function, what then says of the one read each of them makes: Holds, Refuted, RefutedHere or Unresolved, whether a
// check is reached after it.
func verdictsHere(t *testing.T, rd query.Reader, read, check string) map[string]string {
	t.Helper()
	var got struct {
		Ops struct {
			Then []struct {
				Key  string
				Rows []struct {
					Name             string
					OnlyOtherModules []string
				}
			}
			Rows []struct {
				Owner struct{ Name string }
				Then  struct {
					Result, InThisRepository string
					OnlyOtherModules         []string
				}
			}
		}
	}
	claim := `callee: ["` + check + `"], claim: SomePath, assume: [CallsReturn]`
	askGQL(t.Context(), t, rd, newSession(t), `{ ops(callee: ["`+read+`"], op: [Call]) {
		then(`+claim+`) { key rows(first: 50) { name onlyOtherModules } }
		rows(first: 50) { owner { name } then(`+claim+`) { result inThisRepository onlyOtherModules } } } }`, &got)
	own := func(name string) string { return name[strings.LastIndexAny(name, "./:")+1:] }
	short := func(modules []string) string {
		if modules == nil {
			return ""
		}
		names := make([]string, len(modules))
		for i, m := range modules {
			names[i] = own(m)
		}
		return " " + strings.Join(names, ",")
	}
	out := map[string]string{}
	for _, g := range got.Ops.Then {
		for _, r := range g.Rows {
			out[own(r.Name)] = g.Key + short(r.OnlyOtherModules)
		}
	}
	for _, r := range got.Ops.Rows { // one asked alone says the same
		alone := r.Then.Result
		if r.Then.InThisRepository != "" {
			require.Equal(t, "Unresolved", r.Then.Result)
			alone = r.Then.InThisRepository + "Here"
		}
		require.Equal(t, out[own(r.Owner.Name)], alone+short(r.Then.OnlyOtherModules), r.Owner.Name)
	}
	return out
}

const hereProgram = `package m;

import java.util.List;

class Check { static void allowed() {} }

public class Reads {
    static String read() { return "x"; }

    // a class of the program, which another module may extend, and nobody here does
    public static class Plain { public int size() { return 1; } }

    // one that a class of the program extends, which checks
    public static class Base { public int size() { return 1; } }
    public static class Checks extends Base { @Override public int size() { Check.allowed(); return 2; } }

    // one that nobody can extend
    public static final class Sealed { public int size() { return 1; } }

    // an interface of the program that nothing implements: whatever runs is made outside
    public interface Remote { int size(); }

    // types of the library that the program implements too, once without the check and once with it
    static class Mine implements Comparable<String> { public int compareTo(String o) { return 0; } }
    static class Strict implements Runnable { public void run() { Check.allowed(); } }

    String plain(Plain p) { String s = read(); p.size(); return s; }

    String base(Base b) { String s = read(); b.size(); return s; }

    String sealed(Sealed b) { String s = read(); b.size(); return s; }

    String remote(Remote r) { String s = read(); r.size(); return s; }

    String library(List<String> l) { String s = read(); l.size(); return s; }

    String implemented(Comparable<String> c) { String s = read(); c.compareTo(s); return s; }

    String checked(Runnable r) { String s = read(); r.run(); return s; }

    String both(Plain p, Remote r) { String s = read(); p.size(); r.size(); return s; }

    String created() { String s = read(); new Plain().size(); return s; }
}
`

// TestThen_inThisRepository: a call of the program's own class is open only for a type of a module that imports the program, where a type
// stands for those alone that it names. That is said as such: it is no plain no, and not unknown either. Whatever else is open stays so.
func TestThen_inThisRepository(t *testing.T) {
	rd := languageReader(t, "java", map[string]string{"src/main/java/m/Reads.java": hereProgram})
	require.Equal(t, map[string]string{
		"plain":  "RefutedHere Reads$Plain",
		"base":   "Holds",
		"sealed": "Refuted",
		// a list knows no check of the program, whoever wrote it
		"remote": "Refuted", "library": "Refuted", "implemented": "Refuted",
		"checked": "Holds",
		"both":    "RefutedHere Reads$Plain",
		"created": "Refuted",
	}, verdictsHere(t, rd, "Reads.read", "Check.allowed"))
}

// TestThen_inThisRepositoryUnread: a file that is not read may declare the type that changes the answer.
func TestThen_inThisRepositoryUnread(t *testing.T) {
	rd := languageReader(t, "java", map[string]string{"src/main/java/m/Reads.java": hereProgram, "src/main/java/m/Broken.java": "package m;\n\nclass Broken extends Reads.Plain { int size( {{{ \n"})
	got := verdictsHere(t, rd, "Reads.read", "Check.allowed")
	require.Equal(t, "Unresolved", got["plain"])
	require.Equal(t, "Unresolved", got["implemented"])
	require.Equal(t, "Holds", got["base"])
}

// TestThen_inThisRepositoryByShape: where a type stands for every other that has its members, a library's may stand for the program's own.
func TestThen_inThisRepositoryByShape(t *testing.T) {
	rd := languageReader(t, "typescript", map[string]string{"package.json": `{"name": "m", "version": "1.0.0"}`, "tsconfig.json": `{"compilerOptions": {"strict": true}}`, "a.ts": `
export function allowed(): void {}
function read(): string { return "x"; }
export interface Sized { size(): number }
export class Plain implements Sized { size(): number { return 1; } }
export function plain(p: Sized): string { const s = read(); p.size(); return s; }
`})
	require.Equal(t, map[string]string{"plain": "Unresolved"}, verdictsHere(t, rd, "read", "allowed"))
}

// TestThen_inThisRepositoryText: a text answer says it whether it was asked or not.
func TestThen_inThisRepositoryText(t *testing.T) {
	rd := languageReader(t, "java", map[string]string{"src/main/java/m/Reads.java": hereProgram})
	out, err := gql.Run(context.Background(), gql.Config{Reader: rd, Session: newSession(t)},
		`{ ops(callee: ["Reads.read"], owner: "Reads.plain", op: [Call]) { rows { then(callee: ["Check.allowed"], claim: SomePath) { result } } } }`, gql.Text)
	require.NoError(t, err)
	lines := strings.Split(out, "\n")
	require.True(t, slices.ContainsFunc(lines, func(l string) bool {
		return strings.Contains(l, "Refuted in this repository; only a type of a module that imports it could change that, one for ") && strings.Contains(l, "Plain")
	}), out)
}
