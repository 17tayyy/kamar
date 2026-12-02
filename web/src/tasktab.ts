// The tabs of a task's page and their addresses. Nothing here touches the page, so that it can be tested on its own.

export type TaskTab = "summary" | "proofs" | "reviewer" | "rounds" | "changes" | "session";

export const taskTabs: TaskTab[] = ["summary", "proofs", "reviewer", "rounds", "changes", "session"];

// oldParts are the parts the page folded before it had tabs, which links of then still name with ?tab=review&part=.
const oldParts: Record<string, TaskTab> = { resumen: "summary", pruebas: "proofs", revisor: "reviewer", actividad: "rounds", mas: "session" };

// tabOf is the tab an address opens, from its ?tab= and its ?part=: a tab by its name, or the part of an old link.
export function tabOf(tab: string, part: string): TaskTab {
  if (tab === "review" || (!tab && part)) return oldParts[part] || "summary";
  return (taskTabs as string[]).includes(tab) ? (tab as TaskTab) : "summary";
}

// taskPath is the address of a task's page with one of its tabs open.
export function taskPath(id: string, tab: TaskTab = "summary"): string {
  return "/tasks/" + id + (tab === "summary" ? "" : "?tab=" + tab);
}
