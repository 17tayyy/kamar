import { useCallback, useEffect, useMemo, useState } from "react";
import { projectKey, useStored } from "~/lib/stored";
import { peek, seldom, useData, watchAll } from "./api";
import type { Loaded } from "./live";
import type { TaskLine } from "./work";

// size is how many of the tasks that ended come each time.
const size = 60;

// cursors and shown keep, for each list of ended tasks, how far the user opened it and what it last showed whole, so
// that coming back to the page shows what it had.
const opened = new Map<string, number>();
const shown = new Map<string, TaskLine[]>();

// pagesOf are the addresses of the pages of a list loaded so far and the next one to ask for, up to so many; whole says
// all of them are there, and more that kamar has others after them.
export function pagesOf(path: string, pages: number, get: (path: string) => Loaded): { paths: string[]; items: TaskLine[]; whole: boolean; more: boolean; error?: string } {
  const paths: string[] = [];
  const items: TaskLine[] = [];
  let after = "";
  for (let i = 0; i < pages; i++) {
    const page = `${path}&limit=${size}${after && "&after=" + encodeURIComponent(after)}`;
    paths.push(page);
    const { data, error } = get(page) as Loaded<TaskLine[]>;
    if (!data) return { paths, items, whole: false, more: true, error };
    items.push(...data);
    if (data.length < size) return { paths, items, whole: true, more: false, error };
    after = data[data.length - 1].id;
  }
  return { paths, items, whole: true, more: true };
}

function useEnded(path: string) {
  const [pages, setPages] = useState(() => opened.get(path) ?? 1);
  useEffect(() => setPages(opened.get(path) ?? 1), [path]);
  const [, redraw] = useState(0);
  const now = pagesOf(path, pages, peek);
  if (now.whole) shown.set(path, now.items);
  const addresses = now.paths.join("\n");
  useEffect(() => watchAll(addresses.split("\n"), seldom / 4, () => redraw((n) => n + 1)), [addresses]);
  const more = useCallback(() => {
    if (!now.whole || !now.more) return;
    opened.set(path, pages + 1);
    setPages(pages + 1);
  }, [path, pages, now.whole, now.more]);
  return { items: now.whole ? now.items : shown.get(path), more: now.more, loading: !now.whole, error: now.error, loadMore: more };
}

export interface Work {
  // tasks are the ones that are not over, always all of them, and then the ended loaded so far; nothing until both came.
  tasks?: TaskLine[];
  more: boolean;
  loading: boolean;
  error?: string;
  loadMore: () => void;
}

// useWork is the user's tasks, of the project chosen, that match these words and are of this repository.
export function useWork(words: string, repo: string): Work {
  const project = useStored(projectKey);
  const filters = new URLSearchParams({ ...(words && { q: words }), ...(repo && { repo }), ...(project && { project }) }).toString();
  const active = useData<TaskLine[]>("/tasks?state=active" + (filters && "&" + filters));
  const ended = useEnded("/tasks?state=ended" + (filters && "&" + filters));
  const tasks = useMemo(() => {
    if (!active.data || !ended.items) return undefined;
    // A task that just ended can be in both until the next answer.
    const ids = new Set(active.data.map((t) => t.id));
    return [...active.data, ...ended.items.filter((t) => !ids.has(t.id))];
  }, [active.data, ended.items]);
  return { tasks, more: ended.more, loading: ended.loading, error: active.error || ended.error, loadMore: ended.loadMore };
}
