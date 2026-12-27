export interface Check {
  ok(x: string): Promise<boolean> | boolean;
}

export class Remote implements Check {
  async ok(x: string): Promise<boolean> {
    return x.length > 1;
  }
}

export class Local implements Check {
  ok(x: string): boolean {
    return x.length > 0;
  }
}

export class Strict extends Local {
  ok(x: string): true {
    return true;
  }
}

export class Other {
  ok(x: string): number {
    return x.length;
  }
}

export function call(c: Check): Promise<boolean> | boolean {
  return c.ok("a");
}

interface Gate {
  pass(n: number): boolean | Promise<boolean>;
}

class Open implements Gate {
  pass(n: number): boolean {
    return n > 0;
  }
}

export function gate(n: number): boolean | Promise<boolean> {
  const g: Gate = new Open();
  return g.pass(n);
}
