#!/usr/bin/env python3
"""Measures indexing and answering on the pinned repositories, one at a time.

usage: speed.py <dir with repos/> <scrinia binary> [repository...]
Writes bench/results/speed.tsv and bench/results/questions.tsv; a repository already in speed.tsv is measured again
only when it is named. One that gives no graph is left in results/<name>.failed.txt, with what the run said.
A question has 30 seconds: one that reaches them is kept with that time and counted in the column errors.
"""
import json, os, pathlib, re, shutil, statistics, subprocess, sys, time

HERE = pathlib.Path(__file__).resolve().parent
CODE = re.compile(r"\.(go|tsx?|jsx?|mjs|cjs|py|java|rb|rs|c|cc|cpp|h|hpp|sol)$")
MEMORY, CPUS, TIMES, LIMIT, ANSWER = "64G", "32", 3, 2700, "30s"
SPEED = ["repository", "code_lines", "files", "functions", "cold_s", "cold_peak_gb", "cpu_s", "again_s", "one_file_s", "graph_mb", "load_ms", "load"]
ASKED = ["repository", "question", "median_ms", "rows", "complete", "errors"]


def run(args, env):
    """Runs args for LIMIT seconds at most; gives its status, seconds, peak memory in GB, processor seconds and output."""
    start = time.monotonic()
    p = subprocess.Popen(["timeout", "-s", "QUIT", str(LIMIT)] + args, env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
    text = p.stdout.read()
    _, status, use = os.wait4(p.pid, 0)
    return os.waitstatus_to_exitcode(status), time.monotonic() - start, use.ru_maxrss / 1e6, use.ru_utime + use.ru_stime, text


def tracked(repo):
    out = subprocess.run(["git", "-C", repo, "ls-files", "-z"], check=True, capture_output=True, text=True).stdout
    return [f for f in out.split("\0") if f and CODE.search(f) and os.path.isfile(os.path.join(repo, f)) and not os.path.islink(os.path.join(repo, f))]


def lines(repo, files):
    return sum(open(os.path.join(repo, f), "rb").read().count(b"\n") for f in files)


def one_file(repo, files):
    """A source file of middling size that is not a test: the one changed."""
    own = [f for f in files if not re.search(r"test|spec|vendor|third_party|node_modules|\.min\.|generated|/testdata/", f, re.I)]
    own.sort(key=lambda f: (os.path.getsize(os.path.join(repo, f)), f))
    return own[len(own) * 3 // 4]


def write(path, head, rows):
    path.write_text("\n".join("\t".join(map(str, r)) for r in [head] + rows) + "\n")


def read(path):
    return [l.split("\t") for l in path.read_text().splitlines()[1:]] if path.exists() else []


def measure(base, exe, name):
    repo, home = str(base / "repos" / name), str(base / "homes" / name)
    shutil.rmtree(home, ignore_errors=True)
    env = dict(os.environ, SCRINIA_HOME=home)
    index = [exe, "index", "-offline", "-memory", MEMORY, "-cpus", CPUS, repo]
    files = tracked(repo)
    busy = os.getloadavg()[0]
    code, cold, peak, cpu, text = run(index, env)
    if code not in (0, 3):
        (HERE / "results" / f"{name}.failed.txt").write_text(f"index ended with {code} after {cold:.0f} s, {peak:.1f} GB\n{text}")
        raise RuntimeError(f"{name}: index ended with {code} after {cold:.0f} s and {peak:.1f} GB")
    _, again, _, _, _ = run(index, env)
    changed = os.path.join(repo, one_file(repo, files))
    before = open(changed, "rb").read()
    try:
        comment = b"# changed\n" if changed.endswith((".py", ".rb")) else b"// changed\n"
        open(changed, "ab").write(b"\n" + comment)
        _, one, _, _, _ = run(index, env)
    finally:
        open(changed, "wb").write(before)
    asked, took, functions, graph, loads = [], {}, "", "", []
    docs = sorted((HERE / "questions").glob("*.graphql"))
    ask = [exe, "ask", "-v", "-json", "-memory", MEMORY, "-cpus", CPUS, "-limit", ANSWER, "-in", repo]
    for d in docs:
        ask += ["-f", str(d)]
    for _ in range(TIMES):
        p = subprocess.run(ask, env=env, capture_output=True, text=True)
        m = re.search(r"loaded in (\S+), ([\d.]+) (\S+) of memory", p.stderr)
        loads.append(ms(m[1])); graph = float(m[2]) * {"MB": 1, "GB": 1000, "KB": 0.001}[m[3]]
        for d, t in zip(docs, re.findall(r"answered in (\S+)", p.stderr), strict=True):
            took.setdefault(d.stem, []).append(ms(t))
        answers = [json.loads(l) for l in p.stdout.splitlines() if l.startswith("{")]
    for d, a in zip(docs, answers, strict=True):
        root = next(iter((a.get("data") or {"": None}).values())) or {}
        if d.stem == "01-overview":
            functions = root.get("functions", "")
        asked.append([name, d.stem, round(statistics.median(took[d.stem])), root.get("total", ""), root.get("complete", ""), len(a.get("errors") or [])])
    return [name, lines(repo, files), len(files), functions, f"{cold:.1f}", f"{peak:.2f}", f"{cpu:.0f}", f"{again:.1f}", f"{one:.1f}", round(graph),
            round(statistics.median(loads)), f"{busy:.0f}"], asked


def ms(text):
    """A Go duration in milliseconds."""
    unit = {"h": 3.6e6, "m": 6e4, "s": 1e3, "ms": 1, "µs": 1e-3, "ns": 1e-6}
    return sum(float(n) * unit[u] for n, u in re.findall(r"([\d.]+)(h|ms|µs|ns|m|s)", text))


def main():
    base, exe = pathlib.Path(sys.argv[1]).expanduser().resolve(), str(pathlib.Path(sys.argv[2]).resolve())
    out = HERE / "results"
    out.mkdir(exist_ok=True)
    names = sys.argv[3:] or [l.split("\t")[0].split("/")[1] for l in (HERE / "repositories.tsv").read_text().splitlines()]
    for name in names:
        speed, asked = read(out / "speed.tsv"), read(out / "questions.tsv")
        if not sys.argv[3:] and any(r[0] == name for r in speed):
            continue
        try:
            s, a = measure(base, exe, name)
        except RuntimeError as e:
            print(e, flush=True)
            continue
        print("\t".join(map(str, s)), flush=True)
        write(out / "speed.tsv", SPEED, sorted([r for r in speed if r[0] != name] + [s], key=lambda r: int(r[1])))
        write(out / "questions.tsv", ASKED, [r for r in asked if r[0] != name] + a)


main()
