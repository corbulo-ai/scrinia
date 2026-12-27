export async function failing(): Promise<string> {
  const p = Promise.reject(new Error("boom"));
  try {
    return await p;
  } catch (e) {
    return String(e);
  }
}

export function handled(): Promise<string> {
  return Promise.reject(new Error("caught")).catch((r) => String(r));
}

export function control(): Promise<string> {
  return Promise.resolve("fine").catch((r) => String(r));
}

export async function settled(ok: boolean): Promise<string> {
  if (!ok) {
    throw new Error("not ok");
  }
  return "done";
}
