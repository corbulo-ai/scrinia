function touched(n: number): void {
}

function begin(): void {
}

function work(n: number): void {
  touched(n);
}

// later runs cb once the timer fires, after it returns: a setTimeout wrapper.
function later(cb: () => void): void {
  setTimeout(cb, 0);
}

// now runs cb before it returns.
function now(cb: () => void): void {
  cb();
}

export function start(): void {
  begin();
  later(() => work(1));
}

export function direct(): void {
  setTimeout(() => work(3), 0);
}

export function sync(): void {
  now(() => work(2));
}
