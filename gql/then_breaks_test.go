package gql_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const backProgram = `package m;

import java.lang.reflect.InvocationHandler;
import java.lang.reflect.Proxy;
import java.util.*;
import java.util.function.Supplier;

class Check { static void allowed() {} }

public class Reads {
    static String read() { return "x"; }

    // an interface with an implementation of the program, of which a library makes another one that runs the program's handler
    public interface Gate { int pass(); }
    static class Direct implements Gate { public int pass() { return 1; } }
    static Gate made() {
        InvocationHandler h = (proxy, method, args) -> { Check.allowed(); return 1; };
        return (Gate) Proxy.newProxyInstance(Gate.class.getClassLoader(), new Class<?>[] { Gate.class }, h);
    }

    // one that only a loader brings
    public interface Plugin { int go(); }
    static class Own implements Plugin { public int go() { return 1; } }
    static Plugin loaded() { return ServiceLoader.load(Plugin.class).iterator().next(); }

    // a class that runs the function it was made with
    public static class Runner {
        private final Runnable task;
        public Runner(Runnable task) { this.task = task; }
        public void go() { task.run(); }
    }
    static Runner runner() { return new Runner(() -> Check.allowed()); }

    // objects whose own methods a library calls
    public static class Key implements Comparable<Key> {
        @Override public int hashCode() { Check.allowed(); return 1; }
        @Override public boolean equals(Object o) { return o == this; }
        @Override public int compareTo(Key o) { Check.allowed(); return 0; }
        @Override public String toString() { Check.allowed(); return "k"; }
    }
    public static class Held implements AutoCloseable {
        @Override public void close() { Check.allowed(); }
    }
    public static class Silent { @Override public int hashCode() { return 1; } }

    int proxied(Gate g) { read(); return g.pass(); }
    int plugged(Plugin p) { read(); return p.go(); }
    void handed(Runner r) { read(); r.go(); }
    boolean contained(Set<Key> s, Key k) { read(); return s.contains(k); }
    void sorted(List<Key> l) { read(); Collections.sort(l); }
    void compared(List<String> l) { read(); l.sort((a, b) -> { Check.allowed(); return 0; }); }
    String written(Key k) { read(); return String.valueOf(k); }
    String joined(Key k) { read(); return "k" + k; }
    void closed(Held h) { read(); try (Held x = h) { x.hashCode(); } }
    boolean silent(Set<Silent> s, Silent k) { read(); return s.contains(k); }
    boolean words(Set<String> s, String k) { read(); return s.contains(k); }
    boolean any(Set<Object> s, Object k) { read(); return s.contains(k); }
}
`

// TestThen_whatCodeOutsideMayRun: that no path leads to a check is said only where nothing outside could lead there. A library that is handed
// an object or a function of the program may run what that has, and one that makes an object of the program's interface makes it of its own.
func TestThen_whatCodeOutsideMayRun(t *testing.T) {
	rd := languageReader(t, "java", map[string]string{"src/main/java/m/Reads.java": backProgram})
	require.Equal(t, map[string]string{
		// an implementation that a library makes, beside the program's own
		"proxied": "Unresolved", "plugged": "Unresolved",
		// a function handed to the constructor of a class of the program, which runs it
		"handed": "Holds",
		// hashCode, compareTo, a comparator, toString: called by the library, or by the language
		"contained": "Unresolved", "sorted": "Unresolved", "compared": "Unresolved", "written": "Unresolved", "joined": "Unresolved",
		"closed": "Holds",
		// what a set holds is not in its type: with one hashCode in the program that checks, it may be that one
		"silent": "Unresolved", "words": "Unresolved", "any": "Unresolved",
	}, verdictsHere(t, rd, "Reads.read", "Check.allowed"))
}

// TestThen_whatCodeOutsideMayRunAlone: with none that checks, the same calls of the same library decide nothing less than before.
func TestThen_whatCodeOutsideMayRunAlone(t *testing.T) {
	program := strings.NewReplacer("hashCode() { Check.allowed(); ", "hashCode() { ", "compareTo(Key o) { Check.allowed(); ", "compareTo(Key o) { ", "toString() { Check.allowed(); ", "toString() { ",
		"close() { Check.allowed(); }", "close() { }").Replace(backProgram)
	got := verdictsHere(t, languageReader(t, "java", map[string]string{"src/main/java/m/Reads.java": program}), "Reads.read", "Check.allowed")
	for _, fn := range []string{"contained", "sorted", "written", "joined", "silent", "words", "any"} {
		require.Equal(t, "Refuted", got[fn], fn)
	}
	require.Equal(t, "Unresolved", got["compared"], "its comparator still checks")
}

// TestThen_whatCodeOutsideMayRunItself: the function asked may itself be one that a library calls on what it is handed.
func TestThen_whatCodeOutsideMayRunItself(t *testing.T) {
	got := verdictsHere(t, languageReader(t, "java", map[string]string{"src/main/java/m/Reads.java": backProgram}), "Reads.read", "Reads$Key.hashCode")
	require.Equal(t, "Unresolved", got["contained"])
}

// TestThen_whatCodeOutsideMayRunOfAnOperation: what is asked of an operation that nearly every function has is not left open for the
// functions of the program that a library may run: the next round of the loop comes only after the call, whatever that runs.
func TestThen_whatCodeOutsideMayRunOfAnOperation(t *testing.T) {
	var got struct {
		Ops struct {
			Rows []struct{ Then struct{ Result string } }
		}
	}
	askGQL(t.Context(), t, languageReader(t, "java", map[string]string{"src/main/java/m/A.java": `package m;

import java.util.*;

public class A {
    static int one() { return 1; }
    static class Key { @Override public int hashCode() { int n = 0; for (int i : new int[] {1, 2}) n += one(); return n; } }

    void each(List<Key> keys, Set<Key> into) { for (Key k : keys) { into.add(k); } }
}
`}), newSession(t), `{ ops(op: [IterElem], owner: "A.each") { rows { then(op: [IterNext], claim: SomePath, before: {op: [Call, OpaqueCall]}) { result } } } }`, &got)
	require.Len(t, got.Ops.Rows, 1)
	require.Equal(t, "Refuted", got.Ops.Rows[0].Then.Result, "each round passes the call before the next one")
}
