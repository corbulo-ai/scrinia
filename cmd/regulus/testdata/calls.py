"""Calls functions of a program with each set of a few inputs, and says at which lines an error is raised.

The first argument is the name of the error, the next the program, then whether it goes on past a statement that fails, and each other one a line: of the
function that is declared there, or 0 of the program itself.
"""

import ast
import contextlib
import functools
import inspect
import io
import itertools
import json
import signal
import sys


class GoesOn(ast.NodeTransformer):
    """Each expression that stands as a statement is passed over where it fails; so is each value that is printed."""

    def __init__(self, functions):
        self.functions = functions  # in these too, and not only where the program itself runs

    def visit_FunctionDef(self, node):
        return self.generic_visit(node) if self.functions else node

    def visit_Expr(self, node):
        values = [node.value]
        if isinstance(node.value, ast.Call) and getattr(node.value.func, "id", "") == "print":
            values = node.value.args
        out = []
        for value in values:
            passed = ast.ExceptHandler(ast.Name("Exception", ast.Load()), None, [ast.Pass()])
            out.append(ast.fix_missing_locations(ast.copy_location(ast.Try([ast.copy_location(ast.Expr(value), node)], [passed], [], []), node)))
        return out


@functools.cache
def count_of(callable_):
    return len(inspect.signature(callable_).parameters)


def inputs(space):
    out = [0, 1, -1, 2, 5, 0.0, 0.5, True, None, "", "0", [], [0, 0], [1, 1]]
    for kind in [v for v in space.values() if isinstance(v, type)]:
        for n in (0, 1):
            with contextlib.suppress(TypeError):
                out.append(kind(*[n] * count_of(kind)))
    return out


def main():
    says, path, goes_on, lines = sys.argv[1], sys.argv[2], sys.argv[3] == "true", [int(n) for n in sys.argv[4:]]
    with open(path, encoding="utf-8") as f:
        text = f.read()
    whole = compile(GoesOn(goes_on).visit(ast.parse(text)), "main.py", "exec")  # that all functions are declared
    program = whole if goes_on else compile(text, "main.py", "exec")
    at = set()

    def trace(frame, event, arg):
        if frame.f_code.co_filename != "main.py":
            return None
        if event == "exception" and arg[0].__name__ == says and arg[2].tb_next is None:
            at.add(frame.f_lineno)
        return trace

    def late(number, frame):
        raise TimeoutError

    signal.signal(signal.SIGALRM, late)

    def once(do):
        signal.setitimer(signal.ITIMER_REAL, 1)
        try:
            do()
        except (Exception, SystemExit):  # only where it fails so is asked, and that is traced
            pass
        signal.setitimer(signal.ITIMER_REAL, 0)

    def begun(code, count):
        sys.argv = ["main.py"] + ["a"] * count
        space = {"__name__": "__main__"}
        once(lambda: exec(code, space))
        return space

    out = {}
    said = sys.stdout
    sys.stdout = io.StringIO()
    for line in lines:
        at.clear()
        if line == 0:
            sys.settrace(trace)
            for count in range(4):
                begun(program, count)
            sys.settrace(None)
        else:
            space = begun(whole, 0)
            of = next(v for v in space.values() if inspect.isfunction(v) and v.__code__.co_firstlineno == line)
            count = len(inspect.signature(of).parameters)
            for which in itertools.product(range(len(inputs(space))), repeat=count):
                values = inputs(space)
                sys.settrace(trace)
                once(lambda: of(*[values[i] for i in which]))
                sys.settrace(None)
        out[line] = sorted(at)
    sys.stdout = said
    print(json.dumps(out))


main()
