# Stored-flow holes for the behaviour-model slice S1b, read with Function.flow; not fixed by S1.
# spin: `while True:` keeps a false exit from its header to the return (G35).
# pick: `match` is a chain of tests with no Switch region; the sequence pattern [a, b] is an opaque test.


def spin(q):
    while True:
        x = q.get()
        if x is None:
            break
    return 1


def pick(v):
    match v:
        case 1:
            return "one"
        case [a, b]:
            return "pair"
        case _:
            return "other"
