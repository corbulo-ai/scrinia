import asyncio
import threading
from typing import Callable


def touched(n):
    pass


def begin():
    pass


def work(n):
    touched(n)


def spawn(f: Callable[[], None]):
    """Runs f on a new thread: a threading.Thread wrapper."""
    t = threading.Thread(target=f)
    t.start()


def schedule(cb):
    """Runs cb on the event loop, after it returns: a call_soon wrapper."""
    asyncio.get_running_loop().call_soon(cb)


def now(f):
    """Calls f before it returns."""
    f()


def start():
    begin()
    spawn(lambda: work(1))


def later():
    schedule(lambda: work(2))


def sync():
    now(lambda: work(3))
