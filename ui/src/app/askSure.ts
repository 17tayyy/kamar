import type { ReactNode } from "react";

// Asked is something that is asked about before it is done, in a window over the app.
export interface Asked {
  title: string;
  says: string;
  yes: string;
  // icon is that of its button, a bin unless it says another.
  icon?: ReactNode;
  run: () => unknown;
}

let asked: Asked | undefined;
const watchers = new Set<() => void>();

export function askSure(what?: Asked) {
  asked = what;
  watchers.forEach((w) => w());
}
export const sureNow = () => asked;
export const watchSure = (w: () => void) => {
  watchers.add(w);
  return () => void watchers.delete(w);
};
