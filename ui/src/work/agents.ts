import { useSyncExternalStore } from "react";
import type { LiveEvent as AgentEvent, Part } from "~/data/work";

// What the running agents did since this page opened, by task, as kamar streams it.
const parts = new Map<string, Part[]>();
const watchers = new Set<() => void>();
const empty: Part[] = [];

export type { AgentEvent };

export function takeAgentEvent(e: AgentEvent) {
  if (e.type !== "agent" || !e.data?.task) return;
  const p = e.data as Part;
  // What it is writing comes whole once it is written.
  if (p.kind === "delta") return;
  const list = [...(parts.get(p.task!) || []), p].slice(-400);
  parts.set(p.task!, list);
  watchers.forEach((w) => w());
}

export function useAgentParts(task: string): Part[] {
  return useSyncExternalStore(
    (cb) => {
      watchers.add(cb);
      return () => watchers.delete(cb);
    },
    () => parts.get(task) || empty,
  );
}
