import { useShortcuts } from "./keyboard";

// listRow marks the link of a row, for J and K to find it.
export const listRow = { "data-list-row": "" };

// useListKeys moves the focus down and up the rows of the list on the page with J and K; Enter opens the one in focus,
// as any link.
export function useListKeys() {
  useShortcuts([
    { keys: "j", run: () => move(1) },
    { keys: "k", run: () => move(-1) },
  ]);
}

function move(step: 1 | -1) {
  const rows = [...document.querySelectorAll<HTMLElement>("[data-list-row]")];
  const at = rows.indexOf(document.activeElement as HTMLElement);
  const next = at < 0 ? rows.at(step > 0 ? 0 : -1) : rows[Math.min(rows.length - 1, Math.max(0, at + step))];
  next?.focus({ preventScroll: true });
  next?.scrollIntoView({ block: "nearest" });
}
