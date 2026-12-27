import { useQuery } from "@tanstack/react-query";

function load(ctx: { queryKey: readonly unknown[] }): Promise<string[]> {
  return Promise.resolve([String(ctx.queryKey[0])]);
}

function other(): Promise<string[]> {
  return Promise.resolve(["b"]);
}

export function useItems() {
  return useQuery({ queryKey: ["items"], queryFn: load });
}

export function kept() {
  const opts = { queryKey: ["kept"], queryFn: other };
  return opts;
}
