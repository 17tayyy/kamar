import { useSyncExternalStore } from "react";

// The project the user looks at, kept per device; empty for all of them.
const key = "kamar.project";
const watchers = new Set<() => void>();

function read(): string {
  try {
    return localStorage.getItem(key) || "";
  } catch {
    return "";
  }
}

let current = read();

export function setProject(project: string) {
  current = project;
  try {
    if (project) localStorage.setItem(key, project);
    else localStorage.removeItem(key);
  } catch {
    /* remembered only where storage works */
  }
  watchers.forEach((w) => w());
}

export function currentProject(): string {
  return current;
}

export function useProject(): string {
  return useSyncExternalStore(
    (cb) => {
      watchers.add(cb);
      return () => watchers.delete(cb);
    },
    () => current,
  );
}

// scoped adds the project to an API path, so that kamar answers with that project's work only.
export function scoped(path: string, project: string): string {
  if (!project) return path;
  return path + (path.includes("?") ? "&" : "?") + "project=" + encodeURIComponent(project);
}
