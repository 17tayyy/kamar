import { prefetch, prefetchPaged } from "./api";
import { scoped } from "./project";

// warm asks ahead for what a section shows when it opens, so that going to it shows it at once instead of loading.
export function warm(section: string, project: string) {
  const none = new URLSearchParams({ q: "", repo: "" }).toString();
  switch (section) {
    case "tasks":
      prefetchPaged(scoped("/tasks?" + none, project), 60);
      prefetch(scoped("/tasks?state=backlog&limit=200&" + none, project));
      prefetch(scoped("/issues", project));
      prefetch("/machines");
      prefetch("/autostart");
      prefetch("/schedules");
      prefetch("/guards");
      break;
    case "pulls":
      prefetch(scoped("/pulls?limit=200&state=all", project));
      break;
    case "memory":
      prefetch("/wong/library");
      prefetch("/proposals");
      break;
    case "chat":
      prefetch("/chats");
      prefetch("/chats?archived=1");
      prefetch("/machines");
      break;
  }
}

// warmAll warms every section, once the app is idle after it opened.
export function warmAll(project: string) {
  for (const s of ["tasks", "pulls", "memory", "chat"]) warm(s, project);
}
