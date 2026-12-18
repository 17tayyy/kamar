import { useMemo } from "react";
import { startsKey, store, stored, useStored } from "~/lib/stored";

// Choice is where a conversation works, the agent it talks with, empty for Claude, and with which model and effort, as
// the user chose them for it.
export interface Choice {
  repo: string;
  worktree: boolean;
  provider: string;
  model: string;
  effort: string;
}

// Start is a conversation kamar is starting, or did not start. Its id is the draft of its box, which says how it goes,
// and takes the place of the conversation's in its address; title is what the sidebar calls it.
export interface Start {
  id: string;
  title: string;
  choice: Choice;
}

const prefix = "new-";

// isStart says an address is of a conversation that has not started, which has no id of kamar's yet.
export const isStart = (id: string) => id.startsWith(prefix);

// startsIn are the ones this device keeps. They outlive the page, whose messages would be lost with it.
export function startsIn(kept: string): Start[] {
  try {
    const list: unknown = JSON.parse(kept || "[]");
    return Array.isArray(list) ? list.filter((s) => typeof s?.id === "string" && isStart(s.id) && typeof s.title === "string" && typeof s.choice?.repo === "string") : [];
  } catch {
    return [];
  }
}

const keep = (starts: Start[]) => store(startsKey, starts.length ? JSON.stringify(starts) : "");

export function addStart(title: string, choice: Choice): string {
  const id = prefix + Math.random().toString(36).slice(2, 10);
  keep([{ id, title, choice }, ...startsIn(stored(startsKey))]);
  return id;
}

export const changeStart = (id: string, choice: Partial<Choice>) => keep(startsIn(stored(startsKey)).map((s) => (s.id === id ? { ...s, choice: { ...s.choice, ...choice } } : s)));

export const dropStart = (id: string) => keep(startsIn(stored(startsKey)).filter((s) => s.id !== id));

export function useStarts(): Start[] {
  const kept = useStored(startsKey);
  return useMemo(() => startsIn(kept), [kept]);
}
