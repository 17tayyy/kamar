import { useEffect, useRef } from "react";

// useEscape closes what is open with Escape wherever the focus is: a button that turns off as it is pressed loses it,
// and the key then reaches only the window.
export function useEscape(close: () => void) {
  const latest = useRef(close);
  latest.current = close;
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && !e.defaultPrevented && latest.current();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
}
