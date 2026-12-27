"""A pytest plugin that records which function called which, from which lines. Loaded with -p tracer.

SCRINIA_TRACE_ROOT is the checkout and SCRINIA_TRACE_OUT the file written, a JSON list of
[caller file, first line of the call, its last line, callee file, callee's first line, callee's name].
"""
import json, os, sys, threading

ROOT = os.path.realpath(os.environ["SCRINIA_TRACE_ROOT"]) + os.sep
SEEN, FILES = {}, {}
# a generator's or a coroutine's body starts when it is first resumed, not where it is called
RESUMED = 0x20 | 0x80 | 0x200


def own(name):
    if name not in FILES:
        path = os.path.realpath(name)
        rel = path[len(ROOT):] if path.startswith(ROOT) else ""
        FILES[name] = "" if name.startswith("<") or "site-packages" in rel or rel.startswith(("tests/", "test/", ".")) else rel
    return FILES[name]


def profile(frame, event, _):
    if event != "call":
        return
    code, caller = frame.f_code, frame.f_back
    if caller is None or code.co_flags & RESUMED:
        return
    key = (caller.f_code, caller.f_lasti, code)
    if key in SEEN:
        return
    to, at = own(code.co_filename), own(caller.f_code.co_filename)
    if not to or not at or code.co_name == "<module>" or not code.co_flags & 0x2:  # 0x2: a function, not a class body
        SEEN[key] = None
        return
    first, last = caller.f_lineno, caller.f_lineno
    for i, (a, b, _, _) in enumerate(caller.f_code.co_positions()):
        if i * 2 == caller.f_lasti and a:
            first, last = a, b
    SEEN[key] = [at, first, last, to, code.co_firstlineno, code.co_qualname]


def pytest_configure(config):
    sys.setprofile(profile)
    threading.setprofile(profile)


def pytest_unconfigure(config):
    sys.setprofile(None)
    threading.setprofile(None)
    rows = sorted({tuple(r) for r in SEEN.values() if r})
    with open(os.environ["SCRINIA_TRACE_OUT"], "w") as f:
        json.dump(rows, f)
