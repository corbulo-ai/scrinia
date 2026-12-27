class Gate:
    def __init__(self):
        self.open = False
        self.max = 0
        self.slots = 0

    def fill(self, xs, lock):
        if not self.open:
            return 0
        n = 0
        with lock:
            for x in xs:
                if x < 0:
                    raise ValueError("negative")
                n += x
        if n > self.max:
            self.slots = self.max
        else:
            self.slots = n
        return n
