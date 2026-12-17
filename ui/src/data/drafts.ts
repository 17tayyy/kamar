import { useSyncExternalStore } from "react";

// What the user writes to a task is kept here and not in its box: the box leaves as the answer is sent, and the one that
// comes back when kamar does not take it has what they wrote.
const drafts = new Map<string, string>();
const watchers = new Set<() => void>();

export const draftOf = (key: string) => drafts.get(key) ?? "";

export function setDraft(key: string, text: string) {
  if (text) drafts.set(key, text);
  else drafts.delete(key);
  watchers.forEach((w) => w());
}

// giveBack returns to its box what was sent and not taken, before anything the user wrote there since.
export function giveBack(key: string, text: string) {
  setDraft(key, [text, draftOf(key)].filter(Boolean).join("\n\n"));
}

export function useDraft(key: string): string {
  return useSyncExternalStore(
    (w) => {
      watchers.add(w);
      return () => watchers.delete(w);
    },
    () => draftOf(key),
  );
}
