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

// useStored is a choice of the user's this device remembers, empty until they make it.
export function useStored(key: string): string {
  return useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    () => stored(key),
  );
}

export const projectKey = "kamar.project";
export const chatsViewKey = "kamar.chats.view";
export const chatsFoldedKey = "kamar.chats.folded";
// When the user last saw each conversation on this device, and since when this device keeps it.
export const chatsSeenKey = "kamar.chats.seen";
export const chatsSinceKey = "kamar.chats.since";
// The conversation open beside the page.
export const besideKey = "kamar.chats.beside";
// What the user chose for their last new conversation.
export const newChatKey = "kamar.chats.new";
// The conversations kamar is starting, or did not start.
export const startsKey = "kamar.chats.starts";

// "list" when the board shows as one.
export const boardViewKey = "kamar.board.view";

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

// names reads a stored list of names.
export function names(value: string): string[] {
  try {
    const list: unknown = JSON.parse(value || "[]");
    return Array.isArray(list) ? list.filter((x) => typeof x === "string") : [];
  } catch {
    return [];
  }
}
