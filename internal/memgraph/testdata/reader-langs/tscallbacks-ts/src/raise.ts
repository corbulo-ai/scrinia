import { useQuery } from "@tanstack/react-query";

export async function cleanup(p: Promise<string>): Promise<string> {
  try {
    return await p.finally(() => {
      throw new Error("cleanup");
    });
  } catch (e) {
    return String(e);
  }
}

async function failing(): Promise<string[]> {
  throw new Error("fetch");
}

export function useFailing() {
  const result = useQuery({ queryKey: ["f"], queryFn: failing });
  return result.error;
}

export function each(xs: number[]): string {
  try {
    xs.forEach(() => {
      throw new Error("each");
    });
  } catch (e) {
    return String(e);
  }
  return "";
}

export function later(): string {
  try {
    setTimeout(() => {
      throw new Error("later");
    }, 1);
  } catch (e) {
    return String(e);
  }
  return "";
}

export function nested(xs: number[], ys: number[]): string {
  try {
    xs.forEach(() => {
      ys.forEach(() => {
        throw new Error("nested");
      });
    });
  } catch (e) {
    return String(e);
  }
  return "";
}
