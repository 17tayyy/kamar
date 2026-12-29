import { useEffect, useRef } from "react";

// usePop closes what is open over the page with Escape and with a press outside it. What opens it closes it too, and
// says so with data-pop-opens.
export function usePop(open: boolean, close: () => void) {
  const latest = useRef(close);
  latest.current = close;
  useEffect(() => {
    if (!open) return;
    const key = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.defaultPrevented) return;
      // The page under it keeps what it has open.
      e.preventDefault();
      e.stopPropagation();
      latest.current();
    };
    const press = (e: PointerEvent) => {
      if (!(e.target as Element | null)?.closest?.("[data-pop], [data-pop-opens]")) latest.current();
    };
    window.addEventListener("keydown", key, true);
    window.addEventListener("pointerdown", press, true);
    return () => {
      window.removeEventListener("keydown", key, true);
      window.removeEventListener("pointerdown", press, true);
    };
  }, [open]);
}
