import functools


class Item:
    def __init__(self, kind: str):
        self.kind = kind


def _pick(k: Item) -> str:
    return k.kind


def mapped():
    ks = [Item("a")]
    return list(map(_pick, ks))


def keyed():
    ks = [Item("b")]
    return sorted(ks, key=_pick)


def _join(acc: str, k: Item) -> str:
    return acc + k.kind


def folded():
    ks = [Item("c")]
    return functools.reduce(_join, ks, "")


def each():
    ks = [Item("d")]
    return list(map(lambda k: k, ks))
