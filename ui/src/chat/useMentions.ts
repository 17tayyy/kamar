import { useEffect, useState } from "react";
import { api } from "~/data/api";
import type { Mention } from "./mention";

export interface Found extends Mention {
  sub: string;
}

const each = 5;
const none = () => [];
const firstLine = (text: string) => text.trim().split("\n")[0];

// findMentions looks in kamar for what the user may point Claude at; with pulls, only for pull requests. What fails is
// left out, for the rest to be there.
async function findMentions(query: string, pulls: boolean): Promise<Found[]> {
  const q = encodeURIComponent(query.trim());
  const pull = api<{ pull: string; title: string }[]>(`/pulls?state=all&limit=${each}${q ? "&q=" + q : ""}`).catch(none);
  const rest = pulls
    ? ([[], []] as const)
    : await Promise.all([
        api<{ id: string; task: string; repo: string }[]>(`/tasks?limit=${each}${q ? "&q=" + q : ""}`).catch(none),
        api<{ path: string; name: string; description?: string }[]>(`/memory/notes${q ? "?q=" + q : ""}`).catch(none),
      ]);
  const [tasks, notes] = rest;
  return [
    ...tasks.slice(0, each).map((x) => ({ kind: "task" as const, id: x.id, title: firstLine(x.task), sub: x.repo })),
    ...(await pull).slice(0, each).map((x) => ({ kind: "pull" as const, id: x.pull, title: x.title, sub: x.pull })),
    ...notes.slice(0, each).map((x) => ({ kind: "note" as const, id: x.path, title: x.name, sub: x.description || x.path })),
  ];
}

// useMentions is what answers query, or nothing while none is written. The ones before stay until the next come.
export function useMentions(query: string | null, pulls: boolean): Found[] {
  const [found, setFound] = useState<Found[]>([]);
  useEffect(() => {
    if (query === null) return setFound([]);
    let here = true;
    const timer = window.setTimeout(() => findMentions(query, pulls).then((f) => here && setFound(f)), 120);
    return () => {
      here = false;
      window.clearTimeout(timer);
    };
  }, [query, pulls]);
  return found;
}
