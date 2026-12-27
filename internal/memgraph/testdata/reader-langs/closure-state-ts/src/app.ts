// Reads a member of an object inside a closure that captured the variable holding it.
interface Seat { role: string; note: string }

function reserve(invite: () => string): string { return invite(); }

function calledRole(s: Seat): string { return s.role; }

export function called(): string {
  const s: Seat = { role: "called", note: "n" };
  const f = () => calledRole(s);
  return f();
}

function changedRole(s: Seat): string { return s.role; }

export function changed(): string {
  const s: Seat = { role: "before", note: "n" };
  const f = () => changedRole(s);
  s.role = "between";
  const r = f();
  s.role = "after";
  return r;
}

function reassignedRole(s: Seat): string { return s.role; }

export function reassigned(): string {
  let s: Seat = { role: "first", note: "n" };
  const f = () => reassignedRole(s);
  s = { role: "second", note: "m" };
  return f();
}

function handedRole(s: Seat): string { return s.role; }

export function handed(): string {
  const s: Seat = { role: "handed", note: "n" };
  const r = reserve(() => handedRole(s));
  s.role = "later";
  return r;
}

function returnedRole(s: Seat): string { return s.role; }

export function returned(): () => string {
  const s: Seat = { role: "made", note: "n" };
  const f = () => returnedRole(s);
  s.role = "left";
  return f;
}

export function text(): string {
  let text = "made";
  const f = () => text;
  text = "run";
  const r = f();
  text = "late";
  return r + text;
}
