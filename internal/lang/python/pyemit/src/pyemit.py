# pyemit is the code index's Python emitter: it parses one file with the interpreter's own parser (ast) and scope
# analysis (symtable) and writes the tree as one JSON document. It never imports, compiles to bytecode or runs the
# file. Every node is written with its ast class name, its byte range and its fields; every function and class
# carries its scope's symbols as symtable classifies them. What a class means is the Go side's table (lang/python).
# Run: python3 -I -S -B - <root> <path> <classes>   (the script on stdin; classes: the construct table's node classes)
import ast
import codecs
import io
import json
import re
import sys
import symtable
import tokenize

# The exit status when the interpreter's own decoder, parser or scope analysis rejects the file: it is not valid
# Python of this interpreter's version. Every other failure is the emitter's own and ends with status 1 (a check
# of the emitter: SystemExit with its message; an uncaught exception: the interpreter's traceback).
REJECTED = 3


def rejected(e):
    sys.stderr.write("pyemit: %s: %s\n" % (type(e).__name__, e))
    sys.exit(REJECTED)


root, path, known = sys.argv[1], sys.argv[2], set(sys.argv[3].split(","))
with open(root + "/" + path, "rb") as f:
    src = f.read()
try:
    # The source's encoding as Python decodes it: a UTF-8 byte order mark, else a coding cookie, else UTF-8.
    encoding, _ = tokenize.detect_encoding(io.BytesIO(src).readline)
    bom = len(codecs.BOM_UTF8) if src.startswith(codecs.BOM_UTF8) else 0
    text = src[bom:].decode("utf-8" if encoding == "utf-8-sig" else encoding)
except (SyntaxError, ValueError) as e:  # a coding cookie naming no codec; bytes that are not the encoding's
    rejected(e)
lines = text.splitlines(keepends=True)
starts = [bom]
for i, b in enumerate(src):
    if b == 0x0A:
        starts.append(i + 1)


def off(line, col):
    # ast's columns are UTF-8 byte offsets into the decoded line: the file's own bytes are those in its encoding
    if encoding in ("utf-8", "utf-8-sig") or line > len(lines):
        return starts[line - 1] + col
    return starts[line - 1] + len(lines[line - 1].encode("utf-8")[:col].decode("utf-8").encode(encoding))


try:
    tree = ast.parse(src, filename=path, type_comments=False)
except (SyntaxError, ValueError) as e:  # a syntax error (indentation and tabs too); a null byte in the source
    rejected(e)

# Python 3.12 inlines list, set and dict comprehensions (PEP 709): symtable gives them no scope of their own and lists
# their variables in the enclosing scope's, though each still binds its own (its target never leaks). The scopes are
# read as 3.10 to 3.11 read them: symtable runs over the text with each such comprehension written as the generator
# expression of the same parts, which keeps its scope, its parts met in the same order. Only brackets and separators
# change, on their own lines, so every scope keeps its line; the tree is the file's own.
INLINED = sys.version_info >= (3, 12)


def as_generators(text):
    # the lines as the parser counts them (str.splitlines also breaks at a form feed and other separators)
    rows = re.findall(r"[^\r\n]*(?:\r\n|\r|\n)|[^\r\n]+$", text)
    edits = {}  # line -> [(char column, characters replaced, replacement)]

    def char(line, col):
        # ast's UTF-8 byte column into a line, as a character column
        return len(rows[line - 1].encode("utf-8")[:col].decode("utf-8"))

    def at(line, col, old, new):
        edits.setdefault(line, []).append((col, old, new))

    def colon(key, value):
        # the ':' between a dict comprehension's key and its value: past the key's closing parentheses, comments and
        # line breaks (no string stands between them)
        line, col = key.end_lineno, char(key.end_lineno, key.end_col_offset)
        end = (value.lineno, char(value.lineno, value.col_offset))
        while (line, col) < end:
            r = rows[line - 1]
            if col >= len(r) or r[col] in "#\r\n":
                line, col = line + 1, 0
            elif r[col] == ":":
                return line, col
            else:
                col += 1
        raise SystemExit("pyemit: no ':' between the key and the value of the dict comprehension at line %d" % key.lineno)

    def first_for(n):
        # where the first `for` (or `async for`) of comprehension n starts: back from its target over blanks, line
        # breaks and continuations
        g = n.generators[0]
        line, col = g.target.lineno, char(g.target.lineno, g.target.col_offset)

        def back(line, col):
            while True:
                if col > 0 and rows[line - 1][col - 1] in " \t\f\\":
                    col -= 1
                elif col == 0 and line > 1:
                    line, col = line - 1, len(rows[line - 2].rstrip("\r\n"))
                else:
                    return line, col

        line, col = back(line, col)
        if rows[line - 1][max(col - 3, 0):col] != "for":
            raise SystemExit("pyemit: no 'for' before the first target of the comprehension at line %d" % n.lineno)
        col -= 3
        if g.is_async:
            line, col = back(line, col)
            if rows[line - 1][max(col - 5, 0):col] != "async":
                raise SystemExit("pyemit: no 'async for' before the first target of the comprehension at line %d" % n.lineno)
            col -= 5
        return line, col

    for n in ast.walk(tree):
        if isinstance(n, (ast.ListComp, ast.SetComp)):
            at(n.lineno, char(n.lineno, n.col_offset), 1, "(")
            at(n.end_lineno, char(n.end_lineno, n.end_col_offset) - 1, 1, ")")
        elif isinstance(n, ast.DictComp):
            # {k: v for …} as ((k) if (v) else 0 for …): symtable meets a dict comprehension's value before its key,
            # and a conditional expression's test before its body; the key's and the value's text are kept whole
            # (their own parentheses, comments and line breaks)
            at(n.lineno, char(n.lineno, n.col_offset), 1, "((")
            at(*colon(n.key, n.value), 1, ") if (")
            at(*first_for(n), 0, ") else 0 ")
            at(n.end_lineno, char(n.end_lineno, n.end_col_offset) - 1, 1, ")")
    for line, es in edits.items():
        r = rows[line - 1]
        for col, old, new in sorted(es, reverse=True):
            r = r[:col] + new + r[col + old:]
        rows[line - 1] = r
    return "".join(rows)


try:
    top = symtable.symtable(as_generators(text) if INLINED else text, path, "exec")
except (SyntaxError, ValueError) as e:
    rejected(e)
used = set()

# The scope a node opens, as symtable names it: functions, lambdas, comprehensions (their own scope in Python 3) and
# classes. A scope is found among the children of the scope the node stands in, by kind, name and line, the first
# not yet taken: symtable lists a scope's children in the order the compiler meets them, so the tree is read in that
# order (two lambdas on one line are its children in source order; a scope opened in the part of a scoped node that
# the enclosing scope evaluates, a comprehension in another's first iterable or a lambda in a lambda's default,
# comes before the scoped node's own).
SCOPES = {ast.FunctionDef: "function", ast.AsyncFunctionDef: "function", ast.ClassDef: "class", ast.Lambda: "function",
          ast.ListComp: "function", ast.SetComp: "function", ast.DictComp: "function", ast.GeneratorExp: "function"}
NAMES = {ast.Lambda: "lambda", ast.ListComp: "listcomp", ast.SetComp: "setcomp", ast.DictComp: "dictcomp",
         ast.GeneratorExp: "genexpr"}
if INLINED:  # symtable read the comprehensions as generator expressions (as_generators)
    NAMES.update({ast.ListComp: "genexpr", ast.SetComp: "genexpr", ast.DictComp: "genexpr"})
# Python 3.12's generic functions, classes and type aliases (PEP 695): the scope of their type parameters stands
# between the enclosing scope and theirs (symtable's "type parameter" scope; 3.13 names the kind "type parameters").
TYPE_PARAMS = ("type parameter", "type parameters")
# The fields of a scoped node that are evaluated in the enclosing scope (defaults, annotations, decorators, bases; a
# comprehension's first iterable is the other such part), in the order the compiler meets them.
OUTER = {ast.FunctionDef: ("args", "returns", "decorator_list"), ast.AsyncFunctionDef: ("args", "returns", "decorator_list"),
         ast.ClassDef: ("bases", "keywords", "decorator_list"), ast.Lambda: ("args",)}
# The nodes whose fields the compiler meets in another order than the tree lists them: a parameter list's defaults
# come before its annotations (**kwargs' before the keyword-only parameters'), a comprehension's generators before
# its element (a dict comprehension's value before its key).
ORDER = {ast.arguments: ("defaults", "kw_defaults", "posonlyargs", "args", "vararg", "kwarg", "kwonlyargs"),
         ast.ListComp: ("generators", "elt"), ast.SetComp: ("generators", "elt"), ast.GeneratorExp: ("generators", "elt"),
         ast.DictComp: ("generators", "value", "key")}
# The fields holding an annotation the file never evaluates: under "from __future__ import annotations" every
# annotation is kept as text, so Python makes no scope for a lambda or a comprehension written in one. Such a node is
# written without a scope.
UNEVALUATED = set()
if any(isinstance(s, ast.ImportFrom) and s.module == "__future__" and s.level == 0
       and any(a.name == "annotations" for a in s.names) for s in tree.body):
    UNEVALUATED = {(ast.arg, "annotation"), (ast.FunctionDef, "returns"), (ast.AsyncFunctionDef, "returns"),
                   (ast.AnnAssign, "annotation")}


def take(table, n):
    kind = SCOPES[type(n)]
    name = NAMES.get(type(n), getattr(n, "name", None))
    if getattr(n, "type_params", None):
        # a generic def or class: its scope is the only one of its kind in its type parameters' scope
        table = take_kind(table, TYPE_PARAMS, name, n.lineno)
    return take_kind(table, (kind,), name, n.lineno)


def take_kind(table, kinds, name, lineno):
    for c in table.get_children():
        if c.get_id() not in used and c.get_type() in kinds and c.get_name() == name and c.get_lineno() == lineno:
            used.add(c.get_id())
            return c
    raise SystemExit("pyemit: no symbol table for %s %s at line %d" % (kinds[0], name, lineno))


# Every identifier the file writes as a name (a variable, a parameter, a def's or class's name, a global or nonlocal
# statement's name, an import's binding, a caught exception's or a pattern's capture): a private name's mangled form
# written as such is told apart from the private name below.
WRITTEN = set()
for w in ast.walk(tree):
    for field in ("id", "arg", "name", "asname", "rest"):
        v = getattr(w, field, None)
        if isinstance(v, str):
            WRITTEN.add(v)
    if isinstance(w, (ast.Global, ast.Nonlocal)):
        WRITTEN.update(w.names)


def private(name, cls):
    # A name symtable reports mangled inside class cls (__x as _cls__x, the class's name without its leading
    # underscores) is written __x in the source and in the tree: the scope's symbol is given that name. A mangled
    # form the source also writes as such would be two spellings of one variable: refused.
    bare = cls.lstrip("_") if cls else ""
    if not bare or not name.startswith("_" + bare + "__") or name.endswith("__"):
        return name
    if name in WRITTEN:
        raise SystemExit("pyemit: %s is written both as itself and as the private name it mangles in class %s" % (name, cls))
    return name[len(bare) + 1:]


# Each scope's enclosing scope (symtable gives children only).
PARENT = {}


def parents(t):
    for c in t.get_children():
        PARENT[c.get_id()] = t
        parents(c)


parents(top)


def type_param(t, name):
    # whether free name of scope t is a type parameter of a generic def, class or alias around it (3.12): the first
    # scope out from t that binds it, past classes (whose names a nested scope does not see), is a type parameters'
    # scope. The construct table has no scope of them (a type parameter is a TypeVar the interpreter makes): such a
    # name is read as one no scope of the file binds, as a builtin's is.
    p = PARENT.get(t.get_id())
    while p is not None:
        if p.get_type() in TYPE_PARAMS and name in p.get_identifiers() and p.lookup(name).is_local():
            return True
        if p.get_type() not in ("class",) + TYPE_PARAMS and name in p.get_identifiers() and not p.lookup(name).is_free():
            return False
        p = PARENT.get(p.get_id())
    return False


def scope(t, cls):
    # cls: the class whose private names are mangled in this scope (the innermost class around it, or its own)
    out = {}
    for s in t.get_symbols():
        flags = []
        for name in ("is_parameter", "is_local", "is_global", "is_declared_global", "is_free", "is_imported",
                     "is_assigned", "is_referenced", "is_nonlocal"):
            if getattr(s, name)():
                flags.append(name[3:])
        if "free" in flags and type_param(t, s.get_name()):
            flags = ["global" if f == "free" else f for f in flags]
        out[private(s.get_name(), cls)] = flags
    return out


def names(nodes):
    # the names written in nodes that belong to the scope the nodes stand in: not those of a scope opened below
    out, todo = [], list(nodes)
    while todo:
        w = todo.pop()
        if isinstance(w, ast.Name):
            out.append(w.id)
        if type(w) not in SCOPES:
            todo.extend(ast.iter_child_nodes(w))
    return out


def check(own, n):
    # The scope taken for n is n's own: it holds n's parameters and the names n's own code writes (a def's and a
    # class's name is unique on its line: only its parameters are checked). Two scopes of one kind on one line taken
    # in another order than the compiler made them would each be read with the other's symbols.
    want = []
    if isinstance(n, (ast.FunctionDef, ast.AsyncFunctionDef, ast.Lambda)):
        a = n.args
        want = [p.arg for p in a.posonlyargs + a.args + a.kwonlyargs + [x for x in (a.vararg, a.kwarg) if x]]
    if isinstance(n, ast.Lambda):
        want += names([n.body])
    elif type(n) in NAMES:
        first = n.generators[0]
        want = names([first.target] + first.ifs + n.generators[1:] + [getattr(n, f) for f in ORDER[type(n)][1:]])
    have = set(own.get_identifiers())
    for name in want:
        if name not in have and not name.startswith("__"):  # a private name is held mangled
            raise SystemExit("pyemit: the symbol table taken for %s at line %d does not hold its name %s"
                             % (type(n).__name__, n.lineno, name))


def dump(n, table, cls, first_iter=None):
    # table: the scope n stands in, None inside an annotation the file never evaluates; cls: the innermost class
    # around n (its private names are mangled); first_iter: n is a comprehension's first ast.comprehension, whose
    # iterable is this, already dumped in the enclosing scope
    if isinstance(n, ast.AST):
        if isinstance(n, (ast.stmt, ast.expr)) and type(n).__name__ not in known:
            raise SystemExit("pyemit: %s at line %d is no node class of the construct table" % (type(n).__name__, n.lineno))
        d = {"c": type(n).__name__}
        if hasattr(n, "lineno") and n.end_lineno is not None:
            d["s"] = off(n.lineno, n.col_offset)
            d["e"] = off(n.end_lineno, n.end_col_offset)
        own, own_cls = table, cls
        before = {}  # the fields the enclosing scope evaluates, dumped before n's own scope is taken
        if type(n) in SCOPES and table is not None:
            for name in OUTER.get(type(n), ()):
                before[name] = dump(getattr(n, name), None if (type(n), name) in UNEVALUATED else table, cls)
            if type(n) in NAMES and type(n) is not ast.Lambda:
                before["generators"] = dump(n.generators[0].iter, table, cls)
            own = take(table, n)
            check(own, n)
            if isinstance(n, ast.ClassDef):
                own_cls = n.name
            d["scope"] = scope(own, own_cls)
        for name in ORDER.get(type(n), n._fields):
            v = getattr(n, name, None)
            if type(n).__name__ == "TypeAlias":
                # 3.12's `type X = v`: v is evaluated lazily in the alias's own scope, never where it stands, and the
                # construct table reads none of it: written without a scope
                d[name] = dump(v, None, cls)
            elif name == "generators" and name in before:
                # a comprehension's first iterable is evaluated outside it, its other parts inside
                d[name] = [dump(v[0], own, own_cls, first_iter=before[name])] + [dump(g, own, own_cls) for g in v[1:]]
            elif name in before:
                d[name] = before[name]
            elif name == "iter" and first_iter is not None:
                d[name] = first_iter
            elif (type(n), name) in UNEVALUATED:
                d[name] = dump(v, None, cls)
            else:
                d[name] = dump(v, own, own_cls)
        if isinstance(n, ast.Constant):
            d["k"] = type(n.value).__name__
        if isinstance(n, (ast.FunctionDef, ast.AsyncFunctionDef, ast.ClassDef)):
            # each decorator's expression as written: the key its decorator row is read by (its own bytes of the
            # file; ast.get_source_segment splits the whole file again for every decorator)
            for out in d["decorator_list"]:
                out["text"] = src[out["s"]:out["e"]].decode("utf-8" if encoding == "utf-8-sig" else encoding)
        return d
    if isinstance(n, list):
        return [dump(x, table, cls) for x in n]
    if n is None or isinstance(n, (bool, int, str)):
        if isinstance(n, int) and not isinstance(n, bool) and abs(n) >= 1 << 63:
            return str(n)
        return n
    if isinstance(n, float):
        return repr(n)
    return repr(n)


# dumps, not dump: only the one-string form runs in the interpreter's compiled encoder
sys.stdout.write(json.dumps({"emitter": "pyemit/1", "python": "%d.%d" % sys.version_info[:2], "module": dump(tree, top, None),
                             "scope": scope(top, None)}, separators=(",", ":")))
