// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
import type { Mention } from "./mention";

// The messages the user sent, to bring back with the arrows in an empty box.

export interface Entry {
  id: string;
  prompt: string;
  mentions?: Mention[];
}

export interface Position {
  id: string;
  recalled: string;
}

export interface Step {
  position: Position | null;
  prompt: string;
}

// historyOf are the messages to bring back, the same one said twice in a row once.
export function historyOf(said: Entry[]): Entry[] {
  const entries: Entry[] = [];
  for (const entry of said) {
    if (!entry.prompt.trim()) continue;
    if (entries.at(-1)?.prompt === entry.prompt) entries.pop();
    entries.push(entry);
  }
  return entries;
}

function indexOf(entries: Entry[], position: Position): number {
  const byId = entries.findIndex((e) => e.id === position.id);
  return byId >= 0 ? byId : entries.findLastIndex((e) => e.prompt === position.recalled);
}

const recall = (e: Entry): Step => ({ position: { id: e.id, recalled: e.prompt }, prompt: e.prompt });

// step is what the box shows after moving in the history, or null when the arrow is the box's own: one that was brought
// back and then changed is a message of its own.
export function step(direction: "back" | "forward", entries: Entry[], position: Position | null, current: string): Step | null {
  const active = position && position.recalled === current ? indexOf(entries, position) : -1;
  if (direction === "back") {
    if (active < 0 && current) return null;
    const entry = entries[active < 0 ? entries.length - 1 : active - 1];
    return entry ? recall(entry) : null;
  }
  if (active < 0) return null;
  const entry = entries[active + 1];
  return entry ? recall(entry) : { position: null, prompt: "" };
}
