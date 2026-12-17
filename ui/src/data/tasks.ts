import { useMemo } from "react";
import { projectKey, useStored } from "~/lib/stored";
import { useData } from "./api";
import { usePaged } from "./paged";
import type { TaskLine } from "./work";

const idOf = (t: TaskLine) => t.id;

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
  const ended = usePaged("/tasks?state=ended" + (filters && "&" + filters), idOf);
  const tasks = useMemo(() => {
    if (!active.data || !ended.items) return undefined;
    // A task that just ended can be in both until the next answer.
    const ids = new Set(active.data.map((t) => t.id));
    return [...active.data, ...ended.items.filter((t) => !ids.has(t.id))];
  }, [active.data, ended.items]);
  return { tasks, more: ended.more, loading: ended.loading, error: active.error || ended.error, loadMore: ended.loadMore };
}
