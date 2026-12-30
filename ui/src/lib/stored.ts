import { useSyncExternalStore } from "react";

const listeners = new Set<() => void>();
// unsaved holds what the browser could not keep, until the page reloads.
const unsaved = new Map<string, string>();

window.addEventListener("storage", () => listeners.forEach((l) => l()));

// stored is what this device remembers under key, empty when nothing.
export function stored(key: string): string {
  const kept = unsaved.get(key);
  if (kept !== undefined) return kept;
  try {
    return localStorage.getItem(key) || "";
  } catch {
    return "";
  }
}

export function store(key: string, value: string) {
  try {
    if (value) localStorage.setItem(key, value);
    else localStorage.removeItem(key);
    unsaved.delete(key);
  } catch {
    unsaved.set(key, value);
  }
  listeners.forEach((l) => l());
}

const listen = (l: () => void) => {
  listeners.add(l);
  return () => void listeners.delete(l);
};

// useStored is a choice of the user's this device remembers, empty until they make it.
export const useStored = (key: string): string => useStoredOf(() => stored(key));

// useStoredOf is what read makes of what this device remembers, and draws again only as that changes.
export const useStoredOf = <T extends string | number | boolean>(read: () => T): T => useSyncExternalStore(listen, read);

export const projectKey = "kamar.project";

// "columns" when the board shows in them: a device that had chosen the list has it anyway.
export const boardViewKey = "kamar.board.view";

// boardShutKey are the groups of the board's list that are folded.
export const boardShutKey = "kamar.board.shut";

// brainOpenKey are the folders of the brain that are unfolded, one a line.
export const brainOpenKey = "kamar.brain.open";

// historySeenKey is when the history was last looked at, and until when it had been the time before.
export const historySeenKey = "kamar.history.seen";

// What this device remembers for the kamar before this one, which had two apps and opens the one this says: "on" for this.
const newAppKey = "kamar.app.new";
// What the app of before kept that nothing reads any more. The drafts of the works go under other keys.
const ofBefore = /^kamar\.(chats\.|tasks\.view$|draft\.|shown$|editor$)/;

// settle leaves on this device what the kamar before this one needs to open this same app, were it to be put back, and
// takes out what only the app of before used.
export function settle() {
  store(newAppKey, "on");
  try {
    for (const key of Object.keys(localStorage)) if (ofBefore.test(key)) localStorage.removeItem(key);
  } catch {
    // Without the browser's memory there is nothing to take out.
  }
}
