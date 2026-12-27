export class Gate {
  open = false;
  max = 0;
  slots = 0;

  fill(xs: number[]): number {
    if (!this.open) {
      return 0;
    }
    let n = 0;
    try {
      for (const x of xs) {
        if (x < 0) {
          throw new Error("negative");
        }
        n += x;
      }
    } finally {
      this.release();
    }
    if (n > this.max) {
      this.slots = this.max;
    } else {
      this.slots = n;
    }
    return n;
  }

  release(): void {}
}

export async function load(g: Gate, f: () => Promise<number>): Promise<number> {
  const v = await f();
  g.slots = v;
  return v;
}

export function guarded(g: Gate): number {
  try {
    g.release();
  } catch (e) {
    return 1;
  } finally {
    g.slots = 0;
  }
  return 0;
}
