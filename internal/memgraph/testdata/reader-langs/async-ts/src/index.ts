async function fetchIt(): Promise<number> {
  return 1;
}

// load awaits the computation fetchIt's call yields.
export async function load(): Promise<number> {
  const r = await fetchIt();
  return r;
}

// plain (control): not async; it returns the computation without awaiting it.
export function plain(): Promise<number> {
  return fetchIt();
}

// arrow: an async closure awaiting the call.
export const arrow = async (): Promise<void> => {
  await fetchIt();
};
