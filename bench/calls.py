#!/usr/bin/env python3
"""Compares the calls a test suite was seen to make with the callees the graph states at those lines.

usage: calls.py <checkout> <trace.json> <scrinia binary> [misses.tsv]
Prints: repository, calls seen, found, stated open, missing without a word, calls no line writes (a property, an operator,
a decorator applied, a with statement).
"""
import ast, json, os, subprocess, sys

checkout, trace, exe = sys.argv[1:4]
name = os.path.basename(os.path.realpath(checkout))
starts = {}


def declared(path, line):
    """The line of the def (or lambda) whose code starts at line: Python counts a decorated function from its first decorator."""
    if path not in starts:
        at = starts[path] = {}
        for n in ast.walk(ast.parse(open(os.path.join(checkout, path), encoding="utf-8").read())):
            if isinstance(n, (ast.FunctionDef, ast.AsyncFunctionDef)):
                at[min([n.lineno] + [d.lineno for d in n.decorator_list])] = n.lineno
    return starts[path].get(line, line)


seen = {(a, first, last, to, declared(to, line), q) for a, first, last, to, line, q in json.load(open(trace))
        if os.path.isfile(os.path.join(checkout, a)) and os.path.isfile(os.path.join(checkout, to))}
places = sorted({f"{a}:{l}" for a, first, last, *_ in seen for l in range(first, min(last, first + 30) + 1)})
at = {}
for i in range(0, len(places), 150):
    page = places[i:i + 150]
    doc = "{" + " ".join(f'p{j}: at(place: "{p}", op: [Call, OpaqueCall]) {{ rows(first: 100) {{ calleeComplete callee {{ place }} }} }}' for j, p in enumerate(page)) + "}"
    out = subprocess.run([exe, "ask", "-json", "-memory", "16G", "-cpus", "8", "-in", checkout, "-f", "-"], input=doc, capture_output=True, text=True)
    data = json.loads(out.stdout)
    if data.get("errors"):
        sys.exit(str(data["errors"][:3]))
    for j, p in enumerate(page):
        at[p] = data["data"][f"p{j}"]["rows"]
found = stated = silent = unwritten = 0
misses = []
for a, first, last, to, line, q in sorted(seen):
    ops = [o for l in range(first, min(last, first + 30) + 1) for o in at[f"{a}:{l}"]]
    if any(c["place"] == f"{to}:{line}" for o in ops for c in o["callee"]):
        found += 1
    elif not ops:
        unwritten += 1
    elif any(not o["calleeComplete"] for o in ops):
        stated += 1
    else:
        silent += 1
        misses.append(f"{a}:{first}\t{to}:{line}\t{q}")
print(name, len(seen), found, stated, silent, unwritten, sep="\t")
if len(sys.argv) > 4:
    open(sys.argv[4], "w").write("\n".join(misses) + "\n")
