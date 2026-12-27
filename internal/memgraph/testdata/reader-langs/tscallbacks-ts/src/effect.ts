import { useEffect, useMemo } from "react";

function stop(): void {}
function keep(): void {}

export function useTicker(): void {
  useEffect(() => {
    return stop;
  }, []);
}

export function useKept(): () => void {
  return useMemo(() => keep, []);
}
