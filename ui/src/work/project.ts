import { projectKey, useStored } from "~/lib/stored";

export const useProject = () => useStored(projectKey);

// scoped adds the project to an API path, so that kamar answers with that project's work only.
export function scoped(path: string, project: string): string {
  if (!project) return path;
  return path + (path.includes("?") ? "&" : "?") + "project=" + encodeURIComponent(project);
}
