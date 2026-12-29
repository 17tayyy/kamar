import type { FrameData } from "./frame";
import type { Change } from "./live";

// LogoNow is the logo of a project and what it can be, as GET /settings/logo answers it. logo is the id of the image it is
// told by, and repo that of its repositories, both missing when there is none.
export interface LogoNow {
  project: string;
  logo?: string;
  from: "repo" | "mine" | "drawn" | "letter";
  repo?: string;
  drawn: { state: "" | "drawing" | "ready" | "failed"; wish?: string; logos?: string[]; error?: string; why?: "plan" | "claude" };
  // held says the plan has no room for Claude to draw, and draws that this kamar runs agents.
  held?: boolean;
  draws: boolean;
}

export const logoPath = (project: string) => "/settings/logo?project=" + encodeURIComponent(project);
export const logoUrl = (id: string) => "/api/logos/" + encodeURIComponent(id);

// mostLogo is the most bytes of a logo kamar takes.
export const mostLogo = 1024 * 1024;

// plateOf is what goes behind a logo, as its id says: nothing, or a light or a dark plate, and whether it goes in it with
// some room around.
export function plateOf(id: string): { plate?: "light" | "dark"; inside: boolean } {
  const m = /-(light|dark)(-in)?\.\w+$/.exec(id);
  return { plate: m?.[1] as "light" | "dark" | undefined, inside: !!m?.[2] };
}

// onLogo is a project with another logo, in the frame and in its window.
export const onLogo =
  (project: string, from: LogoNow["from"], logo?: string): Change =>
  (path, data) => {
    if (path === "/frame") {
      const frame = data as FrameData;
      return { ...frame, projects: frame.projects.map((p) => (p.name === project ? { ...p, logo } : p)) };
    }
    return path === logoPath(project) ? { ...(data as LogoNow), from, logo } : data;
  };

export const onDrawing =
  (project: string, wish: string): Change =>
  (path, data) =>
    path === logoPath(project) ? { ...(data as LogoNow), drawn: { ...(data as LogoNow).drawn, state: "drawing", wish } } : data;
