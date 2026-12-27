import { useReducer } from "react";

type Act = { kind: string };

function reduce(s: string, a: Act): string {
  return s + a.kind;
}

export function useRed(): string {
  const [s, dispatch] = useReducer(reduce, "r0");
  dispatch({ kind: "go" });
  return s;
}

function Label(props: { text: string }) {
  return <span>{props.text}</span>;
}

export function Page() {
  return <Label text="hi" />;
}
