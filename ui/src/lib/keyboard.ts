import { useEffect, useRef } from "react";
import { Shortcuts, type Shortcut } from "./shortcuts";

const app = new Shortcuts();
window.addEventListener("keydown", app.handle);

// useShortcuts binds the shortcuts while the component is there. Their keys must not change between renders.
export function useShortcuts(shortcuts: Shortcut[]) {
  const latest = useRef(shortcuts);
  latest.current = shortcuts;
  useEffect(() => app.bind(latest.current.map((s, i) => ({ ...s, run: () => latest.current[i].run() }))), []);
}
