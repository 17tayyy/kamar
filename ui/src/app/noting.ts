import { useEffect, useRef } from "react";

// What the user writes down beside the board: an idea, or an issue at once.
export type Noting = "idea" | "issue";

const listeners = new Set<(what: Noting) => void>();

// note opens the panel to write one down.
export const note = (what: Noting) => listeners.forEach((l) => l(what));

export function useNote(open: (what: Noting) => void) {
  const latest = useRef(open);
  latest.current = open;
  useEffect(() => {
    const l = (what: Noting) => latest.current(what);
    listeners.add(l);
    return () => void listeners.delete(l);
  }, []);
}
