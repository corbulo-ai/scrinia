"""Reads a member of an object inside a closure that captured the variable holding it."""


class Seat:
    def __init__(self, role, note):
        self.role = role
        self.note = note


def reserve(invite):
    return invite()


def called_role(s: Seat):
    return s.role


def called():
    s = Seat("called", "n")

    def f():
        return called_role(s)

    return f()


def changed_role(s: Seat):
    return s.role


def changed():
    s = Seat("before", "n")

    def f():
        return changed_role(s)

    s.role = "between"
    r = f()
    s.role = "after"
    return r


def reassigned_role(s: Seat):
    return s.role


def reassigned():
    s = Seat("first", "n")

    def f():
        return reassigned_role(s)

    s = Seat("second", "m")
    return f()


def handed_role(s: Seat):
    return s.role


def handed():
    s = Seat("handed", "n")
    r = reserve(lambda: handed_role(s))
    s.role = "later"
    return r


def returned_role(s: Seat):
    return s.role


def returned():
    s = Seat("made", "n")

    def f():
        return returned_role(s)

    s.role = "left"
    return f


def own_role():
    s = Seat("own", "n")

    def f():
        return s.role

    return f()


def text():
    word = "made"

    def f():
        return word

    word = "run"
    r = f()
    word = "late"
    return r + word
