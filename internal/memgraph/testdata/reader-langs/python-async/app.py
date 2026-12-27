class Conn:
    async def __aenter__(self):
        return self

    async def __aexit__(self, t, e, tb):
        return False

    async def fetch(self, k):
        return k


def numbers(n):
    i = 0
    while i < n:
        yield i
        i = i + 1


def both(n):
    yield from numbers(n)
    yield -1


async def load(c: Conn, keys):
    async with c:
        v = await c.fetch(keys)
    async for item in stream():
        v = item
    return v


async def stream():
    yield 1
