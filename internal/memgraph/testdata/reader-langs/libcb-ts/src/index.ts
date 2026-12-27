type Item = { kind: string; n: number };

export function mapped(): string[] {
  const ks: Item[] = [{ kind: "a", n: 1 }];
  return ks.map((k) => k.kind);
}

function pick(k: Item): string {
  return k.kind;
}

export function mappedNamed(): string[] {
  const ks: Item[] = [{ kind: "b", n: 2 }];
  return ks.map(pick);
}

export function folded(): string {
  const ks: Item[] = [{ kind: "c", n: 3 }];
  return ks.reduce((acc, k) => acc + k.kind, "");
}

export function found(): number {
  const ks: Item[] = [{ kind: "d", n: 4 }];
  const hit = ks.find((k) => k.n > 3);
  return hit ? hit.n : 0;
}

export function later(): Promise<string> {
  const it: Item = { kind: "e", n: 5 };
  return Promise.resolve(it).then((v) => v.kind);
}
